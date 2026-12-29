import { useEffect, useRef, useState, type FormEvent } from 'react';
import { api, ApiError, hasScope, newIdempotencyKey } from '../api/client';
import type { AdminDNSClient, AdminDNSManagedZone, AdminDNSMutation, AdminDNSOperation, AdminDNSRecordType, AdminDNSZoneInput, AdminDNSZonesResponse } from '../api/adminDNSTypes';
import { canManageDNS, dnsCatalogBusy, dnsPayloadBytes, dnsRead, dnsRequestError, dnsZoneInputError, DNS_MAX_REQUEST_BYTES, DNS_OPERATION_LABELS, DNS_RECORD_TYPES, DNS_SOA, DNS_ZONE_LABELS,
  executeDNSMutation, freezeDNSMutation, newDNSRecord, newDNSZoneInput, pollDNSOperation, readDNSCompletion, validAdminDNSAccepted, validAdminDNSOperation,
  validAdminDNSOperationsResponse, validAdminDNSRecoveryAccepted, validAdminDNSZone, validAdminDNSZonesResponse } from '../utils/adminDNS';
import { formatDateTime } from '../utils/format';
import './AdminDNSPage.css';

export interface AdminDNSPageProps { csrfToken: string; scopes: string[] }
const dns = api as typeof api & AdminDNSClient;
type Editor = { mode: 'create' } | { mode: 'update'; zone: AdminDNSManagedZone };
type Pending = { request?: AdminDNSMutation; id?: string; name: string; action: 'upsert' | 'delete'; version?: string;
  phase: 'sending' | 'ambiguous' | 'polling' | 'read-error' | 'readback-error' | 'succeeded' | 'failed' | 'uncertain'; op?: AdminDNSOperation; message?: string };
const phaseLabel = (p: Pending) => p.phase === 'sending' ? 'Đang gửi yêu cầu…' : p.phase === 'polling' ? 'Đã tiếp nhận, đang theo dõi tác vụ native…'
  : p.phase === 'succeeded' ? 'Hoàn tất. Đã đọc lại trạng thái và phiên bản zone từ máy chủ.' : p.phase === 'failed' ? 'Thao tác thất bại. Không tự động gửi lại.'
  : p.phase === 'uncertain' ? 'Chưa xác định được kết quả. Các thay đổi DNS mới bị khóa cho đến khi khôi phục tác vụ.'
  : p.phase === 'ambiguous' ? 'Chưa biết máy chủ đã tiếp nhận yêu cầu hay chưa. Yêu cầu cũ được giữ nguyên để kiểm tra lại.'
  : p.phase === 'readback-error' ? 'Chưa xác nhận được trạng thái zone sau tác vụ. Cần đọc lại trước khi chỉnh sửa tiếp.' : 'Đã dừng theo dõi tự động; chưa xác nhận hoàn tất.';
function errorMessage(error: unknown): string {
  if (error instanceof ApiError) {
    if ([401, 403].includes(error.status)) return 'Phiên hoặc quyền DNS đã thay đổi. Hãy đăng nhập lại.';
    if (error.code === 'version_conflict') return 'Zone đã thay đổi. Đọc lại zone trước khi chỉnh sửa.';
    if (error.code === 'dns_busy') return 'Có tác vụ DNS đang chờ hoặc cần khôi phục. Hãy đọc nhật ký tác vụ.';
    if (error.code === 'zone_exists') return 'Tên zone đã được quản lý. Hãy mở zone trong danh sách.';
    if (error.code === 'zone_limit') return 'Đã đạt giới hạn 100 zone được quản lý. Hãy kiểm tra lại danh sách.';
    if (error.code === 'recovery_conflict') return 'Tác vụ không còn ở trạng thái cần khôi phục hoặc tên xác nhận không trùng. Hãy đọc lại nhật ký.';
    if (error.code === 'serial_exhausted') return 'Serial của zone đã đạt giới hạn. Cần kiểm tra cấu hình native trước khi tiếp tục.';
    if (error.status === 404) return 'Không tìm thấy zone hoặc tác vụ. Hãy đọc lại danh sách.';
    if (error.status === 400) return 'Máy chủ từ chối nội dung zone. Kiểm tra tên, NS gốc, TTL và các bản ghi; yêu cầu tối đa 64 KiB và tệp zone sau kết xuất tối đa 64 KiB.';
  }
  return 'Không đọc được dữ liệu DNS hợp lệ. Hãy thử đọc lại; không tự động gửi lại thay đổi.';
}

export function AdminDNSPage(props: AdminDNSPageProps) {
  return <DNSSession key={JSON.stringify([props.csrfToken, props.scopes])} {...props} />;
}

function DNSSession({ scopes, csrfToken }: AdminDNSPageProps) {
  const canRead = hasScope(scopes, 'dns.read'), manage = canManageDNS(scopes, csrfToken);
  const [catalog, setCatalog] = useState<AdminDNSZonesResponse | null>(null), [history, setHistory] = useState<AdminDNSOperation[]>([]);
  const [ready, setReady] = useState(false), [loading, setLoading] = useState(canRead), [reading, setReading] = useState(false);
  const [error, setError] = useState(''), [query, setQuery] = useState(''), [editor, setEditor] = useState<Editor | null>(null);
  const [deleting, setDeleting] = useState<AdminDNSManagedZone | null>(null), [confirmation, setConfirmation] = useState('');
  const [recovering, setRecovering] = useState<AdminDNSOperation | null>(null), [recoveryConfirmation, setRecoveryConfirmation] = useState('');
  const [pending, setPending] = useState<Pending | null>(null);
  const lifetime = useRef<AbortController | null>(null), writeBusy = useRef(false), readBusy = useRef(false);
  const locked = !!pending && !['succeeded', 'failed'].includes(pending.phase);
  const catalogBusy = !!catalog && dnsCatalogBusy(catalog.data, history);
  const writeAllowed = manage && ready && !loading && !reading && !locked && !catalogBusy;

  async function sessionCheck(signal: AbortSignal, writing = false) {
    const session = await dnsRead(s => api.getSession(s), signal);
    if (session.role !== 'admin' || session.hosting || !hasScope(session.scopes, 'dns.read') ||
        (writing && (session.csrf_token !== csrfToken || !hasScope(session.scopes, 'dns.manage')))) throw new ApiError(403, 'forbidden', 'global_dns_admin_required', '');
  }
  async function readHistory(signal: AbortSignal) {
    const result: unknown = await dnsRead(s => dns.getAdminDNSOperations(25, s), signal);
    if (!validAdminDNSOperationsResponse(result)) throw new Error('invalid_response');
    return result.data;
  }
  async function readCatalog(signal: AbortSignal) {
    const result: unknown = await dnsRead(s => dns.getAdminDNSZones(s), signal);
    if (!validAdminDNSZonesResponse(result)) throw new Error('invalid_response');
    return result;
  }
  function readFailure(e: unknown) {
    setReady(false); setCatalog(null); setHistory([]); setError(errorMessage(e));
    if (e instanceof ApiError && [401, 403].includes(e.status)) { setEditor(null); setDeleting(null); setRecovering(null); }
  }
  async function refresh(signal: AbortSignal) {
    setReady(false); setCatalog(null); setHistory([]); setLoading(true); setError('');
    try {
      await sessionCheck(signal);
      const [zones, operations] = await Promise.all([readCatalog(signal), readHistory(signal)]);
      if (!signal.aborted) { setCatalog(zones); setHistory(operations); setReady(true); }
    } catch (e) { if (!signal.aborted) readFailure(e); throw e; }
    finally { if (!signal.aborted) setLoading(false); }
  }
  useEffect(() => {
    const controller = new AbortController(); lifetime.current = controller;
    if (canRead) void refresh(controller.signal).catch(() => {});
    return () => { controller.abort(); lifetime.current = null; };
    // Credential changes remount the entire session and discard old requests.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  async function openZone(name: string, deletion = false) {
    const controller = lifetime.current;
    if (!controller || controller.signal.aborted || readBusy.current || writeBusy.current || locked) return;
    readBusy.current = true; setReading(true); setError('');
    try {
      await sessionCheck(controller.signal);
      const value: unknown = await dnsRead(s => dns.getAdminDNSZone(name, s), controller.signal);
      if (!validAdminDNSZone(value, name)) throw new Error('invalid_response');
      if (controller.signal.aborted) return;
      if (deletion) { setDeleting(value); setConfirmation(''); setEditor(null); }
      else { setEditor({ mode: 'update', zone: value }); setDeleting(null); }
    } catch (e) { if (!controller.signal.aborted) { setError(errorMessage(e)); if (e instanceof ApiError && [401, 403].includes(e.status)) readFailure(e); } }
    finally { readBusy.current = false; if (!controller.signal.aborted) setReading(false); }
  }

  async function observe(initial: Pending) {
    const controller = lifetime.current;
    if (!initial.id || !controller || controller.signal.aborted || readBusy.current) return;
    const signal = controller.signal;
    readBusy.current = true; setReading(true);
    let terminal: AdminDNSOperation | undefined;
    try {
      await sessionCheck(signal);
      terminal = await pollDNSOperation(s => dns.getAdminDNSOperation(initial.id!, s), { id: initial.id, zone: initial.name, action: initial.action }, signal,
        op => { if (!signal.aborted) setPending({ ...initial, phase: 'polling', op }); });
      if (signal.aborted) return;
      if (terminal.status === 'succeeded') {
        setReady(false); setCatalog(null); setHistory([]);
        const result = await readDNSCompletion((name, s) => dns.getAdminDNSZone(name, s), s => dns.getAdminDNSZones(s),
          { name: initial.name, action: initial.action, version: initial.version }, signal);
        const operations = await readHistory(signal);
        if (signal.aborted) return;
        setCatalog(result.catalog); setHistory(operations); setReady(true);
        setEditor(result.zone ? { mode: 'update', zone: result.zone } : null);
      } else {
        setEditor(null);
        await refresh(signal);
      }
      if (!signal.aborted) setPending({ ...initial, op: terminal, phase: terminal.status as 'succeeded' | 'failed' | 'uncertain' });
    } catch (e) {
      if (!signal.aborted) {
        if (e instanceof ApiError && [401, 403].includes(e.status)) readFailure(e);
        setPending({ ...initial, op: terminal, phase: terminal ? 'readback-error' : 'read-error', message: errorMessage(e) });
      }
    } finally { readBusy.current = false; if (!signal.aborted) setReading(false); }
  }

  async function send(request: AdminDNSMutation, replay = false) {
    const controller = lifetime.current;
    if (!manage || !controller || controller.signal.aborted || writeBusy.current || readBusy.current || !ready ||
        (!replay && request.kind !== 'recover' && (locked || catalogBusy))) return;
    const signal = controller.signal;
    let frozen: AdminDNSMutation;
    try { frozen = replay ? request : freezeDNSMutation(request); }
    catch { setError('Yêu cầu chưa hợp lệ. Đọc lại zone và kiểm tra bản nháp trước khi gửi.'); return; }
    const action = frozen.kind === 'delete' ? 'delete' : frozen.kind === 'recover' ? frozen.action : 'upsert';
    const initial: Pending = { request: frozen, name: frozen.name, action,
      version: frozen.kind === 'recover' ? frozen.version : undefined, phase: 'sending' };
    writeBusy.current = true; setPending(initial); setError('');
    let sent = false;
    try {
      await sessionCheck(signal, true);
      if (!replay) {
        if (frozen.kind === 'update' || frozen.kind === 'delete') {
          const latest: unknown = await dnsRead(s => dns.getAdminDNSZone(frozen.name, s), signal);
          if (!validAdminDNSZone(latest, frozen.name) || latest.version !== frozen.input.expected_version) throw new ApiError(409, 'version_conflict', '', '');
        }
        if (frozen.kind !== 'recover') {
          const [zones, operations] = await Promise.all([readCatalog(signal), readHistory(signal)]);
          if (dnsCatalogBusy(zones.data, operations)) throw new ApiError(409, 'dns_busy', '', '');
        } else {
          const op: unknown = await dnsRead(s => dns.getAdminDNSOperation(frozen.id, s), signal);
          if (!validAdminDNSOperation(op, { id: frozen.id, zone: frozen.name, action: frozen.action }) || op.status !== 'uncertain') throw new ApiError(409, 'recovery_conflict', '', '');
        }
      }
      if (signal.aborted) return;
      sent = true;
      const accepted: unknown = await executeDNSMutation(dns, csrfToken, frozen, signal);
      if (frozen.kind === 'recover') {
        if (!validAdminDNSRecoveryAccepted(accepted, frozen.name, frozen.id)) throw new Error('invalid_response');
      } else if (!validAdminDNSAccepted(accepted, frozen.name)) throw new Error('invalid_response');
      if (!validAdminDNSRecoveryAccepted(accepted, frozen.name) || signal.aborted) return;
      const next: Pending = { ...initial, id: accepted.operation_id, version: validAdminDNSAccepted(accepted) ? accepted.version : initial.version, phase: 'polling' };
      setEditor(null); setDeleting(null); setRecovering(null); setConfirmation(''); setRecoveryConfirmation(''); setPending(next);
      await observe(next);
    } catch (e) {
      if (signal.aborted) return;
      const rejected = e instanceof ApiError && [400, 401, 403, 404, 409, 422, 429].includes(e.status);
      if (!sent || rejected) {
        setPending(null); setError(errorMessage(e));
        if (e instanceof ApiError && [401, 403].includes(e.status)) readFailure(e);
        else if (e instanceof ApiError && e.status === 409) { setEditor(null); setDeleting(null); await refresh(signal).catch(() => {}); setError(errorMessage(e)); }
      } else setPending({ ...initial, phase: 'ambiguous', message: 'Yêu cầu và khóa gửi đã được giữ nguyên. Nút kiểm tra lại chỉ phát lại đúng yêu cầu này để lấy mã tác vụ; không tạo thay đổi mới.' });
    } finally { writeBusy.current = false; }
  }

  function save(input: AdminDNSZoneInput) {
    if (!editor || !writeAllowed || dnsZoneInputError(input)) return;
    const key = newIdempotencyKey();
    void send(editor.mode === 'create' ? { kind: 'create', name: input.name, key, input } :
      { kind: 'update', name: editor.zone.zone.name, key, input: { ...input, expected_version: editor.zone.version } });
  }
  const rows = catalog?.data.filter(z => z.zone.name.includes(query.trim().toLowerCase())) ?? [];
  return <div className="admin-dns">
    <div className="page-header"><div><h1>DNS Zone Manager</h1><p className="page-sub">Quản lý zone authoritative BIND9 trên máy chủ.</p>
      <p className="section-desc">Đây là catalog DNS được quản lý riêng, không tự tạo website hay xác nhận quyền sở hữu tên miền. Hỗ trợ A, AAAA, CNAME, MX, NS, TXT, SRV và CAA. DNSSEC, cụm DNS và các loại bản ghi khác chưa được hỗ trợ.</p></div>
      <div className="form-actions"><button className="btn" type="button" disabled={!canRead || loading || reading || locked || !!editor || !!deleting} onClick={() => { const c = lifetime.current; if (c) void refresh(c.signal).catch(() => {}); }}>Đọc lại danh sách</button>
        {manage ? <button className="btn btn-primary" type="button" disabled={!writeAllowed || !!editor || !!deleting || (catalog?.data.length ?? 100) >= 100} onClick={() => { setEditor({ mode: 'create' }); setPending(null); setError(''); }}>Tạo zone</button> : null}</div></div>
    {!canRead ? <p role="alert">Cần quyền dns.read toàn máy chủ để xem zone DNS.</p> : null}
    {canRead && !manage ? <p>Chỉ đọc. Cần quyền dns.manage và phiên hợp lệ để thay đổi DNS.</p> : null}
    {loading || reading ? <p role="status">Đang đọc dữ liệu DNS…</p> : null}
    {error ? <p role="alert">{error}</p> : null}
    {catalogBusy && !locked ? <p role="status">Có tác vụ DNS đang chờ hoặc chưa xác định kết quả. Các thay đổi mới bị khóa; hãy theo dõi hoặc khôi phục trong nhật ký.</p> : null}
    {catalog && ready ? <>
      <label className="admin-dns-search">Tìm zone<input className="input" type="search" value={query} onChange={e => setQuery(e.target.value)} /></label>
      <p>{rows.length} / {catalog.data.length} zone · Giới hạn {catalog.max_zones} zone, {catalog.max_records} bản ghi mỗi zone.</p>
      {rows.length ? <div className="admin-dns-table-wrap"><table className="data-table admin-dns-table"><caption className="sr-only">Zone DNS được quản lý</caption>
        <thead><tr><th scope="col">Zone</th><th scope="col">Trạng thái</th><th scope="col">Primary NS / Serial</th><th scope="col">Thao tác</th></tr></thead>
        <tbody>{rows.map(z => <tr key={z.zone.name}><td data-label="Zone">{z.zone.name}<small>{z.zone.records.length} bản ghi</small></td><td data-label="Trạng thái">{DNS_ZONE_LABELS[z.status]}{z.version !== z.applied_version ? <small>Nội dung mục tiêu chưa trùng bản đã áp dụng.</small> : null}</td>
          <td data-label="Primary NS / Serial">{z.zone.primary_ns}<small>{z.zone.serial}</small></td><td data-label="Thao tác"><div className="form-actions">
            <button className="btn btn-sm" type="button" disabled={reading || locked || !!editor || !!deleting} onClick={() => void openZone(z.zone.name)}>Mở zone</button>
            {manage ? <button className="btn btn-sm" type="button" disabled={!writeAllowed || !!editor || !!deleting} onClick={() => void openZone(z.zone.name, true)}>Xóa zone</button> : null}</div></td></tr>)}</tbody></table></div> : <p>{catalog.data.length ? 'Không có zone phù hợp bộ lọc.' : 'Chưa có zone DNS được quản lý.'}</p>}
    </> : null}
    {editor ? <DNSZoneForm key={editor.mode === 'create' ? 'new' : editor.zone.version} initial={editor.mode === 'update' ? editor.zone : undefined}
      disabled={!writeAllowed} onSave={save} onCancel={() => { if (!locked) setEditor(null); }} locked={locked} /> : null}
    {deleting ? <section className="card admin-dns-panel" aria-labelledby="dns-delete-title"><h2 id="dns-delete-title">Xóa toàn bộ zone {deleting.zone.name}</h2>
      <p>Xóa toàn bộ {deleting.zone.records.length} bản ghi khỏi catalog được quản lý và cấu hình BIND9. Nhập đúng tên zone để xác nhận.</p>
      <form onSubmit={e => { e.preventDefault(); if (writeAllowed && confirmation === deleting.zone.name) void send({ kind: 'delete', name: deleting.zone.name, key: newIdempotencyKey(), input: { expected_version: deleting.version, confirmation } }); }}>
        <label>Tên zone xác nhận<input className="input" autoComplete="off" spellCheck={false} value={confirmation} disabled={locked} onChange={e => setConfirmation(e.target.value)} /></label>
        <div className="form-actions"><button className="btn btn-danger" type="submit" disabled={!writeAllowed || confirmation !== deleting.zone.name}>Xóa toàn bộ zone</button><button className="btn" type="button" disabled={locked} onClick={() => setDeleting(null)}>Hủy</button></div></form></section> : null}
    {pending ? <section className="card admin-dns-panel" aria-labelledby="dns-progress-title"><h2 id="dns-progress-title">Kết quả tác vụ DNS</h2><p>{pending.name} · {pending.action === 'delete' ? 'Xóa zone' : 'Áp dụng zone'}</p>
      <p role="status">{phaseLabel(pending)}</p>{pending.message ? <p>{pending.message}</p> : null}
      {pending.id ? <small>Mã tác vụ: {pending.id}</small> : null}
      {pending.op?.error ? <details><summary>Lỗi lưu trong tác vụ</summary><pre>{pending.op.error}</pre></details> : null}
      {pending.phase === 'ambiguous' && pending.request ? <button className="btn" type="button" disabled={reading || loading} onClick={() => void send(pending.request!, true)}>Kiểm tra lại đúng yêu cầu đã gửi</button> : null}
      {['read-error', 'readback-error'].includes(pending.phase) && pending.id ? <button className="btn" type="button" disabled={reading || loading} onClick={() => void observe(pending)}>Đọc lại kết quả và zone</button> : null}
    </section> : null}
    {ready ? <details className="admin-dns-history" key={String(history.some(op => ['queued', 'running', 'uncertain'].includes(op.status)))} open={history.some(op => ['queued', 'running', 'uncertain'].includes(op.status))}><summary id="dns-history-title">Nhật ký tác vụ DNS gần đây ({history.length})</summary><p className="section-desc">Tối đa 25 tác vụ gần nhất. Tiếp nhận yêu cầu chưa có nghĩa là BIND9 đã áp dụng thành công.</p>
      {!history.length ? <p>Chưa có tác vụ DNS.</p> : <ul>{history.map(op => <li key={op.id}><strong>{op.zone_name} · {op.action === 'delete' ? 'Xóa zone' : 'Áp dụng zone'}</strong><span>{DNS_OPERATION_LABELS[op.status]} · {formatDateTime(op.updated_at)}</span>
        <small>{op.id}</small>{op.error ? <details><summary>Lỗi tác vụ</summary><pre>{op.error}</pre></details> : null}
        {['queued', 'running'].includes(op.status) ? <button className="btn btn-sm" type="button" disabled={reading || writeBusy.current || locked && pending?.id !== op.id} onClick={() => { setEditor(null); const next: Pending = { id: op.id, name: op.zone_name, action: op.action, version: catalog?.data.find(z => z.zone.name === op.zone_name)?.version, phase: 'polling' }; setPending(next); void observe(next); }}>Theo dõi tác vụ</button> : null}
        {op.status === 'uncertain' ? <><p>Chưa xác định trạng thái native; không tạo yêu cầu áp dụng mới.</p>{manage ? <button className="btn btn-sm" type="button" disabled={reading || writeBusy.current || locked && pending?.phase !== 'uncertain'} onClick={() => { setEditor(null); setDeleting(null); setRecovering(op); setRecoveryConfirmation(''); }}>Khôi phục từ nhật ký native</button> : null}</> : null}
      </li>)}</ul>}
    </details> : null}
    {recovering ? <section className="card admin-dns-panel" aria-labelledby="dns-recover-title"><h2 id="dns-recover-title">Khôi phục tác vụ {recovering.zone_name}</h2>
      <p>Yêu cầu khôi phục dùng lại đúng mã tác vụ cũ. Máy chủ đối chiếu nhật ký native và cấu hình BIND9; có thể nạp lại cấu hình đã biết. Đây không phải thao tác tạo mới hoặc bỏ qua tác vụ chưa rõ kết quả.</p>
      <form onSubmit={e => { e.preventDefault(); if (manage && ready && recoveryConfirmation === recovering.zone_name) void send({ kind: 'recover', name: recovering.zone_name, id: recovering.id, action: recovering.action, version: catalog?.data.find(z => z.zone.name === recovering.zone_name)?.version, key: newIdempotencyKey(), input: { confirmation: recoveryConfirmation } }); }}>
        <label>Nhập đúng tên zone<input className="input" autoComplete="off" spellCheck={false} value={recoveryConfirmation} disabled={reading || writeBusy.current} onChange={e => setRecoveryConfirmation(e.target.value)} /></label>
        <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={!manage || !ready || reading || recoveryConfirmation !== recovering.zone_name}>Khôi phục đúng tác vụ cũ</button><button className="btn" type="button" disabled={writeBusy.current} onClick={() => setRecovering(null)}>Hủy</button></div></form>
    </section> : null}
  </div>;
}

export interface DNSZoneFormProps { initial?: AdminDNSManagedZone; disabled: boolean; locked?: boolean; onSave: (input: AdminDNSZoneInput) => void; onCancel: () => void }
export function DNSZoneForm({ initial, disabled, locked = false, onSave, onCancel }: DNSZoneFormProps) {
  const [input, setInput] = useState<AdminDNSZoneInput>(() => initial ? JSON.parse(JSON.stringify({ name: initial.zone.name, primary_ns: initial.zone.primary_ns, hostmaster: initial.zone.hostmaster, records: initial.zone.records })) : newDNSZoneInput());
  const [removing, setRemoving] = useState<number | null>(null);
  const payload = initial ? { ...input, expected_version: initial.version } : input;
  const validation = dnsZoneInputError(input) || dnsRequestError(payload);
  function updateRecord(index: number, patch: Partial<AdminDNSZoneInput['records'][number]>) { setInput(v => ({ ...v, records: v.records.map((r, i) => i === index ? { ...r, ...patch } : r) })); }
  return <section className="card admin-dns-panel" aria-labelledby="dns-zone-title"><h2 id="dns-zone-title">{initial ? `Zone ${initial.zone.name}` : 'Tạo zone DNS mới'}</h2>
    {initial ? <p>{DNS_ZONE_LABELS[initial.status]} · Serial {initial.zone.serial}. Bảng dưới hiển thị nội dung mục tiêu được lưu; trạng thái áp dụng được đối chiếu sau tác vụ.</p> : <p>Nhập tên zone và cấu hình SOA, sau đó thêm bản ghi NS tại gốc và các bản ghi cần thiết.</p>}
    <form onSubmit={(e: FormEvent) => { e.preventDefault(); if (!disabled && removing === null && !validation) onSave(input); }}>
      <fieldset disabled={disabled}><legend>Thông tin zone và SOA</legend><div className="admin-dns-fields">
        <label>Tên zone<input className="input" value={input.name} readOnly={!!initial} spellCheck={false} autoComplete="off" maxLength={253} onChange={e => setInput(v => ({ ...v, name: e.target.value }))} placeholder="example.com" /></label>
        <label>Primary NS<input className="input" value={input.primary_ns} spellCheck={false} autoComplete="off" maxLength={254} onChange={e => setInput(v => ({ ...v, primary_ns: e.target.value }))} placeholder="ns1.example.com." /></label>
        <label>Hostmaster (dạng DNS)<input className="input" value={input.hostmaster} spellCheck={false} autoComplete="off" maxLength={254} onChange={e => setInput(v => ({ ...v, hostmaster: e.target.value }))} placeholder="hostmaster.example.com." /></label>
      </div><p className="section-desc">SOA do máy chủ tạo: TTL {DNS_SOA.ttl}, refresh {DNS_SOA.refresh}, retry {DNS_SOA.retry}, expire {DNS_SOA.expire}, minimum {DNS_SOA.minimum} giây. Serial tăng tự động; không nhập SOA thô.</p></fieldset>
      <fieldset disabled={disabled || removing !== null}><legend>Bản ghi DNS ({input.records.length} / 256)</legend><p className="section-desc">Tên dùng @ cho gốc, tên tương đối hoặc tên đầy đủ có dấu chấm cuối. Đích NS/MX/CNAME/SRV phải là tên đầy đủ; SRV cho phép dấu chấm khi dịch vụ không khả dụng. CAA dùng tag issue/issuewild/iodef hoặc tag mở rộng, nhập giá trị nguyên bản. TXT nhập văn bản nguyên bản, không thêm dấu ngoặc kép. TTL từ 0 đến 604800 giây; yêu cầu gửi tối đa 64 KiB và tệp zone sau kết xuất tối đa 64 KiB.</p>
        <div className="form-actions"><button className="btn" type="button" disabled={input.records.length >= 256} onClick={() => setInput(v => ({ ...v, records: [...v.records, newDNSRecord()] }))}>Thêm bản ghi</button>
          <button className="btn" type="button" disabled={!input.primary_ns || input.records.length >= 256} onClick={() => setInput(v => ({ ...v, records: [...v.records, { name: '@', type: 'NS', ttl: 300, value: v.primary_ns }] }))}>Thêm NS gốc từ Primary NS</button></div>
        {input.records.length ? <div className="admin-dns-table-wrap"><table className="data-table admin-dns-table admin-dns-records"><caption className="sr-only">Chỉnh sửa các bản ghi trong toàn bộ zone</caption>
          <thead><tr><th scope="col">Tên</th><th scope="col">Loại</th><th scope="col">TTL (giây)</th><th scope="col">Giá trị</th><th scope="col">Thuộc tính</th><th scope="col">Thao tác</th></tr></thead>
          <tbody>{input.records.map((record, i) => <tr key={i}>
            <td data-label="Tên"><input className="input" aria-label={`Tên bản ghi ${i + 1}`} value={record.name} spellCheck={false} onChange={e => updateRecord(i, { name: e.target.value })} /></td>
            <td data-label="Loại"><select className="input" aria-label={`Loại bản ghi ${i + 1}`} value={record.type} onChange={e => updateRecord(i, { type: e.target.value as AdminDNSRecordType, priority: ['MX', 'SRV'].includes(e.target.value) ? 0 : undefined, weight: e.target.value === 'SRV' ? 0 : undefined, port: e.target.value === 'SRV' ? 0 : undefined, flags: e.target.value === 'CAA' ? 0 : undefined, tag: e.target.value === 'CAA' ? 'issue' : undefined })}>{DNS_RECORD_TYPES.map(type => <option key={type}>{type}</option>)}</select></td>
            <td data-label="TTL (giây)"><input className="input" type="number" min={0} max={604800} step={1} aria-label={`TTL bản ghi ${i + 1}`} value={Number.isFinite(record.ttl) ? record.ttl : ''} onChange={e => updateRecord(i, { ttl: e.target.value === '' ? NaN : Number(e.target.value) })} /></td>
            <td data-label="Giá trị"><textarea className="input" rows={2} aria-label={`Giá trị bản ghi ${i + 1}`} value={record.value} spellCheck={false} onChange={e => updateRecord(i, { value: e.target.value })} /></td>
            <td data-label="Thuộc tính"><div className="admin-dns-record-options">{record.type === 'MX' || record.type === 'SRV' ? <label>Priority<input className="input" type="number" min={0} max={65535} step={1} aria-label={`Độ ưu tiên ${record.type} bản ghi ${i + 1}`} value={Number.isFinite(record.priority) ? record.priority : ''} onChange={e => updateRecord(i, { priority: e.target.value === '' ? NaN : Number(e.target.value) })} /></label> : null}
              {record.type === 'SRV' ? <><label>Weight<input className="input" type="number" min={0} max={65535} step={1} aria-label={`Weight SRV bản ghi ${i + 1}`} value={Number.isFinite(record.weight) ? record.weight : ''} onChange={e => updateRecord(i, { weight: e.target.value === '' ? NaN : Number(e.target.value) })} /></label><label>Port<input className="input" type="number" min={0} max={65535} step={1} aria-label={`Port SRV bản ghi ${i + 1}`} value={Number.isFinite(record.port) ? record.port : ''} onChange={e => updateRecord(i, { port: e.target.value === '' ? NaN : Number(e.target.value) })} /></label></> : null}
              {record.type === 'CAA' ? <><label>Flags<input className="input" type="number" min={0} max={255} step={1} aria-label={`Flags CAA bản ghi ${i + 1}`} value={Number.isFinite(record.flags) ? record.flags : ''} onChange={e => updateRecord(i, { flags: e.target.value === '' ? NaN : Number(e.target.value) })} /></label><label>Tag<input className="input" list="dns-caa-tags" maxLength={15} spellCheck={false} aria-label={`Tag CAA bản ghi ${i + 1}`} value={record.tag ?? ''} onChange={e => updateRecord(i, { tag: e.target.value })} /></label></> : null}
              {!['MX', 'SRV', 'CAA'].includes(record.type) ? '—' : null}</div></td>
            <td data-label="Thao tác"><button className="btn btn-sm" type="button" aria-label={`Gỡ bản ghi ${i + 1} khỏi bản nháp`} onClick={() => setRemoving(i)}>Gỡ khỏi bản nháp</button></td>
          </tr>)}</tbody></table></div> : <p>Chưa có bản ghi trong bản nháp.</p>}
        <datalist id="dns-caa-tags"><option value="issue" /><option value="issuewild" /><option value="iodef" /></datalist>
      </fieldset>
      {removing !== null && input.records[removing] ? <div className="admin-dns-record-confirm" role="alertdialog" aria-labelledby="dns-record-remove-title" aria-describedby="dns-record-remove-description"><h3 id="dns-record-remove-title">Xác nhận gỡ bản ghi</h3><p><strong>{input.records[removing].name}</strong> · {input.records[removing].type} · {input.records[removing].value}</p><p id="dns-record-remove-description">Bản ghi chỉ bị gỡ khỏi bản nháp. Thay đổi có hiệu lực sau khi bạn lưu toàn bộ zone và máy chủ xác nhận áp dụng.</p><div className="form-actions"><button className="btn" type="button" disabled={disabled} onClick={() => { setInput(v => ({ ...v, records: v.records.filter((_, n) => n !== removing) })); setRemoving(null); }}>Xác nhận gỡ khỏi bản nháp</button><button className="btn" type="button" autoFocus onClick={() => setRemoving(null)}>Giữ bản ghi</button></div></div> : null}
      {!disabled && validation ? <p role="status" id="dns-validation">{validation}</p> : null}
      <p className="section-desc">Kích thước yêu cầu: {dnsPayloadBytes(payload).toLocaleString('vi-VN')} / {DNS_MAX_REQUEST_BYTES.toLocaleString('vi-VN')} byte, đã tính thông tin phiên bản khi cập nhật.</p>
      <p className="section-desc">Lưu gửi toàn bộ zone, bao gồm các bản ghi đã sửa hoặc gỡ. Hãy kiểm tra nội dung trước khi gửi.</p>
      <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={disabled || removing !== null || !!validation} aria-describedby={!disabled && validation ? 'dns-validation' : undefined}>{initial ? 'Lưu toàn bộ zone' : 'Tạo và áp dụng zone'}</button>
        <button className="btn" type="button" disabled={locked} onClick={onCancel}>{disabled ? 'Đóng' : 'Hủy bản nháp'}</button></div>
    </form>
    {initial ? <details><summary>Thông tin phiên bản</summary><dl><dt>Phiên bản mục tiêu</dt><dd>{initial.version}</dd><dt>Phiên bản đã áp dụng</dt><dd>{initial.applied_version || 'Chưa có'}</dd><dt>Cập nhật lúc (UTC+7)</dt><dd>{formatDateTime(initial.updated_at)}</dd></dl></details> : null}
  </section>;
}
