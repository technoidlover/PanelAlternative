import { useEffect, useRef, useState, type SyntheticEvent } from 'react';
import { api, hasScope } from '../api/client';
import type { Account, AccountsResponse } from '../api/types';
import { DatabasesSection } from '../components/DatabasesSection';
import { DatabaseUsersSection } from '../components/DatabaseUsersSection';
import { DatabaseBackupsSection } from '../components/DatabaseBackupsSection';
import { JobTrackerBanner } from '../components/JobTrackerBanner';
import { useJobPoller } from '../hooks/useJobPoller';
import { validActionAccount, validActionAccounts } from '../utils/adminAccountActions';
import { ADMIN_DATABASE_SECTIONS, databaseAdminSession, databaseJobMatches, databaseJobTerminal, databaseSectionScope,
  databaseWorkspaceLocked, databaseWorkspaceScopes, type AdminDatabaseSection } from '../utils/adminDatabaseWorkspace';
import './AdminDatabasesPage.css';

export interface AdminDatabasesPageProps {
  csrfToken: string; scopes: string[]; initialSection?: AdminDatabaseSection; onChanged?: () => void;
}
export function AdminDatabasesPage(props: AdminDatabasesPageProps) {
  return <DatabaseWorkspace key={JSON.stringify([props.csrfToken, [...props.scopes].sort()])} {...props} />;
}
function DatabaseWorkspace({ csrfToken, scopes, initialSection = 'databases', onChanged }: AdminDatabasesPageProps) {
  const [verified, setVerified] = useState<string[]>(), [sessionError, setSessionError] = useState('');
  const [query, setQuery] = useState(''), [search, setSearch] = useState(''), [page, setPage] = useState(1);
  const [records, setRecords] = useState<AccountsResponse>(), [selected, setSelected] = useState('');
  const [account, setAccount] = useState<Account>(), [error, setError] = useState('');
  const [revision, setRevision] = useState(0), [refreshSignal, setRefreshSignal] = useState(0);
  const [section, setSection] = useState<AdminDatabaseSection>(initialSection);
  const initialSectionRef = useRef(initialSection);
  const [busy, setBusy] = useState(false), [checking, setChecking] = useState(false);
  const [pending, setPending] = useState<{ id: string; accountId: string; section: AdminDatabaseSection; label: string }>();
  const pendingRef = useRef(pending); pendingRef.current = pending;
  const jobSections = useRef(new Map<string, AdminDatabaseSection>());
  const live = useRef(true), checkingRef = useRef(false), replay = useRef(false), busyRef = useRef(false);
  const readable = hasScope(scopes, 'hosting.read');
  useEffect(() => { live.current = true; return () => { live.current = false; }; }, []);
  const { trackedJobs, trackJob, dismissJob } = useJobPoller(job => {
    const p = pendingRef.current;
    if (!p || !databaseJobTerminal(job, p.accountId, p.id, p.section)) return;
    pendingRef.current = undefined; setPending(undefined);
    setRevision(v => v + 1); setRefreshSignal(v => v + 1); onChanged?.();
  });
  useEffect(() => {
    if (!readable) return;
    const c = new AbortController();
    api.getSession(c.signal).then(s => {
      if (c.signal.aborted) return;
      if (!databaseAdminSession(s, csrfToken)) throw new Error('session');
      setVerified(databaseWorkspaceScopes(scopes, s.scopes));
    }).catch(() => { if (!c.signal.aborted) setSessionError('Cần phiên quản trị toàn cục hợp lệ. Hãy đăng nhập lại.'); });
    return () => c.abort();
  }, [csrfToken, scopes, readable]);
  useEffect(() => {
    if (!verified || selected || sessionError) return;
    const c = new AbortController(); setRecords(undefined); setError('');
    api.listAccounts(c.signal, { q: search, page, per_page: 25 }).then(result => {
      if (c.signal.aborted) return;
      if (!validActionAccounts(result, page)) throw new Error('accounts');
      setRecords(result);
    }).catch(() => { if (!c.signal.aborted) setError('Không thể đọc danh sách tài khoản.'); });
    return () => c.abort();
  }, [verified, selected, sessionError, search, page, revision]);
  useEffect(() => {
    if (!verified || !selected || sessionError) return;
    const c = new AbortController(); setAccount(undefined); setError('');
    api.getAccount(selected, c.signal).then(a => {
      if (c.signal.aborted) return;
      if (!validActionAccount(a, selected) || ['deleted', 'deleting'].includes(a.lifecycle)) throw new Error('account');
      setAccount(a);
    }).catch(() => { if (!c.signal.aborted) setError('Không thể đọc tài khoản hiện tại.'); });
    return () => c.abort();
  }, [verified, selected, sessionError, revision]);
  // Existing sections own mutations. Check the live global session before forwarding
  // button activation or keyboard form submission; never replay an API request.
  function guard(event: SyntheticEvent, target: HTMLElement, submitter?: HTMLButtonElement | HTMLInputElement | null) {
    if (replay.current) return;
    event.preventDefault(); event.stopPropagation();
    if (checkingRef.current || busyRef.current || pendingRef.current) return;
    checkingRef.current = true; setChecking(true);
    void api.getSession().then(s => {
      if (!live.current) return;
      const effective = databaseAdminSession(s, csrfToken) ? databaseWorkspaceScopes(scopes, s.scopes) : [];
      if (!effective.includes('hosting.read') || JSON.stringify(effective) !== JSON.stringify(verified)) {
        setSessionError('Phiên hoặc quyền đã thay đổi. Hãy tải lại trang.'); return;
      }
      if (!target.isConnected) return;
      replay.current = true;
      try { if (target instanceof HTMLFormElement) target.requestSubmit(submitter); else target.click(); }
      finally { replay.current = false; }
    }).catch(() => { if (live.current) setError('Không thể xác nhận phiên. Chưa gửi thao tác; hãy đọc lại.'); })
      .finally(() => { checkingRef.current = false; if (live.current) setChecking(false); });
  }
  const locked = databaseWorkspaceLocked(busy || checking, pending?.id);
  useEffect(() => {
    if (!locked && initialSectionRef.current !== initialSection) {
      initialSectionRef.current = initialSection; setSection(initialSection);
    }
  }, [initialSection, locked]);
  const admin = account && verified?.includes(databaseSectionScope(section)) ? {
    csrfToken, busy: databaseWorkspaceLocked(busy, pending?.id),
    onBusyChange: (value: boolean) => { busyRef.current = value; setBusy(value); },
    onJobCreated: (id: string, accountId: string, label: string) => {
      if (accountId !== selected || !/^job_[a-zA-Z0-9_-]{1,128}$/.test(id)) {
        setError('Biên nhận tác vụ không khớp tài khoản. Đọc lại trước khi tiếp tục.');
        const p = { id: id || 'unknown', accountId: selected, section, label }; pendingRef.current = p; setPending(p); return;
      }
      const p = { id, accountId, section, label }; jobSections.current.set(id, section); pendingRef.current = p; setPending(p); trackJob(id, accountId, label);
    },
  } : undefined;
  const jobs = trackedJobs.map(entry => entry.job && !databaseJobMatches(entry.job, entry.accountId, entry.jobId, jobSections.current.get(entry.jobId) ?? section)
    ? { ...entry, job: null, pollError: 'Định danh tác vụ không khớp. Hãy đọc lại.' } : entry);
  return <div className="admin-databases">
    <div className="page-header"><div><h1>{ADMIN_DATABASE_SECTIONS[section]}</h1><p className="page-sub">Quản lý MariaDB và PostgreSQL của từng hosting trên máy chủ hiện tại.</p></div></div>
    {!readable ? <p role="alert">Cần quyền hosting.read.</p> : sessionError ? <p role="alert">{sessionError}</p> : !verified ? <p role="status">Đang kiểm tra phiên quản trị…</p> : <>
      <nav className="database-workspace-controls" aria-label="Quản lý cơ sở dữ liệu">{(Object.keys(ADMIN_DATABASE_SECTIONS) as AdminDatabaseSection[]).map(s => <button className="btn" key={s} disabled={locked} aria-pressed={s === section} onClick={() => { if (!locked) setSection(s); }}>{ADMIN_DATABASE_SECTIONS[s]}</button>)}</nav>
      {error && <p role="alert">{error}</p>}
      {!selected ? <section>
        <form className="database-workspace-controls" onSubmit={e => { e.preventDefault(); if (!locked && query.length <= 128) { setSearch(query); setPage(1); setRevision(v => v + 1); } }}><label>Tìm hosting<input className="input" type="search" maxLength={128} value={query} onChange={e => setQuery(e.target.value)} /></label><button className="btn">Tìm kiếm</button></form>
        {!records ? !error && <p role="status">Đang tải tài khoản…</p> : <><div className="table-wrap"><table className="data-table"><thead><tr><th>Tài khoản</th><th>Tên miền</th><th>Trạng thái</th><th>Chọn</th></tr></thead><tbody>{records.data.map(a => <tr key={a.id}><td>{a.username}</td><td>{a.hostname}</td><td>{a.lifecycle}</td><td><button className="btn" disabled={locked || ['deleted', 'deleting'].includes(a.lifecycle)} onClick={() => { if (!locked) setSelected(a.id); }}>Chọn hosting</button></td></tr>)}</tbody></table></div>{!records.data.length && <p>Không có hosting phù hợp.</p>}
          <nav className="database-workspace-controls" aria-label="Phân trang hosting"><button className="btn" disabled={locked || page <= 1} onClick={() => setPage(v => v - 1)}>Trang trước</button><span>Trang {page} / {Math.max(1, records.pagination.total_pages)}</span><button className="btn" disabled={locked || page >= records.pagination.total_pages} onClick={() => setPage(v => v + 1)}>Trang sau</button></nav></>}
      </section> : <section>
        <div className="database-workspace-controls"><h2>{account?.username ?? selected}</h2><button className="btn" disabled={locked} onClick={() => { if (!locked) { setSelected(''); setAccount(undefined); } }}>Chọn hosting khác</button></div>
        <JobTrackerBanner jobs={jobs} onDismiss={dismissJob} />
        {pending && <p role="status">Đang theo dõi {pending.id}. Tiếp nhận yêu cầu chưa phải thành công.</p>}
        {pending && <button className="btn" disabled={busy || checking} onClick={() => { dismissJob(pending.id); trackJob(pending.id, pending.accountId, pending.label); }}>Đọc lại tác vụ</button>}
        {pending && <button className="btn" disabled={busy || checking} onClick={() => { dismissJob(pending.id); pendingRef.current = undefined; setPending(undefined); setAccount(undefined); setRevision(v => v + 1); setRefreshSignal(v => v + 1); }}>Dừng theo dõi và đọc lại hosting</button>}
        {account && <fieldset className="database-workspace-section" disabled={databaseWorkspaceLocked(busy, pending?.id)}
          onClickCapture={e => { const target = (e.target as HTMLElement).closest('button'); if (target && !target.disabled) guard(e, target); }}
          onSubmitCapture={e => guard(e, e.target as HTMLFormElement, (e.nativeEvent as SubmitEvent).submitter as HTMLButtonElement | null)}>
          {!admin && <p>Chỉ đọc. Cần quyền {databaseSectionScope(section)} để thay đổi.</p>}
          {section === 'databases' && <DatabasesSection key={`databases-${account.id}`} account={account} scopes={verified} refreshSignal={refreshSignal} admin={admin} />}
          {section === 'users' && <DatabaseUsersSection key={`users-${account.id}`} account={account} scopes={verified} refreshSignal={refreshSignal} admin={admin} />}
          {section === 'backups' && <DatabaseBackupsSection key={`backups-${account.id}`} account={account} scopes={verified} refreshSignal={refreshSignal} admin={admin} />}
        </fieldset>}
        {!account && !error && <p role="status">Đang đọc hosting hiện tại…</p>}
      </section>}
      <button className="btn" disabled={busy || checking} onClick={() => { if (pending) { dismissJob(pending.id); trackJob(pending.id, pending.accountId, pending.label); } else { setRevision(v => v + 1); setRefreshSignal(v => v + 1); } }}>Đọc lại</button>
    </>}
  </div>;
}
