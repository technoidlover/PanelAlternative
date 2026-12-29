import { useEffect, useRef, useState } from 'react';
import { api, hasScope } from '../api/client';
import type { AdminKey, AdminKeysParams, AdminKeysResponse, CreateAdminKeyResponse } from '../api/adminKeysTypes';
import { ADMIN_KEY_SCOPES, BOUND_KEY_SCOPES, adminKeyForm, adminKeyInput, manageableKeyID, validAdminKey, validateAdminKeyForm, validAdminKeysResponse } from '../utils/adminKeys';
import type { AdminKeyForm } from '../utils/adminKeys';
import { formatDateTime } from '../utils/format';
import './AdminKeysPage.css';

export interface AdminKeysPageProps { csrfToken: string; scopes: string[] }
const statusLabels = { active: 'Đang hoạt động', expired: 'Đã hết hạn', revoked: 'Đã thu hồi' };
export function AdminKeyTable({ data, disabled = false, onEdit, onRevoke }: { data: AdminKey[]; disabled?: boolean; onEdit?: (key: AdminKey) => void; onRevoke?: (key: AdminKey) => void }) {
  return <div className="table-wrap" role="region" aria-label="Danh sách API token" tabIndex={0}><table className="data-table token-table"><caption>Thời gian theo UTC+7</caption><thead><tr><th scope="col">Name</th><th scope="col">Created</th><th scope="col">Expires</th><th scope="col">Whitelisted IPs</th><th scope="col">Quyền / Phạm vi</th><th scope="col">Trạng thái</th><th scope="col">Actions</th></tr></thead><tbody>{data.filter(k => manageableKeyID(k.id)).map(k => <tr key={k.id}>
    <td><strong>{k.name}</strong><small className="token-detail mono">{k.id}</small></td>
    <td><time dateTime={k.created_at}>{formatDateTime(k.created_at)}</time></td>
    <td>{k.expires_at ? <time dateTime={k.expires_at}>{formatDateTime(k.expires_at)}</time> : 'Không hết hạn'}</td>
    <td>{k.cidrs.map((cidr, i) => <span className="token-detail mono" key={`${i}:${cidr}`}>{cidr}</span>)}</td>
    <td><span>{k.scopes.join(', ')}</span><small className="token-detail">{k.account_id ?? 'Toàn hệ thống'}</small></td><td>{statusLabels[k.status]}{k.revoked_at ? <small className="token-detail">Thu hồi: <time dateTime={k.revoked_at}>{formatDateTime(k.revoked_at)}</time></small> : null}</td>
    <td>{k.status === 'revoked' ? 'Chỉ đọc' : <div className="form-actions">{onEdit ? <button className="btn btn-sm" disabled={disabled} onClick={() => onEdit(k)}>Chỉnh sửa</button> : null}{onRevoke ? <button className="btn btn-sm" disabled={disabled} onClick={() => onRevoke(k)}>Thu hồi</button> : null}</div>}</td>
  </tr>)}</tbody></table></div>;
}
export function AdminKeyFields({ form, scopes, bound, disabled, onChange }: { form: AdminKeyForm; scopes: string[]; bound: boolean; disabled: boolean; onChange: (f: AdminKeyForm) => void }) {
  const choices = ADMIN_KEY_SCOPES.filter(s => (scopes.includes('*') || scopes.includes(s)) && (!bound || BOUND_KEY_SCOPES.includes(s)));
  return <fieldset disabled={disabled} className="token-fields"><label>Tên token<input className="input" value={form.name} required onChange={e => onChange({ ...form, name: e.target.value })} /></label>
    <fieldset><legend>Quyền truy cập (tối đa 20)</legend><div className="token-scopes">{[...new Set([...choices, ...form.scopes])].map(s => <label key={s}><input type="checkbox" checked={form.scopes.includes(s)} onChange={e => onChange({ ...form, scopes: e.target.checked ? [...form.scopes, s] : form.scopes.filter(v => v !== s) })} />{s}{!choices.includes(s as typeof choices[number]) ? ' (không thể cấp)' : ''}</label>)}</div></fieldset>
    <label>IP / CIDR cho phép<textarea className="input mono" rows={4} value={form.cidrs} required onChange={e => onChange({ ...form, cidrs: e.target.value })} /><small>Mỗi dòng một CIDR, ví dụ 192.0.2.1/32 hoặc 2001:db8::/32.</small></label>
    <label><input type="checkbox" checked={form.noExpiry} onChange={e => onChange({ ...form, noExpiry: e.target.checked })} /> Không hết hạn</label>
    {!form.noExpiry ? <label>Hết hạn (giờ địa phương)<input className="input" type="datetime-local" step="0.001" value={form.expiry} required onChange={e => onChange({ ...form, expiry: e.target.value })} /></label> : null}
  </fieldset>;
}
export function AdminKeysPage({ csrfToken, scopes }: AdminKeysPageProps) {
  const canManage = hasScope(scopes, 'keys.manage');
  const [params, setParams] = useState<AdminKeysParams>({ page: 1, per_page: 10, q: '', status: 'all' });
  const [query, setQuery] = useState(''); const [revision, refresh] = useState(0);
  const [result, setResult] = useState<AdminKeysResponse | null>(null); const [loading, setLoading] = useState(canManage);
  const [loadError, setLoadError] = useState(''); const [error, setError] = useState(''); const [notice, setNotice] = useState('');
  const [edit, setEdit] = useState<AdminKey | 'create' | null>(null); const [form, setForm] = useState(adminKeyForm());
  const [revoke, setRevoke] = useState<AdminKey | null>(null); const [confirmation, setConfirmation] = useState('');
  const [busy, setBusy] = useState(false); const busyRef = useRef(false); const alive = useRef(true);
  const [created, setCreated] = useState<CreateAdminKeyResponse | null>(null); const [ambiguous, setAmbiguous] = useState(false);
  const credentialGeneration = useRef(0);
  const scopeKey = scopes.join(',');
  useEffect(() => {
    alive.current = true;
    credentialGeneration.current++;
    setCreated(null); setEdit(null); setRevoke(null); setError(''); setNotice('');
    setForm(adminKeyForm()); setConfirmation(''); setAmbiguous(false); setBusy(false); busyRef.current = false;
    return () => { alive.current = false; credentialGeneration.current++; };
  }, [canManage, csrfToken, scopeKey]);
  useEffect(() => {
    if (!canManage) { setCreated(null); setResult(null); setEdit(null); setRevoke(null); return; }
    const controller = new AbortController(); setLoading(true); setLoadError(''); setResult(null);
    api.getAdminKeys(params, controller.signal).then((data: unknown) => { if (controller.signal.aborted) return; if (!validAdminKeysResponse(data, params)) throw new Error('Phản hồi danh sách token không hợp lệ.'); setResult(data); }).catch((e: unknown) => { if (!controller.signal.aborted) setLoadError(e instanceof Error ? e.message : 'Không thể tải token.'); }).finally(() => { if (!controller.signal.aborted) setLoading(false); });
    return () => controller.abort();
  }, [canManage, params, revision]);
  const reload = () => { setCreated(null); refresh(n => n + 1); };
  const start = (key: AdminKey | 'create') => { setCreated(null); setEdit(key); setForm(adminKeyForm(key === 'create' ? undefined : key)); setError(''); setNotice(''); setAmbiguous(false); };
  async function save() {
    if (!edit || busyRef.current || ambiguous || !canManage || !csrfToken) return;
    const bound = edit !== 'create' && !!edit.account_id;
    const invalid = validateAdminKeyForm(form, scopes, bound); if (invalid) { setError(invalid); return; }
    busyRef.current = true; setBusy(true); setError('');
    const generation = credentialGeneration.current;
    const current = () => alive.current && credentialGeneration.current === generation;
    try {
      const input = adminKeyInput(form, scopes, bound);
      if (edit === 'create') { const value = await api.createAdminKey(csrfToken, input); if (!current()) return; setCreated(value); }
      else { const updated: unknown = await api.updateAdminKey(csrfToken, edit.id, { ...input, expected_version: edit.version }); if (!validAdminKey(updated) || updated.id !== edit.id) throw new Error('Phản hồi cập nhật token không hợp lệ. Kiểm tra lại danh sách.'); }
      if (!current()) return; setEdit(null); setForm(adminKeyForm()); setNotice('Đã lưu token. Đang đọc lại danh sách.'); refresh(n => n + 1);
    } catch (e) {
      if (!current()) return;
      const status = e && typeof e === 'object' && 'status' in e ? e.status : null;
      if (edit === 'create' && (typeof status !== 'number' || status >= 500 || (status >= 200 && status < 300))) setAmbiguous(true);
      setError(status === 409 ? 'Token đã thay đổi. Bản nháp được giữ lại. Đóng biểu mẫu rồi làm mới danh sách trước khi sửa lại.' : e instanceof Error ? e.message : 'Không thể lưu token.');
    } finally { if (current()) { busyRef.current = false; setBusy(false); } }
  }
  async function confirmRevoke() {
    if (!revoke || confirmation !== revoke.name || busyRef.current || !canManage || !csrfToken) return;
    busyRef.current = true; setBusy(true); setError('');
    const generation = credentialGeneration.current;
    const current = () => alive.current && credentialGeneration.current === generation;
    try { await api.revokeAdminKey(csrfToken, revoke.id); if (current()) { setRevoke(null); setConfirmation(''); setNotice('Đã thu hồi token. Đang đọc lại danh sách để xác nhận trạng thái.'); setParams(p => ({ ...p, page: 1, status: 'revoked', q: '' })); setQuery(''); reload(); } }
    catch (e) { if (current()) setError(e instanceof Error ? e.message : 'Không thể thu hồi. Làm mới để kiểm tra trạng thái trước khi thử lại.'); }
    finally { if (current()) { busyRef.current = false; setBusy(false); } }
  }
  return <div className="admin-keys"><div className="page-header"><div><h1>Manage API Tokens</h1><p className="page-sub">Quản lý quyền truy cập và địa chỉ IP được phép của token API.</p></div>{canManage ? <div className="header-actions"><button className="btn btn-primary" disabled={!csrfToken || busy || !!edit || !!revoke || !!created} onClick={() => start('create')}>Tạo token</button><button className="btn" disabled={loading || busy} onClick={reload}>Làm mới</button></div> : null}</div>
    {!canManage ? <p role="status">Bạn cần quyền keys.manage để xem và quản lý token.</p> : <>
      {notice ? <p className="banner" role="status">{notice}</p> : null}
      {created ? <section className="card token-editor" aria-label="Token vừa tạo"><h2>Lưu token ngay</h2><p>Secret chỉ hiển thị một lần. Đóng sẽ xóa secret khỏi màn hình.</p><code className="token-secret">{created.secret}</code><p>ID: {created.id}</p><button className="btn" onClick={() => setCreated(null)}>Đóng</button></section> : null}
      {error ? <p className="banner error" role="alert">{error}</p> : null}
      {edit ? <form className="card token-editor" onSubmit={e => { e.preventDefault(); void save(); }}><h2>{edit === 'create' ? 'Tạo token' : `Chỉnh sửa ${edit.name}`}</h2><p>Phạm vi: {edit === 'create' ? 'Toàn hệ thống' : edit.account_id ?? 'Toàn hệ thống'}. {edit !== 'create' ? 'Không thể đổi tài khoản liên kết.' : ''}</p>
        <AdminKeyFields form={form} scopes={scopes} bound={edit !== 'create' && !!edit.account_id} disabled={busy} onChange={setForm} />
        {ambiguous ? <p role="alert">Chưa xác định token đã được tạo hay chưa. Không gửi lại yêu cầu. Đóng biểu mẫu, làm mới và kiểm tra token; thu hồi token nếu chưa nhận được secret.</p> : null}
        <div className="form-actions"><button className="btn btn-primary" disabled={busy || ambiguous || !csrfToken} type="submit">{busy ? 'Đang lưu…' : 'Lưu token'}</button><button className="btn" type="button" disabled={busy} onClick={() => { setEdit(null); setError(''); }}>Đóng</button></div></form> : null}
      {revoke ? <form className="card token-editor" onSubmit={e => { e.preventDefault(); void confirmRevoke(); }}><h2>Thu hồi {revoke.name}</h2><p>Token và phiên đăng nhập dựa trên token sẽ mất quyền truy cập. Không thể hoàn tác.</p><label>Nhập chính xác tên token<input className="input" value={confirmation} disabled={busy} onChange={e => setConfirmation(e.target.value)} autoComplete="off" /></label><div className="form-actions"><button className="btn" disabled={busy || !csrfToken || confirmation !== revoke.name}>Xác nhận thu hồi</button><button type="button" className="btn" disabled={busy} onClick={() => { setRevoke(null); setError(''); }}>Hủy</button></div></form> : null}
      <section className="card"><form className="token-filters" onSubmit={e => { e.preventDefault(); setParams(p => ({ ...p, page: 1, q: query })); }}><label>Tìm theo tên<input className="input" value={query} maxLength={100} onChange={e => setQuery(e.target.value)} /></label><button className="btn" type="submit">Tìm kiếm</button><label>Trạng thái<select className="input" value={params.status} onChange={e => setParams(p => ({ ...p, page: 1, status: e.target.value as AdminKeysParams['status'] }))}><option value="all">Tất cả</option>{Object.entries(statusLabels).map(([v,label]) => <option key={v} value={v}>{label}</option>)}</select></label><label>Mỗi trang<select className="input" value={params.per_page} onChange={e => setParams(p => ({ ...p, page: 1, per_page: Number(e.target.value) }))}>{[10,20,50,100].map(n => <option key={n}>{n}</option>)}</select></label></form>
      {loading ? <p role="status" className="empty-box">Đang tải token…</p> : loadError ? <p className="banner error" role="alert">{loadError} <button className="btn" onClick={reload}>Thử lại</button></p> : result && !result.data.length ? <p className="empty-box">Không có token phù hợp.</p> : null}
      {result && !loading && !loadError ? <><AdminKeyTable data={result.data} disabled={busy || !!edit || !!revoke || !csrfToken} onEdit={start} onRevoke={key => { setRevoke(key); setConfirmation(''); setError(''); }} /><nav className="token-pagination" aria-label="Phân trang token"><button className="btn" disabled={result.pagination.page <= 1} onClick={() => setParams(p => ({ ...p, page: (p.page ?? 1)-1 }))}>Trang trước</button><span>Trang {result.pagination.page} / {Math.max(1,result.pagination.total_pages)} · {result.pagination.total} token</span><button className="btn" disabled={result.pagination.page >= result.pagination.total_pages} onClick={() => setParams(p => ({ ...p, page: (p.page ?? 1)+1 }))}>Trang sau</button></nav></> : null}</section>
    </>}
  </div>;
}
