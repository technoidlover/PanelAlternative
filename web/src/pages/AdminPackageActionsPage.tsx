import { useEffect, useRef, useState } from 'react';
import { api, ApiError, hasScope, newIdempotencyKey } from '../api/client';
import type { Plan } from '../api/types';
import { PlanEditor } from '../components/PlanManagement';
import { validPlan } from '../utils/plans';
import { formatBytes } from '../utils/format';

export type AdminPackageAction = 'package-create' | 'package-edit' | 'package-delete';
const titles = { 'package-create': 'Add a Package', 'package-edit': 'Edit a Package', 'package-delete': 'Delete a Package' };
type Pending = { name: string; version: number; key: string; confirmation: string };

export function AdminPackageActionsPage({ action, csrfToken, scopes, onChanged }: { action: AdminPackageAction; csrfToken: string; scopes: string[]; onChanged?: () => void }) {
  const [plans, setPlans] = useState<Plan[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState('');
  const [selected, setSelected] = useState('');
  const [editing, setEditing] = useState(false);
  const [confirmation, setConfirmation] = useState('');
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [busy, setBusy] = useState(false);
  const [pending, setPending] = useState<Pending | null>(null);
  const [committed, setCommitted] = useState(false);
  const [revision, setRevision] = useState(0);
  const guard = useRef(false);
  const generation = useRef(0);
  const canRead = hasScope(scopes, 'plans.read');
  const canManage = hasScope(scopes, 'plans.manage');
  const context = JSON.stringify([action, csrfToken, scopes.join(','), revision]);
  const editorContext = useRef({ context, version: 0 });
  if (editorContext.current.context !== context) editorContext.current = { context, version: editorContext.current.version + 1 };
  const editorVersion = editorContext.current.version;
  const activeEditor = () => editorContext.current.version === editorVersion;
  const plan = plans.find(p => p.name === selected);
  useEffect(() => {
    const current = ++generation.current;
    const ctrl = new AbortController();
    guard.current = false; setBusy(false); setPending(null); setCommitted(false); setEditing(false); setSelected(''); setConfirmation(''); setError('');
    setLoading(true); setLoadError(''); setPlans([]);
    if (!canRead) { setLoading(false); return () => { ctrl.abort(); generation.current++; }; }
    api.listPlans(ctrl.signal).then(value => {
      if (ctrl.signal.aborted || generation.current !== current) return;
      if (!value || !Array.isArray(value.data) || value.data.length > 200 || !value.data.every(validPlan) || new Set(value.data.map(p => p.name)).size !== value.data.length) throw Error('invalid catalog');
      setPlans(value.data);
    }).catch(() => { if (!ctrl.signal.aborted) setLoadError('Không tải được danh sách gói. Hãy làm mới.'); })
      .finally(() => { if (!ctrl.signal.aborted) setLoading(false); });
    return () => { ctrl.abort(); generation.current++; };
  }, [context, canRead, canManage]);
  const loadCatalog = async () => {
    const value = await api.listPlans();
    if (!value || !Array.isArray(value.data) || value.data.length > 200 || !value.data.every(validPlan)) throw Error('invalid catalog');
    return value.data;
  };
  async function remove() {
    if (guard.current || !canManage || !csrfToken || (!pending && (!plan || confirmation !== plan.name))) return;
    const request = pending ?? { name: plan!.name, version: plan!.version, key: newIdempotencyKey(), confirmation };
    guard.current = true; setBusy(true); setError(''); setPending(request);
    const current = generation.current;
    let didCommit = committed;
    try {
      if (!didCommit) {
        await api.deletePlan(csrfToken, request.name, { expected_version: request.version, confirm_name: request.confirmation }, request.key);
        didCommit = true;
        if (generation.current === current && activeEditor()) setCommitted(true);
      }
      const fresh = await loadCatalog();
      if (generation.current !== current || !activeEditor()) return;
      if (fresh.some(p => p.name === request.name)) throw Error('package still present');
      setPlans(fresh); setSelected(''); setConfirmation(''); setPending(null); setCommitted(false);
      setNotice(`Đã xóa gói ${request.name}; danh mục máy chủ đã được đọc lại.`); onChanged?.();
    } catch (err) {
      if (generation.current !== current || !activeEditor()) return;
      if (!didCommit && err instanceof ApiError && [400,403,404,409].includes(err.status)) {
        setPending(null); setCommitted(false);
        setError(err.code === 'plan_in_use' ? 'Gói đang được tài khoản tham chiếu, kể cả tài khoản đã xóa. Không thể xóa lịch sử gói; có thể ngừng cung cấp trong danh mục.' : err.code === 'last_active_plan' ? 'Phải giữ ít nhất một gói đang cung cấp.' : 'Không thể xóa gói. Hãy làm mới danh sách trước khi thử lại.');
      } else setError(didCommit ? 'Máy chủ đã nhận xóa nhưng chưa xác nhận được danh mục. Chỉ đọc lại kết quả, không gửi lại lệnh xóa.' : 'Chưa xác định yêu cầu đã được xử lý hay chưa. Thử lại sẽ giữ nguyên gói, phiên bản và khóa yêu cầu.');
    } finally { if (generation.current === current && activeEditor()) { guard.current = false; setBusy(false); } }
  }
  return <div className="admin-package-actions">
    <div className="page-header"><div><h1>{titles[action]}</h1><p className="page-sub">{action === 'package-delete' ? 'Xóa gói không còn tài khoản tham chiếu; giữ nguyên lịch sử và tài nguyên hosting.' : 'Quản lý gói dịch vụ native. Mọi runtime được mở cho mọi tài khoản.'}</p></div>{action !== 'package-create' ? <button className="btn" disabled={busy || !!pending || editing || loading} onClick={() => { setSelected(''); setConfirmation(''); setError(''); setRevision(v => v + 1); }}>Làm mới</button> : null}</div>
    {!canRead || !canManage ? <p role="alert">Cần quyền plans.read và plans.manage để dùng công cụ này.</p> : <>
      {notice ? <p className="banner" role="status">{notice}</p> : null}
      {error ? <p className="banner error" role="alert">{error}</p> : null}
      {loading ? <p role="status">Đang tải danh sách gói…</p> : loadError ? <p role="alert">{loadError}</p> : null}
      {action === 'package-create' ? <PlanEditor key={`create-${editorVersion}`} edit={{ kind: 'create' }} csrfToken={csrfToken} onClose={() => { if (activeEditor()) setRevision(v => v + 1); }} onConflict={() => { if (activeEditor()) onChanged?.(); }} onSaved={p => { if (!activeEditor()) return; setNotice(`Đã tạo gói ${p.name} v${p.version}.`); setRevision(v => v + 1); onChanged?.(); }} /> : <>
        <form className="card" style={{ padding: 20 }} onSubmit={e => { e.preventDefault(); if (!plan || !csrfToken || loading || loadError || busy || pending || editing) return; if (action === 'package-edit') setEditing(true); else void remove(); }}>
          <label htmlFor="admin-package-select">Package</label>
          <select className="input" id="admin-package-select" value={selected} disabled={loading || !!loadError || busy || !!pending || editing} onChange={e => { setSelected(e.target.value); setConfirmation(''); setError(''); setNotice(''); }}><option value="">Chọn một gói</option>{plans.map(p => <option key={p.name} value={p.name}>{p.name} (v{p.version}{p.active ? '' : ' · ngừng cung cấp'})</option>)}</select>
          {!loading && !loadError && !plans.length ? <p>Chưa có gói nào.</p> : null}
          {plan ? <><dl className="kv-list"><div className="kv-row"><dt>CPU / RAM / Tasks</dt><dd>{plan.cpu_percent}% / {formatBytes(plan.memory_bytes)} / {plan.tasks_max}</dd></div><div className="kv-row"><dt>Đĩa / Inode</dt><dd>{formatBytes(plan.disk_bytes)} / {plan.inodes}</dd></div></dl>
            {action === 'package-delete' ? <label>Nhập chính xác tên gói<input className="input" value={confirmation} disabled={busy || !!pending} onChange={e => setConfirmation(e.target.value)} autoComplete="off" /></label> : <p>Xuất bản phiên bản mới. Tài khoản hiện có giữ phiên bản đã gán; không tự thay đổi hàng loạt.</p>}
          </> : null}
          <div className="form-actions" style={{ marginTop: 16 }}><button className="btn btn-primary" disabled={!plan || !csrfToken || loading || !!loadError || busy || !!pending || editing || (action === 'package-delete' && confirmation !== plan.name)}>{action === 'package-delete' ? 'Delete' : 'Edit'}</button></div>
        </form>
        {pending ? <div className="form-actions"><button className="btn" disabled={busy} onClick={() => void remove()}>{busy ? 'Đang xác nhận…' : committed ? 'Đọc lại danh mục' : 'Thử lại cùng yêu cầu'}</button></div> : null}
        {editing && plan ? <PlanEditor key={`${editorVersion}-${plan.name}-${plan.version}`} edit={{ kind: 'publish', plan }} csrfToken={csrfToken} onClose={() => { if (!activeEditor()) return; setEditing(false); setRevision(v => v + 1); }} onConflict={() => { if (activeEditor()) onChanged?.(); }} onSaved={p => { if (!activeEditor()) return; setEditing(false); setNotice(`Đã xuất bản ${p.name} v${p.version}; tài khoản hiện có giữ phiên bản đã gán.`); setRevision(v => v + 1); onChanged?.(); }} /> : null}
      </>}
    </>}
  </div>;
}
