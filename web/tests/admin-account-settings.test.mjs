import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';
const root = fileURLToPath(new URL('..', import.meta.url));
const temp = fs.mkdtempSync(path.join(root, 'node_modules/.admin-account-settings-'));
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));
const output = path.join(temp, 'settings.cjs');
await esbuild.build({ stdin: { contents: `export * from './src/utils/adminAccountSettings';export {api as realApi} from './src/api/client';export {validActionAccount,validActionAccounts} from './src/utils/adminAccountActions';
 import React from 'react';import {renderToStaticMarkup} from 'react-dom/server';import {AdminAccountSettingsPage} from './src/pages/AdminAccountSettingsPage';
 export const page=props=>renderToStaticMarkup(React.createElement(AdminAccountSettingsPage,props));`, resolveDir: root }, bundle: true, platform: 'node', format: 'cjs', outfile: output, loader: { '.css': 'empty' } });
const m = await import(pathToFileURL(output).href);
const plan = { name: 'basic', version: 1, cpu_percent: 100, memory_bytes: 268435456, tasks_max: 64, disk_bytes: 134217728, inodes: 8192 };
const account = (i = 1) => ({ id: `host_${i}`, username: `tenant${i}`, hostname: `tenant${i}.example.test`, email: 'owner@example.test', plan_name: plan.name,
  plan_version: 1, plan: { ...plan }, lifecycle: 'ready', restrictions: ['admin_suspended'], created_at: '2026-12-08T00:00:00Z', disk_quota_override_bytes: null, quota_revision: 0 });
const usage = (limit = plan.disk_bytes) => ({ quota_scope: 'account_volume', filesystem_quota: true, disk_used_bytes: 0, disk_limit_bytes: limit, applied_disk_limit_bytes: limit, inodes_used: 0, inodes_limit: plan.inodes,
  plan_disk_limit_bytes: plan.disk_bytes, plan_inodes_limit: plan.inodes, over_limit: false, sampled_at: '2026-12-08T00:00:00Z', db_accounting: false, mail_accounting: false });
const job = (change = {}) => ({ id: 'job_quota', account_id: 'host_1', operation: 'apply', status: 'succeeded', attempts: 1, error: '', created_at: '2026-12-08T00:00:00Z', ...change });
const response = (data, page = 1, total = data.length) => ({ data, pagination: { page, per_page: 25, total, total_pages: Math.ceil(total / 25) } });

test('MiB input converts decimal values exactly with no rounding and enforces native byte bounds', () => {
  for (const [input, bytes] of [['8', 8388608], ['8192', 8589934592], ['8.0009765625', 8389632], ['128.5', 134742016]]) assert.equal(m.quotaBytesFromMiB(input), bytes);
  for (const input of ['', '7', '8193', '8.0001', '8.0000000000000001', '-8', '+8', '8e2', ' 8', '8 ', 'NaN', 'Infinity', '8.', '８']) assert.equal(m.quotaBytesFromMiB(input), null, input);
});
test('base validators tolerate quota metadata while quota changes fail closed on missing or malformed revision', () => {
  assert.ok(m.validActionAccount(account())); assert.ok(m.validActionAccounts(response([account()]), 1)); assert.ok(m.validQuotaAccount(account()));
  for (const change of [{ quota_revision: undefined }, { quota_revision: -1 }, { quota_revision: 0.5 }, { disk_quota_override_bytes: undefined }, { disk_quota_override_bytes: -1 }, { disk_quota_override_bytes: 8388609 }]) assert.equal(m.validQuotaAccount({ ...account(), ...change }), false);
  assert.ok(m.settingsAllowed('quota', ['hosting.read', 'hosting.quota'])); assert.equal(m.settingsAllowed('quota', ['hosting.read', 'hosting.modify']), false);
  assert.ok(m.settingsAllowed('password', ['hosting.read', 'hosting.panel_passwords'])); assert.ok(m.settingsAllowed('contact', ['hosting.read', 'hosting.modify']));
});
test('quota readback requires next revision, matching effective kernel limit, immutable plan and independent locks', () => {
  const request = { account: account(), key: 'frozen', input: { expected_revision: 0, disk_bytes: 268435456 } };
  const observed = { ...account(), quota_revision: 1, disk_quota_override_bytes: 268435456 };
  assert.ok(m.quotaObserved(request, observed, usage(268435456)));
  for (const change of [{ quota_revision: 0 }, { quota_revision: 2 }, { disk_quota_override_bytes: null }, { restrictions: [] }, { lifecycle: 'provisioning' }, { plan: { ...plan, disk_bytes: 268435456 } }]) assert.equal(m.quotaObserved(request, { ...observed, ...change }, usage(268435456)), false);
  assert.equal(m.quotaObserved(request, observed, usage()), false);
  assert.ok(m.quotaObserved({ account: observed, key: 'reset', input: { expected_revision: 1, disk_bytes: null } }, { ...account(), quota_revision: 2 }, usage()));
});
test('SSR provides dedicated titles and honest capability boundaries', () => {
  for (const tool of ['quota', 'password', 'contact']) {
    const html = m.page({ tool, scopes: ['*'], csrfToken: 'csrf' });
    assert.ok(html.includes(`<h1>${m.SETTINGS_TITLES[tool]}</h1>`)); assert.match(html, /Đang kiểm tra phiên/);
  }
  assert.match(m.page({ tool: 'password', scopes: ['*'], csrfToken: 'csrf' }), /không đổi mật khẩu hệ điều hành hoặc SFTP/);
  assert.match(m.page({ tool: 'contact', scopes: ['*'], csrfToken: 'csrf' }), /chưa sửa tên miền, ngôn ngữ/);
  assert.match(m.page({ tool: 'quota', scopes: ['hosting.read'], csrfToken: 'csrf' }), /hosting.quota/);
});

const harnessOutput = path.join(temp, 'harness.cjs');
await esbuild.build({ stdin: { contents: `export {AdminAccountSettingsPage} from './src/pages/AdminAccountSettingsPage';export {PanelPasswordSection as RealPanelPasswordSection} from './src/components/PanelPasswordSection';export * from 'hooks';export {api,ApiError} from 'mock-client';export {navigation} from 'navigation';`, resolveDir: root }, bundle: true, platform: 'node', format: 'cjs', outfile: harnessOutput, loader: { '.css': 'empty' }, plugins: [{ name: 'settings-hooks', setup(build) {
  build.onResolve({ filter: /^(react|react\/jsx-runtime|hooks|mock-client|navigation)$/ }, args => ({ path: args.path, namespace: 'mock' }));
  build.onResolve({ filter: /api\/client$/ }, () => ({ path: 'mock-client', namespace: 'mock' }));
  build.onResolve({ filter: /components\/FileNavigationGuard$/ }, () => ({ path: 'navigation', namespace: 'mock' }));
  build.onResolve({ filter: /components\/(PanelPasswordSection|AccountContactSection)$/ }, args => args.importer.endsWith('AdminAccountSettingsPage.tsx') ? ({ path: args.path.split('/').at(-1), namespace: 'mock' }) : undefined);
  build.onLoad({ filter: /.*/, namespace: 'mock' }, args => ({ contents: args.path === 'mock-client' ? `let n=0;export const api={};export const hasScope=(scopes,scope)=>scopes.includes('*')||scopes.includes(scope);export const newIdempotencyKey=()=>('settings_key_'+ ++n);export class ApiError extends Error{constructor(status){super();this.status=status;}}` :
    args.path === 'navigation' ? `export const navigation={guard:null};const register=guard=>{navigation.guard=guard;return()=>{navigation.guard=null;}};export const useFileNavigation=()=>({register});` :
      args.path === 'PanelPasswordSection' || args.path === 'AccountContactSection' ? `export const ${args.path}='mock-${args.path}';` :
        args.path === 'react/jsx-runtime' ? `export const jsx=(type,props)=>({type,props});export const jsxs=jsx;export const Fragment='fragment';` :
          args.path === 'react' ? `export {useState,useRef,useEffect,useId} from 'hooks';` :
            `let values=[],effects=[],cursor=0,pending=[];const instances=new Map();export function reset(){for(const state of instances.values())for(const e of state.effects)e?.cleanup?.();instances.clear();values=[];effects=[];pending=[];cursor=0;}
             export function useState(initial){const i=cursor++,state=values;if(!(i in state))state[i]=typeof initial==='function'?initial():initial;return [state[i],v=>{state[i]=typeof v==='function'?v(state[i]):v;}];}
             export function useRef(initial){const i=cursor++;if(!(i in values))values[i]={current:initial};return values[i];}
             export function useId(){const i=cursor++;return 'fixture-id-'+i;}
             export function useEffect(fn,deps){const i=cursor++,slots=effects,old=slots[i];if(!old||deps.some((v,k)=>v!==old.deps[k])){old?.cleanup?.();slots[i]={deps};pending.push(()=>{slots[i].cleanup=fn();});}}
             export function render(component,name='page'){let state=instances.get(name);if(!state){state={values:[],effects:[]};instances.set(name,state);}values=state.values;effects=state.effects;cursor=0;pending=[];const tree=component();const work=pending;pending=[];for(const fn of work)fn();return tree;}` }));
} }] });
const h = await import(pathToFileURL(harnessOutput).href);
const nodes = tree => tree == null || typeof tree !== 'object' ? [] : Array.isArray(tree) ? tree.flatMap(nodes) : [tree, ...nodes(tree.props?.children)];
const text = tree => tree == null || typeof tree === 'boolean' ? '' : typeof tree !== 'object' ? String(tree) : Array.isArray(tree) ? tree.map(text).join('') : text(tree.props?.children);
const button = (tree, label) => nodes(tree).find(n => n.type === 'button' && text(n) === label);
const settle = () => new Promise(resolve => setImmediate(resolve));
let props, render, calls, observed, actualUsage, changes;
async function setup(tool = 'quota', scopes = ['*']) {
  h.reset(); calls = []; changes = 0; observed = account(); actualUsage = usage();
  props = { tool, scopes, csrfToken: 'csrf', onChanged: () => changes++ }; render = () => h.render(() => h.AdminAccountSettingsPage(props));
  h.api.getSession = async () => ({ role: 'admin', scopes: props.scopes, csrf_token: props.csrfToken });
  h.api.listAccounts = async (_signal, params) => { calls.push(params); return response([account()]); };
  h.api.getAccount = async () => observed; h.api.listJobs = async () => ({ data: [] }); h.api.getUsage = async () => actualUsage; h.api.getJob = async () => job();
  render(); await settle(); render(); await settle(); return render();
}
async function select(tree) { button(tree, 'Chọn tài khoản').props.onClick(); render(); await settle(); return render(); }
function setMiB(tree, value = '256') { nodes(tree).find(n => n.type === 'input' && n.props.inputMode === 'decimal').props.onChange({ target: { value } }); return render(); }
function submit(tree) { nodes(tree).find(n => n.type === 'form').props.onSubmit({ preventDefault() {} }); }

test('role and scope checks reject tenant sessions; list pagination is server-side and selection collapses step one', async () => {
  let tree = await setup('quota', ['hosting.read']); assert.equal(calls.length, 0);
  tree = await setup(); h.api.getSession = async () => ({ role: 'user', hosting: account(), scopes: ['*'], csrf_token: 'new' }); props = { ...props, csrfToken: 'new' };
  render(); await settle(); tree = render(); assert.match(text(tree), /Cần phiên quản trị toàn cục/);
  tree = await setup(); h.api.listAccounts = async (_signal, params) => { calls.push(params); return response(Array.from({ length: 25 }, (_, i) => account(i + (params.page - 1) * 25 + 1)), params.page, 57); };
  nodes(tree).find(n => n.type === 'input').props.onChange({ target: { value: '%_literal' } }); tree = render(); submit(tree); render(); await settle(); tree = render();
  button(tree, 'Trang sau').props.onClick(); render(); await settle(); tree = render(); assert.equal(calls.at(-1).page, 2); assert.equal(calls.at(-1).q, '%_literal'); assert.equal(calls.at(-1).per_page, 25);
  h.api.getAccount = async id => account(Number(id.split('_')[1])); tree = await select(tree);
  assert.match(text(tree), /Đã chọn: tenant26/); assert.doesNotMatch(text(tree), /Trang trước|Tìm kiếm/); h.reset();
});

test('quota requests freeze revision/payload/key, block duplicate submission and confirm job plus kernel limit', async () => {
  let tree = setMiB(await select(await setup())); const writes = [];
  h.api.setAccountQuota = async (...args) => { writes.push(args); if (writes.length === 1) throw new TypeError('network'); return { job_id: 'job_quota', account_id: 'host_1', status: 'accepted' }; };
  let finishJob; h.api.getJob = () => new Promise(resolve => { finishJob = resolve; });
  submit(tree); submit(tree); render(); await settle(); tree = render(); assert.equal(writes.length, 1); assert.equal(changes, 0);
  assert.equal(h.navigation.guard(), false); assert.equal(button(tree, 'Chọn tài khoản khác').props.disabled, true);
  button(tree, 'Thử lại cùng yêu cầu quota').props.onClick(); render(); await settle(); tree = render();
  assert.equal(writes.length, 2); assert.deepEqual(writes[0], writes[1]); assert.deepEqual(writes[0][2], { expected_revision: 0, disk_bytes: 268435456 }); assert.equal(changes, 0);
  observed = { ...account(), quota_revision: 1, disk_quota_override_bytes: 268435456 }; actualUsage = usage(268435456);
  finishJob(job()); await settle(); tree = render(); assert.match(text(tree), /Đã áp dụng và xác nhận quota thực tế/); assert.equal(changes, 1); assert.equal(h.navigation.guard(), true); h.reset();
});

test('wrong-job bindings, unapplied quota and explicit read retry never resubmit the mutation', async () => {
  let tree = setMiB(await select(await setup())); let writes = 0;
  h.api.setAccountQuota = async () => { writes++; return { job_id: 'job_quota', status: 'accepted' }; };
  h.api.getJob = async () => job({ account_id: 'foreign' }); submit(tree); render(); await settle(); tree = render(); await settle(); tree = render();
  assert.equal(changes, 0); assert.match(text(tree), /Đọc lại kết quả quota/); assert.equal(writes, 1);
  h.api.getJob = async () => job(); observed = { ...account(), quota_revision: 1, disk_quota_override_bytes: 268435456 };
  button(tree, 'Đọc lại kết quả quota').props.onClick(); render(); await settle(); tree = render(); assert.equal(changes, 0); assert.equal(writes, 1);
  actualUsage = usage(268435456); button(tree, 'Đọc lại kết quả quota').props.onClick(); render(); await settle(); tree = render();
  assert.equal(changes, 1); assert.equal(writes, 1); h.reset();
});

test('reset sends null, stale revision preflight sends nothing, and malformed metadata disables quota', async () => {
  let tree = await select(await setup()); observed = { ...account(), quota_revision: 1 };
  let writes = 0; h.api.setAccountQuota = async () => { writes++; return { job_id: 'job_quota', status: 'accepted' }; };
  tree = setMiB(tree); submit(tree); render(); await settle(); tree = render(); assert.equal(writes, 0); assert.match(text(tree), /thông tin đã thay đổi/);
  tree = await setup(); observed = { ...account(), quota_revision: 4, disk_quota_override_bytes: 268435456 }; tree = await select(tree);
  nodes(tree).find(n => n.type === 'input' && n.props.type === 'checkbox').props.onChange({ target: { checked: true } }); tree = render();
  let input; h.api.setAccountQuota = async (_csrf, _id, body) => { input = body; throw new h.ApiError(409); }; submit(tree); render(); await settle(); render();
  assert.deepEqual(input, { expected_revision: 4, disk_bytes: null });
  tree = await setup(); observed = { ...account(), quota_revision: undefined }; tree = await select(tree);
  assert.match(text(tree), /Chưa có metadata quota hợp lệ/); assert.equal(nodes(tree).find(n => n.type === 'fieldset').props.disabled, true); h.reset();
});

test('reused password/contact sections are keyed by credentials; contact refresh retains its mounted editor and busy-blocks', async () => {
  let tree = await select(await setup('password'));
  assert.ok(nodes(tree).find(n => n.type === 'mock-PanelPasswordSection')); assert.match(text(tree), /không đổi mật khẩu hệ điều hành hoặc SFTP/);
  tree = await select(await setup('contact'));
  const editor = nodes(tree).find(n => n.type === 'mock-AccountContactSection'); assert.equal(editor.props.busy, false);
  let finishRefresh; h.api.getAccount = () => new Promise(resolve => { finishRefresh = resolve; });
  editor.props.onRefresh(); tree = render(); tree = render();
  assert.ok(nodes(tree).find(n => n.type === 'mock-AccountContactSection')); assert.equal(nodes(tree).find(n => n.type === 'mock-AccountContactSection').props.busy, true);
  finishRefresh({ ...account(), email: 'fresh@example.test' }); await settle(); tree = render(); assert.equal(nodes(tree).find(n => n.type === 'mock-AccountContactSection').props.account.email, 'fresh@example.test');
  const before = changes; button(tree, 'Chọn tài khoản khác').props.onClick(); render(); editor.props.onSaved('old@example.test'); render(); assert.equal(changes, before); h.reset();
});

test('credential change and unmount suppress late mutation completions and callbacks', async () => {
  for (const cancel of ['credential', 'unmount']) {
    let tree = setMiB(await select(await setup())); let finish;
    h.api.setAccountQuota = () => new Promise(resolve => { finish = resolve; }); submit(tree); render(); await settle();
    if (cancel === 'credential') { props = { ...props, csrfToken: 'replacement' }; render(); } else h.reset();
    finish({ job_id: 'job_quota', status: 'accepted' }); await settle(); tree = render(); assert.equal(changes, 0); assert.doesNotMatch(text(tree), /Đã áp dụng và xác nhận/); h.reset();
  }
});

test('edited reused forms require explicit discard before account switching and block stale callbacks', async () => {
  const previousWindow = globalThis.window;
  try {
    let confirms = 0, allow = false;
    globalThis.window = { confirm() { confirms++; return allow; } };
    let tree = await select(await setup('contact'));
    const editor = nodes(tree).find(n => n.type === 'mock-AccountContactSection');
    assert.equal(nodes(tree).some(n => n.props?.onChangeCapture || n.props?.onSubmitCapture || n.props?.onClickCapture), false);
    editor.props.onDirtyChange(true); tree = render();
    button(tree, 'Chọn tài khoản khác').props.onClick(); tree = render(); assert.match(text(tree), /Đã chọn: tenant1/); assert.equal(confirms, 1);
    allow = true; button(tree, 'Chọn tài khoản khác').props.onClick(); tree = render(); assert.doesNotMatch(text(tree), /Đã chọn:/);
    editor.props.onSaved('late@example.test'); render(); assert.equal(changes, 0); h.reset();
  } finally { globalThis.window = previousWindow; }
});

test('real password save and pending-request discard clear dirty state and allow navigation without prompting', async () => {
  const previousWindow = globalThis.window;
  try {
    let prompts = 0; globalThis.window = { confirm() { prompts++; return false; } };
    for (const outcome of ['save', 'cancel']) {
      let tree = await select(await setup('password'));
      const editor = nodes(tree).find(n => n.type === 'mock-PanelPasswordSection');
      h.api.getPanelPassword = async () => ({ enabled: true, revision: 1, updated_at: '2026-12-08T00:00:00Z' });
      let finish;
      h.api.setPanelPassword = () => outcome === 'save' ? new Promise(resolve => { finish = resolve; }) : Promise.reject(new TypeError('network'));
      const renderPassword = () => h.render(() => h.RealPanelPasswordSection(editor.props), 'password');
      renderPassword(); await settle(); let passwordTree = renderPassword();
      nodes(passwordTree).find(n => n.type === 'input' && n.props.type === 'password').props.onChange({ target: { value: 'Fixture-Only-Password!123' } });
      passwordTree = renderPassword(); tree = render(); assert.equal(h.navigation.guard(), false);
      nodes(passwordTree).find(n => n.type === 'form').props.onSubmit({ preventDefault() {} }); renderPassword(); render();
      const before = prompts;
      if (outcome === 'save') finish({ enabled: true, revision: 2, updated_at: '2026-12-09T00:00:00Z' });
      await settle(); passwordTree = renderPassword(); tree = render();
      if (outcome === 'cancel') {
        assert.equal(h.navigation.guard(), false);
        button(passwordTree, 'Bỏ yêu cầu và tải trạng thái').props.onClick(); renderPassword(); await settle(); renderPassword(); tree = render();
      }
      assert.equal(h.navigation.guard(), true, outcome);
      button(tree, 'Chọn tài khoản khác').props.onClick(); tree = render();
      assert.equal(prompts, before + (outcome === 'cancel' ? 1 : 0), outcome); assert.doesNotMatch(text(tree), /Đã chọn:/); h.reset();
    }
  } finally { globalThis.window = previousWindow; }
});


test('explicit unlimited metadata and applied zero are valid; finite MiB input never implies unlimited', () => {
  const unlimited = { ...account(), disk_quota_override_bytes: 0 };
  assert.ok(m.validQuotaBytes(0)); assert.ok(m.validQuotaAccount(unlimited)); assert.equal(m.effectiveQuota(unlimited), 0);
  assert.equal(m.quotaBytesFromMiB('0'), null); assert.equal(m.quotaBytesFromMiB('0.0'), null);
  assert.ok(m.validSettingsUsage(usage(0))); assert.equal(m.appliedQuota(usage(0)), 0);
  for (const value of [null, -1, 1, 8388609, Infinity, '0']) assert.equal(m.validSettingsUsage({ ...usage(0), applied_disk_limit_bytes: value }), false);
  assert.equal(m.validSettingsUsage({ ...usage(0), inodes_limit: 0 }), false);
  const missing = usage(0); delete missing.applied_disk_limit_bytes;
  assert.equal(m.appliedQuota(missing), null);
});

test('quota confirmation binds base, desired and applied limits and keeps unlimited distinct from null reset', () => {
  const request = { account: account(), key: 'unlimited', input: { expected_revision: 0, disk_bytes: 0 } };
  const unlimited = { ...account(), disk_quota_override_bytes: 0, quota_revision: 1 };
  assert.ok(m.quotaObserved(request, unlimited, usage(0)));
  assert.equal(m.quotaObserved(request, unlimited, { ...usage(0), applied_disk_limit_bytes: plan.disk_bytes }), false);
  const missing = usage(0); delete missing.applied_disk_limit_bytes;
  assert.equal(m.quotaObserved(request, unlimited, missing), false);
  assert.equal(m.quotaObserved(request, unlimited, { ...usage(0), plan_disk_limit_bytes: 268435456 }), false);
  const reset = { account: unlimited, key: 'reset', input: { expected_revision: 1, disk_bytes: null } };
  const restored = { ...account(), quota_revision: 2 };
  assert.equal(m.quotaObserved(reset, restored, { ...usage(), applied_disk_limit_bytes: 0 }), false);
  assert.ok(m.quotaObserved(reset, restored, usage()));
});

const quotaCheckbox = (tree, label) => nodes(nodes(tree).find(n => n.type === 'label' && text(n).includes(label))).find(n => n.type === 'input' && n.props.type === 'checkbox');

test('unlimited selection freezes zero and exact key through uncertain retry, then confirms applied zero', async () => {
  let tree = await select(await setup());
  quotaCheckbox(tree, 'Không giới hạn dung lượng đĩa').props.onChange({ target: { checked: true } }); tree = render();
  assert.equal(nodes(tree).find(n => n.type === 'input' && n.props.inputMode === 'decimal').props.disabled, true);
  const writes = []; let finishJob;
  h.api.setAccountQuota = async (...args) => { writes.push(args); if (writes.length === 1) throw new TypeError('network'); return { job_id: 'job_quota', status: 'accepted' }; };
  h.api.getJob = () => new Promise(resolve => { finishJob = resolve; });
  submit(tree); render(); await settle(); tree = render(); assert.equal(changes, 0);
  assert.deepEqual(writes[0][2], { expected_revision: 0, disk_bytes: 0 });
  assert.equal(nodes(tree).find(n => n.type === 'fieldset').props.disabled, true);
  // A queued retry uses its deep-copied request even if a stale event changes form state.
  quotaCheckbox(tree, 'Bỏ quota riêng').props.onChange({ target: { checked: true } }); tree = render();
  button(tree, 'Thử lại cùng yêu cầu quota').props.onClick(); render(); await settle(); tree = render();
  assert.deepEqual(writes[1], writes[0]);
  observed = { ...account(), quota_revision: 1, disk_quota_override_bytes: 0 }; actualUsage = usage(0);
  finishJob(job()); await settle(); tree = render();
  assert.equal(changes, 1); assert.match(text(tree), /Đã áp dụng và xác nhận quota thực tế/); assert.match(text(tree), /Không giới hạn/);
  assert.match(text(tree), /Đọc lại tài khoản và dung lượng để bắt đầu thay đổi tiếp theo/);
  assert.equal(nodes(tree).find(n => n.type === 'fieldset').props.disabled, true);
  button(tree, 'Đọc lại tài khoản và dung lượng').props.onClick(); render(); await settle(); tree = render();
  assert.equal(nodes(tree).find(n => n.type === 'fieldset').props.disabled, false);
  assert.equal(quotaCheckbox(tree, 'Không giới hạn dung lượng đĩa').props.checked, true);
  assert.doesNotMatch(text(tree), /Đọc lại tài khoản và dung lượng để bắt đầu thay đổi tiếp theo/); h.reset();
});

test('unlimited remains unconfirmed until actual applied limit is zero, with read-only retry', async () => {
  let tree = await select(await setup());
  quotaCheckbox(tree, 'Không giới hạn dung lượng đĩa').props.onChange({ target: { checked: true } }); tree = render();
  let writes = 0;
  h.api.setAccountQuota = async () => { writes++; observed = { ...account(), quota_revision: 1, disk_quota_override_bytes: 0 }; actualUsage = { ...usage(0), applied_disk_limit_bytes: plan.disk_bytes }; return { job_id: 'job_quota', status: 'accepted' }; };
  submit(tree); render(); await settle(); tree = render(); await settle(); tree = render();
  assert.equal(changes, 0); assert.equal(writes, 1); assert.match(text(tree), /Đọc lại kết quả quota/);
  actualUsage = usage(0); button(tree, 'Đọc lại kết quả quota').props.onClick(); render(); await settle(); tree = render();
  assert.equal(changes, 1); assert.equal(writes, 1); h.reset();
});

test('existing unlimited displays applied zero honestly, resets with null and can restore a finite ceiling', async () => {
  for (const mode of ['package', 'finite']) {
    let tree = await setup(); observed = { ...account(), quota_revision: 2, disk_quota_override_bytes: 0 }; actualUsage = usage(0); tree = await select(tree);
    assert.equal(quotaCheckbox(tree, 'Không giới hạn dung lượng đĩa').props.checked, true);
    assert.match(text(tree), /Hạn mức đang áp dụng0 MiB \/ Không giới hạn/);
    if (mode === 'package') {
      quotaCheckbox(tree, 'Bỏ quota riêng').props.onChange({ target: { checked: true } }); tree = render();
      assert.equal(quotaCheckbox(tree, 'Không giới hạn dung lượng đĩa').props.checked, false);
    } else {
      quotaCheckbox(tree, 'Không giới hạn dung lượng đĩa').props.onChange({ target: { checked: false } }); tree = setMiB(render(), '256');
    }
    let input; h.api.setAccountQuota = async (_csrf, _id, body) => { input = body; throw new h.ApiError(409); };
    submit(tree); render(); await settle(); render();
    assert.deepEqual(input, { expected_revision: 2, disk_bytes: mode === 'package' ? null : 268435456 }); h.reset();
  }
});

test('missing applied measurement cannot enable a mutation or claim desired limit as applied', async () => {
  let tree = await setup(); observed = { ...account(), disk_quota_override_bytes: 0 }; actualUsage = usage(0); delete actualUsage.applied_disk_limit_bytes;
  tree = await select(tree);
  assert.match(text(tree), /Hạn mức đang áp dụng0 MiB \/ Chưa xác định/);
  assert.match(text(tree), /Chưa có hạn mức kernel được xác nhận/);
  assert.equal(nodes(tree).find(n => n.type === 'fieldset').props.disabled, true);
  let writes = 0; h.api.setAccountQuota = async () => { writes++; };
  quotaCheckbox(tree, 'Bỏ quota riêng').props.onChange({ target: { checked: true } }); tree = render(); submit(tree); render(); await settle();
  assert.equal(writes, 0); h.reset();
});


test('real parent usage client preserves unlimited zero and still rejects zero package or inode limits', async () => {
  const previous = globalThis.fetch;
  try {
    globalThis.fetch = async () => new Response(JSON.stringify(usage(0)), { status: 200 });
    const value = await m.realApi.getUsage('host_1');
    assert.equal(value.disk_limit_bytes, 0); assert.equal(value.applied_disk_limit_bytes, 0); assert.ok(m.validSettingsUsage(value));
    for (const field of ['inodes_limit', 'plan_disk_limit_bytes', 'plan_inodes_limit']) {
      globalThis.fetch = async () => new Response(JSON.stringify({ ...usage(0), [field]: 0 }), { status: 200 });
      await assert.rejects(m.realApi.getUsage('host_1'), error => error.code === 'invalid_response');
    }
  } finally { globalThis.fetch = previous; }
});
