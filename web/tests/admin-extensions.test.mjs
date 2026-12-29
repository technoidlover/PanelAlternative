import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const temp = fs.mkdtempSync(fileURLToPath(new URL('../node_modules/.admin-extensions-', import.meta.url)));
const output = path.join(temp, 'page.cjs');
await esbuild.build({
  stdin: { contents: `export * from './src/utils/adminExtensions'; export * from './src/api/adminExtensionTypes'; export * from './src/pages/AdminExtensionsPage'; export {api} from './src/api/client';`, resolveDir: fileURLToPath(new URL('..', import.meta.url)) },
  bundle: true, platform: 'node', format: 'cjs', outfile: output, loader: { '.css': 'empty' },
  plugins: [{ name: 'extension-test-controls', setup(build) {
    build.onResolve({ filter: /^react$/ }, args => args.importer.endsWith('AdminExtensionsPage.tsx') ? { path: 'hooks', namespace: 'extension-test' } : undefined);
    build.onResolve({ filter: /(?:^|\/)api\/client$/ }, () => ({ path: 'client', namespace: 'extension-test' }));
    build.onLoad({ filter: /.*/, namespace: 'extension-test' }, args => ({ contents: args.path === 'hooks'
      ? `export const useState=v=>globalThis.__extensionHooks.state(v); export const useRef=v=>globalThis.__extensionHooks.ref(v); export const useEffect=(f,d)=>globalThis.__extensionHooks.effect(f,d);`
      : `export const api={}; let key=0; export const newIdempotencyKey=()=> 'extension-test-'+(++key);` }));
  } }],
});
const m = await import(pathToFileURL(output).href), { api } = m;
test.after(() => { delete globalThis.__extensionHooks; fs.rmSync(temp, { recursive: true, force: true }); });
const manifest = { id: 'demo-plugin', name: 'Demo', version: '1.0.0', description: 'Declarative provisioning', operations: ['list_accounts'] };
const plugin = { manifest, enabled: false, version: 'a'.repeat(64), created_at: '2026-12-14T12:00:00Z', updated_at: '2026-12-14T12:00:00Z' };
const operations = m.ADMIN_EXTENSION_OPERATION_IDS.map(id => ({ id, method: ['list_accounts', 'list_plans', 'get_account', 'get_job'].includes(id) ? 'GET' : 'POST', path: '/api/v1/accounts', scope: id === 'get_job' ? 'jobs.read' : 'accounts.read', mutating: !['list_accounts', 'list_plans', 'get_account', 'get_job'].includes(id) }));
const registry = (data = []) => ({ data, operations });
const session = { role: 'admin', scopes: ['plugins.read', 'plugins.manage'], csrf_token: 'csrf' };
const nodes = t => !t || typeof t !== 'object' ? [] : Array.isArray(t) ? t.flatMap(nodes) : typeof t.type === 'function' ? nodes(t.type(t.props)) : [t, ...nodes(t.props?.children)];
const text = t => t == null || typeof t === 'boolean' ? '' : typeof t !== 'object' ? String(t) : Array.isArray(t) ? t.map(text).join('') : typeof t.type === 'function' ? text(t.type(t.props)) : text(t.props?.children);
function mount(overrides = {}) {
  const slots = [], effects = []; let index = 0, dirty = true, tree;
  const props = { csrfToken: 'csrf', scopes: ['plugins.read', 'plugins.manage'], ...overrides };
  const hooks = {
    state(initial) { const i = index++; if (!(i in slots)) slots[i] = typeof initial === 'function' ? initial() : initial; return [slots[i], v => { slots[i] = typeof v === 'function' ? v(slots[i]) : v; dirty = true; }]; },
    ref(initial) { const i = index++; if (!(i in slots)) slots[i] = { current: initial }; return slots[i]; },
    effect(fn, deps) { const i = index++, prev = slots[i]; if (!prev || deps.some((d, j) => !Object.is(d, prev.deps[j]))) { slots[i] = { deps, cleanup: prev?.cleanup }; effects.push(() => { slots[i].cleanup?.(); slots[i].cleanup = fn(); }); } },
  };
  const render = () => { globalThis.__extensionHooks = hooks; let limit = 25; while (dirty) { assert.ok(limit--); dirty = false; index = 0; tree = m.AdminExtensionsPage(props); effects.splice(0).forEach(f => f()); } return tree; };
  render();
  return {
    render, update(p) { Object.assign(props, p); dirty = true; render(); }, all: p => nodes(render()).filter(p), text: () => text(render()),
    button(label) { const b = nodes(render()).find(n => n.type === 'button' && text(n) === label); assert.ok(b, label); return b; },
    click(label) { const b = this.button(label); assert.equal(!!b.props.disabled, false, label); b.props.onClick?.(); render(); },
    input(index, value) { this.all(n => n.type === 'input' && n.props.type !== 'checkbox')[index].props.onChange({ target: { value } }); render(); },
    submit() { this.all(n => n.type === 'form')[0].props.onSubmit({ preventDefault() {} }); render(); },
    unmount() { for (const s of slots) s?.cleanup?.(); },
  };
}
const settle = () => new Promise(r => setImmediate(r));
function stub(rows = [plugin]) { api.getSession = async () => session; api.getAdminExtensions = async () => registry(rows); }
function fillInstall(view) {
  view.click('Cài extension'); view.input(0, manifest.id); view.input(1, manifest.name); view.input(3, manifest.description);
  view.all(n => n.type === 'input' && n.props.type === 'checkbox')[0].props.onChange({ target: { checked: true } }); view.render(); view.input(4, manifest.id);
}
test.beforeEach(() => { for (const key of Object.keys(api)) delete api[key]; stub(); });

test('manifest whitelist enforces UTF-8 byte limits, exact IDs, semver and declarative operations', () => {
  assert.equal(m.extensionManifestError(manifest), null);
  for (const change of [{ id: 'ab' }, { id: 'Demo-plugin' }, { id: 'a'.repeat(33) }, { name: '界'.repeat(34) }, { name: '   ' }, { name: 'hidden\u200b' }, { version: '01.2.3' }, { version: '1.0.0-beta' }, { version: '1000000.0.0' }, { description: '界'.repeat(171) }, { description: '\u202e' }, { operations: [] }, { operations: ['execute'] }, { operations: ['list_accounts', 'list_accounts'] }, { url: 'https://example.invalid' }, { code: 'anything' }]) assert.ok(m.extensionManifestError({ ...manifest, ...change }), JSON.stringify(change));
  assert.equal(m.extensionManifestError({ ...manifest, name: '界'.repeat(33), description: '界'.repeat(170) }), null);
  assert.equal(m.extensionManifestError({ ...manifest, operations: [...m.ADMIN_EXTENSION_OPERATION_IDS] }), null);
});

test('registry validation rejects malformed CAS, timestamps, duplicate IDs, excess plugins and operation catalogs', () => {
  assert.equal(m.validAdminExtensions(registry([plugin])), true);
  for (const change of [{ enabled: 'false' }, { version: '1.0.0' }, { version: 'A'.repeat(64) }, { created_at: 'yesterday' }, { updated_at: '2026-02-30T00:00:00Z' }, { updated_at: '2026-01-01T24:00:00Z' }]) assert.equal(m.validAdminExtensions(registry([{ ...plugin, ...change }])), false);
  assert.equal(m.validAdminExtensions(registry([plugin, plugin])), false);
  assert.equal(m.validAdminExtensions(registry(Array.from({ length: 21 }, (_, i) => ({ ...plugin, manifest: { ...manifest, id: `plugin-${i}` } })))), false);
  for (const catalog of [[], [...operations, operations[0]], operations.map((o, i) => i ? o : { ...o, id: 'execute' }), operations.map((o, i) => i ? o : { ...o, path: 'https://example.invalid' }), operations.map((o, i) => i ? o : { ...o, mutating: true })]) assert.equal(m.validAdminExtensions({ data: [], operations: catalog }), false);
});

test('replay snapshots deeply freeze payload and key; readback requires exact target and changed CAS', () => {
  const request = m.freezeExtensionRequest({ kind: 'install', key: 'frozen-key', input: { manifest: structuredClone(manifest), confirmation: manifest.id } });
  assert.throws(() => request.input.manifest.operations.push('get_job'));
  assert.throws(() => { request.key = 'other'; });
  assert.equal(m.extensionMutationConfirmed(request, registry([plugin])), true);
  assert.equal(m.extensionMutationConfirmed(request, registry([{ ...plugin, enabled: true }])), false);
  const update = m.freezeExtensionRequest({ kind: 'update', id: manifest.id, key: 'key', input: { enabled: true, expected_version: plugin.version, confirmation: manifest.id }, before: plugin });
  assert.equal(m.extensionMutationConfirmed(update, registry([{ ...plugin, enabled: true }])), false);
  assert.equal(m.extensionMutationConfirmed(update, registry([{ ...plugin, enabled: true, version: 'b'.repeat(64) }])), true);
  assert.equal(m.validExtensionMutationResponse(request, { plugin: { ...plugin, enabled: true } }), false);
});

test('read and manage scopes are separate; verified global admin session gates registry access', async () => {
  assert.equal(m.extensionAccess(['plugins.manage']), false); assert.equal(m.extensionAccess(['plugins.read']), true); assert.equal(m.extensionAccess(['plugins.read'], true), false); assert.equal(m.extensionAccess(['*'], true), true);
  let reads = 0; api.getAdminExtensions = async () => { reads++; return registry([plugin]); };
  const denied = mount({ scopes: ['plugins.manage'] }); await settle(); assert.equal(reads, 0); assert.match(denied.text(), /Cần quyền plugins.read/); denied.unmount();
  const reader = mount({ scopes: ['plugins.read'] }); await settle(); assert.equal(reads, 1); assert.equal(reader.button('Cài extension').props.disabled, true); assert.match(reader.text(), /Chế độ chỉ đọc/); assert.match(reader.text(), /gateway/); reader.unmount();
  for (const invalid of [{ ...session, role: 'user' }, { ...session, hosting: { id: 'tenant' } }, { ...session, csrf_token: 'other' }, { ...session, scopes: ['plugins.manage'] }]) {
    api.getSession = async () => invalid; const v = mount(); await settle(); assert.equal(reads, 1); assert.match(v.text(), /Cần phiên quản trị viên toàn cục/); v.unmount();
  }
});

test('ambiguous install reuses the same frozen payload/key and requires independent readback', async () => {
  let rows = [], calls = []; api.getAdminExtensions = async () => registry(rows);
  api.installAdminExtension = async (...args) => { calls.push(args); if (calls.length === 1) throw Error('network'); rows = [plugin]; return { plugin }; };
  const v = mount(); try {
    await settle(); fillInstall(v); v.submit(); await settle(); assert.match(v.text(), /network/); assert.equal(calls.length, 1);
    assert.ok(v.all(n => n.type === 'fieldset')[0].props.disabled); v.submit(); await settle();
    assert.equal(calls.length, 2); assert.equal(calls[0][1], calls[1][1]); assert.equal(calls[0][2], calls[1][2]); assert.equal(calls[0][0], 'csrf'); assert.ok(calls[0][3] instanceof AbortSignal);
    assert.deepEqual(calls[0][1], { manifest, confirmation: manifest.id }); assert.match(v.text(), /Đã đọc lại registry và xác nhận/); assert.equal(v.all(n => n.type === 'form').length, 0);
  } finally { v.unmount(); }
});

test('exact ID confirmation gates mutations; successful delete response alone never clears editor', async () => {
  let rows = [plugin], calls = []; api.getAdminExtensions = async () => registry(rows); api.deleteAdminExtension = async (...args) => { calls.push(args); return { id: manifest.id, status: 'absent' }; };
  const v = mount(); try {
    await settle(); v.click(`Xóa ${manifest.id}`); v.input(0, 'DEMO-plugin'); v.submit(); assert.equal(calls.length, 0);
    v.input(0, manifest.id); v.submit(); await settle(); assert.equal(calls.length, 1); assert.deepEqual(calls[0].slice(0, 3), ['csrf', manifest.id, { expected_version: plugin.version, confirmation: manifest.id }]);
    assert.match(v.text(), /chưa xác nhận thay đổi/); assert.equal(v.all(n => n.type === 'form').length, 1);
    rows = []; v.click('Kiểm tra lại trạng thái'); await settle(); assert.equal(calls.length, 1); assert.match(v.text(), /Đã đọc lại registry và xác nhận/);
  } finally { v.unmount(); }
});

test('CAS conflict preserves draft and blocks stale retries until close/reload; enabled deletion is disabled', async () => {
  let calls = []; api.updateAdminExtension = async (...args) => { calls.push(args); throw Object.assign(Error('stale'), { status: 409 }); };
  const v = mount(); try {
    await settle(); v.click(`Bật ${manifest.id}`); v.input(0, manifest.id); v.submit(); await settle();
    assert.deepEqual(calls[0][2], { enabled: true, expected_version: plugin.version, confirmation: manifest.id }); assert.match(v.text(), /CAS đã cũ/); assert.equal(v.button('Thử lại cùng yêu cầu').props.disabled, true); v.submit(); await settle(); assert.equal(calls.length, 1);
    v.click('Đóng và tải lại'); await settle(); assert.equal(v.all(n => n.type === 'form').length, 0);
  } finally { v.unmount(); }
  stub([{ ...plugin, enabled: true }]); const enabled = mount(); await settle(); assert.equal(enabled.button(`Xóa ${manifest.id}`).props.disabled, true); enabled.unmount();
});

test('disable freezes the enabled plugin CAS and cannot succeed until disabled state is read back', async () => {
  let rows = [{ ...plugin, enabled: true }], calls = [];
  api.getAdminExtensions = async () => registry(rows);
  api.updateAdminExtension = async (...args) => { calls.push(args); return { plugin: { ...plugin, version: 'b'.repeat(64) } }; };
  const v = mount(); try {
    await settle(); v.click(`Tắt ${manifest.id}`); v.input(0, manifest.id); v.submit(); await settle();
    assert.deepEqual(calls[0][2], { enabled: false, expected_version: plugin.version, confirmation: manifest.id }); assert.match(v.text(), /chưa xác nhận thay đổi/);
    rows = [{ ...plugin, version: 'b'.repeat(64) }]; v.click('Kiểm tra lại trạng thái'); await settle();
    assert.equal(calls.length, 1); assert.match(v.text(), /Đã đọc lại registry và xác nhận/); assert.equal(v.button(`Xóa ${manifest.id}`).props.disabled, false);
  } finally { v.unmount(); }
});

test('session is reverified before mutations; malformed readback retains frozen request', async () => {
  let calls = 0; api.updateAdminExtension = async () => { calls++; return { plugin: { ...plugin, enabled: true, version: 'b'.repeat(64) } }; };
  const v = mount(); try {
    await settle(); v.click(`Bật ${manifest.id}`); v.input(0, manifest.id); api.getSession = async () => ({ ...session, scopes: ['plugins.read'] }); v.submit(); await settle(); assert.equal(calls, 0);
    api.getSession = async () => session; api.getAdminExtensions = async () => ({ data: [] }); v.submit(); await settle(); assert.equal(calls, 1); assert.match(v.text(), /Không đọc được registry hợp lệ/); assert.equal(v.all(n => n.type === 'form').length, 1);
  } finally { v.unmount(); }
});

test('credential change and unmount abort mutations and suppress stale readback/success', async () => {
  let resolve, signal, reads = 0; api.getAdminExtensions = async () => { reads++; return registry([plugin]); }; api.updateAdminExtension = (...args) => { signal = args[4]; return new Promise(r => { resolve = r; }); };
  const v = mount(); await settle(); v.click(`Bật ${manifest.id}`); v.input(0, manifest.id); v.submit(); await settle();
  v.update({ csrfToken: 'new', scopes: [] }); assert.equal(signal.aborted, true); resolve({ plugin: { ...plugin, enabled: true, version: 'b'.repeat(64) } }); await settle(); assert.equal(reads, 1); assert.doesNotMatch(v.text(), /Đã đọc lại registry và xác nhận/); v.unmount();
  stub(); const u = mount(); await settle(); u.click(`Bật ${manifest.id}`); u.input(0, manifest.id); u.submit(); await settle(); u.unmount(); assert.equal(signal.aborted, true); resolve({ plugin: { ...plugin, enabled: true, version: 'b'.repeat(64) } }); await settle(); assert.doesNotMatch(u.text(), /Đã đọc lại registry và xác nhận/);
});

test('loading, error, empty, max-capacity and CSRF guards render without invented success', async () => {
  api.getAdminExtensions = async () => { throw Error('offline'); }; const failed = mount(); assert.match(failed.text(), /Đang tải registry/); await settle(); assert.match(failed.text(), /offline/); assert.doesNotMatch(failed.text(), /Chưa có extension/); failed.unmount();
  stub([]); const empty = mount({ csrfToken: '' }); await settle(); assert.match(empty.text(), /Chưa có extension/); assert.equal(empty.button('Cài extension').props.disabled, true); empty.unmount();
  stub(Array.from({ length: 20 }, (_, i) => ({ ...plugin, manifest: { ...manifest, id: `plugin-${i}` } }))); const full = mount(); await settle(); assert.equal(full.button('Cài extension').props.disabled, true); full.unmount();
});
