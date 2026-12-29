import { useEffect, useRef, useState, type FormEvent } from 'react';
import { api, ApiError, hasScope, newIdempotencyKey } from '../api/client';
import type { AdminService, AdminServiceAction, AdminServiceOperation, AdminServicesResponse } from '../api/adminServicesTypes';
import { allowedServiceActions, canSubmitServiceAction, filterAdminServices, pollServiceOperation, serviceRead,
  SERVICE_ACTION_LABELS, SERVICE_OPERATION_LABELS, validAdminServiceActionAccepted, validAdminServiceActionsResponse, validAdminServicesResponse } from '../utils/adminServices';
import { formatDateTime } from '../utils/format';
import './AdminServicesPage.css';

export interface AdminServicesPageProps { scopes: string[]; csrfToken: string }
type Progress = { id?: string; service: string; action: AdminServiceAction; phase: 'sending' | 'polling' | 'read-error' | 'refresh-error' | 'succeeded' | 'failed' | 'uncertain'; op?: AdminServiceOperation; message?: string };
const errorMessage = (e: unknown) => e instanceof ApiError && [401, 403].includes(e.status)
  ? 'Phiên hoặc quyền đã thay đổi. Hãy đăng nhập lại.' : 'Không thể đọc trạng thái. Hãy thử đọc lại; thao tác sẽ không được gửi lại.';

export function AdminServicesPage(props: AdminServicesPageProps) {
  // Credential changes destroy every old selection, request and polling loop.
  return <ServicesSession key={JSON.stringify([props.scopes, props.csrfToken])} {...props} />;
}

function ServicesSession({ scopes, csrfToken }: AdminServicesPageProps) {
  const canRead = hasScope(scopes, 'server.read');
  const canManage = canRead && hasScope(scopes, 'server.manage') && !!csrfToken;
  const [ready, setReady] = useState(false), [loading, setLoading] = useState(canRead);
  const [data, setData] = useState<AdminServicesResponse | null>(null);
  const [history, setHistory] = useState<AdminServiceOperation[]>([]), [historyError, setHistoryError] = useState('');
  const [error, setError] = useState(''), [query, setQuery] = useState(''), [state, setState] = useState('all');
  const [selection, setSelection] = useState<{ service: AdminService; action: AdminServiceAction } | null>(null);
  const [confirmation, setConfirmation] = useState(''), [progress, setProgress] = useState<Progress | null>(null);
  const [revision, setRevision] = useState(0), [polling, setPolling] = useState(false);
  const lifetime = useRef<AbortController | null>(null), busy = useRef(false), readBusy = useRef(false);
  const locked = !!progress && !['succeeded', 'failed'].includes(progress.phase);

  async function sessionCheck(signal: AbortSignal, mutate = false) {
    const session = await serviceRead(s => api.getSession(s), signal);
    if (session.role !== 'admin' || session.hosting || session.csrf_token !== csrfToken || !hasScope(session.scopes, 'server.read') ||
      (mutate && !hasScope(session.scopes, 'server.manage'))) throw new ApiError(403, 'forbidden', 'global_admin_required', '');
  }
  async function freshServices(signal: AbortSignal) {
    const result: unknown = await serviceRead(s => api.getAdminServices(s), signal);
    if (!validAdminServicesResponse(result)) throw new Error('invalid_response');
    if (!signal.aborted) setData(result);
  }
  async function freshHistory(signal: AbortSignal) {
    try {
      const result: unknown = await serviceRead(s => api.getAdminServiceActions(25, s), signal);
      if (!validAdminServiceActionsResponse(result)) throw new Error('invalid_response');
      if (!signal.aborted) { setHistory(result.data); setHistoryError(''); }
    } catch (e) { if (!signal.aborted) { setHistory([]); setHistoryError(errorMessage(e)); } }
  }

  useEffect(() => {
    const controller = new AbortController(); lifetime.current = controller;
    setReady(false); setHistory([]); setHistoryError('');
    if (!canRead) { setLoading(false); return () => controller.abort(); }
    void (async () => {
      try {
        await sessionCheck(controller.signal);
        if (controller.signal.aborted) return;
        setReady(true);
        await Promise.all([freshServices(controller.signal), freshHistory(controller.signal)]);
      } catch (e) { if (!controller.signal.aborted) { setData(null); setError(errorMessage(e)); } }
      finally { if (!controller.signal.aborted) setLoading(false); }
    })();
    return () => { controller.abort(); lifetime.current = null; };
    // The keyed parent remounts this session on scope/token changes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [revision]);

  async function observe(initial: Progress) {
    const controller = lifetime.current;
    if (!controller || controller.signal.aborted || !initial.id || readBusy.current) return;
    const signal = controller.signal;
    readBusy.current = true; setPolling(true);
    try {
      await sessionCheck(signal);
      const op = await pollServiceOperation(s => api.getAdminServiceAction(initial.id!, s),
        { id: initial.id, service: initial.service, action: initial.action }, signal,
        op => { if (!signal.aborted) setProgress({ ...initial, phase: 'polling', op }); });
      if (signal.aborted) return;
      if (op.status === 'succeeded') {
        // Keep controls locked until a post-completion read has actually returned.
        setData(null);
        try { await freshServices(signal); }
        catch (e) { if (!signal.aborted) setProgress({ ...initial, op, phase: 'refresh-error', message: errorMessage(e) }); return; }
      }
      if (!signal.aborted) setProgress({ ...initial, op, phase: op.status as 'succeeded' | 'failed' | 'uncertain' });
      await freshHistory(signal);
    } catch (e) {
      if (!signal.aborted) {
        if (e instanceof ApiError && [401, 403].includes(e.status)) { setReady(false); setData(null); setHistory([]); }
        setProgress({ ...initial, phase: 'read-error', message: errorMessage(e) });
      }
    } finally { readBusy.current = false; if (!signal.aborted) setPolling(false); }
  }

  async function submit(event: FormEvent) {
    event.preventDefault();
    const controller = lifetime.current;
    if (!selection || !ready || !data || locked || busy.current || !controller || controller.signal.aborted ||
      !canSubmitServiceAction(selection.service, selection.action, confirmation, scopes, csrfToken)) return;
    const signal = controller.signal;
    const frozen = Object.freeze({ service: selection.service.id, action: selection.action, confirmation });
    const idempotencyKey = newIdempotencyKey();
    const initial: Progress = { service: frozen.service, action: frozen.action, phase: 'sending' };
    busy.current = true; setProgress(initial); setError('');
    let sent = false;
    try {
      await sessionCheck(signal, true);
      // Recheck backend metadata immediately before writing.
      const current: unknown = await serviceRead(s => api.getAdminServices(s), signal);
      if (!validAdminServicesResponse(current)) throw new Error('invalid_response');
      const target = current.data.find(s => s.id === frozen.service);
      if (!target || !canSubmitServiceAction(target, frozen.action, frozen.confirmation, scopes, csrfToken)) throw new Error('service_changed');
      if (signal.aborted) return;
      sent = true;
      const accepted: unknown = await serviceRead(() => api.createAdminServiceAction(csrfToken, frozen, idempotencyKey), signal);
      if (!validAdminServiceActionAccepted(accepted)) throw new Error('invalid_response');
      if (signal.aborted) return;
      const next: Progress = { ...initial, id: accepted.operation_id, phase: 'polling' };
      setSelection(null); setConfirmation(''); setProgress(next);
      await observe(next);
    } catch (e) {
      if (signal.aborted) return;
      if (e instanceof ApiError && [401, 403].includes(e.status)) { setReady(false); setData(null); setHistory([]); setSelection(null); }
      if (!sent) { setProgress(null); setError(e instanceof Error && e.message === 'service_changed' ? 'Dịch vụ hoặc thao tác cho phép đã thay đổi. Hãy làm mới danh sách.' : errorMessage(e)); }
      else {
        setProgress({ ...initial, phase: 'uncertain', message: 'Chưa xác nhận được yêu cầu đã gửi. Kiểm tra lịch sử và máy chủ thủ công; không gửi lại.' });
        await freshHistory(signal);
      }
    } finally { busy.current = false; }
  }

  const rows = data ? filterAdminServices(data.data, query, state) : [];
  const states = data ? [...new Set(data.data.map(s => s.active).filter(Boolean))].sort() : [];
  return <div className="admin-services">
    <div className="page-header"><div><h1>Service Manager</h1><p className="page-sub">Quản lý dịch vụ native toàn máy chủ. Thời gian theo UTC+7.</p><p className="section-desc">NGINX và PostgreSQL là dịch vụ nền của panel, chỉ hỗ trợ khởi động và nạp lại cấu hình tại đây. Theo dõi và tự khởi động lại dịch vụ chưa được cấu hình trong công cụ này.</p></div>
      <button type="button" className="btn" disabled={!canRead || loading || locked || busy.current || polling} onClick={() => { setSelection(null); setConfirmation(''); setData(null); setError(''); setLoading(true); setRevision(v => v + 1); }}>Làm mới</button></div>
    {!canRead ? <p role="alert">Cần quyền server.read toàn máy chủ để xem dịch vụ.</p> : null}
    {!canManage && canRead ? <p>Chỉ đọc. Cần quyền server.manage và phiên hợp lệ để thao tác.</p> : null}
    {loading ? <p role="status">Đang đọc trạng thái dịch vụ…</p> : null}
    {error ? <p role="alert">{error}</p> : null}
    {data && ready ? <>
      <div className="admin-services-filters"><label>Tìm dịch vụ<input className="input" type="search" value={query} onChange={e => setQuery(e.target.value)} /></label>
        <label>Trạng thái thực tế<select className="input" value={state} onChange={e => setState(e.target.value)}><option value="all">Tất cả</option>
          <option value="available">Có sẵn</option><option value="unavailable">Không khả dụng</option><option value="not_found">Không tìm thấy</option>
          {states.map(s => <option key={s} value={s}>{s}</option>)}</select></label></div>
      <p className="section-desc">Thu thập lúc {formatDateTime(data.collected_at)} · {rows.length} / {data.data.length} dịch vụ</p>
      {rows.length ? <ServiceTable rows={rows} disabled={!canManage || locked || polling} onAction={(service, action) => { setSelection({ service, action }); setConfirmation(''); setError(''); }} />
        : <p>{data.data.length ? 'Không có dịch vụ phù hợp bộ lọc.' : 'Máy chủ chưa trả về dịch vụ nào.'}</p>}
    </> : null}
    {selection && !locked ? <section className="card admin-service-confirm" aria-labelledby="service-confirm-title"><h2 id="service-confirm-title">{SERVICE_ACTION_LABELS[selection.action]}: {selection.service.label}</h2>
      <p>Thao tác có thể gián đoạn dịch vụ. Nhập chính xác <strong>{selection.service.id}</strong> để xác nhận.</p>
      <form onSubmit={submit}><label htmlFor="service-confirmation">Mã dịch vụ<input id="service-confirmation" className="input" autoFocus autoComplete="off" spellCheck={false} value={confirmation} onChange={e => setConfirmation(e.target.value)} /></label>
        <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={!data || !canSubmitServiceAction(selection.service, selection.action, confirmation, scopes, csrfToken)}>Xác nhận {SERVICE_ACTION_LABELS[selection.action].toLocaleLowerCase()}</button>
          <button className="btn" type="button" onClick={() => { setSelection(null); setConfirmation(''); }}>Hủy</button></div></form></section> : null}
    {progress ? <section className="card admin-service-progress" aria-labelledby="service-progress-title"><h2 id="service-progress-title">Kết quả thao tác</h2>
      <p>{SERVICE_ACTION_LABELS[progress.action]} · {progress.service}{progress.id ? ` · ${progress.id}` : ''}</p>
      <p role="status">{progress.phase === 'sending' ? 'Đang gửi yêu cầu…' : progress.phase === 'polling' ? `${progress.op ? SERVICE_OPERATION_LABELS[progress.op.status] : 'Đã tiếp nhận, đang chờ'}. Đang đọc kết quả native…`
        : progress.phase === 'succeeded' ? 'Thành công. Đã đọc lại trạng thái dịch vụ mới từ máy chủ.'
        : progress.phase === 'failed' ? 'Thao tác thất bại. Không tự động gửi lại.'
        : progress.phase === 'uncertain' ? 'Kết quả chưa chắc chắn. Cần kiểm tra máy chủ và nhật ký thủ công; không gửi lại.'
        : progress.phase === 'refresh-error' ? 'Tác vụ đã thành công nhưng chưa đọc được trạng thái dịch vụ mới.' : 'Đã dừng theo dõi tự động. Chưa xác nhận hoàn tất.'}</p>
      {progress.message ? <p role="alert">{progress.message}</p> : null}
      {progress.op?.error ? <details><summary>Lỗi lưu trong nhật ký</summary><pre>{progress.op.error}</pre></details> : null}
      {['read-error', 'refresh-error'].includes(progress.phase) && progress.id ? <button className="btn" type="button" disabled={polling} onClick={() => void observe(progress)}>Đọc lại kết quả</button> : null}
    </section> : null}
    {ready ? <section className="admin-services-history" aria-labelledby="service-history-title"><div className="card-head"><h2 id="service-history-title">Lịch sử thao tác gần đây</h2>
      <button className="btn" type="button" disabled={loading || polling} onClick={() => { const c = lifetime.current; if (c) void freshHistory(c.signal); }}>Đọc lại lịch sử</button></div>
      {historyError ? <p role="alert">{historyError}</p> : null}
      {!historyError && !history.length ? <p>Chưa có thao tác trong nhật ký.</p> : null}
      <ul className="admin-service-journal">{history.map(op => <li key={op.id}><strong>{op.service} · {SERVICE_ACTION_LABELS[op.action]}</strong><span>{SERVICE_OPERATION_LABELS[op.status]} · {formatDateTime(op.updated_at)}</span>
        <small>{op.id}</small>{op.status === 'uncertain' ? <p>Cần kiểm tra thủ công; không gửi lại.</p> : null}
        {op.error ? <details><summary>Lỗi tác vụ</summary><pre>{op.error}</pre></details> : null}
        {['queued', 'running'].includes(op.status) ? <button className="btn btn-sm" type="button" disabled={locked || polling || busy.current} onClick={() => { const next: Progress = { id: op.id, service: op.service, action: op.action, phase: 'polling' }; setProgress(next); void observe(next); }}>Đọc kết quả</button> : null}
      </li>)}</ul></section> : null}
  </div>;
}

export function ServiceTable({ rows, disabled, onAction }: { rows: AdminService[]; disabled: boolean; onAction: (service: AdminService, action: AdminServiceAction) => void }) {
  return <div className="admin-services-table-wrap"><table className="data-table admin-services-table"><caption className="sr-only">Trạng thái native và thao tác dịch vụ</caption>
    <thead><tr><th scope="col">Dịch vụ / Unit</th><th scope="col">Trạng thái</th><th scope="col">Load / Active / Sub</th><th scope="col">Khởi động cùng máy chủ</th><th scope="col">Thao tác</th></tr></thead>
    <tbody>{rows.map(service => <tr key={service.id}><td data-label="Dịch vụ / Unit"><strong>{service.label}</strong><small>{service.id} · {service.unit || '—'}</small></td>
      <td data-label="Trạng thái">{({ available: 'Có sẵn', unavailable: 'Không khả dụng', not_found: 'Không tìm thấy' })[service.status]}</td>
      <td data-label="Load / Active / Sub">{service.load || '—'} / {service.active || '—'} / {service.sub || '—'}</td>
      <td data-label="Khởi động cùng máy chủ">{service.enabled || '—'}</td>
      <td data-label="Thao tác"><div className="form-actions">{allowedServiceActions(service).map(action => <button key={action} className="btn btn-sm" type="button" disabled={disabled} aria-label={`${SERVICE_ACTION_LABELS[action]} ${service.label}`} onClick={() => onAction(service, action)}>{SERVICE_ACTION_LABELS[action]}</button>)}
        {!allowedServiceActions(service).length ? <span>Không có thao tác khả dụng</span> : null}</div></td></tr>)}</tbody></table></div>;
}
