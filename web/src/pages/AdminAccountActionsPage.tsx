import { useEffect, useRef, useState, type FormEvent } from 'react';
import { api, ApiError, newIdempotencyKey } from '../api/client';
import type { Account, AccountsResponse, Job, Plan, SuspensionReason } from '../api/types';
import { activePlans, canApplyPlan, planLimitFields, validPlan } from '../utils/plans';
import { formatBytes, lifecycleLabel, restrictionLabel } from '../utils/format';
import { ADMIN_ACCOUNT_ACTION_TITLES, accountActionAllowed, accountActionBlocked, accountActionObserved, actionAccountFingerprint,
  hasActionScope, validActionAccount, validActionAccounts, validActionAccepted, validActionJob, validActionJobs,
  type AdminAccountAction, type FrozenAccountAction } from '../utils/adminAccountActions';
import './AdminAccountActionsPage.css';
export type { AdminAccountAction } from '../utils/adminAccountActions';

export interface AdminAccountActionsPageProps {
  action: AdminAccountAction; plans: Plan[]; scopes: string[]; csrfToken: string;
  onJobAccepted?: (jobId: string, accountId: string, label: string) => void;
  onCompleted?: () => void;
}
type Load<T> = { key: string; value?: T; error?: string };
type Progress = { request: FrozenAccountAction; phase: 'sending' | 'uncertain' | 'polling' | 'read-error' | 'failed' | 'rejected' | 'succeeded'; jobId?: string; message?: string };
const message = (e: unknown) => e instanceof ApiError && e.status === 403 ? 'Phiên này không có quyền thực hiện thao tác.' :
  e instanceof ApiError && e.status === 409 ? 'Tài khoản đã thay đổi hoặc đang có tác vụ. Hãy đọc lại trạng thái.' : 'Không thể xác nhận kết quả. Hãy thử đọc lại.';

export function AdminAccountActionsPage({ action, plans, scopes, csrfToken, onJobAccepted, onCompleted }: AdminAccountActionsPageProps) {
  const scopeKey = scopes.join(',');
  const allowed = accountActionAllowed(action, scopes) && !!csrfToken;
  const contextKey = JSON.stringify([action, scopeKey, csrfToken]);
  const [role, setRole] = useState<Load<boolean>>({ key: '' });
  const [q, setQ] = useState(''), [search, setSearch] = useState(''), [page, setPage] = useState(1);
  const [revision, setRevision] = useState(0), [readRevision, setReadRevision] = useState(0);
  const [list, setList] = useState<Load<AccountsResponse>>({ key: '' });
  const [selected, setSelected] = useState('');
  const [detail, setDetail] = useState<Load<{ account: Account; jobs: Job[] }>>({ key: '' });
  const [planName, setPlanName] = useState(''), [typedName, setTypedName] = useState('');
  const [progress, setProgress] = useState<Progress | null>(null);
  const busy = useRef(false), generation = useRef(0);
  const callbacks = useRef({ onJobAccepted, onCompleted }); callbacks.current = { onJobAccepted, onCompleted };
  const acceptedIds = useRef(new Set<string>()), completedIds = useRef(new Set<string>());
  const roleReady = allowed && role.key === contextKey && role.value === true;
  const listKey = JSON.stringify([contextKey, search, page, revision]);
  const detailKey = JSON.stringify([contextKey, selected, revision]);
  const result = roleReady && list.key === listKey ? list.value : undefined;
  const listError = list.key === listKey ? list.error : undefined;
  const current = roleReady && detail.key === detailKey ? detail.value : undefined;
  const account = current?.account;
  const locked = !!progress && !['failed', 'rejected', 'succeeded'].includes(progress.phase);
  const mountedContext = useRef(contextKey); mountedContext.current = contextKey;

  useEffect(() => {
    const controller = new AbortController(); generation.current++; busy.current = false;
    setProgress(null); setSelected(''); setDetail({ key: '' }); setPlanName(''); setTypedName(''); setRole({ key: contextKey });
    if (allowed) api.getSession(controller.signal).then(session => {
      if (controller.signal.aborted) return;
      if (session.role !== 'admin' || session.hosting || session.csrf_token !== csrfToken || !accountActionAllowed(action, session.scopes)) throw new Error('forbidden');
      setRole({ key: contextKey, value: true });
    }).catch(() => { if (!controller.signal.aborted) setRole({ key: contextKey, error: 'Cần phiên quản trị toàn cục có quyền phù hợp. Hãy đăng nhập lại.' }); });
    return () => { generation.current++; controller.abort(); };
  }, [contextKey, allowed, action, csrfToken]);

  useEffect(() => {
    if (!roleReady) return;
    const controller = new AbortController(); setList({ key: listKey });
    api.listAccounts(controller.signal, { q: search, page, per_page: 25, status: 'all' }).then(value => {
      if (controller.signal.aborted) return;
      if (!validActionAccounts(value, page)) throw new Error('invalid_response');
      setList({ key: listKey, value });
    }).catch(e => { if (!controller.signal.aborted) setList({ key: listKey, error: message(e) }); });
    return () => controller.abort();
  }, [roleReady, listKey, search, page]);

  useEffect(() => {
    if (!roleReady || !selected) return;
    const controller = new AbortController(); setDetail({ key: detailKey }); setPlanName(''); setTypedName('');
    Promise.all([api.getAccount(selected, controller.signal), api.listJobs(selected, controller.signal)]).then(([a, jobs]) => {
      if (controller.signal.aborted) return;
      if (!validActionAccount(a, selected) || !validActionJobs(jobs, selected)) throw new Error('invalid_response');
      setDetail({ key: detailKey, value: { account: a, jobs: jobs.data } });
    }).catch(e => { if (!controller.signal.aborted) setDetail({ key: detailKey, error: message(e) }); });
    return () => controller.abort();
  }, [roleReady, selected, detailKey]);

  useEffect(() => {
    if (!roleReady || progress?.phase !== 'polling' || !progress.jobId) return;
    const { request, jobId } = progress;
    const controller = new AbortController(); let timer: ReturnType<typeof setTimeout> | undefined;
    async function poll() {
      try {
        const job = await api.getJob(jobId!, controller.signal);
        if (controller.signal.aborted) return;
        if (!validActionJob(job, request.account.id, jobId, request.action === 'terminate' ? 'delete' : 'apply')) throw new Error('invalid_job');
        if (job.status === 'failed') { setProgress({ request, jobId, phase: 'failed', message: 'Tác vụ thất bại. Hãy đọc lại tài khoản trước khi tạo yêu cầu mới.' }); return; }
        if (job.status !== 'succeeded') { timer = setTimeout(poll, 1750); return; }
        const observed = await api.getAccount(request.account.id, controller.signal);
        if (controller.signal.aborted) return;
        if (!accountActionObserved(request, observed)) throw new Error('unconfirmed_state');
        setDetail({ key: detailKey, value: { account: observed, jobs: [job] } });
        setProgress({ request, jobId, phase: 'succeeded', message: 'Đã hoàn tất và đọc lại trạng thái tài khoản.' });
        if (!completedIds.current.has(jobId!)) { completedIds.current.add(jobId!); callbacks.current.onCompleted?.(); }
      } catch (e) { if (!controller.signal.aborted) setProgress({ request, jobId, phase: 'read-error', message: message(e) }); }
    }
    void poll();
    return () => { controller.abort(); if (timer) clearTimeout(timer); };
  }, [roleReady, progress, readRevision, detailKey]);

  async function send(request: FrozenAccountAction, retry = false) {
    if (busy.current || !roleReady || (!retry && locked)) return;
    busy.current = true;
    const epoch = generation.current, ctx = contextKey;
    const active = () => epoch === generation.current && ctx === mountedContext.current;
    setProgress({ request, phase: 'sending' });
    let mutationStarted = false;
    try {
      const session = await api.getSession();
      if (!active()) return;
      if (session.role !== 'admin' || session.hosting || session.csrf_token !== csrfToken || !accountActionAllowed(action, session.scopes) ||
          (request.reason === 'admin_suspended' && !hasActionScope(session.scopes, 'hosting.admin_suspend'))) throw new Error('forbidden');
      if (!retry) {
        const [fresh, jobs] = await Promise.all([api.getAccount(request.account.id), api.listJobs(request.account.id)]);
        if (!active()) return;
        if (!validActionAccount(fresh, request.account.id) || !validActionJobs(jobs, fresh.id) || actionAccountFingerprint(fresh) !== actionAccountFingerprint(request.account) || accountActionBlocked(action, fresh, jobs.data)) throw new Error('stale_account');
      }
      mutationStarted = true;
      const result = request.action === 'change-plan' ? await api.changePlan(csrfToken, request.account.id, request.plan!.name, request.idempotencyKey) :
        request.action === 'terminate' ? await api.deleteAccount(csrfToken, request.account.id, request.idempotencyKey) :
        request.suspend ? await api.suspendAccount(csrfToken, request.account.id, request.reason!, request.idempotencyKey) :
          await api.unsuspendAccount(csrfToken, request.account.id, request.reason!, request.idempotencyKey);
      if (!active()) return;
      if (!validActionAccepted(result, request.account.id)) throw new Error('invalid_accepted');
      setProgress({ request, jobId: result.job_id, phase: 'polling' });
      if (!acceptedIds.current.has(result.job_id)) {
        acceptedIds.current.add(result.job_id);
        callbacks.current.onJobAccepted?.(result.job_id, request.account.id, `${ADMIN_ACCOUNT_ACTION_TITLES[action]}: ${request.account.username}`);
      }
    } catch (e) {
      if (!active()) return;
      const definite = e instanceof ApiError && e.status >= 400 && e.status < 500 && e.status !== 408;
      setProgress({ request, phase: retry || (mutationStarted && !definite) ? 'uncertain' : 'rejected', message: retry || (mutationStarted && !definite)
        ? 'Chưa xác định máy chủ đã nhận yêu cầu hay chưa. Chỉ gửi lại đúng yêu cầu với cùng mã chống trùng.'
        : 'Không gửi được yêu cầu hoặc dữ liệu đã thay đổi. Hãy đọc lại tài khoản và kiểm tra quyền.' });
    } finally { if (active()) busy.current = false; }
  }

  const offeredPlans = activePlans(plans).filter(validPlan);
  const target = offeredPlans.find(p => p.name === planName);
  const disabled = !account || !current || !roleReady || locked || !!progress || accountActionBlocked(action, account, current.jobs);
  function begin(reason?: SuspensionReason) {
    if (disabled || !account || (action === 'terminate' && typedName !== account.username) ||
        (action === 'change-plan' && !canApplyPlan(account, target)) ||
        (reason === 'admin_suspended' && !hasActionScope(scopes, 'hosting.admin_suspend'))) return;
    const frozen = JSON.parse(JSON.stringify({ action, account, idempotencyKey: newIdempotencyKey(),
      ...(action === 'change-plan' ? { plan: target } : {}), ...(reason ? { reason, suspend: !account.restrictions.includes(reason) } : {}) })) as FrozenAccountAction;
    void send(frozen);
  }
  function refreshSelected() { if (locked) return; setProgress(null); setRevision(v => v + 1); }
  function searchAccounts(e: FormEvent) { e.preventDefault(); if (locked || [...q].length > 128) return; setSelected(''); setProgress(null); setSearch(q); setPage(1); setRevision(v => v + 1); }

  return <div className="admin-account-actions">
    <div className="page-header"><div><h1>{ADMIN_ACCOUNT_ACTION_TITLES[action]}</h1><p className="page-sub">Chọn một tài khoản hosting để thực hiện thao tác và theo dõi kết quả.</p></div></div>
    {!allowed ? <p role="alert">Cần quyền đọc tài khoản và quyền thao tác tương ứng trong phiên quản trị.</p> : role.error && role.key === contextKey ? <p role="alert">{role.error}</p> : !roleReady ? <p role="status">Đang kiểm tra phiên quản trị…</p> : <>
      <section aria-label="Chọn tài khoản" className="account-action-chooser">
        {selected ? <div className="account-action-search"><p>Đã chọn: <strong>{account?.username ?? selected}</strong>{account ? ` · ${account.hostname}` : ''}</p><button className="btn" type="button" disabled={locked} onClick={() => { if (locked) return; setSelected(''); setProgress(null); setTypedName(''); setPlanName(''); setRevision(v => v + 1); }}>Chọn tài khoản khác</button></div> : <>
        <form className="account-action-search" onSubmit={searchAccounts}><label>Tìm tài khoản<input className="input" type="search" value={q} disabled={locked} onChange={e => setQ(e.target.value)} /></label><button className="btn" disabled={locked || [...q].length > 128}>Tìm kiếm</button></form>
        <p className="section-desc">Tên đăng nhập, tên miền, email hoặc mã tài khoản; tối đa 128 ký tự.</p>
        {!result && !listError ? <p role="status">Đang tải tài khoản…</p> : listError ? <p role="alert">{listError} <button className="btn" disabled={locked} onClick={() => setRevision(v => v + 1)}>Thử tải lại</button></p> : result ? <>
          <div className="table-wrap" role="region" tabIndex={0} aria-label="Danh sách tài khoản"><table className="data-table"><thead><tr><th>Tài khoản</th><th>Tên miền</th><th>Gói hiện tại</th><th>Trạng thái</th><th>Chọn</th></tr></thead><tbody>{result.data.map(a => <tr key={a.id} aria-selected={a.id === selected}><td>{a.username}<small>{a.id}</small></td><td>{a.hostname}</td><td>{a.plan_name} v{a.plan_version}</td><td>{lifecycleLabel(a.lifecycle).text}</td><td><button className="btn btn-sm" type="button" disabled={locked || a.lifecycle === 'deleted'} onClick={() => { if (locked) return; setSelected(a.id); setProgress(null); setTypedName(''); setPlanName(''); }}>{a.id === selected ? 'Đã chọn' : 'Chọn tài khoản'}</button></td></tr>)}</tbody></table></div>
          {!result.data.length ? <p role="status">Không có tài khoản phù hợp.</p> : null}
          <nav className="account-action-pagination" aria-label="Phân trang tài khoản"><button className="btn" disabled={locked || page <= 1} onClick={() => setPage(v => v - 1)}>Trang trước</button><span>Trang {page} / {Math.max(1, result.pagination.total_pages)} · {result.pagination.total} tài khoản</span><button className="btn" disabled={locked || page >= result.pagination.total_pages} onClick={() => setPage(v => v + 1)}>Trang sau</button></nav>
        </> : null}
        </>}
      </section>
      {selected ? <section className="card account-action-editor" aria-label="Thao tác tài khoản đã chọn">
        {!current && detail.key === detailKey && detail.error ? <p role="alert">{detail.error} <button className="btn" disabled={locked} onClick={refreshSelected}>Đọc lại tài khoản</button></p> : !account ? <p role="status">Đang đọc trạng thái mới nhất…</p> : <>
          <div className="card-head"><div><h2>{account.username}</h2><p>{account.hostname} · {account.id}</p></div><button className="btn" disabled={locked} onClick={refreshSelected}>Đọc lại tài khoản</button></div>
          <p>Trạng thái: {lifecycleLabel(account.lifecycle).text}. Gói: {account.plan_name} v{account.plan_version}.</p>
          <p>Hạn chế: {account.restrictions.length ? account.restrictions.map(r => restrictionLabel(r).title).join('; ') : 'Không có'}.</p>
          {accountActionBlocked(action, account, current!.jobs) ? <p role="status">Tài khoản đang có tác vụ hoặc trạng thái chưa cho phép. Hãy đọc lại sau khi tác vụ kết thúc.</p> : null}
          {action === 'change-plan' ? <form onSubmit={e => { e.preventDefault(); begin(); }}>
            <label>Gói mới<select className="input" value={planName} disabled={disabled} onChange={e => setPlanName(e.target.value)}><option value="">Chọn gói đang cung cấp</option>{offeredPlans.map(p => <option key={p.name} value={p.name}>{p.name} v{p.version}</option>)}</select></label>
            {!offeredPlans.length ? <p role="status">Chưa có danh mục gói hoạt động. Cần quyền plans.read và danh mục tải thành công.</p> : null}
            <div className="table-wrap"><table className="data-table"><caption>Đối chiếu giới hạn: {account.plan_name} v{account.plan_version}{target ? ` → ${target.name} v${target.version}` : ''}</caption><thead><tr><th>Giới hạn</th><th>Hiện tại</th><th>Gói mới</th></tr></thead><tbody>{planLimitFields.map(([field, label]) => <tr key={field}><th scope="row">{label}</th><td>{field === 'disk_bytes' || field === 'memory_bytes' ? formatBytes(account.plan[field]) : account.plan[field]}</td><td>{target ? field === 'disk_bytes' || field === 'memory_bytes' ? formatBytes(target[field]) : target[field] : '—'}</td></tr>)}</tbody></table></div>
            <p className="section-desc">Giữ các khóa thanh toán và quản trị. Đổi gói sẽ bỏ quota đĩa riêng và dùng quota của gói mới. Hạ hạn mức có thể làm tài khoản vượt quota; kết quả chỉ được xác nhận sau tác vụ.</p><button className="btn btn-primary" disabled={disabled || !canApplyPlan(account, target)}>Áp dụng gói mới</button>
          </form> : action === 'suspension' ? <div className="account-action-locks">{(['billing_suspended', 'admin_suspended'] as const).map(reason => <div key={reason}><div><h3>{restrictionLabel(reason).title}</h3><p>{account.restrictions.includes(reason) ? 'Đang khóa' : 'Không khóa'}</p></div><button className="btn" disabled={disabled || (reason === 'admin_suspended' && !hasActionScope(scopes, 'hosting.admin_suspend'))} onClick={() => begin(reason)}>{account.restrictions.includes(reason) ? 'Mở khóa' : 'Tạm khóa'}</button></div>)}<p>Mỗi lý do được thay đổi độc lập. Mở một khóa không gỡ các hạn chế khác. Khóa quản trị cần thêm quyền hosting.admin_suspend.</p></div> : <form onSubmit={e => { e.preventDefault(); begin(); }}>
            <p>Thao tác xóa vĩnh viễn dữ liệu hosting và bản sao lưu cơ sở dữ liệu cục bộ, thu hồi phiên đăng nhập và khóa gắn tài khoản. Không có tùy chọn giữ DNS hoặc giữ bản sao lưu trong quy trình này.</p>
            <label>Nhập chính xác {account.username} để xác nhận<input className="input" value={typedName} disabled={disabled} onChange={e => setTypedName(e.target.value)} autoComplete="off" spellCheck={false} /></label>
            <button className="btn btn-danger" disabled={disabled || typedName !== account.username}>{account.lifecycle === 'deleting' ? 'Thử lại xóa tài khoản' : 'Xác nhận xóa tài khoản'}</button>
          </form>}
        </>}
      </section> : null}
      {progress ? <section className="account-action-progress" aria-label="Kết quả thao tác">
        <p role={['failed', 'rejected', 'uncertain', 'read-error'].includes(progress.phase) ? 'alert' : 'status'}>{progress.message ?? (progress.phase === 'sending' ? 'Đang kiểm tra và gửi yêu cầu…' : 'Đã nhận yêu cầu. Đang chờ tác vụ và kiểm tra trạng thái thực tế…')}</p>
        {progress.jobId ? <p>Mã tác vụ: {progress.jobId}</p> : null}
        {progress.phase === 'uncertain' ? <button className="btn" onClick={() => void send(progress.request, true)}>Gửi lại cùng yêu cầu</button> : null}
        {progress.phase === 'read-error' ? <button className="btn" onClick={() => { setProgress(p => p ? { ...p, phase: 'polling', message: undefined } : p); setReadRevision(v => v + 1); }}>Đọc lại kết quả tác vụ</button> : null}
        {['failed', 'rejected', 'succeeded'].includes(progress.phase) ? <button className="btn" onClick={refreshSelected}>Đọc lại trước thao tác tiếp theo</button> : null}
      </section> : null}
    </>}
  </div>;
}

