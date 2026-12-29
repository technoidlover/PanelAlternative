import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const root = fileURLToPath(new URL('..', import.meta.url));
const source = fs.readFileSync(path.join(root, 'src/pages/AccountDetailPage.tsx'), 'utf8');
// Keep real JSX and handlers; seed named hooks and inspect child props without a browser.
const names = [...source.matchAll(/const \[(\w+),\s*\w+\] = useState/g)].map(m => m[1]);
const temp = fs.mkdtempSync(path.join(root, 'node_modules/.account-workspace-'));
test.after(() => { fs.rmSync(temp, { recursive: true, force: true }); delete globalThis.__workspaceTest; });
await esbuild.build({
  stdin: { contents: `export {AccountDetailPage} from './src/pages/AccountDetailPage'; export {api} from './src/api/client';`, resolveDir: root },
  bundle: true, platform: 'node', format: 'cjs', outfile: path.join(temp, 'page.cjs'), loader: { '.css': 'empty' },
  plugins: [{ name: 'shallow-workspace', setup(build) {
    build.onResolve({ filter: /^react$/ }, args => args.importer.endsWith('AccountDetailPage.tsx') ? { path: 'hooks', namespace: 'workspace' } : undefined);
    build.onResolve({ filter: /components\// }, args => ({ path: args.path.split('/').at(-1), namespace: 'workspace' }));
    build.onLoad({ filter: /.*/, namespace: 'workspace' }, args => {
      if (args.path === 'hooks') return { contents: `
        export const useState = initial => {
          const h = globalThis.__workspaceTest, name = h.names[h.cursor++];
          if (!Object.hasOwn(h.state, name)) h.state[name] = typeof initial === 'function' ? initial() : initial;
          return [h.state[name], value => { h.state[name] = typeof value === 'function' ? value(h.state[name]) : value; }];
        };
        export const useEffect = (effect, deps) => {
          if (typeof deps?.[0] !== 'string' || typeof deps?.[1] === 'number' || typeof deps?.[2] !== 'function') return;
          const h = globalThis.__workspaceTest;
          if (!h.routeDeps || deps.some((value, i) => !Object.is(value, h.routeDeps[i]))) {
            h.routeDeps = deps; h.routeEffect = effect;
          }
        };
        export const useCallback = value => value;
        export const useId = () => 'workspace-' + globalThis.__workspaceTest.ids++;
      ` };
      if (args.path === 'FileNavigationGuard') return { contents: `const allowNavigation = () => { const h = globalThis.__workspaceTest; h.guardCalls++; return h.allow; }; export const useFileNavigation = () => ({allowNavigation});` };
      return { contents: `export const ${args.path} = 'mock-${args.path}';` };
    });
  } }],
});
const { AccountDetailPage, api } = await import(pathToFileURL(path.join(temp, 'page.cjs')).href);
const account = { id: 'host-a', username: 'tenant', hostname: 'tenant.example.test', email: 'owner@example.test', plan_name: 'basic', plan_version: 1, lifecycle: 'ready', restrictions: [], created_at: '2026-12-05T00:00:00Z' };
const tools = ['overview', 'files', 'sftp', 'databases', 'backups', 'domains', 'runtime', 'security', 'email', 'jobs'];
const labels = ['Thông tin tài khoản', 'Tệp', 'SFTP', 'Cơ sở dữ liệu', 'Sao lưu', 'Tên miền', 'Ứng dụng', 'Bảo mật', 'Email', 'Tác vụ'];
let h, props;
function setup(state = {}, overrides = {}) {
  h = globalThis.__workspaceTest = { names, state: { account, loading: false, jobsLoading: false, ...state }, cursor: 0, ids: 0, allow: true, guardCalls: 0, back: 0, accepted: [], loads: 0 };
  props = { accountId: account.id, scopes: ['*'], csrfToken: 'csrf', plans: [], hasActivePolledJob: false, refreshSignal: 3, onBack: () => h.back++, onJobAccepted: (...args) => h.accepted.push(args), ...overrides };
  api.getAccount = async () => { h.loads++; return account; };
  api.listJobs = async () => ({ data: [] });
}
function render() {
  h.cursor = 0; h.ids = 0;
  const nodes = [];
  function walk(node) {
    if (Array.isArray(node)) return node.forEach(walk);
    if (!node || typeof node !== 'object') return;
    nodes.push(node); walk(node.props?.children);
  }
  const tree = AccountDetailPage(props);
  if (h.routeEffect) {
    const effect = h.routeEffect; h.routeEffect = null;
    const previous = h.state.toolSelection; effect();
    if (previous !== h.state.toolSelection) return render();
  }
  walk(tree); return nodes;
}
const nav = nodes => nodes.filter(node => node.props?.className === 'account-tool-button');
const panel = (nodes, name) => nodes.find(node => node.type === `mock-${name}`);
const region = (nodes, label) => nodes.find(node => node.props?.['aria-label'] === label);
function select(tool) { nav(render())[tools.indexOf(tool)].props.onClick(); return render(); }

test('overview exposes ten native controls and only identity, plan and lifecycle panels', () => {
  setup(); const nodes = render(), buttons = nav(nodes);
  assert.deepEqual(buttons.map(node => node.props.children), labels);
  assert.ok(buttons.every(node => node.type === 'button' && node.props.type === 'button'));
  assert.equal(buttons.filter(node => node.props['aria-current']).length, 1);
  assert.equal(buttons[0].props['aria-current'], 'page');
  assert.ok(nodes.some(node => node.props?.id === buttons[0].props['aria-controls']));
  for (const label of ['Thông tin tài khoản', 'Thay đổi gói hosting', 'Trạng thái tạm khóa độc lập', 'Vùng nguy hiểm: xóa tài khoản']) assert.ok(region(nodes, label), label);
  assert.deepEqual(nodes.filter(node => /mock-.*Section$|mock-RuntimeDetails/.test(String(node.type))).map(node => node.type), ['mock-AccountContactSection']);
});

test('each tool conditionally mounts its existing panels once, with no unrelated panels', () => {
  const expected = { overview: ['AccountContactSection'], files: ['FilesSection', 'UsageSection'], sftp: ['SFTPSection'], databases: ['DatabasesSection', 'DatabaseUsersSection'], backups: ['DatabaseBackupsSection'], domains: ['DomainsSection'], runtime: ['RuntimeDetails'], security: ['PanelPasswordSection'], email: ['MailDomainsSection', 'MailboxesSection'], jobs: [] };
  for (const tool of tools) {
    setup(); const nodes = select(tool);
    assert.deepEqual(nodes.filter(node => /mock-.*Section$|mock-RuntimeDetails/.test(String(node.type))).map(node => node.type.slice(5)), expected[tool], tool);
    assert.equal(Boolean(region(nodes, 'Lịch sử tác vụ của tài khoản')), tool === 'jobs');
    assert.equal(Boolean(region(nodes, 'Liên kết đăng nhập cổng người dùng')), tool === 'security');
    assert.equal(Boolean(region(nodes, 'Thông tin tài khoản')), tool === 'overview');
    assert.equal(nav(nodes)[tools.indexOf(tool)].props['aria-current'], 'page');
  }
});

test('file guard vetoes tool and back navigation; refresh retains tool, account change opens overview', () => {
  setup(); select('files'); h.allow = false;
  select('domains'); assert.equal(h.state.toolSelection.tool, 'files');
  const back = () => render().find(node => node.type === 'button' && node.props.children === 'Quay lại danh sách').props.onClick();
  back(); assert.equal(h.back, 0);
  h.allow = true; select('domains'); back();
  assert.equal(h.state.toolSelection.tool, 'domains'); assert.equal(h.back, 1);
  const calls = h.guardCalls; select('domains'); assert.equal(h.guardCalls, calls);
  props.refreshSignal++; assert.equal(nav(render())[5].props['aria-current'], 'page');
  props.accountId = 'host-b'; assert.equal(nav(render())[0].props['aria-current'], 'page');
});

test('all asynchronous CRUD panels retain busy propagation, scope gates and accepted-job callbacks', async () => {
  const managed = [['sftp', 'SFTPSection'], ['databases', 'DatabasesSection'], ['databases', 'DatabaseUsersSection'], ['backups', 'DatabaseBackupsSection'], ['domains', 'DomainsSection'], ['email', 'MailDomainsSection'], ['email', 'MailboxesSection']];
  for (const [tool, name] of managed) {
    setup(); const child = panel(select(tool), name);
    assert.equal(child.props.refreshSignal, 3); assert.equal(child.props.admin.csrfToken, 'csrf');
    child.props.admin.onBusyChange(true);
    assert.ok(nav(render()).every(node => node.props.disabled));
    select('overview'); assert.equal(h.state.toolSelection.tool, tool);
    const back = render().find(node => node.type === 'button' && node.props.children === 'Quay lại danh sách');
    assert.equal(back.props.disabled, true); back.props.onClick(); assert.equal(h.back, 0);
    child.props.admin.onBusyChange(false);
    child.props.admin.onJobCreated('job-a', account.id, name);
    assert.deepEqual(h.accepted, [['job-a', account.id, name]]);
    await Promise.resolve(); assert.equal(h.loads, 1);
    for (const state of [{ jobsError: 'failed' }, { loadError: 'failed' }, { jobsLoading: true }, { loading: true }, { mutating: 'other' }, { jobs: [{ status: 'queued' }] }]) {
      setup({ toolSelection: { accountId: account.id, tool }, ...state }, { initialTool: tool });
      assert.equal(panel(render(), name).props.admin.busy, true, `${tool}: ${JSON.stringify(state)}`);
    }
    setup({ toolSelection: { accountId: account.id, tool } }, { hasActivePolledJob: true, initialTool: tool });
    assert.equal(panel(render(), name).props.admin.busy, true);
    setup({}, { scopes: ['hosting.read'] }); assert.equal(panel(select(tool), name).props.admin, undefined);
  }
  setup(); const files = panel(select('files'), 'FilesSection');
  files.props.onBusyChange(true); assert.equal(panel(render(), 'FilesSection').props.busy, true);
  files.props.onBusyChange(false); assert.equal(panel(render(), 'FilesSection').props.busy, false);
});

test('dangerous deletion retains confirmation and lifecycle/scope gates', () => {
  setup(); assert.equal(panel(render(), 'ConfirmDeleteDialog').props.account, null);
  render().find(node => node.type === 'button' && node.props.children === 'Xóa tài khoản').props.onClick();
  assert.equal(panel(render(), 'ConfirmDeleteDialog').props.account, account);
  panel(render(), 'ConfirmDeleteDialog').props.onCancel(); assert.equal(panel(render(), 'ConfirmDeleteDialog').props.account, null);
  setup({ account: { ...account, lifecycle: 'deleted' } });
  assert.equal(region(render(), 'Vùng nguy hiểm: xóa tài khoản'), undefined);
  assert.equal(region(render(), 'Thay đổi gói hosting'), undefined);
  setup({}, { scopes: ['hosting.read'] });
  assert.equal(region(render(), 'Vùng nguy hiểm: xóa tài khoản'), undefined);
  assert.equal(region(render(), 'Trạng thái tạm khóa độc lập'), undefined);
});

test('scoped styling uses shared theme tokens, visible focus and narrow-screen reflow', () => {
  const css = fs.readFileSync(path.join(root, 'src/styles/account-workspace.css'), 'utf8');
  assert.match(source, /import '\.\.\/styles\/account-workspace\.css'/);
  assert.match(css, /:focus-visible\s*\{\s*outline: 2px solid var\(--accent\)/);
  assert.match(css, /min-height: 44px/); assert.match(css, /repeat\(2, minmax\(0, 1fr\)\)/);
  assert.doesNotMatch(css, /#[0-9a-f]{3,8}\b|\[data-theme|!important|outline:\s*(?:none|0)/i);
});



test('initialTool supports guarded parent shortcuts without resetting local navigation', () => {
  for (const initialTool of tools) {
    setup({}, { initialTool });
    assert.equal(nav(render())[tools.indexOf(initialTool)].props['aria-current'], 'page');
  }
  setup({}, { initialTool: 'files' }); render();
  h.allow = false; props.initialTool = 'backups';
  assert.equal(nav(render())[1].props['aria-current'], 'page');
  assert.equal(h.guardCalls, 1);
  h.allow = true; props.initialTool = 'databases';
  assert.equal(nav(render())[3].props['aria-current'], 'page');
  select('email');
  assert.equal(nav(render())[8].props['aria-current'], 'page');
  props.refreshSignal++;
  assert.equal(nav(render())[8].props['aria-current'], 'page');
  h.allow = false; props.accountId = 'host-b';
  assert.equal(nav(render())[8].props['aria-current'], 'page');
  h.allow = true; props.accountId = 'host-c'; props.initialTool = 'backups';
  assert.equal(nav(render())[4].props['aria-current'], 'page');
  assert.equal(h.state.toolSelection.accountId, 'host-c');
  props.initialTool = undefined;
  assert.equal(nav(render())[0].props['aria-current'], 'page');
});

test('backup description promises only existing basic database clone operations', () => {
  setup({}, { initialTool: 'backups' });
  const heading = render().find(node => node.props?.className === 'account-tool-heading');
  const description = heading.props.children[1].props.children;
  assert.match(description, /Sao lưu và khôi phục vào cơ sở dữ liệu mới/);
  assert.doesNotMatch(description, /tải xuống|download|archive/i);
});
