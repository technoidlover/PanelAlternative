import { useEffect, useRef, useState } from 'react';
import { api, ApiError, newIdempotencyKey } from '../api/client';
import type { Account, AccountsResponse, DatabasesResponse, DatabaseBackupsResponse } from '../api/types';
import type { AdminFileBackupsResponse, FileBackupArea } from '../api/adminFileBackupTypes';
import { validActionAccount, validActionAccounts, validActionAccepted, validActionJob } from '../utils/adminAccountActions';
import { validAdminFileBackups, freezeFileBackupRequest, fileBackupObserved } from '../utils/adminFileBackups';
import { validBackupDatabaseHistory, validDatabaseBackupsResponse } from '../utils/databaseBackups';
import './AdminBackupRunPage.css';

export interface AdminBackupRunPageProps { csrfToken: string; scopes: string[] }
const required = ['hosting.read', 'backups.manage', 'hosting.database_backups'];
export const backupRunScopes = (scopes: readonly string[]) => required.every(s => scopes.includes('*') || scopes.includes(s));
export function backupRunSession(s: Awaited<ReturnType<typeof api.getSession>>, csrf: string) {
  return !!csrf && s.role === 'admin' && !s.hosting && s.csrf_token === csrf && backupRunScopes(s.scopes);
}
export type BackupStep = Readonly<{ kind: 'file' | 'database'; target: string; label: string; key: string; engine?: string; name?: string }>;
export type BackupRow = { kind: string; target: string; label: string; status: 'pending' | 'running' | 'completed' | 'failed' | 'uncertain'; backupId?: string; jobId?: string; sha256?: string; sizeBytes?: number };
export function backupRunPlan(a: Account, db: DatabasesResponse, files: AdminFileBackupsResponse, backups: DatabaseBackupsResponse, prefix: string, key = newIdempotencyKey): readonly BackupStep[] {
  if (!validActionAccount(a) || a.lifecycle !== 'ready' || a.restrictions.length || !/^[a-z][a-z0-9_]{0,11}$/.test(prefix) || !validBackupDatabaseHistory(db) || db.lifecycle !== 'ready' || db.restrictions.length || !validAdminFileBackups(files, a.id, a.username) || !validDatabaseBackupsResponse(backups)) throw Error('preflight');
  const present = db.data.filter(d => d.state === 'present');
  if (present.length > 20 || new Set(db.data.map(d => d.id)).size !== db.data.length || files.data.filter(b => b.status !== 'absent').length + 3 > 10 || backups.data.filter(b => b.status !== 'absent').length + present.length > 10 || backups.data.length + present.length > 40) throw Error('capacity');
  const steps: BackupStep[] = (['public_html', 'app', 'private'] as const).map(area => ({ kind: 'file', target: area, label: `${prefix}_${area}`, key: key() }));
  present.forEach((d, i) => steps.push({ kind: 'database', target: d.id, engine: d.engine, name: d.database_name, label: `${prefix}_d${i + 1}`, key: key() }));
  if (steps.some(s => (s.kind === 'file' ? files.data : backups.data).some(b => b.label === s.label))) throw Error('collision');
  return Object.freeze(steps.map(s => Object.freeze(s)));
}
// Each read and mutation has a deadline. DB mutation cannot be aborted by the existing API.
async function bounded<T>(fn: (signal: AbortSignal) => Promise<T>, signal: AbortSignal, ms = 30000): Promise<T> {
  const c = new AbortController(); let timer: ReturnType<typeof setTimeout> | undefined;
  let abort: () => void = () => {};
  try {
    return await Promise.race([new Promise<never>((_, reject) => {
      abort = () => { c.abort(); reject(Error('stopped')); };
      signal.addEventListener('abort', abort, { once: true });
      timer = setTimeout(() => { c.abort(); reject(Error('timeout')); }, ms);
      if (signal.aborted) abort();
    }), Promise.resolve().then(() => { if (signal.aborted) throw Error('stopped'); return fn(c.signal); })]);
  } finally { clearTimeout(timer); signal.removeEventListener('abort', abort); }
}
export async function executeBackupRun(client: typeof api, csrf: string, account: Account, steps: readonly BackupStep[], signal: AbortSignal, update: (rows: BackupRow[]) => void, pause = () => new Promise<void>(r => setTimeout(r, 1000))) {
  const rows: BackupRow[] = steps.map(s => ({ kind: s.kind, target: s.target, label: s.label, status: 'pending' }));
  const emit = () => update(rows.map(r => ({ ...r })));
  emit();
  for (let i = 0; i < steps.length; i++) {
    if (signal.aborted) break;
    const s = steps[i], row = rows[i]; let sent = false, mutationResolved = false, definitiveFailure = false;
    try {
      const session = await bounded(sig => client.getSession(sig), signal);
      if (!backupRunSession(session, csrf)) throw Error('session');
      const a = await bounded(sig => client.getAccount(account.id, sig), signal);
      if (!validActionAccount(a, account.id) || a.username !== account.username || a.hostname !== account.hostname || a.lifecycle !== 'ready' || a.restrictions.length) throw Error('account');
      if (signal.aborted) break;
      row.status = 'running'; emit(); sent = true;
      if (s.kind === 'file') {
        const request = freezeFileBackupRequest('create', a.id, a.username, s.key, a.username, s.target as FileBackupArea, s.label);
        const receipt = await bounded(sig => client.createAdminFileBackup(csrf, a.id, { area: s.target as FileBackupArea, label: s.label, confirmation: a.username }, s.key, sig), signal);
        mutationResolved = true;
        const list = await bounded(sig => client.getAdminFileBackups(a.id, sig), signal);
        if (!fileBackupObserved(request, receipt, list)) throw Error('readback');
        row.backupId = receipt.backup.id; row.sha256 = receipt.backup.sha256; row.sizeBytes = receipt.backup.size_bytes;
      } else {
        const ack = await bounded(() => client.createDatabaseBackup(csrf, a.id, { database_id: s.target, label: s.label }, s.key), signal);
        mutationResolved = true;
        if (!validActionAccepted(ack, a.id)) throw Error('ack');
        row.jobId = ack.job_id; emit();
        let succeeded = false;
        for (let attempt = 0; attempt < 60; attempt++) {
          const job = await bounded(sig => client.getJob(ack.job_id, sig), signal, 10000);
          if (!validActionJob(job, a.id, ack.job_id) || job.operation !== 'database_backup') throw Error('job_identity');
          if (job.status === 'failed') { definitiveFailure = true; throw Error('job_failed'); }
          if (job.status === 'succeeded') { succeeded = true; break; }
          await bounded(() => pause(), signal, 2000);
        }
        if (!succeeded) throw Error('poll_limit');
        const list = await bounded(sig => client.listDatabaseBackups(a.id, sig), signal);
        if (!validDatabaseBackupsResponse(list)) throw Error('readback');
        const b = list.data.find(b => b.label === s.label && b.source_database_id === s.target && b.engine === s.engine && b.source_database_name === s.name && b.status === 'ready');
        if (!b) throw Error('readback');
        row.backupId = b.id; row.sha256 = b.sha256; row.sizeBytes = b.size_bytes;
      }
      row.status = 'completed'; emit();
    } catch (e) {
      // Operator stop before any mutation was sent: nothing happened, so the row stays pending (not failed) and the run stops.
      if (signal.aborted && !sent) break;
      row.status = !sent || definitiveFailure || (!mutationResolved && e instanceof ApiError && e.status >= 400 && e.status < 500 && ![408, 429].includes(e.status)) ? 'failed' : 'uncertain';
      emit(); break;
    }
  }
  return rows;
}
export function backupRunReceipt(account: Pick<Account, 'id' | 'username'>, rows: BackupRow[], startedAt: string, finishedAt: string) {
  return { version: 1, purpose: 'operator_readback_only', restorable_full_backup_manifest: false, atomic: false, account: { id: account.id, username: account.username }, startedAt, finishedAt,
    rows: rows.map(r => ({ kind: r.kind, target: r.target, label: r.label, status: r.status, backupId: r.backupId, jobId: r.jobId, sha256: r.sha256, sizeBytes: r.sizeBytes })) };
}
export function AdminBackupRunPage(props: AdminBackupRunPageProps) {
  return <BackupWizard key={JSON.stringify([props.csrfToken, props.scopes])} {...props} />;
}
function BackupWizard({ csrfToken, scopes }: AdminBackupRunPageProps) {
  const [ready, setReady] = useState(false), [error, setError] = useState('');
  const [query, setQuery] = useState(''), [search, setSearch] = useState(''), [page, setPage] = useState(1), [revision, setRevision] = useState(0);
  const [accounts, setAccounts] = useState<AccountsResponse>();
  const [selected, setSelected] = useState<Account>();
  const [inventory, setInventory] = useState<{ db: DatabasesResponse; files: AdminFileBackupsResponse; backups: DatabaseBackupsResponse }>();
  const [prefix, setPrefix] = useState(''), [confirmation, setConfirmation] = useState('');
  const [rows, setRows] = useState<BackupRow[]>([]), [running, setRunning] = useState(false), [done, setDone] = useState(false);
  const [receipt, setReceipt] = useState<ReturnType<typeof backupRunReceipt>>();
  const alive = useRef(true), busy = useRef(false), runController = useRef<AbortController | undefined>(undefined);
  useEffect(() => { alive.current = true; return () => { alive.current = false; runController.current?.abort(); }; }, []);
  useEffect(() => {
    const c = new AbortController(); setReady(false);
    if (!backupRunScopes(scopes)) { setError('Cần hosting.read, backups.manage và hosting.database_backups.'); return; }
    void bounded(s => api.getSession(s), c.signal).then(s => { if (!backupRunSession(s, csrfToken)) throw Error('session'); if (!c.signal.aborted) setReady(true); }).catch(() => { if (!c.signal.aborted) setError('Phiên quản trị toàn cục, CSRF hoặc quyền không hợp lệ.'); });
    return () => c.abort();
  }, [csrfToken, scopes]);
  useEffect(() => {
    if (!ready || selected) return;
    const c = new AbortController(); setAccounts(undefined); setError('');
    void bounded(s => api.listAccounts(s, { q: search, page, per_page: 25 }), c.signal).then(a => { if (!validActionAccounts(a, page)) throw Error('accounts'); if (!c.signal.aborted) setAccounts(a); }).catch(() => { if (!c.signal.aborted) setError('Không đọc được danh sách hosting.'); });
    return () => c.abort();
  }, [ready, selected, search, page, revision]);
  async function choose(a: Account) {
    if (busy.current) return; busy.current = true; setSelected(a); setInventory(undefined); setError('');
    const c = new AbortController(); runController.current = c;
    try {
      const fresh = await bounded(s => api.getAccount(a.id, s), c.signal);
      if (!validActionAccount(fresh, a.id) || fresh.username !== a.username || fresh.lifecycle !== 'ready' || fresh.restrictions.length) throw Error('account');
      const db = await bounded(s => api.listDatabases(a.id, s), c.signal);
      const files = await bounded(s => api.getAdminFileBackups(a.id, s), c.signal);
      const backups = await bounded(s => api.listDatabaseBackups(a.id, s), c.signal);
      if (!validBackupDatabaseHistory(db) || !validAdminFileBackups(files, a.id, a.username) || !validDatabaseBackupsResponse(backups)) throw Error('inventory');
      if (alive.current) { setSelected(fresh); setInventory({ db, files, backups }); }
    } catch { if (alive.current) setError('Không đọc được trạng thái hoặc tồn kho hợp lệ.'); }
    finally { busy.current = false; }
  }
  async function start() {
    if (busy.current || done || !selected || !inventory || confirmation !== selected.username || !backupRunScopes(scopes)) return;
    let steps: readonly BackupStep[];
    try { steps = backupRunPlan(selected, inventory.db, inventory.files, inventory.backups, prefix); }
    catch { setError('Không thể bắt đầu: kiểm tra tiền tố, nhãn trùng, trạng thái và dung lượng còn lại (3 tệp, tối đa 20 DB; mỗi loại tối đa 10 bản hiện có).'); return; }
    busy.current = true; setRunning(true); setError('');
    const c = new AbortController(); runController.current = c; const startedAt = new Date().toISOString();
    const result = await executeBackupRun(api, csrfToken, selected, steps, c.signal, r => { if (alive.current) setRows(r); });
    if (alive.current) { setReceipt(backupRunReceipt(selected, result, startedAt, new Date().toISOString())); setDone(true); setRunning(false); }
    busy.current = false;
  }
  function download() {
    if (!receipt) return;
    const url = URL.createObjectURL(new Blob([JSON.stringify(receipt, null, 2)], { type: 'application/json' }));
    const a = document.createElement('a'); a.href = url; a.download = 'backup-run-receipt.json'; a.click(); setTimeout(() => URL.revokeObjectURL(url), 1000);
  }
  return <div className="admin-backup-run"><div className="page-header"><div><h1>Sao lưu tài khoản theo lượt</h1><p className="page-sub">Lượt sao lưu cục bộ, best effort: 3 vùng tệp và các DB MariaDB/PostgreSQL hiện có. Không nguyên tử, không bảo đảm nhất quán giữa các bước, không phải bản sao lưu toàn bộ có thể khôi phục. Không tự xóa dữ liệu.</p></div></div>
    {error && <p role="alert">{error}</p>}
    {!ready ? <p role="status">Đang kiểm tra phiên quản trị…</p> : !selected ? <section>
      <form className="backup-run-controls" onSubmit={e => { e.preventDefault(); setSearch(query); setPage(1); setRevision(r => r + 1); }}><label>Tìm hosting<input className="input" maxLength={128} value={query} onChange={e => setQuery(e.target.value)} /></label><button className="btn">Tìm kiếm</button></form>
      {!accounts ? <p role="status">Đang tải hosting…</p> : <><div className="table-wrap"><table className="data-table"><thead><tr><th>Username</th><th>Hostname</th><th>Trạng thái</th><th>Chọn</th></tr></thead><tbody>{accounts.data.map(a => <tr key={a.id}><td>{a.username}</td><td>{a.hostname}</td><td>{a.lifecycle}</td><td><button className="btn" disabled={a.lifecycle !== 'ready' || !!a.restrictions.length} onClick={() => void choose(a)}>Chọn hosting</button></td></tr>)}</tbody></table></div><nav className="backup-run-controls" aria-label="Phân trang"><button className="btn" disabled={page <= 1} onClick={() => setPage(p => p - 1)}>Trang trước</button><span>Trang {page}</span><button className="btn" disabled={page >= accounts.pagination.total_pages} onClick={() => setPage(p => p + 1)}>Trang sau</button></nav></>}
    </section> : <section><h2>{selected.username}</h2>
      {!running && !done && <button className="btn" onClick={() => { runController.current?.abort(); setSelected(undefined); setInventory(undefined); setError(''); }}>Chọn hosting khác</button>}
      {!inventory ? <p>Đang đọc tồn kho…</p> : <><p>public_html, app, private · {inventory.db.data.filter(d => d.state === 'present').length} DB hiện có</p><ul>{inventory.db.data.filter(d => d.state === 'present').map(d => <li key={d.id}>{d.engine}: {d.database_name}</li>)}</ul>
        <form onSubmit={e => { e.preventDefault(); void start(); }}><fieldset disabled={running || done}><legend>Xác nhận lượt sao lưu</legend><label>Tiền tố sao lưu<input className="input" value={prefix} maxLength={12} onChange={e => setPrefix(e.target.value)} /></label><p>1–12 ký tự a–z, 0–9, _, bắt đầu bằng chữ thường.</p><label>Xác nhận username<input className="input" autoComplete="off" value={confirmation} onChange={e => setConfirmation(e.target.value)} /></label><button className="btn btn-primary" disabled={confirmation !== selected.username || !/^[a-z][a-z0-9_]{0,11}$/.test(prefix)}>Bắt đầu sao lưu</button></fieldset></form></>}
      {running && <button className="btn" onClick={() => runController.current?.abort()}>Dừng lượt sao lưu</button>}
      {!!rows.length && <div className="table-wrap"><table className="data-table"><thead><tr><th>Nhãn / đích</th><th>Trạng thái</th><th>Biên nhận</th></tr></thead><tbody>{rows.map(r => <tr key={r.label}><td>{r.label}<small>{r.target}</small></td><td>{r.status}</td><td>{r.backupId || r.jobId || '—'}</td></tr>)}</tbody></table></div>}
      {done && <p role="status">{rows.every(r => r.status === 'completed') ? 'Lượt sao lưu hoàn tất' : 'Lượt sao lưu đã dừng; cần kiểm tra.'} Đã xác nhận: {rows.filter(r => r.status === 'completed').length}; thất bại: {rows.filter(r => r.status === 'failed').length}; chưa xác định: {rows.filter(r => r.status === 'uncertain').length}.</p>}
      {(running || done) && <p>Chỉ completed đã được đọc lại từ API. uncertain cần kiểm tra danh sách sao lưu và job theo nhãn/mã trước thao tác tiếp theo; không gửi lại tự động. Dừng chỉ hủy yêu cầu tệp đang chờ và ngăn bước tiếp theo; DB đã gửi có thể tiếp tục chạy trên máy chủ. pending chưa được gửi. Giữ các bản đã hoàn thành; không tự dọn dẹp.</p>}
      {receipt && <><button className="btn" onClick={download}>Tải biên bản JSON</button><p>Biên bản trong bộ nhớ phục vụ kiểm tra vận hành; không chứa khóa phiên hoặc khóa chống trùng, không phải manifest khôi phục toàn bộ.</p></>}
    </section>}
  </div>;
}


