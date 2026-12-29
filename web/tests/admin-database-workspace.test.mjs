import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const root = fileURLToPath(new URL('..', import.meta.url));
const temp = fs.mkdtempSync(path.join(root, 'node_modules/.admin-database-workspace-'));
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));
const output = path.join(temp, 'workspace.cjs');
await esbuild.build({ stdin: { contents: `export * from './src/utils/adminDatabaseWorkspace';
export {AdminDatabasesPage} from './src/pages/AdminDatabasesPage';export * from 'harness';export {api} from 'mock-client';`, resolveDir: root },
  bundle: true, platform: 'node', format: 'cjs', outfile: output, loader: { '.css': 'empty' }, plugins: [{ name: 'workspace-harness', setup(build) {
    build.onResolve({ filter: /^(react|react\/jsx-runtime|harness|mock-client)$/ }, args => ({ path: args.path, namespace: 'mock' }));
    build.onResolve({ filter: /api\/client$/ }, () => ({ path: 'mock-client', namespace: 'mock' }));
    build.onResolve({ filter: /hooks\/useJobPoller$/ }, () => ({ path: 'poller', namespace: 'mock' }));
    build.onResolve({ filter: /components\/(DatabasesSection|DatabaseUsersSection|DatabaseBackupsSection|JobTrackerBanner)$/ }, args => ({ path: args.path.split('/').pop(), namespace: 'component' }));
    build.onLoad({ filter: /.*/, namespace: 'component' }, args => ({ contents: `export const ${args.path} = '${args.path}';` }));
    build.onLoad({ filter: /.*/, namespace: 'mock' }, args => ({ contents:
      args.path === 'mock-client' ? `export const api={};export const hasScope=(s,v)=>s.includes('*')||s.includes(v);` :
      args.path === 'react/jsx-runtime' ? `export const jsx=(type,props)=>({type,props});export const jsxs=jsx;export const Fragment='fragment';` :
      args.path === 'react' ? `export {useState,useRef,useEffect} from 'harness';` :
      args.path === 'poller' ? `export {useJobPoller} from 'harness';` :
      `let values=[],effects=[],cursor=0,pending=[];export const tracked=[];let terminal;export const observe=job=>terminal(job);
      export function useJobPoller(fn){terminal=fn;return {trackedJobs:[],trackJob:(...v)=>tracked.push(v),dismissJob:()=>{}};}
      export function reset(){for(const e of effects)e?.cleanup?.();values=[];effects=[];pending=[];cursor=0;tracked.length=0;}
      export function useState(initial){const i=cursor++;if(!(i in values))values[i]=initial;return [values[i],v=>values[i]=typeof v==='function'?v(values[i]):v];}
      export function useRef(initial){const i=cursor++;if(!(i in values))values[i]={current:initial};return values[i];}
      export function useEffect(fn,deps){const i=cursor++,old=effects[i];if(!old||deps.some((v,k)=>v!==old.deps[k])){old?.cleanup?.();effects[i]={deps};pending.push(()=>effects[i].cleanup=fn());}}
      export function render(fn){cursor=0;const tree=fn();const work=pending;pending=[];for(const f of work)f();return tree;}` }));
  } }] });
const m = await import(pathToFileURL(output).href);
const plan = { name: 'basic', version: 1, active: true, cpu_percent: 100, memory_bytes: 268435456, tasks_max: 64, disk_bytes: 134217728, inodes: 8192 };
const account = (id = 'host_1') => ({ id, username: 'tenant', hostname: 'tenant.example.test', email: 'a@example.test', plan_name: 'basic', plan_version: 1, plan, lifecycle: 'ready', restrictions: [], created_at: '2026-12-08T00:00:00Z' });
const job = (patch = {}) => ({ id: 'job_one', account_id: 'host_1', operation: 'apply', status: 'succeeded', attempts: 1, error: '', created_at: '2026-12-08T00:00:00Z', ...patch });
const session = (patch = {}) => ({ role: 'admin', scopes: ['*'], csrf_token: 'csrf', ...patch });
const nodes = tree => tree == null || typeof tree !== 'object' ? [] : Array.isArray(tree) ? tree.flatMap(nodes) : [tree, ...nodes(tree.props?.children)];
const text = tree => tree == null || typeof tree === 'boolean' ? '' : typeof tree !== 'object' ? String(tree) : Array.isArray(tree) ? tree.map(text).join('') : text(tree.props?.children);
const button = (tree, label) => nodes(tree).find(n => n.type === 'button' && text(n) === label);
const settle = () => new Promise(resolve => setImmediate(resolve));
let props, calls, changed;
function render() { return m.render(() => { const wrapper = m.AdminDatabasesPage(props); return wrapper.type(wrapper.props); }); }
async function setup(extra = {}, actual = session()) {
  m.reset(); calls = []; changed = 0; props = { csrfToken: 'csrf', scopes: ['*'], onChanged: () => changed++, ...extra };
  m.api.getSession = async () => { calls.push(['session']); return actual; };
  m.api.listAccounts = async (_signal, params) => { calls.push(['list', params]); return { data: [account()], pagination: { page: params.page, per_page: 25, total: 1, total_pages: 1 } }; };
  m.api.getAccount = async (id, signal) => { calls.push(['account', id, signal]); return account(id); };
  render(); await settle(); render(); await settle(); return render();
}
async function select() { const tree = render(); button(tree, 'Chọn hosting').props.onClick(); render(); await settle(); return render(); }

test('global session and intersected read/mutation scopes fail closed', () => {
  assert.equal(m.databaseAdminSession(session(), 'csrf'), true);
  for (const patch of [{ role: 'user' }, { hosting: { id: 'host_1' } }, { csrf_token: 'other' }, { scopes: [] }, { scopes: [null] }]) {
    assert.equal(m.databaseAdminSession(session(patch), 'csrf'), false);
  }
  assert.deepEqual(m.databaseWorkspaceScopes(['*'], ['hosting.read', 'hosting.database_users']), ['hosting.read', 'hosting.database_users']);
  assert.deepEqual(m.databaseWorkspaceScopes(['hosting.read'], ['*']), ['hosting.read']);
  assert.equal(m.databaseSectionScope('backups'), 'hosting.database_backups');
  assert.equal(m.databaseWorkspaceLocked(false, 'job_one'), true);
});

test('job identity, operation and terminal status must match before refresh', () => {
  assert.equal(m.databaseJobTerminal(job(), 'host_1', 'job_one', 'databases'), true);
  assert.equal(m.databaseJobTerminal(job({ status: 'failed' }), 'host_1', 'job_one', 'users'), true);
  for (const patch of [{ id: 'job_other' }, { account_id: 'foreign' }, { operation: 'delete' }, { status: 'queued' }, { status: 'running' }]) {
    assert.equal(m.databaseJobTerminal(job(patch), 'host_1', 'job_one', 'databases'), false);
  }
  assert.equal(m.databaseJobTerminal(job({ operation: 'database_restore' }), 'host_1', 'job_one', 'backups'), true);
  assert.equal(m.databaseJobTerminal(job(), 'host_1', 'job_one', 'backups'), false);
});

test('chooser requires hosting.read and a global session before listing', async () => {
  let tree = await setup({ scopes: [] }); assert.match(text(tree), /hosting.read/); assert.equal(calls.length, 0);
  tree = await setup({}, session({ hosting: { id: 'host_1' } })); assert.match(text(tree), /phiên quản trị toàn cục/); assert.equal(calls.filter(c => c[0] === 'list').length, 0);
  tree = await setup(); assert.deepEqual(calls.find(c => c[0] === 'list')[1], { q: '', page: 1, per_page: 25 });
  assert.ok(button(tree, 'Chọn hosting')); assert.match(text(tree), /MariaDB và PostgreSQL/); assert.doesNotMatch(text(tree), /Mongo|MSSQL/);
});

test('fresh account snapshot and exactly one existing section render with scoped admin props', async () => {
  for (const [initialSection, name, scope] of [['databases', 'DatabasesSection', 'hosting.databases'], ['users', 'DatabaseUsersSection', 'hosting.database_users'], ['backups', 'DatabaseBackupsSection', 'hosting.database_backups']]) {
    await setup({ initialSection }, session({ scopes: ['hosting.read', scope] })); const tree = await select();
    const children = nodes(tree).filter(n => /^(DatabasesSection|DatabaseUsersSection|DatabaseBackupsSection)$/.test(n.type));
    assert.equal(children.length, 1); assert.equal(children[0].type, name); assert.equal(children[0].props.account.id, 'host_1');
    assert.equal(children[0].props.admin.csrfToken, 'csrf'); assert.deepEqual(children[0].props.scopes, ['hosting.read', scope]);
    assert.equal(calls.filter(c => c[0] === 'account').length, 1);
  }
  await setup({}, session({ scopes: ['hosting.read'] })); const tree = await select();
  assert.equal(nodes(tree).find(n => n.type === 'DatabasesSection').props.admin, undefined);
});

test('accepted jobs lock navigation; only a matching terminal observation refreshes account and child', async () => {
  await setup(); let tree = await select(); const child = nodes(tree).find(n => n.type === 'DatabasesSection');
  child.props.admin.onBusyChange(true); tree = render(); assert.equal(button(tree, 'Chọn hosting khác').props.disabled, true);
  child.props.admin.onJobCreated('job_one', 'host_1', 'Create DB'); child.props.admin.onBusyChange(false);
  tree = render(); assert.equal(changed, 0); assert.equal(calls.filter(c => c[0] === 'account').length, 1);
  assert.equal(button(tree, 'Chọn hosting khác').props.disabled, true); assert.equal(button(tree, 'Database users').props.disabled, true);
  for (const value of [job({ status: 'queued' }), job({ account_id: 'foreign' }), job({ id: 'job_other' })]) { m.observe(value); render(); }
  assert.equal(changed, 0);
  m.observe(job({ status: 'failed' })); render(); await settle(); tree = render();
  assert.equal(changed, 1); assert.equal(calls.filter(c => c[0] === 'account').length, 2);
  assert.equal(nodes(tree).find(n => n.type === 'DatabasesSection').props.refreshSignal, 1);
  m.observe(job()); assert.equal(changed, 1);
});

test('readback and stop tracking never resubmit mutations or report success', async () => {
  await setup(); let tree = await select(); nodes(tree).find(n => n.type === 'DatabasesSection').props.admin.onJobCreated('job_one', 'host_1', 'Create DB');
  tree = render(); button(tree, 'Đọc lại tác vụ').props.onClick(); assert.equal(m.tracked.length, 2); assert.equal(changed, 0);
  button(tree, 'Dừng theo dõi và đọc lại hosting').props.onClick(); render(); await settle(); tree = render();
  assert.equal(changed, 0); assert.equal(button(tree, 'Chọn hosting khác').props.disabled, false);
  assert.ok(calls.every(c => ['session', 'account', 'list'].includes(c[0])));
});

test('session changes block captured child activation without forwarding it', async () => {
  await setup(); let tree = await select(); m.api.getSession = async () => session({ csrf_token: 'changed' });
  let prevented = 0, activated = 0;
  const event = { preventDefault: () => prevented++, stopPropagation() {}, target: { closest: () => ({ disabled: false, isConnected: true, click: () => activated++ }) } };
  nodes(tree).find(n => n.type === 'fieldset').props.onClickCapture(event); await settle(); tree = render();
  assert.equal(prevented, 1); assert.equal(activated, 0); assert.match(text(tree), /Phiên hoặc quyền đã thay đổi/);
  assert.equal(nodes(tree).filter(n => n.type === 'DatabasesSection').length, 0);
});

test('a verified activation forwards once even after the checking state renders', async () => {
  await setup(); await select(); let activated = 0;
  const previous = globalThis.HTMLFormElement;
  globalThis.HTMLFormElement = class {};
  try {
    const capture = nodes(render()).find(n => n.type === 'fieldset').props.onClickCapture;
    const target = { disabled: false, isConnected: true, click() { activated++; capture(event); } };
    const event = { preventDefault() {}, stopPropagation() {}, target: { closest: () => target } };
    capture(event); const checking = render();
    assert.equal(button(checking, 'Chọn hosting khác').props.disabled, true);
    assert.equal(nodes(checking).find(n => n.type === 'DatabasesSection').props.admin.busy, false);
    await settle(); assert.equal(activated, 1); assert.equal(button(render(), 'Chọn hosting khác').props.disabled, false);
  } finally { if (previous === undefined) delete globalThis.HTMLFormElement; else globalThis.HTMLFormElement = previous; }
});
