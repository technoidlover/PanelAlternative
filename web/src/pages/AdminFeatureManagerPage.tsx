import { useEffect, useRef, useState } from 'react';
import { api, hasScope, newIdempotencyKey } from '../api/client';
import { ADMIN_FEATURE_KEYS } from '../api/adminFeatureTypes';
import type { AdminFeatureBinding, AdminFeatureBindingsResponse, AdminFeatureList, AdminFeatureListsResponse, CreateAdminFeatureListInput, DeleteAdminFeatureListInput, SetAdminFeatureBindingInput, UpdateAdminFeatureListInput } from '../api/adminFeatureTypes';
import { FEATURE_LABELS, featureError, featureListForm, featureNameError, validAdminFeatureBindings, validAdminFeatureLists } from '../utils/adminFeatures';
import './AdminFeatureManagerPage.css';

interface Props { csrfToken: string; scopes: string[]; onChanged?: () => void }
type Editor = { kind: 'create' } | { kind: 'edit'; list: AdminFeatureList } | { kind: 'delete'; list: AdminFeatureList } | { kind: 'bind'; binding: AdminFeatureBinding };
type Pending = { key: string; sent: boolean } & (
  { kind: 'create'; input: CreateAdminFeatureListInput; existingIDs: string[] } |
  { kind: 'edit'; id: string; input: UpdateAdminFeatureListInput } |
  { kind: 'delete'; id: string; input: DeleteAdminFeatureListInput } |
  { kind: 'bind'; input: SetAdminFeatureBindingInput }
);

export function AdminFeatureFields({ value, disabled, onChange }: { value: CreateAdminFeatureListInput; disabled: boolean; onChange: (value: CreateAdminFeatureListInput) => void }) {
  return <fieldset className="feature-fields" disabled={disabled}><label>Tên danh sách<input className="input" autoComplete="off" value={value.name} onChange={e => onChange({ ...value, name: e.target.value })} required /></label>
    <fieldset><legend>Tính năng được phép</legend><div className="feature-flags">{ADMIN_FEATURE_KEYS.map(key => <label key={key}><input type="checkbox" checked={value.features[key]} onChange={e => onChange({ ...value, features: { ...value.features, [key]: e.target.checked } })} />{FEATURE_LABELS[key]}</label>)}</div></fieldset>
    <p>Runtime ứng dụng luôn được mở và không thể tắt bằng danh sách tính năng.</p>
  </fieldset>;
}

export function AdminFeatureListTable({ lists, disabled, onEdit, onDelete }: { lists: AdminFeatureList[]; disabled: boolean; onEdit: (list: AdminFeatureList) => void; onDelete: (list: AdminFeatureList) => void }) {
  return <div className="feature-table-wrap"><table className="data-table feature-table"><caption>Danh sách tính năng</caption><thead><tr><th scope="col">Tên danh sách</th><th scope="col">Tính năng được phép</th><th scope="col">Thao tác</th></tr></thead><tbody>{lists.map(list => <tr key={list.id}><th scope="row" data-label="Tên danh sách">{list.name}</th><td data-label="Tính năng được phép">{ADMIN_FEATURE_KEYS.filter(key => list.features[key]).map(key => FEATURE_LABELS[key]).join(', ') || 'Không có tính năng tùy chọn'}<small>Runtime ứng dụng: luôn mở</small></td><td data-label="Thao tác"><div className="form-actions"><button className="btn btn-sm" disabled={disabled} onClick={() => onEdit(list)} aria-label={`Chỉnh sửa ${list.name}`}>Chỉnh sửa</button><button className="btn btn-sm" disabled={disabled} onClick={() => onDelete(list)} aria-label={`Xóa ${list.name}`}>Xóa</button></div></td></tr>)}</tbody></table></div>;
}

function sameFlags(a: CreateAdminFeatureListInput, b: AdminFeatureList) { return a.name === b.name && ADMIN_FEATURE_KEYS.every(key => a.features[key] === b.features[key]); }
export function featureMutationConfirmed(pending: Pending, lists: AdminFeatureListsResponse, bindings: AdminFeatureBindingsResponse | null): boolean {
  if (pending.kind === 'create') return lists.data.some(list => !pending.existingIDs.includes(list.id) && sameFlags(pending.input, list));
  if (pending.kind === 'edit') return lists.data.some(list => list.id === pending.id && sameFlags(pending.input, list));
  if (pending.kind === 'delete') return !lists.data.some(list => list.id === pending.id);
  return !!bindings?.data.some(binding => binding.plan_id === pending.input.plan_id && binding.plan_version === pending.input.plan_version && binding.feature_list_id === pending.input.feature_list_id);
}

export function AdminFeatureManagerPage({ csrfToken, scopes, onChanged }: Props) {
  const canManage = hasScope(scopes, 'features.manage');
  const canBind = canManage && hasScope(scopes, 'plans.manage');
  const scopeKey = scopes.join(',');
  const [lists, setLists] = useState<AdminFeatureListsResponse | null>(null);
  const [bindings, setBindings] = useState<AdminFeatureBindingsResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [bindingLoading, setBindingLoading] = useState(false);
  const [loadError, setLoadError] = useState('');
  const [bindingError, setBindingError] = useState('');
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [reload, setReload] = useState(0);
  const [editor, setEditor] = useState<Editor | null>(null);
  const [form, setForm] = useState(featureListForm);
  const [confirmation, setConfirmation] = useState('');
  const [selectedList, setSelectedList] = useState('');
  const [busy, setBusy] = useState(false);
  const [frozen, setFrozen] = useState(false);
  const pending = useRef<Pending | null>(null);
  const busyRef = useRef(false);
  const generation = useRef(0);
  const mutationController = useRef<AbortController | null>(null);

  useEffect(() => {
    const epoch = ++generation.current;
    const controller = new AbortController();
    setLists(null); setBindings(null); setLoading(canManage); setBindingLoading(canManage); setEditor(null); setError(''); setNotice(''); setLoadError(''); setBindingError(''); setFrozen(false); setBusy(false); pending.current = null; busyRef.current = false; setForm(featureListForm()); setConfirmation(''); setSelectedList('');
    if (canManage) {
      api.getAdminFeatureLists(controller.signal).then((data: unknown) => {
        if (!validAdminFeatureLists(data)) throw new Error('Phản hồi danh sách tính năng không hợp lệ.');
        if (!controller.signal.aborted && generation.current === epoch) setLists(data);
      }).catch((e: unknown) => { if (!controller.signal.aborted && generation.current === epoch) setLoadError(featureError(e)); }).finally(() => { if (!controller.signal.aborted && generation.current === epoch) setLoading(false); });
      api.getAdminFeatureBindings(controller.signal).then((data: unknown) => {
        if (!validAdminFeatureBindings(data)) throw new Error('Phản hồi gán gói không hợp lệ.');
        if (!controller.signal.aborted && generation.current === epoch) setBindings(data);
      }).catch((e: unknown) => { if (!controller.signal.aborted && generation.current === epoch) setBindingError(featureError(e)); }).finally(() => { if (!controller.signal.aborted && generation.current === epoch) setBindingLoading(false); });
    }
    return () => { generation.current++; controller.abort(); mutationController.current?.abort(); };
  }, [canManage, canBind, csrfToken, scopeKey, reload]);

  function open(value: Editor) {
    setEditor(value); setForm(featureListForm(value.kind === 'edit' ? value.list : undefined)); setConfirmation(''); setSelectedList(value.kind === 'bind' ? value.binding.feature_list_id ?? '' : ''); setError(''); setNotice('');
  }
  function prepare(): Pending | null {
    if (!editor || !lists) return null;
    const key = newIdempotencyKey();
    if (editor.kind === 'create' || editor.kind === 'edit') {
      const invalid = featureNameError(form.name); if (invalid) { setError(invalid); return null; }
      const input = { name: form.name, features: { ...form.features } };
      return editor.kind === 'create' ? { kind: 'create', key, sent: false, input, existingIDs: lists.data.map(list => list.id) } : { kind: 'edit', key, sent: false, id: editor.list.id, input: { ...input, expected_version: editor.list.version } };
    }
    if (editor.kind === 'delete') {
      if (confirmation !== editor.list.name) { setError('Nhập chính xác tên danh sách để xác nhận xóa.'); return null; }
      return { kind: 'delete', id: editor.list.id, key, sent: false, input: { expected_version: editor.list.version, confirmation } };
    }
    if (!canBind || !bindings || (selectedList && !lists.data.some(list => list.id === selectedList))) return null;
    return { kind: 'bind', key, sent: false, input: { plan_id: editor.binding.plan_id, plan_version: editor.binding.plan_version, feature_list_id: selectedList || null, expected_revision: bindings.revision } };
  }

  async function submit(verifyOnly = false) {
    if (busyRef.current || !csrfToken || !canManage || !editor || (editor.kind === 'bind' && !canBind)) return;
    const operation = pending.current ?? prepare(); if (!operation) return;
    pending.current = operation; busyRef.current = true; setBusy(true); setFrozen(true); setError(''); setNotice('');
    const epoch = generation.current;
    const controller = new AbortController(); mutationController.current = controller;
    const current = () => !controller.signal.aborted && generation.current === epoch;
    try {
      if (!verifyOnly) {
        operation.sent = true;
        if (operation.kind === 'create') await api.createAdminFeatureList(csrfToken, operation.input, operation.key);
        else if (operation.kind === 'edit') await api.updateAdminFeatureList(csrfToken, operation.id, operation.input, operation.key);
        else if (operation.kind === 'delete') await api.deleteAdminFeatureList(csrfToken, operation.id, operation.input, operation.key);
        else await api.setAdminFeatureBinding(csrfToken, operation.input, operation.key);
      }
      if (!current()) return;
      const listResult: unknown = await api.getAdminFeatureLists(controller.signal);
      if (!validAdminFeatureLists(listResult)) throw new Error('Không đọc được danh sách hợp lệ để xác nhận thay đổi. Thử kiểm tra lại.');
      const bindingResult: unknown = operation.kind === 'bind' ? await api.getAdminFeatureBindings(controller.signal) : bindings;
      if (operation.kind === 'bind' && !validAdminFeatureBindings(bindingResult)) throw new Error('Không đọc được thông tin gán gói hợp lệ. Thử kiểm tra lại.');
      if (!current()) return;
      const checkedBindings = validAdminFeatureBindings(bindingResult) ? bindingResult : null;
      setLists(listResult); setBindings(checkedBindings);
      if (!featureMutationConfirmed(operation, listResult, checkedBindings)) throw new Error('Dữ liệu đọc lại chưa xác nhận thay đổi. Yêu cầu được giữ nguyên; kiểm tra lại hoặc thử lại cùng yêu cầu.');
      pending.current = null; setFrozen(false); setEditor(null); setForm(featureListForm()); setConfirmation(''); setNotice('Đã đọc lại và xác nhận thay đổi.');
      onChanged?.();
    } catch (e) { if (current()) setError(featureError(e)); }
    finally { if (current()) { busyRef.current = false; setBusy(false); } }
  }
  const blocked = busy || frozen || !!editor || loading || !lists || !!loadError || !csrfToken;
  return <div className="admin-features"><div className="page-header"><div><h1>Feature Manager</h1><p className="page-sub">Quản lý danh sách tính năng và gán cho gói hosting. Runtime ứng dụng luôn được mở cho mọi người dùng.</p></div>{canManage ? <div className="header-actions"><button className="btn btn-primary" disabled={blocked} onClick={() => open({ kind: 'create' })}>Tạo danh sách</button><button className="btn" disabled={busy || frozen || !!editor || loading || bindingLoading} onClick={() => setReload(n => n + 1)}>Làm mới</button></div> : null}</div>
    {!canManage ? <p role="status">Bạn cần quyền features.manage để quản lý danh sách tính năng.</p> : <>
      {!csrfToken ? <p className="banner" role="status">Phiên chưa sẵn sàng để lưu thay đổi. Đăng nhập lại nếu tình trạng này tiếp diễn.</p> : null}
      {notice ? <p className="banner" role="status">{notice}</p> : null}{error ? <p className="banner error" role="alert">{error}</p> : null}
      {editor ? <form className="card feature-editor" onSubmit={e => { e.preventDefault(); void submit(); }}><h2>{editor.kind === 'create' ? 'Tạo danh sách tính năng' : editor.kind === 'edit' ? `Chỉnh sửa ${editor.list.name}` : editor.kind === 'delete' ? `Xóa ${editor.list.name}` : `Gán tính năng cho ${editor.binding.plan_name} (gói hiện tại v${editor.binding.plan_version})`}</h2>
        {editor.kind === 'create' || editor.kind === 'edit' ? <AdminFeatureFields value={form} disabled={busy || frozen} onChange={setForm} /> : editor.kind === 'delete' ? <><p>Không thể xóa danh sách đang được gán cho gói. Hãy đổi gán hoặc khôi phục mặc định cho gói trước.</p><label>Nhập chính xác tên danh sách<input className="input" value={confirmation} autoComplete="off" disabled={busy || frozen} onChange={e => setConfirmation(e.target.value)} /></label></> : <><label>Danh sách tính năng<select className="input" disabled={busy || frozen} value={selectedList} onChange={e => setSelectedList(e.target.value)}><option value="">Mặc định — mở tất cả tính năng</option>{lists?.data.map(list => <option key={list.id} value={list.id}>{list.name}</option>)}</select></label><p>Thay đổi áp dụng cho mọi tài khoản dùng tên gói này, kể cả tài khoản giữ phiên bản cũ. Chọn mặc định để bỏ gán danh sách. Runtime ứng dụng luôn được mở.</p></>}
        {frozen ? <p role="status">Bản nháp đã được cố định để thử lại an toàn. Chỉ hoàn tất sau khi dữ liệu đọc lại xác nhận thay đổi.</p> : null}
        <div className="form-actions"><button className="btn btn-primary" disabled={busy || !csrfToken || (!frozen && editor.kind === 'delete' && confirmation !== editor.list.name)}>{busy ? 'Đang xác nhận…' : frozen ? 'Thử lại cùng yêu cầu' : editor.kind === 'delete' ? 'Xác nhận xóa' : 'Lưu thay đổi'}</button>{frozen ? <button className="btn" type="button" disabled={busy} onClick={() => void submit(true)}>Kiểm tra lại trạng thái</button> : null}<button className="btn" type="button" disabled={busy} onClick={() => { pending.current = null; setFrozen(false); setEditor(null); setForm(featureListForm()); setConfirmation(''); setError(''); setNotice(frozen ? 'Đã đóng bản nháp. Làm mới để kiểm tra trạng thái trước khi tạo yêu cầu mới.' : ''); if (frozen) setReload(n => n + 1); }}>Đóng</button></div>
      </form> : null}
      <section className="card feature-section" aria-label="Danh sách tính năng">{loading ? <p role="status">Đang tải danh sách tính năng…</p> : loadError ? <p className="banner error" role="alert">{loadError} <button className="btn" disabled={busy || frozen} onClick={() => setReload(n => n + 1)}>Thử lại</button></p> : lists && !lists.data.length ? <p>Chưa có danh sách tính năng. Tạo danh sách để cấu hình quyền sử dụng cho gói hosting.</p> : lists ? <AdminFeatureListTable lists={lists.data} disabled={blocked} onEdit={list => open({ kind: 'edit', list })} onDelete={list => open({ kind: 'delete', list })} /> : null}</section>
      <section className="card feature-section" aria-labelledby="feature-binding-title"><h2 id="feature-binding-title">Gán danh sách cho gói</h2><p>Gói chưa được gán danh sách sử dụng mặc định với tất cả tính năng được mở. Gán theo tên gói và áp dụng cho mọi tài khoản dùng gói đó, kể cả tài khoản giữ phiên bản gói cũ. Phiên bản đang hiển thị dùng để kiểm tra gói chưa thay đổi khi lưu.</p>{!canBind ? <p role="status">Bạn cần thêm quyền plans.manage để thay đổi gán gói.</p> : null}{bindingLoading ? <p role="status">Đang tải gói hosting…</p> : bindingError ? <p className="banner error" role="alert">{bindingError} <button className="btn" disabled={busy || frozen} onClick={() => setReload(n => n + 1)}>Thử lại</button></p> : bindings && !bindings.data.length ? <p>Chưa có gói hosting để gán danh sách.</p> : bindings ? <ul className="feature-bindings">{bindings.data.map(binding => <li key={`${binding.plan_id}:${binding.plan_version}`}><div><strong>{binding.plan_name} · v{binding.plan_version}</strong><span>{binding.feature_list_id === null ? 'Mặc định — mở tất cả tính năng' : lists?.data.find(list => list.id === binding.feature_list_id)?.name ?? 'Danh sách không có trong dữ liệu hiện tại'}</span></div><button className="btn btn-sm" disabled={blocked || !canBind} onClick={() => open({ kind: 'bind', binding })} aria-label={`Đổi danh sách cho ${binding.plan_name} phiên bản ${binding.plan_version}`}>Đổi danh sách</button></li>)}</ul> : null}</section>
    </>}
  </div>;
}
