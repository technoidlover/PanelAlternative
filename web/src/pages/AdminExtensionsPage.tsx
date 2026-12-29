import { useEffect, useRef, useState } from 'react';
import { api, newIdempotencyKey } from '../api/client';
import type { AdminExtension, AdminExtensionsResponse } from '../api/adminExtensionTypes';
import { extensionAccess, extensionError, extensionManifestError, extensionManifestForm, extensionMutationConfirmed, freezeExtensionRequest, validAdminExtensions, validExtensionMutationResponse } from '../utils/adminExtensions';
import type { ExtensionPending } from '../utils/adminExtensions';
import './AdminExtensionsPage.css';

interface Props { csrfToken: string; scopes: string[] }
type Editor = { kind: 'install' } | { kind: 'update'; plugin: AdminExtension } | { kind: 'delete'; plugin: AdminExtension };

export function AdminExtensionsPage({ csrfToken, scopes }: Props) {
  const canRead = extensionAccess(scopes);
  const canManage = extensionAccess(scopes, true);
  const scopeKey = [...scopes].sort().join(',');
  const [registry, setRegistry] = useState<AdminExtensionsResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState('');
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [verifiedManage, setVerifiedManage] = useState(false);
  const [reload, setReload] = useState(0);
  const [editor, setEditor] = useState<Editor | null>(null);
  const [manifest, setManifest] = useState(extensionManifestForm);
  const [confirmation, setConfirmation] = useState('');
  const [busy, setBusy] = useState(false);
  const [frozen, setFrozen] = useState(false);
  const [stale, setStale] = useState(false);
  const pending = useRef<ExtensionPending | null>(null);
  const busyRef = useRef(false);
  const generation = useRef(0);
  const mutationController = useRef<AbortController | null>(null);

  async function checkSession(signal: AbortSignal, mutate: boolean) {
    const session = await api.getSession(signal);
    if (session.role !== 'admin' || session.hosting || !Array.isArray(session.scopes) || !extensionAccess(session.scopes, mutate) || (csrfToken && session.csrf_token !== csrfToken) || (mutate && !csrfToken)) {
      throw new Error('Cần phiên quản trị viên toàn cục với plugins.read và, khi thay đổi, plugins.manage. Phiên đăng nhập phải khớp.');
    }
    return session;
  }

  useEffect(() => {
    const epoch = ++generation.current;
    const controller = new AbortController();
    setRegistry(null); setLoading(canRead); setLoadError(''); setError(''); setNotice(''); setEditor(null); setManifest(extensionManifestForm()); setConfirmation(''); setBusy(false); setFrozen(false); setStale(false); setVerifiedManage(false);
    pending.current = null; busyRef.current = false;
    const current = () => !controller.signal.aborted && generation.current === epoch;
    if (canRead) void (async () => {
      try {
        const session = await checkSession(controller.signal, false);
        if (!current()) return;
        const value: unknown = await api.getAdminExtensions(controller.signal);
        if (!validAdminExtensions(value)) throw new Error('Phản hồi registry không hợp lệ. Không thể xác nhận danh sách extension.');
        if (current()) { setRegistry(value); setVerifiedManage(extensionAccess(session.scopes, true)); }
      } catch (e) { if (current()) setLoadError(extensionError(e)); }
      finally { if (current()) setLoading(false); }
    })();
    return () => { generation.current++; controller.abort(); mutationController.current?.abort(); };
  }, [csrfToken, scopeKey, canRead, reload]);

  function open(value: Editor) {
    if (busyRef.current || pending.current) return;
    setEditor(value); setManifest(extensionManifestForm()); setConfirmation(''); setError(''); setNotice(''); setStale(false);
  }
  function prepare(): ExtensionPending | null {
    if (!editor || !registry) return null;
    const id = editor.kind === 'install' ? manifest.id : editor.plugin.manifest.id;
    if (confirmation !== id) { setError('Nhập chính xác ID extension để xác nhận.'); return null; }
    if (editor.kind === 'install') {
      const invalid = extensionManifestError(manifest);
      if (invalid) { setError(invalid); return null; }
      if (registry.data.length >= 20 || registry.data.some(p => p.manifest.id === id)) { setError('Registry tối đa 20 extension; ID phải chưa tồn tại.'); return null; }
      return freezeExtensionRequest({ kind: 'install', key: newIdempotencyKey(), input: { manifest, confirmation } });
    }
    if (editor.kind === 'delete' && editor.plugin.enabled) { setError('Phải tắt extension trước khi xóa.'); return null; }
    const guard = { expected_version: editor.plugin.version, confirmation };
    return freezeExtensionRequest(editor.kind === 'delete'
      ? { kind: 'delete', id, key: newIdempotencyKey(), input: guard }
      : { kind: 'update', id, key: newIdempotencyKey(), input: { ...guard, enabled: !editor.plugin.enabled }, before: editor.plugin });
  }
  async function submit(verifyOnly = false) {
    if (busyRef.current || !canManage || !verifiedManage || !csrfToken || !editor || (stale && !verifyOnly)) return;
    const operation = pending.current ?? prepare();
    if (!operation) return;
    pending.current = operation; busyRef.current = true; setBusy(true); setFrozen(true); setError(''); setNotice('');
    const epoch = generation.current;
    const controller = new AbortController(); mutationController.current = controller;
    const current = () => !controller.signal.aborted && generation.current === epoch;
    try {
      await checkSession(controller.signal, true);
      if (!current()) return;
      if (!verifyOnly) {
        const result: unknown = operation.kind === 'install'
          ? await api.installAdminExtension(csrfToken, operation.input, operation.key, controller.signal)
          : operation.kind === 'update'
            ? await api.updateAdminExtension(csrfToken, operation.id, operation.input, operation.key, controller.signal)
            : await api.deleteAdminExtension(csrfToken, operation.id, operation.input, operation.key, controller.signal);
        if (!current()) return;
        if (!validExtensionMutationResponse(operation, result)) throw new Error('Phản hồi thay đổi không hợp lệ. Yêu cầu được giữ nguyên; kiểm tra trạng thái trước khi tiếp tục.');
      }
      // A mutation response alone is not proof: independently read the registry.
      const value: unknown = await api.getAdminExtensions(controller.signal);
      if (!current()) return;
      if (!validAdminExtensions(value)) throw new Error('Không đọc được registry hợp lệ để xác nhận. Yêu cầu được giữ nguyên.');
      setRegistry(value);
      if (!extensionMutationConfirmed(operation, value)) throw new Error('Dữ liệu đọc lại chưa xác nhận thay đổi. Kiểm tra lại hoặc thử lại cùng yêu cầu.');
      pending.current = null; setFrozen(false); setStale(false); setEditor(null); setManifest(extensionManifestForm()); setConfirmation(''); setNotice('Đã đọc lại registry và xác nhận thay đổi.');
    } catch (e) {
      if (current()) {
        setError(extensionError(e));
        if (e && typeof e === 'object' && 'status' in e && (e.status === 409 || e.status === 412)) setStale(true);
      }
    } finally { if (current()) { busyRef.current = false; setBusy(false); } }
  }
  function close() {
    if (busyRef.current) return;
    const uncertain = !!pending.current;
    pending.current = null; setEditor(null); setFrozen(false); setStale(false); setConfirmation(''); setError('');
    if (uncertain) { setRegistry(null); setLoading(true); setReload(n => n + 1); }
  }
  const writable = canManage && verifiedManage && !!csrfToken;
  const blocked = busy || frozen || !!editor || loading || !registry || !!loadError;
  const targetID = editor?.kind === 'install' ? manifest.id : editor?.plugin.manifest.id ?? '';
  return <div className="admin-extensions">
    <div className="page-header"><div><h1>API Extensions</h1><p className="page-sub">Registry khai báo cho provisioning gateway. Tối đa 20 extension.</p></div><div className="header-actions"><button className="btn btn-primary" disabled={!writable || blocked || (registry?.data.length ?? 20) >= 20} onClick={() => open({ kind: 'install' })}>Cài extension</button><button className="btn" disabled={!canRead || busy || frozen || !!editor || loading} onClick={() => setReload(n => n + 1)}>Làm mới</button></div></div>
    <p>Chỉ khai báo các thao tác API có sẵn. Không chạy mã plugin, URL bên ngoài hoặc mã giao diện; không có billing hay store.</p>
    <p className="banner">API key gọi gateway cũng phải có quyền tương ứng cho từng thao tác. Manifest không cấp thêm quyền. Gateway chỉ dùng API key; trang này không thực thi thao tác gateway trong trình duyệt.</p>
    {!canRead ? <p role="status">Cần quyền plugins.read để xem registry; thay đổi cần thêm plugins.manage và vai trò quản trị viên toàn cục.</p> : <>
      {!canManage || (registry && !verifiedManage) ? <p role="status">Chế độ chỉ đọc. Thay đổi cần cả plugins.read và plugins.manage trong phiên quản trị viên toàn cục.</p> : null}
      {!csrfToken ? <p role="status">Phiên chưa sẵn sàng để lưu thay đổi.</p> : null}
      {notice ? <p className="banner" role="status">{notice}</p> : null}
      {error ? <p className="banner error" role="alert">{error}</p> : null}
      {editor ? <form className="card extension-editor" onSubmit={e => { e.preventDefault(); void submit(); }}>
        <h2>{editor.kind === 'install' ? 'Cài manifest mới' : editor.kind === 'delete' ? `Xóa ${targetID}` : `${editor.plugin.enabled ? 'Tắt' : 'Bật'} ${targetID}`}</h2>
        {editor.kind === 'install' ? <fieldset disabled={busy || frozen} className="extension-fields">
          <label>ID<input className="input" value={manifest.id} autoComplete="off" onChange={e => setManifest({ ...manifest, id: e.target.value })} /><small>3–32 ký tự; bắt đầu bằng chữ thường, tiếp theo là chữ thường, số hoặc dấu gạch nối.</small></label>
          <label>Tên (tối đa 100 byte)<input className="input" value={manifest.name} onChange={e => setManifest({ ...manifest, name: e.target.value })} /></label>
          <label>Phiên bản manifest (x.y.z)<input className="input" value={manifest.version} onChange={e => setManifest({ ...manifest, version: e.target.value })} /></label>
          <label>Mô tả (tối đa 512 byte)<input className="input" value={manifest.description} onChange={e => setManifest({ ...manifest, description: e.target.value })} /></label>
          <fieldset><legend>Thao tác được phép</legend><div className="extension-operations">{registry?.operations.map(operation => <label key={operation.id}><input type="checkbox" checked={manifest.operations.includes(operation.id)} onChange={e => setManifest({ ...manifest, operations: e.target.checked ? [...manifest.operations, operation.id] : manifest.operations.filter(id => id !== operation.id) })} /><span><code>{operation.id}</code><small>Quyền: {operation.scope}</small><span className="extension-badge">{operation.mutating ? 'Thay đổi dữ liệu' : 'Chỉ đọc'}</span></span></label>)}</div></fieldset>
          <p>Extension mới luôn được cài ở trạng thái tắt. Bật extension là một thao tác xác nhận riêng.</p>
        </fieldset> : <><p>{editor.kind === 'delete' ? 'Extension phải đang tắt trước khi xóa.' : 'Thay đổi trạng thái quyền truy cập qua gateway.'}</p><p>Phiên bản CAS: <code>{editor.plugin.version}</code></p></>}
        <label className="extension-confirm">Nhập chính xác ID để xác nhận: <code>{targetID || '(ID mới)'}</code><input className="input" aria-label="Xác nhận ID extension" autoComplete="off" value={confirmation} disabled={busy || frozen} onChange={e => setConfirmation(e.target.value)} /></label>
        {frozen ? <p role="status">Đã cố định payload và khóa idempotency. Yêu cầu thử lại giữ nguyên; chỉ hoàn tất sau khi đọc lại registry xác nhận.</p> : null}
        <div className="form-actions"><button className="btn btn-primary" disabled={busy || !writable || stale || (!frozen && (!targetID || confirmation !== targetID))}>{busy ? 'Đang xác nhận…' : frozen ? 'Thử lại cùng yêu cầu' : 'Xác nhận'}</button>{frozen ? <button className="btn" type="button" disabled={busy} onClick={() => void submit(true)}>Kiểm tra lại trạng thái</button> : null}<button className="btn" type="button" disabled={busy} onClick={close}>{frozen ? 'Đóng và tải lại' : 'Đóng'}</button></div>
      </form> : null}
      <section className="card extension-section" aria-label="Registry extension">
        {loading ? <p role="status">Đang tải registry…</p> : loadError ? <p className="banner error" role="alert">{loadError}</p> : !registry ? null : !registry.data.length ? <p>Chưa có extension được cài.</p> : <ul className="extension-list">{registry.data.map(plugin => <li key={plugin.manifest.id}><h2>{plugin.manifest.name} <small>{plugin.manifest.id} · v{plugin.manifest.version}</small></h2><p>{plugin.manifest.description}</p><p>Trạng thái: <strong>{plugin.enabled ? 'Đang bật' : 'Đang tắt'}</strong></p><p>Thao tác: {plugin.manifest.operations.join(', ')}</p><p>CAS: <code>{plugin.version}</code></p><p>Tạo: <time dateTime={plugin.created_at}>{plugin.created_at}</time> · Cập nhật: <time dateTime={plugin.updated_at}>{plugin.updated_at}</time></p><div className="form-actions"><button className="btn" disabled={!writable || blocked} onClick={() => open({ kind: 'update', plugin })}>{plugin.enabled ? 'Tắt' : 'Bật'} {plugin.manifest.id}</button><button className="btn" disabled={!writable || blocked || plugin.enabled} onClick={() => open({ kind: 'delete', plugin })}>Xóa {plugin.manifest.id}</button></div>{plugin.enabled ? <small>Tắt extension trước khi xóa.</small> : null}</li>)}</ul>}
      </section>
      {registry ? <section className="card extension-section" aria-labelledby="extension-gateway-title"><h2 id="extension-gateway-title">Tài liệu provisioning gateway</h2><p>Đường dẫn: <code>/api/v1/extensions/{'{plugin_id}'}/gateway/{'{operation}'}</code>. Chỉ extension đang bật và thao tác được khai báo trong manifest mới có thể được gọi.</p><p>Với thao tác theo tài khoản, truyền <code>account_id</code> bằng query parameter; với <code>get_job</code>, truyền <code>job_id</code> bằng query parameter. Request body theo schema của API chuẩn hiện có bên dưới. API key vẫn phải sở hữu quyền tương ứng.</p><div className="extension-table-wrap"><table className="data-table"><caption>10 thao tác gateway được hỗ trợ</caption><thead><tr><th scope="col">Thao tác</th><th scope="col">API chuẩn</th><th scope="col">Quyền bắt buộc</th><th scope="col">Tác động</th></tr></thead><tbody>{registry.operations.map(o => <tr key={o.id}><th scope="row">{o.id}</th><td><code>{o.method} {o.path}</code></td><td><code>{o.scope}</code></td><td>{o.mutating ? 'Thay đổi dữ liệu' : 'Chỉ đọc'}</td></tr>)}</tbody></table></div></section> : null}
    </>}
  </div>;
}
