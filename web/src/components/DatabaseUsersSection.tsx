import { useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { api, ApiError, hasScope, newIdempotencyKey } from '../api/client';
import type { Account, DatabaseUser, DatabaseUsersResponse, DatabasesResponse, MutationAccepted } from '../api/types';
import { databaseUserCreateError, databaseUserDatabaseUsable, databaseUserDeleteConfirmed, databaseUserPasswordError, databaseUserPolicy } from '../utils/databaseUsers';
import { formatDateTime } from '../utils/format';
import { StatusPill } from './StatusPill';

interface Admin {
  csrfToken: string;
  busy: boolean;
  onBusyChange: (busy: boolean) => void;
  onJobCreated: (jobId: string, accountId: string, label: string) => void;
}
interface Props { account: Account; scopes: readonly string[]; refreshSignal: number; admin?: Admin; selfService?: Admin }
interface Pending {
  kind: 'create' | 'password' | 'delete';
  key: string;
  password: string;
  databaseId?: string;
  name?: string;
  target?: DatabaseUser;
}

export function databaseUserRetryNeeded(error: unknown): boolean {
  return !(error instanceof ApiError && error.status >= 400 && error.status < 500 && ![408, 429].includes(error.status));
}

export function DatabaseUserList({ response, onAction, disabled = true, compact = false }: {
  compact?: boolean;
  response: DatabaseUsersResponse;
  onAction?: (user: DatabaseUser, action: 'password' | 'delete') => void;
  disabled?: boolean;
}) {
  if (compact) return <>
    <h3>Người dùng hiện tại</h3>
    <p className="field-hint">Mỗi người dùng được gán cố định cho một cơ sở dữ liệu với quyền đọc/ghi của máy chủ.</p>
    <div className="database-table-scroll"><table className="database-table"><thead><tr><th scope="col">Người dùng</th><th scope="col">Cơ sở dữ liệu</th><th scope="col">Trạng thái</th><th scope="col">Thao tác</th></tr></thead><tbody>
      {response.data.length ? response.data.map(user => <tr key={user.id}><th scope="row" className="mono">{user.db_user}</th><td><span className="mono">{user.database_name}</span><br />{user.engine === 'mariadb' ? 'MariaDB' : 'PostgreSQL'}</td><td>{user.state === 'present' ? 'Đã yêu cầu tạo' : 'Đã yêu cầu xóa'}</td><td>{onAction && user.state === 'present' ? <div className="form-actions"><button type="button" className="btn btn-sm" disabled={disabled} onClick={() => onAction(user, 'password')} aria-label={`Đổi mật khẩu ${user.db_user}`}>Đổi mật khẩu</button><button type="button" className="btn btn-danger btn-sm" disabled={disabled} onClick={() => onAction(user, 'delete')} aria-label={`Thu hồi truy cập ${user.db_user}`}>Xóa người dùng</button></div> : '—'}</td></tr>) : <tr><td colSpan={4}>Bạn chưa có người dùng cơ sở dữ liệu.</td></tr>}
    </tbody></table></div>
    <details className="tool-help"><summary>Kết nối bằng mật khẩu và quyền truy cập</summary><DatabaseUserList response={response} /></details>
  </>;
  return <>
    <p className="section-desc">Mỗi DB user có danh tính riêng do hệ thống cấp, gắn cố định với một cơ sở dữ liệu. Quyền cố định, không tùy chỉnh cho từng user.</p>
    <p className="field-hint">PostgreSQL: đọc/ghi toàn bộ và CREATE trong schema của DB được gán.</p>
    {response.capabilities.mariadb ? <p className="field-hint">MariaDB: đọc/ghi, tạo, sửa và xóa bảng, chỉ mục, tham chiếu, bảng tạm và khóa bảng trong DB được gán. Không tạo view, routine, trigger hoặc event để tránh đối tượng mất chủ sở hữu khi xóa user.</p> : <p className="field-hint">Máy chủ hiện chỉ hỗ trợ DB user bằng mật khẩu cho PostgreSQL.</p>}
    <p className="field-hint">Bản ghi thể hiện trạng thái mục tiêu; cần job thành công để xác nhận đã áp dụng. Tên đã xóa không được tái sử dụng.</p>
    {!response.data.length ? <p className="section-desc">Tài khoản chưa có DB user. Tạo người dùng cho cơ sở dữ liệu hiện có được hỗ trợ.</p> : <div className="kv-list" role="list" aria-label="DB user của tài khoản">
      {response.data.map(user => <div className="restriction-row" role="listitem" key={user.id}>
        <div style={{ minWidth: 0, overflowWrap: 'anywhere' }}>
          <div className="cell-primary mono">{user.db_user}</div>
          <p className="cell-sub">Nhãn: {user.name} · {user.engine === 'mariadb' ? 'MariaDB' : 'PostgreSQL'} · DB được gán: <span className="mono">{user.database_name}</span></p>
          <p className="field-hint">{user.engine === 'mariadb' ? <>Kết nối <span className="mono">{user.db_user}@localhost</span> qua Unix socket MariaDB bên dưới, dùng mật khẩu.</> : 'Kết nối qua Unix socket PostgreSQL bên dưới, dùng db_user và mật khẩu.'}</p>
          <p className="cell-sub">Mục tiêu: {user.state === 'present' ? 'có DB user (present)' : 'xóa DB user (absent), bản ghi lưu'} · Revision {user.revision}</p>
          <p className="field-hint">Tạo lúc {formatDateTime(user.created_at)}</p>
          {onAction && user.state === 'present' ? <div className="form-actions">
            <button type="button" className="btn btn-sm" disabled={disabled} onClick={() => onAction(user, 'password')} aria-label={`Đổi mật khẩu ${user.db_user}`}>Đổi mật khẩu</button>
            <button type="button" className="btn btn-danger btn-sm" disabled={disabled} onClick={() => onAction(user, 'delete')} aria-label={`Xóa DB user ${user.db_user}`}>Xóa DB user</button>
          </div> : null}
        </div>
      </div>)}
    </div>}
    <h3>Kết nối PostgreSQL bằng mật khẩu</h3>
    <dl className="kv-list">
      <div className="kv-row"><dt className="kv-key">Unix socket</dt><dd className="kv-val mono">{response.connection.postgresql_socket} · port {response.connection.postgresql_port}</dd></div>
      <div className="kv-row"><dt className="kv-key">Xác thực</dt><dd className="kv-val">{response.connection.authentication}</dd></div>
    </dl>
    {response.capabilities.mariadb ? <>
      <h3>Kết nối MariaDB bằng mật khẩu</h3>
      <dl className="kv-list">
        <div className="kv-row"><dt className="kv-key">Unix socket</dt><dd className="kv-val mono">{response.connection.mariadb_socket}</dd></div>
        <div className="kv-row"><dt className="kv-key">Xác thực</dt><dd className="kv-val">{response.connection.mariadb_authentication}</dd></div>
      </dl>
      <p className="field-hint">Tài khoản MariaDB dùng hnu_…@localhost, chỉ kết nối qua Unix socket. Chọn socket, db_user và DB được gán trong cấu hình ứng dụng. mysql_native_password dùng SHA-1 kiểu cũ để tương thích, không có mức bảo vệ như SCRAM của PostgreSQL.</p>
    </> : null}
    <p className="field-hint">Dùng đúng db_user và tên DB được gán với mật khẩu đã đặt. Không có listener công khai. Danh tính UID Linux vẫn dùng peer cho PostgreSQL và unix_socket cho MariaDB; tạm khóa hosting chặn truy cập DB.</p>
    <p className="field-hint">Giới hạn toàn tài khoản: {response.limits.max_present} DB user present, {response.limits.max_records} bản ghi gồm cả đã xóa.</p>
  </>;
}

export function DatabaseUsersSection({ account, scopes, refreshSignal, admin: adminContext, selfService }: Props) {
  const admin = adminContext ?? selfService;
  const compact = !!selfService && !adminContext;
  const [response, setResponse] = useState<DatabaseUsersResponse | null>(null);
  const [databases, setDatabases] = useState<DatabasesResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);
  const [refresh, setRefresh] = useState(0);
  const [databaseId, setDatabaseId] = useState('');
  const [name, setName] = useState('');
  const [password, setPassword] = useState('');
  const [showPassword, setShowPassword] = useState(false);
  const [target, setTarget] = useState<{ user: DatabaseUser; action: 'password' | 'delete' } | null>(null);
  const [typed, setTyped] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [retry, setRetry] = useState(false);
  const [acceptedJob, setAcceptedJob] = useState(false);
  const pending = useRef<Pending | null>(null);
  const inFlight = useRef(false);
  const mounted = useRef(false);
  const id = useId();
  const canRead = hasScope(scopes, 'hosting.read');
  const canManage = !!admin?.csrfToken && canRead && hasScope(scopes, 'hosting.database_users');

  useEffect(() => {
    mounted.current = true;
    return () => { mounted.current = false; if (pending.current) pending.current.password = ''; pending.current = null; };
  }, []);
  useEffect(() => { setAcceptedJob(false); }, [refreshSignal]);
  useEffect(() => { if (!canManage) { if (pending.current) pending.current.password = ''; pending.current = null; setPassword(''); setShowPassword(false); setRetry(false); } }, [canManage]);
  useEffect(() => {
    const ctrl = new AbortController();
    setResponse(null); setDatabases(null); setLoadError(false);
    if (!canRead) { setLoading(false); return () => ctrl.abort(); }
    setLoading(true);
    void Promise.all([api.listDatabaseUsers(account.id, ctrl.signal), canManage ? api.listDatabases(account.id, ctrl.signal) : Promise.resolve(null)])
      .then(([users, dbs]) => { if (!ctrl.signal.aborted) { setResponse(users); setDatabases(dbs); } })
      .catch(() => { if (!ctrl.signal.aborted) setLoadError(true); })
      .finally(() => { if (!ctrl.signal.aborted) setLoading(false); });
    return () => ctrl.abort();
  }, [account.id, canRead, canManage, refreshSignal, refresh]);

  const policy = databaseUserPolicy(account, scopes, canManage, loading || loadError || submitting || retry || acceptedJob || !!admin?.busy);
  const available = databases?.data.filter(database => databaseUserDatabaseUsable(database, response ?? undefined)) ?? [];
  const selected = available.find(database => database.id === databaseId);
  const createError = response && databases && selected ? databaseUserCreateError(name, selected, databases, response) : null;
  const clear = () => { if (pending.current) pending.current.password = ''; pending.current = null; setPassword(''); setShowPassword(false); setTarget(null); setTyped(''); setRetry(false); };
  const reload = () => { setResponse(null); setLoading(true); setRefresh(value => value + 1); };

  const run = async (operation: Pending) => {
    if (!admin || !canManage || inFlight.current || admin.busy || acceptedJob) return;
    const allowed = databaseUserPolicy(account, scopes, true, false);
    if (operation.kind === 'create' ? !allowed.create : !allowed.maintain) return;
    pending.current = operation; inFlight.current = true; setSubmitting(true); setPassword(''); setShowPassword(false); setActionError(null); admin.onBusyChange(true);
    try {
      let ack: MutationAccepted;
      if (operation.kind === 'create') ack = await api.createDatabaseUser(admin.csrfToken, account.id, { database_id: operation.databaseId!, name: operation.name!, password: operation.password }, operation.key);
      else if (operation.kind === 'password') ack = await api.rotateDatabaseUserPassword(admin.csrfToken, account.id, operation.target!.id, { password: operation.password, expected_revision: operation.target!.revision }, operation.key);
      else ack = await api.deleteDatabaseUser(admin.csrfToken, account.id, operation.target!.id, operation.target!.revision, operation.key);
      operation.password = '';
      if (!mounted.current) return;
      clear(); setName(''); setAcceptedJob(true);
      admin.onJobCreated(ack.job_id, ack.account_id ?? account.id, operation.kind === 'create' ? 'Tạo DB user' : operation.kind === 'password' ? 'Đổi mật khẩu DB user' : 'Xóa DB user');
      reload();
    } catch (error) {
      if (!mounted.current) { operation.password = ''; return; }
      // API diagnostics may echo submitted secrets; show only fixed messages.
      if (databaseUserRetryNeeded(error)) { setRetry(true); setActionError('Chưa xác nhận được kết quả yêu cầu DB user.'); }
      else { clear(); reload(); setActionError('Yêu cầu DB user bị từ chối. Kiểm tra quyền, revision, giới hạn và trạng thái hosting rồi thử lại.'); }
    } finally {
      inFlight.current = false;
      if (mounted.current) { setSubmitting(false); admin.onBusyChange(false); }
    }
  };

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (!response || !canManage || retry) return;
    if (target) {
      const current = response.data.find(user => user.id === target.user.id && user.revision === target.user.revision && user.state === 'present');
      if (!policy.maintain || !current || (target.action === 'delete' && !databaseUserDeleteConfirmed(typed, current))) return;
      const error = target.action === 'password' ? databaseUserPasswordError(password) : null;
      if (error) { setActionError(error); return; }
      void run({ kind: target.action, target: current, password: target.action === 'password' ? password : '', key: newIdempotencyKey() });
    } else {
      if (!policy.create || !selected || !databases) return;
      const error = databaseUserCreateError(name, selected, databases, response) ?? databaseUserPasswordError(password);
      if (error) { setActionError(error); return; }
      void run({ kind: 'create', databaseId: selected.id, name, password, key: newIdempotencyKey() });
    }
  };

  return <section className={compact ? "database-workspace-section" : "card"} aria-label="Database users">
    <div className="card-head"><h2>{compact ? "Người dùng cơ sở dữ liệu" : "Database users"}</h2><button type="button" className="btn btn-sm" disabled={!canRead || loading || submitting || retry} onClick={reload}>Làm mới DB user</button></div>
    {!canRead ? <p className="section-desc">Cần quyền hosting.read để xem DB user.</p> : <>
      {!canManage ? <StatusPill text="Chỉ đọc" tone="neu" /> : null}
      {loading ? <p role="status">Đang tải DB user...</p> : null}
      {loadError ? <div className="banner error" role="alert">Không thể tải DB user hoặc danh sách DB. <button className="btn btn-sm" type="button" disabled={submitting || retry} onClick={reload}>Thử tải lại</button></div> : null}
      {actionError ? <p className="banner error" role="alert">{actionError}</p> : null}
      {submitting ? <p role="status">Đang gửi yêu cầu DB user...</p> : null}
      {acceptedJob ? <p role="status">Đã nhận job, chưa xác nhận áp dụng. Đang chờ kết quả tác vụ hosting.</p> : null}
      {retry && pending.current ? <div className="banner warn" role="status"><p>Chưa rõ kết quả. Thử gửi lại cùng yêu cầu; mật khẩu chỉ giữ tạm trong bộ nhớ phiên này.</p><button type="button" className="btn" disabled={submitting || !!admin?.busy || !databaseUserPolicy(account, scopes, canManage, false)[pending.current.kind === 'create' ? 'create' : 'maintain']} onClick={() => { if (pending.current) void run(pending.current); }}>Thử lại cùng yêu cầu</button></div> : null}

      {canManage && response && !retry ? <form className="field" onSubmit={submit}>
        <h3>{target ? `${target.action === 'delete' ? 'Xóa DB user' : 'Đổi mật khẩu'} ${target.user.db_user}` : (compact ? 'Thêm người dùng mới' : 'Tạo DB user')}</h3>
        {!target ? <>
          {!compact ? <p className="field-hint">Chỉ tạo khi hosting sẵn sàng, không hạn chế và không có job đang chạy. Đổi mật khẩu hoặc xóa dùng được khi hosting sẵn sàng hoặc lỗi và đang rảnh, kể cả tạm khóa hoặc vượt quota.</p> : null}
          <label htmlFor={`${id}-database`}>Cơ sở dữ liệu được gán</label>
          <select id={`${id}-database`} className="input" value={selected ? databaseId : ''} required disabled={!policy.create} onChange={event => setDatabaseId(event.target.value)}><option value="">Chọn cơ sở dữ liệu</option>{available.map(database => <option key={database.id} value={database.id}>{database.database_name} ({database.engine === 'mariadb' ? 'MariaDB' : 'PostgreSQL'})</option>)}</select>
          {!available.length ? <p className="field-hint">Chưa có cơ sở dữ liệu present hỗ trợ mật khẩu. Tạo cơ sở dữ liệu được hỗ trợ trước khi tạo DB user.</p> : null}
          <label htmlFor={`${id}-name`}>Tên người dùng</label>
          <input id={`${id}-name`} className="input mono" value={name} required maxLength={24} autoComplete="off" autoCapitalize="none" spellCheck={false} disabled={!policy.create} aria-invalid={!!createError} aria-describedby={`${id}-name-hint${createError ? ` ${id}-name-error` : ''}`} onChange={event => setName(event.target.value)} />
          <p id={`${id}-name-hint`} className="field-hint">1–24 ký tự a–z, 0–9 hoặc _, bắt đầu bằng chữ thường. db_user do hệ thống cấp; nhãn đã xóa không được dùng lại trên bất kỳ DB nào của tài khoản.</p>
          {createError ? <p id={`${id}-name-error`} className="field-error" aria-live="polite">{createError}</p> : null}
        </> : null}
        {target?.action === 'delete' ? <>
          <p className="section-desc">Xóa danh tính và quyền truy cập của DB user. Dữ liệu trong cơ sở dữ liệu được giữ nguyên. Bản ghi xóa vẫn được lưu; không thể tái sử dụng tên.</p>
          <label htmlFor={`${id}-confirm`}>Nhập chính xác {target.user.db_user} để xác nhận</label>
          <input id={`${id}-confirm`} className="input mono" value={typed} disabled={!policy.maintain} autoComplete="off" autoCapitalize="none" spellCheck={false} onChange={event => setTyped(event.target.value)} />
        </> : <>
          <label htmlFor={`${id}-password`}>Mật khẩu mới</label>
          <input id={`${id}-password`} className="input" type={showPassword ? "text" : "password"} autoComplete="new-password" spellCheck={false} value={password} minLength={16} maxLength={128} required disabled={target ? !policy.maintain : !policy.create} aria-describedby={`${id}-password-hint`} onChange={event => setPassword(event.target.value)} />
          <button type="button" className="btn btn-sm" aria-pressed={showPassword} disabled={target ? !policy.maintain : !policy.create} onClick={() => setShowPassword(value => !value)}>{showPassword ? 'Ẩn mật khẩu' : 'Hiện mật khẩu'}</button>
          <p id={`${id}-password-hint`} className="field-hint">16–128 ký tự ASCII in được (33–126), không có dấu cách. Mật khẩu được xóa khỏi biểu mẫu khi gửi, chỉ giữ tạm trong bộ nhớ nếu cần thử lại cùng yêu cầu.</p>
        </>}
        <div className="form-actions">
          {target ? <button type="button" className="btn" disabled={submitting} onClick={clear}>Hủy</button> : null}
          <button type="submit" className={target?.action === 'delete' ? 'btn btn-danger-solid' : 'btn btn-primary'} disabled={target ? !policy.maintain || (target.action === 'delete' ? !databaseUserDeleteConfirmed(typed, target.user) : !!databaseUserPasswordError(password)) : !policy.create || !selected || !!createError || !!databaseUserPasswordError(password)}>{target ? target.action === 'delete' ? 'Xác nhận xóa DB user' : 'Đổi mật khẩu' : 'Tạo DB user'}</button>
        </div>
      </form> : null}
      {response ? <DatabaseUserList compact={compact} response={response} onAction={canManage ? (user, action) => { if (!policy.maintain) return; setTarget({ user, action }); setPassword(''); setTyped(''); setActionError(null); } : undefined} disabled={!policy.maintain} /> : null}
    </>}
  </section>;
}
