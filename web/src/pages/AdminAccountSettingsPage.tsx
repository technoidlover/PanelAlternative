import { useEffect, useRef, useState, type FormEvent } from 'react';
import { api, ApiError, newIdempotencyKey } from '../api/client';
import type { AccountsResponse, Job } from '../api/types';
import { PanelPasswordSection } from '../components/PanelPasswordSection';
import { AccountContactSection } from '../components/AccountContactSection';
import { useFileNavigation } from '../components/FileNavigationGuard';
import { validActionAccount, validActionAccounts, validActionAccepted, validActionJob, validActionJobs } from '../utils/adminAccountActions';
import { SETTINGS_TITLES, appliedQuota, effectiveQuota, quotaBytesFromMiB, quotaObserved, settingsAllowed, validQuotaAccount, validSettingsUsage,
  type AdminAccountSettingsTool, type FrozenQuotaRequest, type SettingsAccount, type SettingsUsage } from '../utils/adminAccountSettings';
import { formatBytes, formatDateTime, lifecycleLabel } from '../utils/format';
import './AdminAccountSettingsPage.css';

export interface AdminAccountSettingsPageProps {
  tool: AdminAccountSettingsTool; scopes: string[]; csrfToken: string; onChanged?: () => void;
}
type Load<T> = { key: string; value?: T; error?: string; loading?: boolean };
type QuotaState = { request: FrozenQuotaRequest; phase: 'sending' | 'uncertain' | 'polling' | 'read-error' | 'failed' | 'rejected' | 'succeeded'; jobId?: string; message?: string };
const errorMessage = (e: unknown) => e instanceof ApiError && e.status === 403 ? 'Phiên này không có quyền thực hiện thao tác.' :
  e instanceof ApiError && e.status === 409 ? 'Thông tin tài khoản đã thay đổi. Hãy đọc lại trước khi thao tác.' : 'Không thể tải hoặc xác nhận dữ liệu. Hãy thử đọc lại.';
const quotaLabel = (bytes: number) => bytes === 0 ? 'Không giới hạn' : formatBytes(bytes);
// Stop waiting without pretending a timed-out mutation was cancelled on the server.
async function bounded<T>(operation: Promise<T>, milliseconds = 15000): Promise<T> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  try { return await Promise.race([operation, new Promise<never>((_, reject) => { timer = setTimeout(() => reject(new Error('timeout')), milliseconds); })]); }
  finally { if (timer) clearTimeout(timer); }
}

export function AdminAccountSettingsPage({ tool, scopes, csrfToken, onChanged }: AdminAccountSettingsPageProps) {
  const contextKey = JSON.stringify([tool, scopes, csrfToken]);
  const allowed = settingsAllowed(tool, scopes) && !!csrfToken;
  const [session, setSession] = useState<Load<boolean>>({ key: '' });
  const [query, setQuery] = useState(''), [search, setSearch] = useState(''), [page, setPage] = useState(1);
  const [revision, setRevision] = useState(0), [detailRevision, setDetailRevision] = useState(0);
  const [list, setList] = useState<Load<AccountsResponse>>({ key: '' });
  const [selected, setSelected] = useState('');
  const [detail, setDetail] = useState<Load<{ account: SettingsAccount; jobs: Job[] }>>({ key: '' });
  const [usage, setUsage] = useState<Load<SettingsUsage>>({ key: '' });
  const [miB, setMiB] = useState(''), [reset, setReset] = useState(false), [unlimited, setUnlimited] = useState(false);
  const [progress, setProgress] = useState<QuotaState | null>(null);
  const [embeddedDirty, setEmbeddedDirty] = useState(false);
  const epoch = useRef(0), inFlight = useRef(false), observedContext = useRef(contextKey);
  observedContext.current = contextKey;
  const changed = useRef(onChanged); changed.current = onChanged;
  const done = useRef(new Set<string>());
  const heading = useRef<HTMLHeadingElement>(null);
  const { register } = useFileNavigation();
  const ready = allowed && session.key === contextKey && session.value === true;
  const listKey = JSON.stringify([contextKey, search, page, revision]);
  const detailKey = JSON.stringify([contextKey, selected]);
  const current = ready && detail.key === detailKey ? detail.value : undefined;
  const account = current?.account;
  const records = ready && list.key === listKey ? list.value : undefined;
  const locked = !!progress && !['succeeded', 'failed', 'rejected'].includes(progress.phase);
  const usageValue = ready && usage.key === detailKey ? usage.value : undefined;
  const usageReady = !!usageValue && appliedQuota(usageValue) !== null;
  const epochIs = (generation: number, context: string) => epoch.current === generation && observedContext.current === context;

  const allowLeave = () => {
    if (locked || inFlight.current) return false;
    return !embeddedDirty || window.confirm('Đóng biểu mẫu và bỏ dữ liệu đang nhập hoặc yêu cầu đang chờ? Đóng không hủy thao tác đã gửi trên máy chủ.');
  };
  const leave = useRef(allowLeave); leave.current = allowLeave;
  useEffect(() => register(() => leave.current()), [register]);
  useEffect(() => {
    const controller = new AbortController(); epoch.current++; inFlight.current = false;
    setSession({ key: contextKey }); setSelected(''); setDetail({ key: '' }); setUsage({ key: '' }); setProgress(null); setEmbeddedDirty(false); setMiB(''); setReset(false); setUnlimited(false);
    if (allowed) bounded(api.getSession(controller.signal)).then(value => {
      if (controller.signal.aborted) return;
      if (value.role !== 'admin' || value.hosting || value.csrf_token !== csrfToken || !settingsAllowed(tool, value.scopes)) throw new Error('forbidden');
      setSession({ key: contextKey, value: true });
    }).catch(() => { if (!controller.signal.aborted) setSession({ key: contextKey, error: 'Cần phiên quản trị toàn cục với quyền phù hợp. Hãy đăng nhập lại.' }); });
    return () => { epoch.current++; controller.abort(); };
  }, [contextKey, allowed, tool, csrfToken]);

  useEffect(() => {
    if (!ready || selected) return;
    const controller = new AbortController(); setList({ key: listKey });
    bounded(api.listAccounts(controller.signal, { q: search, page, per_page: 25, status: 'all' })).then(value => {
      if (controller.signal.aborted) return;
      if (!validActionAccounts(value, page)) throw new Error('invalid_response');
      setList({ key: listKey, value });
    }).catch(e => { if (!controller.signal.aborted) setList({ key: listKey, error: errorMessage(e) }); });
    return () => controller.abort();
  }, [ready, selected, listKey, page, search]);

  useEffect(() => {
    if (!ready || !selected) return;
    const controller = new AbortController(); setDetail(previous => ({ key: detailKey, value: previous.key === detailKey ? previous.value : undefined, loading: true })); setUsage({ key: detailKey }); setMiB(''); setReset(false); setUnlimited(false);
    bounded(Promise.all([api.getAccount(selected, controller.signal), api.listJobs(selected, controller.signal)])).then(([a, jobs]) => {
      if (controller.signal.aborted) return;
      if (!validActionAccount(a, selected) || !validActionJobs(jobs, selected)) throw new Error('invalid_response');
      setDetail({ key: detailKey, value: { account: a, jobs: jobs.data } });
      setUnlimited(a.disk_quota_override_bytes === 0);
      setMiB(String((effectiveQuota(a) === 0 ? a.plan.disk_bytes : effectiveQuota(a)) / 1048576));
    }).catch(e => { if (!controller.signal.aborted) setDetail(previous => ({ key: detailKey, value: previous.key === detailKey ? previous.value : undefined, error: errorMessage(e) })); });
    if (tool === 'quota') bounded(api.getUsage(selected, controller.signal)).then(value => {
      if (controller.signal.aborted) return;
      if (!validSettingsUsage(value)) throw new Error('invalid_response');
      setUsage({ key: detailKey, value });
    }).catch(e => { if (!controller.signal.aborted) setUsage({ key: detailKey, error: errorMessage(e) }); });
    return () => controller.abort();
  }, [ready, selected, detailKey, detailRevision, tool]);
  useEffect(() => { if (account) heading.current?.focus(); }, [selected, !!account]);

  const refreshAccount = (notify = false) => {
    if (locked || inFlight.current) return;
    if (notify) { setEmbeddedDirty(false); changed.current?.(); }
    setProgress(null); setDetailRevision(v => v + 1);
  };
  useEffect(() => {
    if (!ready || progress?.phase !== 'polling' || !progress.jobId) return;
    const { request, jobId } = progress;
    const controller = new AbortController(); let timer: ReturnType<typeof setTimeout> | undefined;
    const deadline = Date.now() + 120000;
    async function poll() {
      try {
        const j = await bounded(api.getJob(jobId!, controller.signal));
        if (controller.signal.aborted) return;
        if (!validActionJob(j, request.account.id, jobId, 'apply')) throw new Error('invalid_job');
        if (j.status === 'failed') { setProgress({ request, jobId, phase: 'failed', message: 'Tác vụ áp quota thất bại. Đọc lại tài khoản trước khi tạo yêu cầu mới.' }); return; }
        if (j.status !== 'succeeded') {
          if (Date.now() >= deadline) throw new Error('poll_timeout');
          timer = setTimeout(poll, 1750); return;
        }
        const [a, u] = await bounded(Promise.all([api.getAccount(request.account.id, controller.signal), api.getUsage(request.account.id, controller.signal)]));
        if (controller.signal.aborted) return;
        if (!quotaObserved(request, a, u)) throw new Error('unconfirmed_quota');
        setDetail({ key: detailKey, value: { account: a, jobs: [j] } }); setUsage({ key: detailKey, value: u });
        setProgress({ request, jobId, phase: 'succeeded', message: 'Đã áp dụng và xác nhận quota thực tế trên volume tài khoản. Đọc lại tài khoản và dung lượng để bắt đầu thay đổi tiếp theo.' });
        if (!done.current.has(jobId!)) { done.current.add(jobId!); changed.current?.(); }
      } catch (e) { if (!controller.signal.aborted) setProgress({ request, jobId, phase: 'read-error', message: `${errorMessage(e)} Chưa xác nhận quota thực tế.` }); }
    }
    void poll();
    return () => { controller.abort(); if (timer) clearTimeout(timer); };
  }, [ready, progress, detailKey]);

  async function sendQuota(request: FrozenQuotaRequest, retry = false) {
    if (!ready || inFlight.current || (locked && !retry)) return;
    inFlight.current = true;
    const generation = epoch.current, context = contextKey;
    setProgress({ request, phase: 'sending' });
    let sent = false;
    try {
      const s = await bounded(api.getSession());
      if (!epochIs(generation, context)) return;
      if (s.role !== 'admin' || s.hosting || s.csrf_token !== csrfToken || !settingsAllowed('quota', s.scopes)) throw new Error('forbidden');
      if (!retry) {
        const [fresh, jobs] = await bounded(Promise.all([api.getAccount(request.account.id), api.listJobs(request.account.id)]));
        if (!epochIs(generation, context)) return;
        if (!validQuotaAccount(fresh, request.account.id) || !validActionJobs(jobs, request.account.id) ||
            fresh.quota_revision !== request.input.expected_revision || fresh.disk_quota_override_bytes !== request.account.disk_quota_override_bytes ||
            fresh.plan_name !== request.account.plan_name || fresh.plan_version !== request.account.plan_version ||
            fresh.lifecycle !== request.account.lifecycle || fresh.username !== request.account.username ||
            JSON.stringify([...fresh.restrictions].sort()) !== JSON.stringify([...request.account.restrictions].sort()) ||
            jobs.data.some(j => j.status === 'queued' || j.status === 'running') || !['ready', 'failed'].includes(fresh.lifecycle)) throw new Error('stale_account');
      }
      sent = true;
      const accepted = await bounded(api.setAccountQuota(csrfToken, request.account.id, request.input, request.key));
      if (!epochIs(generation, context)) return;
      if (!validActionAccepted(accepted, request.account.id)) throw new Error('invalid_accepted');
      setProgress({ request, phase: 'polling', jobId: accepted.job_id });
    } catch (e) {
      if (!epochIs(generation, context)) return;
      const rejected = e instanceof ApiError && e.status >= 400 && e.status < 500 && ![408, 429].includes(e.status);
      const uncertain = retry || (sent && !rejected);
      setProgress({ request, phase: uncertain ? 'uncertain' : 'rejected', message: uncertain
        ? 'Chưa xác định yêu cầu đã được nhận. Không tự gửi lại; thử lại sẽ giữ nguyên quota, revision và mã chống trùng.'
        : 'Chưa gửi được quota hoặc thông tin đã thay đổi. Hãy đọc lại tài khoản và kiểm tra quyền.' });
    } finally { if (epochIs(generation, context)) inFlight.current = false; }
  }
  const mutable = !!account && !detail.loading && !detail.error && ['ready', 'failed'].includes(account.lifecycle) && !!current && !current.jobs.some(j => j.status === 'queued' || j.status === 'running');
  const inputBytes = reset ? null : unlimited ? 0 : quotaBytesFromMiB(miB);
  const validInput = reset || unlimited || inputBytes !== null;
  function submitQuota(event: FormEvent) {
    event.preventDefault();
    if (!account || !validQuotaAccount(account) || !mutable || !validInput || progress || inFlight.current || !ready ||
        inputBytes === account.disk_quota_override_bytes || !usageReady) return;
    const frozen = JSON.parse(JSON.stringify({ account, key: newIdempotencyKey(), input: { expected_revision: account.quota_revision, disk_bytes: inputBytes } })) as FrozenQuotaRequest;
    void sendQuota(frozen);
  }
  function selectAccount(id: string) { if (!allowLeave()) return; epoch.current++; setSelected(id); setEmbeddedDirty(false); setProgress(null); setDetailRevision(v => v + 1); }
  function changeAccount() { if (!allowLeave()) return; epoch.current++; setSelected(''); setEmbeddedDirty(false); setProgress(null); setRevision(v => v + 1); }
  function searchAccounts(event: FormEvent) { event.preventDefault(); if (!allowLeave() || [...query].length > 128) return; setSearch(query); setPage(1); setRevision(v => v + 1); }
  // Callbacks from reused editors are tied to this selected account and credential epoch.
  const editorEpoch = epoch.current, editorContext = contextKey;
  const contactRefresh = (notify: boolean) => { if (!epochIs(editorEpoch, editorContext)) return; refreshAccount(notify); };

  return <div className="admin-account-settings">
    <div className="page-header"><div><h1>{SETTINGS_TITLES[tool]}</h1><p className="page-sub">{tool === 'password' ? 'Mật khẩu đăng nhập panel hosting; không đổi mật khẩu hệ điều hành hoặc SFTP.' : tool === 'contact' ? 'Sửa email liên hệ. Công cụ này chưa sửa tên miền, ngôn ngữ hoặc các thuộc tính WHM khác.' : 'Điều chỉnh hạn mức đĩa riêng cho một tài khoản; giữ nguyên phiên bản và hạn mức gói.'}</p></div></div>
    {!allowed ? <p role="alert">Cần quyền hosting.read và {tool === 'quota' ? 'hosting.quota' : tool === 'password' ? 'hosting.panel_passwords' : 'hosting.modify'} trong phiên quản trị.</p> : session.key === contextKey && session.error ? <p role="alert">{session.error}</p> : !ready ? <p role="status">Đang kiểm tra phiên quản trị…</p> : <>
      <section className="settings-account-chooser" aria-label="Bước 1: Chọn tài khoản">
        {selected ? <div className="settings-account-summary"><p>Đã chọn: <strong>{account?.username ?? selected}</strong>{account ? ` · ${account.hostname}` : ''}</p><button className="btn" disabled={locked} onClick={changeAccount}>Chọn tài khoản khác</button></div> : <>
          <form className="settings-account-search" onSubmit={searchAccounts}><label>Tìm tài khoản<input className="input" type="search" value={query} onChange={e => setQuery(e.target.value)} /></label><button className="btn" disabled={[...query].length > 128}>Tìm kiếm</button></form>
          <p className="section-desc">Tìm theo tên đăng nhập, tên miền, email hoặc mã tài khoản; tối đa 128 ký tự.</p>
          {!records && !(list.key === listKey && list.error) ? <p role="status">Đang tải tài khoản…</p> : list.key === listKey && list.error ? <p role="alert">{list.error} <button className="btn" onClick={() => setRevision(v => v + 1)}>Thử lại danh sách</button></p> : records ? <>
            <div className="table-wrap" role="region" tabIndex={0} aria-label="Danh sách tài khoản"><table className="data-table"><thead><tr><th>Tên đăng nhập</th><th>Tên miền</th><th>Gói</th><th>Trạng thái</th><th>Chọn</th></tr></thead><tbody>{records.data.map(a => <tr key={a.id}><td>{a.username}<small>{a.id}</small></td><td>{a.hostname}</td><td>{a.plan_name} v{a.plan_version}</td><td>{lifecycleLabel(a.lifecycle).text}</td><td><button className="btn btn-sm" disabled={a.lifecycle === 'deleted' || a.lifecycle === 'deleting'} onClick={() => selectAccount(a.id)}>Chọn tài khoản</button></td></tr>)}</tbody></table></div>
            {!records.data.length ? <p role="status">Không có tài khoản phù hợp.</p> : null}
            <nav className="settings-account-pagination" aria-label="Phân trang tài khoản"><button className="btn" disabled={page <= 1} onClick={() => setPage(v => v - 1)}>Trang trước</button><span>Trang {page} / {Math.max(1, records.pagination.total_pages)} · {records.pagination.total} tài khoản</span><button className="btn" disabled={page >= records.pagination.total_pages} onClick={() => setPage(v => v + 1)}>Trang sau</button></nav>
          </> : null}
        </>}
      </section>
      {selected ? <section className="settings-account-step" aria-label="Bước 2: Thiết lập tài khoản">
        <h2 ref={heading} tabIndex={-1}>{account?.username ?? 'Tài khoản đã chọn'}</h2>
        {!account ? detail.key === detailKey && detail.error ? <p role="alert">{detail.error} <button className="btn" onClick={() => refreshAccount()}>Đọc lại tài khoản</button></p> : <p role="status">Đang đọc trạng thái tài khoản mới nhất…</p> : <>
          {detail.loading ? <p role="status">Đang đọc lại tài khoản…</p> : detail.error ? <p role="alert">{detail.error} <button className="btn" onClick={() => refreshAccount()}>Thử đọc lại tài khoản</button></p> : null}
          <p>{account.hostname} · {account.id} · {lifecycleLabel(account.lifecycle).text}</p>
          {!mutable ? <p role="status">Tài khoản đang có tác vụ hoặc chưa ở trạng thái cho phép sửa. Hãy đọc lại sau khi tác vụ kết thúc.</p> : null}
          {tool === 'quota' ? <>
            <dl className="kv-list"><div className="kv-row"><dt>Quota gói gốc ({account.plan_name} v{account.plan_version})</dt><dd>{formatBytes(account.plan.disk_bytes)}</dd></div><div className="kv-row"><dt>Quota riêng</dt><dd>{validQuotaAccount(account) ? account.disk_quota_override_bytes === null ? 'Theo gói' : quotaLabel(account.disk_quota_override_bytes) : 'Chưa có metadata quota hợp lệ'}</dd></div><div className="kv-row"><dt>Hạn mức mục tiêu</dt><dd>{validQuotaAccount(account) ? quotaLabel(effectiveQuota(account)) : 'Chưa xác định'}</dd></div></dl>
            {usageValue ? <><dl className="kv-list"><div className="kv-row"><dt>Đĩa đã dùng / Hạn mức đang áp dụng</dt><dd>{formatBytes(usageValue.disk_used_bytes)} / {appliedQuota(usageValue) === null ? 'Chưa xác định' : quotaLabel(appliedQuota(usageValue)!)}</dd></div><div className="kv-row"><dt>Lấy mẫu (UTC+7)</dt><dd>{formatDateTime(usageValue.sampled_at)}</dd></div></dl>{!usageReady ? <p role="status">Chưa có hạn mức kernel được xác nhận; hãy đọc lại dung lượng trước khi đổi quota.</p> : null}</> : <p role={usage.key === detailKey && usage.error ? 'alert' : 'status'}>{usage.key === detailKey && usage.error ? `${usage.error} Chưa có xác nhận quota thực tế.` : 'Đang đọc dung lượng thực tế…'}</p>}
            <form onSubmit={submitQuota}>
              <fieldset disabled={!mutable || !validQuotaAccount(account) || !usageReady || !!progress}>
                <label>Hạn mức đĩa (MiB)<input className="input" inputMode="decimal" value={miB} disabled={reset || unlimited} onChange={e => setMiB(e.target.value)} aria-describedby="settings-quota-hint" /></label>
                <label className="settings-quota-reset"><input type="checkbox" checked={reset} onChange={e => { setReset(e.target.checked); if (e.target.checked) setUnlimited(false); }} /> Bỏ quota riêng, dùng lại quota gói</label>
                <label className="settings-quota-reset"><input type="checkbox" checked={unlimited} onChange={e => { setUnlimited(e.target.checked); if (e.target.checked) setReset(false); }} /> Không giới hạn dung lượng đĩa</label>
                <p id="settings-quota-hint" className="field-hint">Hạn mức hữu hạn: 8–8192 MiB, tương ứng chính xác với bội số 1024 byte. Không giới hạn bỏ trần byte; hạn mức inode và dung lượng vật lý vẫn áp dụng. Dùng lại quota gói là thao tác riêng. Mọi runtime vẫn được mở.</p>
                {!validInput ? <p role="alert">Nhập MiB hợp lệ trong giới hạn; không tự làm tròn byte.</p> : null}
                <button className="btn btn-primary" disabled={!validInput || inputBytes === account.disk_quota_override_bytes}>Áp dụng quota</button>
              </fieldset>
            </form>
            <p className="section-desc">Giảm quota có thể chặn ghi khi dung lượng vượt hạn mức. Quota này dùng chung volume tài khoản; không thay inode hoặc sửa quota từng mailbox/database.</p>
            {progress ? <div className="settings-quota-progress"><p role={['uncertain', 'read-error', 'rejected', 'failed'].includes(progress.phase) ? 'alert' : 'status'}>{progress.message ?? (progress.phase === 'sending' ? 'Đang kiểm tra và gửi quota…' : 'Đang chờ tác vụ áp quota và đọc lại hạn mức thực tế…')}</p>{progress.jobId ? <p>Mã tác vụ: {progress.jobId}</p> : null}
              {progress.phase === 'uncertain' ? <button className="btn" onClick={() => void sendQuota(progress.request, true)}>Thử lại cùng yêu cầu quota</button> : null}
              {progress.phase === 'read-error' ? <button className="btn" onClick={() => setProgress(p => p ? { ...p, phase: 'polling', message: undefined } : p)}>Đọc lại kết quả quota</button> : null}
            </div> : null}
            <button className="btn" disabled={locked} onClick={() => refreshAccount()}>Đọc lại tài khoản và dung lượng</button>
          </> : <div key={`${contextKey}:${selected}`}>
            <fieldset className="settings-embedded-fieldset" disabled={!mutable}>
              {tool === 'password' ? <PanelPasswordSection account={account} scopes={scopes} csrfToken={csrfToken} onDirtyChange={setEmbeddedDirty} /> :
                <AccountContactSection account={account} scopes={scopes} csrfToken={csrfToken} busy={!mutable} onSaved={() => contactRefresh(true)} onRefresh={() => contactRefresh(false)} onDirtyChange={setEmbeddedDirty} />}
            </fieldset>
          </div>}
        </>}
      </section> : null}
    </>}
  </div>;
}
