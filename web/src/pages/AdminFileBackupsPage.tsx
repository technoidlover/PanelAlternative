import { useEffect, useRef, useState, type FormEvent } from 'react';
import { api, ApiError, newIdempotencyKey } from '../api/client';
import type { Account, AccountsResponse } from '../api/types';
import type { AdminFileBackupResult, AdminFileBackupsResponse, FileBackupArea } from '../api/adminFileBackupTypes';
import { validActionAccount, validActionAccounts } from '../utils/adminAccountActions';
import { fileBackupConfirmed, fileBackupLabelValid, fileBackupObserved, fileBackupsAllowed, freezeFileBackupRequest,
  validAdminFileBackups, validFileBackupReceipt, type FrozenFileBackupRequest } from '../utils/adminFileBackups';
import { formatBytes, formatDateTime } from '../utils/format';
import './AdminFileBackupsPage.css';

export interface AdminFileBackupsPageProps { csrfToken: string; scopes: string[] }
// Credential and scope changes unmount all account state, including frozen requests.
export function AdminFileBackupsPage(props: AdminFileBackupsPageProps) {
  return <BackupAccounts key={JSON.stringify([props.csrfToken, [...props.scopes].sort()])} {...props} />;
}
async function bounded<T>(controller: AbortController, run: () => Promise<T>): Promise<T> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  try { return await Promise.race([run(), new Promise<never>((_, reject) => { timer = setTimeout(() => { reject(new Error('timeout')); controller.abort(); }, 40000); })]); }
  finally { clearTimeout(timer); }
}
const failure = 'Không thể đọc hoặc xác nhận dữ liệu. Hãy thử lại.';

function BackupAccounts({ csrfToken, scopes }: AdminFileBackupsPageProps) {
  const [session, setSession] = useState<'loading' | 'ready' | 'error'>('loading');
  const [verifiedScopes, setVerifiedScopes] = useState<string[]>([]);
  const [query, setQuery] = useState(''), [search, setSearch] = useState(''), [page, setPage] = useState(1);
  const [revision, setRevision] = useState(0), [records, setRecords] = useState<AccountsResponse>();
  const [error, setError] = useState(''), [selected, setSelected] = useState('');
  const readable = fileBackupsAllowed(scopes);
  useEffect(() => {
    if (!readable) return;
    const controller = new AbortController(); let live = true;
    bounded(controller, () => api.getSession(controller.signal)).then(s => {
      if (s.role !== 'admin' || s.hosting || s.csrf_token !== csrfToken || !fileBackupsAllowed(s.scopes)) throw new Error('session');
      if (live) { setVerifiedScopes(['hosting.read', ...(fileBackupsAllowed(scopes, true) && fileBackupsAllowed(s.scopes, true) ? ['backups.manage'] : [])]); setSession('ready'); }
    }).catch(() => { if (live) setSession('error'); });
    return () => { live = false; controller.abort(); };
  }, [csrfToken, readable]);
  useEffect(() => {
    if (session !== 'ready' || selected) return;
    const controller = new AbortController(); let live = true; setRecords(undefined); setError('');
    bounded(controller, () => api.listAccounts(controller.signal, { q: search, page, per_page: 25 })).then(value => {
      if (!validActionAccounts(value, page)) throw new Error('response');
      if (live) setRecords(value);
    }).catch(() => { if (live) setError(failure); });
    return () => { live = false; controller.abort(); };
  }, [session, selected, search, page, revision]);
  return <div className="admin-file-backups"><div className="page-header"><div><h1>Sao lưu tệp tài khoản</h1>
    <p className="page-sub">Chỉ sao lưu tệp. Khôi phục vào thư mục private mới; không ghi đè, không khôi phục toàn bộ hosting, không tải xuống.</p></div></div>
    {!readable ? <p role="alert">Cần quyền hosting.read.</p> : session === 'error' ? <p role="alert">Cần phiên quản trị toàn cục hợp lệ. Hãy đăng nhập lại.</p> : session !== 'ready' ? <p role="status">Đang kiểm tra phiên quản trị…</p> : selected ?
      <BackupEditor key={selected} accountId={selected} csrfToken={csrfToken} scopes={verifiedScopes} onBack={() => { setSelected(''); setRevision(v => v + 1); }} /> : <section>
        <form className="file-backup-controls" onSubmit={e => { e.preventDefault(); if ([...query].length <= 128) { setSearch(query); setPage(1); setRevision(v => v + 1); } }}>
          <label>Tìm tài khoản<input className="input" type="search" value={query} onChange={e => setQuery(e.target.value)} /></label><button className="btn" disabled={[...query].length > 128}>Tìm kiếm</button></form>
        {error ? <p role="alert">{error} <button className="btn" onClick={() => setRevision(v => v + 1)}>Thử lại</button></p> : !records ? <p role="status">Đang tải tài khoản…</p> : <>
          <div className="table-wrap"><table className="data-table"><thead><tr><th>Tên đăng nhập</th><th>Tên miền</th><th>Trạng thái</th><th>Chọn</th></tr></thead><tbody>{records.data.map(a => <tr key={a.id}><td>{a.username}</td><td>{a.hostname}</td><td>{a.lifecycle}</td><td><button className="btn" disabled={['deleted', 'deleting'].includes(a.lifecycle)} onClick={() => setSelected(a.id)}>Chọn tài khoản</button></td></tr>)}</tbody></table></div>
          {!records.data.length && <p>Không có tài khoản phù hợp.</p>}
          <nav className="file-backup-controls" aria-label="Phân trang tài khoản"><button className="btn" disabled={page <= 1} onClick={() => setPage(v => v - 1)}>Trang trước</button><span>Trang {page} / {Math.max(1, records.pagination.total_pages)} · {records.pagination.total} tài khoản</span><button className="btn" disabled={page >= records.pagination.total_pages} onClick={() => setPage(v => v + 1)}>Trang sau</button></nav>
        </>}
      </section>}
  </div>;
}

type Pending = { request: FrozenFileBackupRequest; phase: 'sending' | 'uncertain' | 'read-error' | 'success'; receipt?: AdminFileBackupResult };
function BackupEditor({ accountId, csrfToken, scopes, onBack }: AdminFileBackupsPageProps & { accountId: string; onBack: () => void }) {
  const [account, setAccount] = useState<Account>(), [list, setList] = useState<AdminFileBackupsResponse>();
  const [error, setError] = useState(''), [revision, setRevision] = useState(0);
  const [area, setArea] = useState<FileBackupArea>('public_html'), [label, setLabel] = useState(''), [confirmation, setConfirmation] = useState('');
  const [pending, setPending] = useState<Pending>();
  const alive = useRef(true), busy = useRef(false), controllers = useRef(new Set<AbortController>());
  useEffect(() => { alive.current = true; return () => { alive.current = false; for (const c of controllers.current) c.abort(); controllers.current.clear(); }; }, []);
  const run = async <T,>(fn: (signal: AbortSignal) => Promise<T>) => {
    const c = new AbortController(); controllers.current.add(c);
    try { return await bounded(c, () => fn(c.signal)); } finally { controllers.current.delete(c); }
  };
  useEffect(() => {
    let live = true; setAccount(undefined); setList(undefined); setError('');
    void run(async signal => {
      const a = await api.getAccount(accountId, signal);
      if (signal.aborted || !alive.current || !live) return;
      if (!validActionAccount(a, accountId) || ['deleted', 'deleting'].includes(a.lifecycle)) throw new Error('account');
      const result = await api.getAdminFileBackups(accountId, signal);
      if (!validAdminFileBackups(result, accountId, a.username)) throw new Error('response');
      if (live && alive.current) { setAccount(a); setList(result); }
    }).catch(() => { if (live && alive.current) { setPending(undefined); setConfirmation(''); setLabel(''); setError(failure); } });
    return () => { live = false; for (const c of controllers.current) c.abort(); };
  }, [accountId, revision]);
  const write = fileBackupsAllowed(scopes, true) && !!csrfToken;
  const locked = !!pending && pending.phase !== 'success';
  const mutable = write && !!account && account.lifecycle === 'ready' && !!list && !error;
  async function readback(request: FrozenFileBackupRequest, receipt: AdminFileBackupResult) {
    const result = await run(signal => api.getAdminFileBackups(request.accountId, signal));
    if (!validAdminFileBackups(result, request.accountId, request.username) || !fileBackupObserved(request, receipt, result)) throw new Error('unconfirmed');
    if (alive.current) { setList(result); setPending({ request, receipt, phase: 'success' }); setConfirmation(''); }
  }
  async function send(request: FrozenFileBackupRequest, receipt?: AdminFileBackupResult) {
    if (busy.current || !write || !account || request.accountId !== account.id || request.username !== account.username) return;
    busy.current = true; setPending({ request, receipt, phase: 'sending' });
    let accepted = receipt;
    let accountChecked = false;
    try {
      const s = await run(signal => api.getSession(signal));
      if (!alive.current) return;
      if (s.role !== 'admin' || s.hosting || s.csrf_token !== csrfToken || !fileBackupsAllowed(s.scopes, true)) {
        setPending(undefined); setAccount(undefined); setList(undefined); setConfirmation(''); setLabel(''); setError('Quyền hoặc phiên đã thay đổi. Hãy đăng nhập lại.'); return;
      }
      const fresh = await run(signal => api.getAccount(request.accountId, signal));
      if (!alive.current) return;
      if (!validActionAccount(fresh, request.accountId) || fresh.username !== request.username || fresh.lifecycle !== 'ready') {
        setPending(undefined); setAccount(undefined); setList(undefined); setConfirmation(''); setLabel(''); setError('Tài khoản đã thay đổi. Hãy đọc lại.'); return;
      }
      accountChecked = true;
      if (!accepted) {
        const value = await run(signal => request.action === 'create'
          ? api.createAdminFileBackup(csrfToken, request.accountId, { area: request.input.area!, label: request.input.label!, confirmation: request.input.confirmation }, request.key, signal)
          : request.action === 'restore' ? api.restoreAdminFileBackup(csrfToken, request.accountId, request.backupId!, { confirmation: request.input.confirmation }, request.key, signal)
          : api.deleteAdminFileBackup(csrfToken, request.accountId, request.backupId!, { confirmation: request.input.confirmation }, request.key, signal));
        if (!alive.current) return;
        if (!validFileBackupReceipt(value, request)) throw new Error('receipt');
        accepted = value;
      }
      await readback(request, accepted);
    } catch (e) {
      if (!alive.current) return;
      if (e instanceof ApiError && ([401, 403].includes(e.status) || (!accountChecked && e.status === 404))) {
        setPending(undefined); setAccount(undefined); setList(undefined); setConfirmation(''); setLabel(''); setError('Phiên, quyền hoặc tài khoản không còn hợp lệ. Hãy đọc lại hoặc đăng nhập lại.');
      } else setPending({ request, receipt: accepted, phase: accepted ? 'read-error' : 'uncertain' });
    }
    finally { busy.current = false; }
  }
  function submit(action: FrozenFileBackupRequest['action'], backupId?: string) {
    if (!mutable || !account || !list || pending || busy.current || !fileBackupConfirmed(confirmation, account.username)) return;
    if (action === 'create' && (!fileBackupLabelValid(label) || list.data.filter(b => b.status !== 'absent').length >= list.limits.max_backups)) return;
    if (action !== 'create' && !list.data.some(b => b.id === backupId && (action === 'delete' ? b.status !== 'absent' : b.status === 'ready'))) return;
    void send(freezeFileBackupRequest(action, account.id, account.username, newIdempotencyKey(), confirmation, area, label, backupId));
  }
  function create(e: FormEvent) { e.preventDefault(); submit('create'); }
  return <section><div className="file-backup-controls"><h2>{account?.username ?? accountId}</h2><button className="btn" disabled={locked} onClick={onBack}>Chọn tài khoản khác</button><button className="btn" disabled={locked} onClick={() => { setPending(undefined); setRevision(v => v + 1); }}>Đọc lại</button></div>
    {error ? <p role="alert">{error}</p> : !account || !list ? <p role="status">Đang đọc tài khoản và sao lưu…</p> : <>
      {!write && <p role="status">Chỉ đọc. Cần thêm quyền backups.manage để tạo, xóa hoặc khôi phục.</p>}
      <p>Giới hạn: {list.limits.max_backups} bản hiện có · tệp nén {formatBytes(list.limits.max_archive_bytes)} · giải nén {formatBytes(list.limits.max_uncompressed_bytes)} · {list.limits.max_entries} mục.</p>
      <fieldset disabled={!mutable || !!pending}><legend>Tạo và xác nhận thao tác</legend>
        <label>Nhập chính xác tên đăng nhập ({account.username})<input className="input" autoComplete="off" value={confirmation} onChange={e => setConfirmation(e.target.value)} /></label>
        <form className="file-backup-controls" onSubmit={create}><label>Vùng tệp<select className="input" value={area} onChange={e => setArea(e.target.value as FileBackupArea)}><option value="public_html">public_html</option><option value="app">app</option><option value="private">private</option></select></label><label>Nhãn<input className="input" value={label} onChange={e => setLabel(e.target.value)} /></label><button className="btn btn-primary" disabled={!fileBackupConfirmed(confirmation, account.username) || !fileBackupLabelValid(label) || list.data.filter(b => b.status !== 'absent').length >= 10}>Tạo sao lưu</button></form>
        <p className="field-hint">Nhãn 1–24 ký tự a–z, 0–9, _, bắt đầu bằng chữ thường. Tên đăng nhập xác nhận áp dụng cho cả tạo, xóa và khôi phục.</p>
      </fieldset>
      <div className="table-wrap"><table className="data-table"><thead><tr><th>Nhãn / mã</th><th>Vùng</th><th>Trạng thái</th><th>Dung lượng / mục</th><th>Ngày tạo</th><th>Thao tác</th></tr></thead><tbody>{list.data.map(b => <tr key={b.id}><td>{b.label}<small>{b.id}</small></td><td>{b.area}</td><td>{b.status}</td><td>{formatBytes(b.size_bytes)} / {b.entries}</td><td>{formatDateTime(b.created_at)}</td><td><button className="btn btn-sm" disabled={!mutable || !!pending || b.status !== 'ready' || !fileBackupConfirmed(confirmation, account.username)} onClick={() => submit('restore', b.id)}>Khôi phục vào private mới</button> <button className="btn btn-sm" disabled={!mutable || !!pending || b.status === 'absent' || !fileBackupConfirmed(confirmation, account.username)} onClick={() => submit('delete', b.id)}>Xóa</button></td></tr>)}</tbody></table></div>
      {!list.data.length && <p>Chưa có bản sao lưu tệp.</p>}
    </>}
    {pending && <div><p role={pending.phase === 'uncertain' || pending.phase === 'read-error' ? 'alert' : 'status'}>{pending.phase === 'sending' ? 'Đang gửi hoặc đọc lại kết quả…' : pending.phase === 'success' ? 'Đã xác nhận kết quả bằng danh sách đọc lại.' : pending.phase === 'read-error' ? 'Đã nhận biên nhận; chưa xác nhận danh sách. Chưa báo thành công.' : 'Chưa xác định kết quả. Thử lại giữ nguyên nội dung và mã chống trùng.'}</p>
      {pending.phase === 'success' && pending.request.action === 'restore' && <p>Đường dẫn khôi phục từ biên nhận máy chủ: <code>{pending.receipt?.restored_path}</code>. Tệp gốc không bị ghi đè.</p>}
      {(pending.phase === 'uncertain' || pending.phase === 'read-error') && <button className="btn" onClick={() => void send(pending.request, pending.receipt)}>{pending.receipt ? 'Đọc lại kết quả' : 'Thử lại cùng yêu cầu'}</button>}
    </div>}
  </section>;
}
