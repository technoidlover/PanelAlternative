import { useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { api, ApiError, hasScope } from '../api/client';
import type { Account, DatabaseEngine, DatabaseEngineOption, DatabasesResponse, Job, MutationAccepted, TenantDatabase } from '../api/types';
import { databaseActions, databaseDeleteConfirmed, databaseNameError } from '../utils/databases';
import { formatDateTime, jobStatusLabel } from '../utils/format';

export interface DatabaseAdmin {
  csrfToken: string;
  busy: boolean;
  onBusyChange: (busy: boolean) => void;
  onJobCreated: (jobId: string, accountId: string, label: string) => void;
}

interface DatabasesSectionProps {
  account: Account;
  refreshSignal: number;
  admin?: DatabaseAdmin;
  selfService?: DatabaseAdmin;
  scopes?: readonly string[];
  jobContext?: { lastJob?: Job };
}

function errorMessage(error: unknown): string {
  if (error instanceof ApiError && error.status === 409 && error.code === 'database_users_present') return 'Cơ sở dữ liệu còn DB user present. Xóa các DB user được gán trong mục Database users trước khi xóa cơ sở dữ liệu.';
  return error instanceof ApiError
    ? `${error.message} (${error.code}${error.requestId ? `, ${error.requestId}` : ''})`
    : 'Yêu cầu cơ sở dữ liệu thất bại. Vui lòng thử lại.';
}

export function DatabaseList({ response, username, onDelete, deleteDisabled = true, compact = false }: {
  compact?: boolean;
  response: DatabasesResponse;
  username: string;
  onDelete?: (database: TenantDatabase) => void;
  deleteDisabled?: boolean;
}) {
  if (compact) return <>
    <h3>Cơ sở dữ liệu hiện tại</h3>
    <p className="field-hint">Thay đổi chỉ hoàn tất khi tác vụ thành công. Xóa người dùng được gán trước khi xóa cơ sở dữ liệu.</p>
    <div className="database-table-scroll"><table className="database-table"><thead><tr><th scope="col">Cơ sở dữ liệu</th><th scope="col">Loại</th><th scope="col">Trạng thái</th><th scope="col">Thao tác</th></tr></thead><tbody>
      {response.data.length ? response.data.map(database => <tr key={database.id}><th scope="row" className="mono">{database.database_name}</th><td>{database.engine === 'mariadb' ? 'MariaDB' : 'PostgreSQL'}</td><td>{database.state === 'present' ? 'Đã yêu cầu tạo' : 'Đã yêu cầu xóa'}</td><td>{onDelete && database.state === 'present' ? <button type="button" className="btn btn-danger btn-sm" disabled={deleteDisabled} onClick={() => onDelete(database)} aria-label={`Xóa cơ sở dữ liệu ${database.database_name}`}>Xóa</button> : '—'}</td></tr>) : <tr><td colSpan={4}>Bạn chưa có cơ sở dữ liệu.</td></tr>}
    </tbody></table></div>
    <details className="tool-help"><summary>Kết nối ứng dụng và giới hạn máy chủ</summary><DatabaseList response={response} username={username} /></details>
  </>;
  return (
    <>
      <p className="section-desc">Danh sách thể hiện trạng thái mục tiêu, không xác nhận engine đã áp dụng thành công. Bản ghi mục tiêu xóa được giữ lại; chưa tái sử dụng tên.</p>
      {response.data.length === 0 ? <p className="field-hint">Tài khoản chưa có bản ghi cơ sở dữ liệu.</p> : (
        <div className="kv-list" role="list" aria-label="Cơ sở dữ liệu của tài khoản">
          {response.data.map((database) => (
            <div key={database.id} role="listitem" className="restriction-row">
              <div>
                <div className="cell-primary mono">{database.database_name}</div>
                <p className="cell-sub">{database.engine} · Nhãn: {database.name} · User: <span className="mono">{database.db_user}</span></p>
                <p className="cell-sub">Mục tiêu: {database.state === 'present' ? 'có cơ sở dữ liệu (present)' : 'xóa cơ sở dữ liệu (absent), bản ghi lưu'} · {formatDateTime(database.created_at)}</p>
              </div>
              {onDelete && database.state === 'present' ? (
                <button type="button" className="btn btn-danger btn-sm" disabled={deleteDisabled}
                  aria-label={`Xóa cơ sở dữ liệu ${database.database_name} (${database.engine})`} onClick={() => onDelete(database)}>Xóa</button>
              ) : null}
            </div>
          ))}
        </div>
      )}
      <h3>Kết nối từ ứng dụng của tài khoản</h3>
      <p className="section-desc">Ứng dụng phải chạy dưới tài khoản Linux <span className="mono">hp_{username}</span> của hosting và dùng đúng DB user, tên cơ sở dữ liệu trong bản ghi. PostgreSQL dùng peer; MariaDB dùng unix_socket. Chưa có mật khẩu cho danh tính UID này hoặc truy cập DB từ xa. DB user riêng dùng mật khẩu trong mục Database users bên dưới, tùy hỗ trợ của máy chủ. Tạm khóa hosting sẽ chặn danh tính DB và ngắt phiên hiện tại.</p>
      <dl className="kv-list">
        <div className="kv-row"><dt className="kv-key">PostgreSQL Unix socket</dt><dd className="kv-val mono">{response.connection.postgresql_socket} · port {response.connection.postgresql_port}</dd></div>
        <div className="kv-row"><dt className="kv-key">MariaDB Unix socket</dt><dd className="kv-val mono">{response.connection.mariadb_socket}</dd></div>
      </dl>
      {!response.limits.per_tenant_database_cgroup ? (
        <p className="field-hint">Hai engine dùng dịch vụ DB chung. CPU/RAM của DB không được tính vào cgroup ứng dụng của từng hosting; giới hạn gói ứng dụng không giới hạn riêng tài nguyên DB.</p>
      ) : null}
      <p className="field-hint">Quản lý danh tính dùng mật khẩu riêng trong mục Database users; sao lưu cục bộ trong mục Sao lưu cơ sở dữ liệu. Panel chưa có SQL tùy ý. Cần xóa mọi DB user present được gán trước khi xóa cơ sở dữ liệu.</p>
    </>
  );
}

export function DatabasesSection({ account, refreshSignal, admin: adminContext, selfService, scopes = [], jobContext }: DatabasesSectionProps) {
  const admin = adminContext ?? (selfService?.csrfToken && hasScope(scopes, 'hosting.read') && hasScope(scopes, 'hosting.databases') ? selfService : undefined);
  const compact = !!selfService && !adminContext;
  const [acceptedJob, setAcceptedJob] = useState(false);
  const [uncertain, setUncertain] = useState(false);
  useEffect(() => { setAcceptedJob(false); }, [refreshSignal]);
  const [response, setResponse] = useState<DatabasesResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [revision, setRevision] = useState(0);
  const [engines, setEngines] = useState<DatabaseEngineOption[]>([]);
  const [enginesLoading, setEnginesLoading] = useState(false);
  const [engineError, setEngineError] = useState<string | null>(null);
  const [engineRevision, setEngineRevision] = useState(0);
  const [engine, setEngine] = useState<DatabaseEngine | ''>('');
  const [name, setName] = useState('');
  const [nameError, setNameError] = useState<string | null>(null);
  const [target, setTarget] = useState<TenantDatabase | null>(null);
  const [typedName, setTypedName] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const inFlight = useRef(false);
  const [actionError, setActionError] = useState<string | null>(null);
  const engineId = useId();
  const nameId = useId();
  const confirmId = useId();
  const isAdmin = Boolean(admin);

  useEffect(() => {
    const ctrl = new AbortController();
    setResponse(null);
    if (selfService && !hasScope(scopes, 'hosting.read')) { setLoading(false); return () => ctrl.abort(); }
    setLoading(true);
    setLoadError(null);
    void api.listDatabases(account.id, ctrl.signal).then((result) => {
      if (!ctrl.signal.aborted) setResponse(result);
    }).catch((error: unknown) => {
      if (!ctrl.signal.aborted) setLoadError(errorMessage(error));
    }).finally(() => {
      if (!ctrl.signal.aborted) setLoading(false);
    });
    return () => ctrl.abort();
  }, [account.id, refreshSignal, revision, Boolean(selfService), hasScope(scopes, 'hosting.read')]);

  useEffect(() => {
    if (!isAdmin) return;
    const ctrl = new AbortController();
    setEnginesLoading(true);
    setEngineError(null);
    setEngines([]);
    void api.listDatabaseEngines(ctrl.signal).then((result) => {
      if (!ctrl.signal.aborted) setEngines(result.data);
    }).catch((error: unknown) => {
      if (!ctrl.signal.aborted) setEngineError(errorMessage(error));
    }).finally(() => {
      if (!ctrl.signal.aborted) setEnginesLoading(false);
    });
    return () => ctrl.abort();
  }, [isAdmin, engineRevision]);

  const actions = response ? databaseActions(account, response, loading || Boolean(loadError) || submitting || acceptedJob || uncertain || !admin?.csrfToken || Boolean(admin?.busy)) : { create: false, delete: false };
  const installed = engines.filter((option) => option.installed);
  const selectedInstalled = installed.some((option) => option.id === engine);

  const mutate = async (request: () => Promise<MutationAccepted>, label: string) => {
    if (!admin || inFlight.current) return;
    inFlight.current = true;
    setSubmitting(true);
    admin.onBusyChange(true);
    setActionError(null);
    try {
      const accepted = await request();
      setAcceptedJob(true);
      admin.onJobCreated(accepted.job_id, accepted.account_id ?? account.id, label);
      setName('');
      setTarget(null);
      setTypedName('');
      setRevision((value) => value + 1);
    } catch (error) {
      setUncertain(!(error instanceof ApiError && error.status >= 400 && error.status < 500 && ![408, 429].includes(error.status)));
      setActionError(errorMessage(error));
    } finally {
      inFlight.current = false;
      setSubmitting(false);
      admin.onBusyChange(false);
    }
  };

  const create = (event: FormEvent) => {
    event.preventDefault();
    if (!admin || !response || !actions.create || !engine || !selectedInstalled || enginesLoading || engineError) return;
    const error = databaseNameError(name, engine, response.data);
    setNameError(error);
    if (error) return;
    void mutate(() => api.createDatabase(admin.csrfToken, account.id, { engine, name }), `Tạo DB ${engine}/${name} cho ${account.username}`);
  };

  const remove = (event: FormEvent) => {
    event.preventDefault();
    if (!admin || !target || !actions.delete || !response?.data.some((database) => database.id === target.id && database.state === 'present') || !databaseDeleteConfirmed(typedName, target)) return;
    void mutate(() => api.deleteDatabase(admin.csrfToken, account.id, target.id), `Xóa DB ${target.database_name} của ${account.username}`);
  };

  return (
    <section className={compact ? "database-workspace-section" : "card"} aria-label="Cơ sở dữ liệu">
      <div className="card-head">
        <h2>{compact && admin ? "Tạo cơ sở dữ liệu" : "Cơ sở dữ liệu"}</h2>
        <button type="button" className="btn btn-sm" disabled={loading || submitting} onClick={() => setRevision((value) => value + 1)}>Làm mới DB</button>
      </div>
      {loading ? <p role="status">Đang tải cơ sở dữ liệu...</p> : null}
      {loadError ? <div className="banner error" role="alert"><div className="banner-body">{loadError}</div><button type="button" className="btn btn-sm" disabled={loading} onClick={() => setRevision((value) => value + 1)}>Thử lại</button></div> : null}
      {actionError ? <div className="banner error" role="alert">{actionError}</div> : null}

      {!compact && response ? <DatabaseList compact={compact} response={response} username={account.username} onDelete={admin ? (database) => { setTarget(database); setTypedName(''); setActionError(null); } : undefined} deleteDisabled={!actions.delete} /> : null}
      {jobContext ? <p className="field-hint">Job hosting gần nhất: {jobContext.lastJob ? `${jobContext.lastJob.id} · ${jobStatusLabel(jobContext.lastJob.status).text}${jobContext.lastJob.error ? ` · ${jobContext.lastJob.error}` : ''}` : 'chưa có dữ liệu job; xem lịch sử tác vụ bên dưới.'}</p> : null}
      {acceptedJob ? <p role="status">Đang chờ kết quả tác vụ cơ sở dữ liệu…</p> : null}
      {uncertain ? <p className="banner warn" role="alert">Chưa xác nhận được yêu cầu. Kiểm tra danh sách và lịch sử tác vụ trước khi gửi yêu cầu mới.</p> : null}
      {admin ? (
        <>
          {!compact ? <h3>Tạo cơ sở dữ liệu</h3> : null}
          {!compact ? <p className="field-hint">Chỉ tạo khi hosting sẵn sàng, không tạm khóa và không có job đang chạy. Tối đa 20 DB mục tiêu present và 40 bản ghi gồm cả mục tiêu xóa là giới hạn kỹ thuật, không phải quota gói. Có thể xóa khi tạm khóa hoặc lỗi nếu hosting đang rảnh.</p> : <p className="section-desc">Chọn loại cơ sở dữ liệu và đặt tên cho ứng dụng của bạn.</p>}
          {enginesLoading ? <p role="status">Đang kiểm tra engine...</p> : null}
          {engineError ? <div className="banner error" role="alert"><div className="banner-body">{engineError}</div><button type="button" className="btn btn-sm" onClick={() => setEngineRevision((value) => value + 1)}>Thử lại danh mục engine</button></div> : null}
          {!enginesLoading && !engineError && installed.length === 0 ? <p className="field-hint">Danh mục chưa có engine DB được xác nhận đã cài và kết nối được.</p> : null}
          <form className="field" onSubmit={create}>
            <label htmlFor={engineId}>Loại cơ sở dữ liệu</label>
            <select id={engineId} className="input" value={selectedInstalled ? engine : ''} required
              disabled={!actions.create || enginesLoading || Boolean(engineError) || installed.length === 0}
              onChange={(event) => { setEngine(event.target.value as DatabaseEngine); setNameError(null); }}>
              <option value="" disabled>Chọn loại cơ sở dữ liệu</option>
              {installed.map((option) => <option key={option.id} value={option.id}>{option.id === 'mariadb' ? 'MariaDB' : 'PostgreSQL'}</option>)}
            </select>
            <label htmlFor={nameId}>Tên cơ sở dữ liệu</label>
            <input id={nameId} className="input mono" value={name} required maxLength={24} autoComplete="off" spellCheck={false}
              disabled={!actions.create} aria-invalid={Boolean(nameError)} aria-describedby={`${nameId}-hint${nameError ? ` ${nameId}-error` : ''}`}
              onChange={(event) => { setName(event.target.value); setNameError(null); }} />
            <p id={`${nameId}-hint`} className="field-hint">1–24 ký tự a–z, 0–9 hoặc _, bắt đầu bằng chữ thường. Tên vật lý do hệ thống cấp.</p>
            {nameError ? <p id={`${nameId}-error`} className="field-error" role="alert">{nameError}</p> : null}
            <div className="form-actions"><button type="submit" className="btn btn-primary" disabled={!actions.create || !selectedInstalled || !name || enginesLoading || Boolean(engineError)}>{submitting ? 'Đang gửi...' : 'Tạo cơ sở dữ liệu'}</button></div>
          </form>
          {target ? (
            <form className="field" onSubmit={remove} aria-label={`Xác nhận xóa ${target.database_name}`}>
              <h3>Xóa cơ sở dữ liệu</h3>
              <p className="section-desc">Xóa vĩnh viễn dữ liệu của <span className="mono">{target.database_name}</span> ({target.engine}). Bản sao lưu cục bộ đã có được giữ riêng; bản ghi mục tiêu xóa vẫn được giữ lại.</p>
              <label htmlFor={confirmId}>Nhập chính xác <span className="mono">{target.database_name}</span> để xác nhận</label>
              <input id={confirmId} className="input mono" autoFocus autoComplete="off" spellCheck={false} value={typedName} disabled={!actions.delete}
                onChange={(event) => setTypedName(event.target.value)} />
              <div className="form-actions">
                <button type="button" className="btn" disabled={submitting} onClick={() => { setTarget(null); setTypedName(''); }}>Hủy</button>
                <button type="submit" className="btn btn-danger-solid" disabled={!actions.delete || !databaseDeleteConfirmed(typedName, target)}>{submitting ? 'Đang gửi...' : 'Xác nhận xóa cơ sở dữ liệu'}</button>
              </div>
            </form>
          ) : null}
        </>
      ) : null}

      {compact && response ? <DatabaseList compact={compact} response={response} username={account.username} onDelete={admin ? (database) => { setTarget(database); setTypedName(''); setActionError(null); } : undefined} deleteDisabled={!actions.delete} /> : null}
    </section>
  );
}
