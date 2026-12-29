import { useEffect, useRef, useState } from 'react';
import { api, hasScope, newIdempotencyKey } from '../api/client';
import type { BrowserSession, CreatePlanInput, Plan } from '../api/types';
import { planForm, planInput, planLimitFields, validPlan, validatePlanForm } from '../utils/plans';
import './AdminPackageClonePage.css';

function globalAdmin(session: BrowserSession, csrfToken: string) {
  return session?.role === 'admin' && session.hosting == null && !!csrfToken && session.csrf_token === csrfToken &&
    Array.isArray(session.scopes) && hasScope(session.scopes, 'plans.read') && hasScope(session.scopes, 'plans.manage');
}
async function catalog(signal?: AbortSignal) {
  const value = await api.listPlans(signal);
  if (!value || !Array.isArray(value.data) || value.data.length > 200 || !value.data.every(p => validPlan(p) && /^[a-z][a-z0-9_-]{0,63}$/.test(p.name)) ||
    new Set(value.data.map(p => p.name)).size !== value.data.length) throw Error('Danh mục gói không hợp lệ.');
  return value.data;
}
function sameSource(a: Plan, b: Plan) {
  return a.name === b.name && a.version === b.version && a.active === b.active && planLimitFields.every(([field]) => a[field] === b[field]);
}
type Pending = { input: Readonly<CreatePlanInput>; key: string; committed: boolean };

export function AdminPackageClonePage({ csrfToken, scopes, onChanged }: { csrfToken: string; scopes: string[]; onChanged?: () => void }) {
  const [plans, setPlans] = useState<Plan[]>([]);
  const [sourceName, setSourceName] = useState('');
  const [name, setName] = useState('');
  const [loading, setLoading] = useState(true);
  const [authorized, setAuthorized] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [revision, setRevision] = useState(0);
  const [locked, setLocked] = useState(false);
  const pending = useRef<Pending | null>(null);
  const guard = useRef(false);
  const generation = useRef(0);
  const context = JSON.stringify([csrfToken, scopes, revision]);
  const identity = useRef(context);
  identity.current = context;
  const allowed = !!csrfToken && hasScope(scopes, 'plans.read') && hasScope(scopes, 'plans.manage');
  useEffect(() => {
    const ctrl = new AbortController();
    ++generation.current;
    pending.current = null; guard.current = false;
    setLoading(true); setAuthorized(false); setBusy(false); setLocked(false);
    setPlans([]); setSourceName(''); setName(''); setError(''); setNotice('');
    void (async () => {
      try {
        if (!allowed) return;
        const session = await api.getSession(ctrl.signal);
        if (ctrl.signal.aborted || identity.current !== context) return;
        if (!globalAdmin(session, csrfToken)) throw Error('Cần phiên admin toàn máy chủ, CSRF hợp lệ và quyền plans.read, plans.manage.');
        setAuthorized(true);
        const fresh = await catalog(ctrl.signal);
        if (!ctrl.signal.aborted && identity.current === context) setPlans(fresh);
      } catch (err) {
        if (!ctrl.signal.aborted && identity.current === context) setError(err instanceof Error ? err.message : 'Không tải được danh mục gói.');
      } finally { if (!ctrl.signal.aborted && identity.current === context) setLoading(false); }
    })();
    return () => { ctrl.abort(); ++generation.current; };
  }, [context, allowed, csrfToken]);
  const source = plans.find(p => p.name === sourceName && p.active);
  const validation = source ? validatePlanForm({ ...planForm(source), name }) : {};
  const validName = /^[a-z][a-z0-9_-]{0,63}$/.test(name) && !validation.name;
  const canSubmit = allowed && authorized && !loading && !!source && validName && !plans.some(p => p.name === name);
  async function clone() {
    if (guard.current || !allowed || !authorized || (!pending.current && !canSubmit)) return;
    guard.current = true; setBusy(true); setError(''); setNotice('');
    const current = generation.current;
    const active = () => identity.current === context && generation.current === current;

    try {
      const session = await api.getSession();
      if (!active()) return;
      if (!globalAdmin(session, csrfToken)) {
        setAuthorized(false);
        throw Error('Cần phiên admin toàn máy chủ, CSRF hợp lệ và quyền plans.read, plans.manage.');
      }
      if (!pending.current) {
        const snapshot = { ...source! };
        const input = Object.freeze(planInput({ ...planForm(snapshot), name }));
        const fresh = await catalog();
        if (!active()) return;
        setPlans(fresh);
        const current = fresh.find(p => p.name === snapshot.name);
        if (!current || !current.active || !sameSource(snapshot, current)) {
          setSourceName('');
          throw Error('Gói nguồn đã thay đổi. Chọn lại nguồn từ danh mục mới.');
        }
        if (fresh.some(p => p.name === input.name)) throw Error('Tên gói mới đã tồn tại.');
        pending.current = { input, key: newIdempotencyKey(), committed: false };
        setLocked(true);
      }
      const request = pending.current;
      if (!request.committed) {

        // Replay bodies may describe a later catalog state; only readback establishes success.
        await api.createPlan(csrfToken, request.input, request.key);
        if (!active()) return;
        request.committed = true;
      }
      const fresh = await catalog();
      if (!active()) return;
      const target = fresh.find(p => p.name === request.input.name);
      if (!target || target.version !== 1 || !target.active || !planLimitFields.every(([field]) => target[field] === request.input[field])) {
        throw Error('Chưa xác nhận được gói đích v1 với đúng giới hạn đã sao chép.');
      }
      setPlans(fresh); setSourceName(''); setName(''); pending.current = null; setLocked(false);
      setNotice(`Đã tạo bản sao ${target.name} v1; đã xác nhận đúng giới hạn từ danh mục máy chủ.`);
      onChanged?.();
    } catch (err) {
      if (!active()) return;
      const detail = err instanceof Error ? err.message : 'Không xác nhận được yêu cầu.';
      setError(pending.current ? pending.current.committed
        ? 'Chưa xác nhận được gói đích v1 với đúng giới hạn đã sao chép. Thử lại chỉ đọc danh mục.'
        : 'Kết quả chưa xác định. Thử lại giữ nguyên payload và khóa yêu cầu.' : detail);
    } finally { if (active()) { guard.current = false; setBusy(false); } }
  }
  return <div className="admin-package-clone">
    <div className="page-header"><div><h1>Sao chép gói</h1><p className="page-sub">Tạo gói native mới từ giới hạn của một gói đang cung cấp.</p></div></div>
    <p>Chỉ sao chép CPU, RAM, tasks, đĩa và inode. Mọi runtime luôn mở. Gói mới không kế thừa liên kết tính năng (feature binding) của gói nguồn.</p>
    <p>Danh mục được kiểm tra lại trước khi tạo; không có khóa phiên bản nguồn hay giao dịch nguyên tử giữa các danh mục. Gói nguồn có thể thay đổi sau kiểm tra.</p>
    {!allowed || (!loading && !authorized) ? <p role="alert">Cần phiên admin toàn máy chủ, không gắn hosting, CSRF hợp lệ và quyền plans.read, plans.manage.</p> : null}
    {loading ? <p role="status">Đang tải danh sách gói…</p> : null}
    {error ? <p role="alert" className="banner error">{error}</p> : null}
    {notice ? <p role="status" className="banner">{notice}</p> : null}
    {allowed && authorized && !loading ? <form className="card clone-form" onSubmit={e => { e.preventDefault(); void clone(); }}>
      {!plans.some(p => p.active) ? <p>Chưa có gói đang cung cấp để sao chép.</p> : null}
      <label>Gói nguồn<select className="input" aria-label="Gói nguồn" value={sourceName} disabled={busy || locked} onChange={e => { setSourceName(e.target.value); setError(''); setNotice(''); }}>
        <option value="">Chọn gói nguồn</option>{plans.filter(p => p.active).map(p => <option key={p.name} value={p.name}>{p.name} (v{p.version})</option>)}
      </select></label>
      {source ? <dl className="clone-limits">{planLimitFields.map(([field, label]) => <div key={field}><dt>{label}</dt><dd>{source[field]}</dd></div>)}</dl> : null}
      <label>Tên gói mới<input className="input" aria-label="Tên gói mới" value={name} disabled={busy || locked} onChange={e => { setName(e.target.value); setError(''); setNotice(''); }} autoComplete="off" maxLength={64} /></label>
      <p>Tên gồm 1–64 ký tự: bắt đầu bằng a-z, tiếp theo là a-z, 0-9, _ hoặc -.</p>
      <button className="btn btn-primary" disabled={busy || (!locked && !canSubmit)}>{busy ? 'Đang xác nhận…' : locked ? pending.current?.committed ? 'Đọc lại danh mục' : 'Thử lại cùng yêu cầu' : 'Tạo bản sao'}</button>
    </form> : null}
    <button className="btn" type="button" disabled={busy || locked} onClick={() => setRevision(v => v + 1)}>Làm mới</button>
  </div>;
}


