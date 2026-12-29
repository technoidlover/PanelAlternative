import { useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { api, ApiError, hasScope, newIdempotencyKey } from '../api/client';
import type { Account, DatabaseBackup, DatabaseBackupsResponse, DatabasesResponse, MutationAccepted } from '../api/types';
import { backupCreateError, backupDeletable, backupDeleteConfirmed, backupPolicy, backupRestoreError, validBackupDatabaseHistory } from '../utils/databaseBackups';
import { formatBytes, formatDateTime, type PillTone } from '../utils/format';
import { StatusPill } from './StatusPill';

interface Admin {
  csrfToken: string;
  busy: boolean;
  onBusyChange: (busy: boolean) => void;
  onJobCreated: (jobId: string, accountId: string, label: string) => void;
}
interface Props { account: Account; scopes: readonly string[]; refreshSignal: number; admin?: Admin }
type Pending = { key: string } & (
  { kind: 'create'; input: { database_id: string; label: string } } |
  { kind: 'restore'; backupId: string; input: { name: string } } |
  { kind: 'delete'; backupId: string }
);

export function backupRetryNeeded(error: unknown): boolean {
  return !(error instanceof ApiError && error.status >= 400 && error.status < 500 && ![408, 429].includes(error.status));
}

const statuses: Record<DatabaseBackup['status'], { text: string; tone: PillTone }> = {
  queued: { text: 'Đang chờ', tone: 'info' }, ready: { text: 'Sẵn sàng', tone: 'pos' },
  failed: { text: 'Thất bại', tone: 'neg' }, deleting: { text: 'Đang xóa', tone: 'warn' }, absent: { text: 'Đã xóa', tone: 'neu' },
};

export function DatabaseBackupList({ response, onAction, writeDisabled = true, deleteDisabled = true }: {
  response: DatabaseBackupsResponse;
  onAction?: (backup: DatabaseBackup, kind: 'restore' | 'delete') => void;
  writeDisabled?: boolean;
  deleteDisabled?: boolean;
}) {
  return <>
    <p className="field-hint">Giới hạn: {response.limits.max_present} bản sao lưu chưa xóa, {response.limits.max_records} bản ghi lịch sử; tối đa {formatBytes(response.limits.max_archive_bytes)} mỗi tệp sao lưu. Tệp PostgreSQL không nén. Nhãn đã dùng được giữ vĩnh viễn trong tài khoản.</p>
    {!response.data.length ? <p className="section-desc">Tài khoản chưa có bản sao lưu cơ sở dữ liệu.</p> : <div className="kv-list" role="list" aria-label="Bản sao lưu của tài khoản">
      {response.data.map(backup => <div className="restriction-row" role="listitem" key={backup.id}>
        <div style={{ minWidth: 0, overflowWrap: 'anywhere' }}>
          <div className="pill-list"><span className="cell-primary">{backup.label}</span><StatusPill {...statuses[backup.status]} /></div>
          <p className="cell-sub">{backup.engine === 'postgresql' ? 'PostgreSQL' : 'MariaDB'} · DB nguồn: <span className="mono">{backup.source_database_name}</span></p>
          <p className="cell-sub">{formatDateTime(backup.created_at)} (UTC+7) · Trạng thái: {backup.status}</p>
          <p className="field-hint">Kích thước: {backup.size_bytes.toLocaleString('vi-VN')} byte · SHA-256: <span className="mono">{backup.sha256 || 'Chưa có'}</span></p>
          <details className="database-backup-identifiers"><summary>Định danh sao lưu</summary><p className="field-hint">{backup.id} · DB nguồn: {backup.source_database_id}</p></details>
          {backup.status === 'failed' ? <p className="field-hint">Bản sao lưu thất bại chỉ có thể xóa. Muốn sao lưu lại, tạo yêu cầu mới với nhãn mới. Lỗi sao lưu không có nghĩa website đã dừng.</p> : null}
          {onAction && backupDeletable(backup) ? <div className="form-actions">
            {backup.status === 'ready' ? <button type="button" className="btn btn-sm" disabled={writeDisabled} onClick={() => onAction(backup, 'restore')} aria-label={`Khôi phục ${backup.label}`}>Khôi phục vào DB mới</button> : null}
            <button type="button" className="btn btn-danger btn-sm" disabled={deleteDisabled} onClick={() => onAction(backup, 'delete')} aria-label={`Xóa sao lưu ${backup.label}`}>Xóa</button>
          </div> : null}
        </div>
      </div>)}
    </div>}
  </>;
}

export function DatabaseBackupsSection({ account, scopes, refreshSignal, admin }: Props) {
  const [response, setResponse] = useState<DatabaseBackupsResponse | null>(null);
  const [databases, setDatabases] = useState<DatabasesResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState(false);
  const [historyError, setHistoryError] = useState(false);
  const [refresh, setRefresh] = useState(0);
  const [databaseId, setDatabaseId] = useState('');
  const [label, setLabel] = useState('');
  const [name, setName] = useState('');
  const [target, setTarget] = useState<{ backup: DatabaseBackup; kind: 'restore' | 'delete' } | null>(null);
  const [typed, setTyped] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [retry, setRetry] = useState(false);
  const [acceptedJob, setAcceptedJob] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);
  const pending = useRef<Pending | null>(null);
  const inFlight = useRef(false);
  const mounted = useRef(false);
  const actionInput = useRef<HTMLInputElement>(null);
  const id = useId();
  const canRead = hasScope(scopes, 'hosting.read');
  const canManage = !!admin && canRead && hasScope(scopes, 'hosting.database_backups');
  const accountState = JSON.stringify([account.lifecycle, account.restrictions]);

  useEffect(() => { mounted.current = true; return () => { mounted.current = false; pending.current = null; }; }, []);
  useEffect(() => { setAcceptedJob(false); }, [refreshSignal]);
  useEffect(() => { actionInput.current?.focus(); }, [target]);
  useEffect(() => {
    const ctrl = new AbortController();
    setResponse(null); setDatabases(null); setLoadError(false); setHistoryError(false);
    if (!canRead) { setLoading(false); return () => ctrl.abort(); }
    setLoading(true);
    const backups = api.listDatabaseBackups(account.id, ctrl.signal).then(result => {
      if (!ctrl.signal.aborted) setResponse(result);
    }).catch(() => { if (!ctrl.signal.aborted) setLoadError(true); });
    const history = canManage ? api.listDatabases(account.id, ctrl.signal).then(result => {
      if (!validBackupDatabaseHistory(result)) throw new Error('Invalid database history');
      if (!ctrl.signal.aborted) setDatabases(result);
    }).catch(() => { if (!ctrl.signal.aborted) setHistoryError(true); }) : Promise.resolve();
    void Promise.all([backups, history]).finally(() => { if (!ctrl.signal.aborted) setLoading(false); });
    return () => ctrl.abort();
  }, [account.id, accountState, canRead, canManage, refreshSignal, refresh]);

  const policy = backupPolicy(account, scopes, canManage, loading || loadError || submitting || retry || acceptedJob || !!admin?.busy);
  const writable = policy.write && !!databases && databases.lifecycle === 'ready' && databases.restrictions.length === 0;
  const available = databases?.data.filter(database => database.state === 'present' && response?.capabilities[database.engine]) ?? [];
  const createError = response && databases ? backupCreateError(label, databaseId, databases, response) : null;
  const currentTarget = response?.data.find(backup => backup.id === target?.backup.id);
  const restoreError = databases && currentTarget ? backupRestoreError(name, currentTarget, databases) : null;
  const clear = () => { pending.current = null; setTarget(null); setTyped(''); setName(''); setRetry(false); };
  const reload = () => { setResponse(null); setDatabases(null); setLoading(true); setRefresh(value => value + 1); };

  const run = async (operation: Pending) => {
    if (!admin || !canManage || inFlight.current || admin.busy || acceptedJob) return;
    const allowed = backupPolicy(account, scopes, true, false);
    if (operation.kind === 'delete' ? !allowed.remove : !allowed.write) return;
    pending.current = operation; inFlight.current = true; setSubmitting(true); setActionError(null); admin.onBusyChange(true);
    try {
      let ack: MutationAccepted;
      if (operation.kind === 'create') ack = await api.createDatabaseBackup(admin.csrfToken, account.id, operation.input, operation.key);
      else if (operation.kind === 'restore') ack = await api.restoreDatabaseBackup(admin.csrfToken, account.id, operation.backupId, operation.input, operation.key);
      else ack = await api.deleteDatabaseBackup(admin.csrfToken, account.id, operation.backupId, operation.key);
      if (!mounted.current) return;
      clear(); setLabel(''); setAcceptedJob(true);
      admin.onJobCreated(ack.job_id, ack.account_id ?? account.id, operation.kind === 'create' ? 'Sao lưu cơ sở dữ liệu' : operation.kind === 'restore' ? 'Khôi phục vào DB mới' : 'Xóa bản sao lưu');
      reload();
    } catch (error) {
      if (!mounted.current) return;
      if (backupRetryNeeded(error)) { setRetry(true); setActionError('Chưa xác nhận được kết quả yêu cầu sao lưu.'); }
      else { clear(); reload(); setActionError('Yêu cầu bị từ chối. Làm mới và kiểm tra quyền, nhãn, giới hạn và trạng thái hosting.'); }
    } finally {
      inFlight.current = false;
      admin.onBusyChange(false);
      if (mounted.current) setSubmitting(false);
    }
  };

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (!response || retry || !canManage) return;
    if (target) {
      if (!currentTarget) return;
      if (target.kind === 'delete') {
        if (policy.remove && backupDeleteConfirmed(typed, currentTarget)) void run({ kind: 'delete', backupId: currentTarget.id, key: newIdempotencyKey() });
      } else if (writable && databases && !backupRestoreError(name, currentTarget, databases)) {
        void run({ kind: 'restore', backupId: currentTarget.id, input: { name }, key: newIdempotencyKey() });
      }
    } else if (writable && databases && !backupCreateError(label, databaseId, databases, response)) {
      void run({ kind: 'create', input: { database_id: databaseId, label }, key: newIdempotencyKey() });
    }
  };

  return <section className="card" aria-label="Sao lưu cơ sở dữ liệu">
    <div className="card-head"><h2>Sao lưu cơ sở dữ liệu</h2><button type="button" className="btn btn-sm" disabled={!canRead || loading || submitting} onClick={reload}>Làm mới sao lưu</button></div>
    <p className="section-desc">Bản sao lưu cục bộ trên cùng máy chủ, không phải bản dự phòng ngoài máy chủ cho khôi phục thảm họa. Không sao lưu toàn bộ máy chủ.</p>
    <p className="field-hint">Phạm vi ban đầu: bảng thường và sequence trong schema public của PostgreSQL; bảng InnoDB của MariaDB. Máy chủ từ chối view, routine, event, trigger, cột sinh, kiểu dữ liệu tùy chỉnh, phân vùng và tên bảng ngoài ASCII hoặc định danh không đơn giản.</p>
	<p className="field-hint">Tạm dừng migration và các thay đổi cấu trúc bảng trong lúc sao lưu.</p>
    <p className="field-hint">Khôi phục chỉ vào cơ sở dữ liệu mới cùng tài khoản và engine, không ghi đè, không sao chép hay tạo thông tin đăng nhập. Có thể khôi phục bản sẵn sàng khi DB nguồn đã xóa.</p>
    {!canRead ? <p className="field-hint">Cần quyền hosting.read để xem sao lưu.</p> : null}
    {loading ? <p role="status">Đang tải sao lưu...</p> : null}
    {loadError ? <div className="banner error" role="alert">Không tải được bản sao lưu. Chọn Làm mới sao lưu để thử lại.</div> : null}
    {historyError ? <div className="banner error" role="alert">Không tải được lịch sử DB để kiểm tra tên mới. Tạo và khôi phục đang khóa; vẫn có thể xóa sao lưu. Chọn Làm mới sao lưu để thử lại.</div> : null}
    {actionError ? <div className="banner error" role="alert">{actionError}</div> : null}
    {retry ? <div><p className="field-hint">Thử lại gửi đúng yêu cầu cũ để tránh tạo trùng. Không gửi yêu cầu mới khi kết quả chưa rõ.</p><button type="button" className="btn" disabled={submitting || !!admin?.busy || !(pending.current?.kind === 'delete' ? backupPolicy(account, scopes, canManage, false).remove : backupPolicy(account, scopes, canManage, false).write)} onClick={() => { if (pending.current) void run(pending.current); }}>Thử lại cùng yêu cầu</button></div> : null}
    {acceptedJob ? <p role="status">Đã nhận job, chưa xác nhận hoàn tất. Theo dõi tác vụ; dữ liệu được tải lại khi job kết thúc.</p> : null}
    {canManage && account.lifecycle === 'failed' ? <p className="field-hint">Hosting đang lỗi: dùng Đồng bộ lại sau lỗi (Reconcile) trước khi tạo hoặc khôi phục. Nếu lượt khôi phục bị gián đoạn, kết quả chưa xác định và DB mới được giữ lại; sau đồng bộ, khôi phục vào DB mới với nhãn khác, không chạy lại lượt nhập dang dở.</p> : null}
    {response ? <DatabaseBackupList response={response} writeDisabled={!writable} deleteDisabled={!policy.remove} onAction={canManage ? (backup, kind) => { setTarget({ backup, kind }); setTyped(''); setName(''); setActionError(null); } : undefined} /> : null}
    {canManage && response ? <>
      <p className="field-hint">Tạo và khôi phục cần hosting sẵn sàng, không hạn chế và không có tác vụ đang chạy. Xóa bản sẵn sàng hoặc thất bại vẫn được phép khi tạm khóa hoặc vượt quota, nếu hosting đang rảnh.</p>
      <form className="field" onSubmit={submit} aria-label={target ? (target.kind === 'delete' ? 'Xác nhận xóa sao lưu' : 'Khôi phục vào DB mới') : 'Tạo bản sao lưu'}>
        {target ? <>
          <h3>{target.kind === 'delete' ? 'Xóa bản sao lưu' : 'Khôi phục vào DB mới'}: {target.backup.label}</h3>
          {target.kind === 'delete' ? <>
            <p className="section-desc">Xóa tệp sao lưu vĩnh viễn. Bản ghi và nhãn vẫn được giữ; DB nguồn không bị xóa.</p>
            <label htmlFor={`${id}-confirm`}>Nhập chính xác {target.backup.label} để xác nhận</label>
            <input ref={actionInput} id={`${id}-confirm`} className="input mono" autoComplete="off" autoCapitalize="none" spellCheck={false} value={typed} disabled={!policy.remove} onChange={event => setTyped(event.target.value)} />
          </> : <>
            <p className="section-desc">Tạo một DB {target.backup.engine === 'postgresql' ? 'PostgreSQL' : 'MariaDB'} mới từ bản sao lưu này. DB nguồn được giữ nguyên. Không tạo DB user hay sao chép mật khẩu.</p>
            <p className="field-hint">Nếu khôi phục bị gián đoạn, kết quả chưa xác định và DB mới được giữ lại. Đồng bộ lại hosting bị lỗi (Reconcile), rồi khôi phục vào DB mới với nhãn khác. Không chạy lại lượt nhập dang dở.</p>
            <label htmlFor={`${id}-name`}>Nhãn DB mới</label>
            <input ref={actionInput} id={`${id}-name`} className="input mono" autoComplete="off" autoCapitalize="none" spellCheck={false} required maxLength={24} value={name} disabled={!writable} aria-invalid={!!name && !!restoreError} aria-describedby={`${id}-name-hint ${id}-name-error`} onChange={event => setName(event.target.value)} />
            <p className="field-hint" id={`${id}-name-hint`}>1–24 ký tự a–z, 0–9 hoặc _, bắt đầu bằng chữ thường. Tên mới chưa từng dùng trong cùng engine, kể cả DB đã xóa. Hệ thống cấp tên vật lý mới.</p>
            <p className="field-error" id={`${id}-name-error`} aria-live="polite">{name ? restoreError : ''}</p>
          </>}
          <div className="form-actions"><button type="button" className="btn" disabled={submitting || retry} onClick={clear}>Hủy</button><button type="submit" className={target.kind === 'delete' ? 'btn btn-danger-solid' : 'btn btn-primary'} disabled={target.kind === 'delete' ? !policy.remove || !currentTarget || !backupDeleteConfirmed(typed, currentTarget) : !writable || !currentTarget || !!restoreError || !name}>{submitting ? 'Đang gửi...' : target.kind === 'delete' ? 'Xác nhận xóa sao lưu' : 'Khôi phục vào DB mới'}</button></div>
        </> : <>
          <h3>Tạo bản sao lưu</h3>
          <label htmlFor={`${id}-database`}>DB nguồn</label>
          <select id={`${id}-database`} className="input" value={available.some(database => database.id === databaseId) ? databaseId : ''} required disabled={!writable} onChange={event => setDatabaseId(event.target.value)}><option value="">Chọn cơ sở dữ liệu</option>{available.map(database => <option key={database.id} value={database.id}>{database.database_name} ({database.engine === 'postgresql' ? 'PostgreSQL' : 'MariaDB'})</option>)}</select>
          <label htmlFor={`${id}-label`}>Nhãn sao lưu</label>
          <input id={`${id}-label`} className="input" autoComplete="off" autoCapitalize="none" spellCheck={false} required maxLength={24} value={label} disabled={!writable} aria-invalid={!!label && !!createError} aria-describedby={`${id}-label-hint ${id}-label-error`} onChange={event => setLabel(event.target.value)} />
          <p className="field-hint" id={`${id}-label-hint`}>1–24 ký tự a–z, 0–9 hoặc _, bắt đầu bằng chữ thường. Dùng nhãn mới cho mỗi bản sao lưu.</p>
          <p className="field-error" id={`${id}-label-error`} aria-live="polite">{label ? createError : ''}</p>
          {!loading && databases && !available.length ? <p className="field-hint">Chưa có DB nguồn hiện có. Bản sao lưu sẵn sàng vẫn có thể khôi phục vào DB mới.</p> : null}
          <div className="form-actions"><button type="submit" className="btn btn-primary" disabled={!writable || !!createError || !label || !databaseId}>{submitting ? 'Đang gửi...' : 'Tạo bản sao lưu'}</button></div>
        </>}
      </form>
    </> : null}
  </section>;
}
