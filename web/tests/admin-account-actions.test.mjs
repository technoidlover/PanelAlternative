import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const root = fileURLToPath(new URL('..', import.meta.url));
const temp = fs.mkdtempSync(path.join(root, 'node_modules/.admin-account-actions-'));
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));
const output = path.join(temp, 'actions.cjs');
await esbuild.build({ stdin: { contents: `export * from './src/utils/adminAccountActions';
 import React from 'react';import {renderToStaticMarkup} from 'react-dom/server';import {AdminAccountActionsPage} from './src/pages/AdminAccountActionsPage';
 export const page=props=>renderToStaticMarkup(React.createElement(AdminAccountActionsPage,props));`, resolveDir: root }, bundle: true, platform: 'node', format: 'cjs', outfile: output, loader: { '.css': 'empty' } });
const m = await import(pathToFileURL(output).href);
const plan = { name: 'basic', version: 1, active: true, cpu_percent: 100, memory_bytes: 268435456, tasks_max: 64, disk_bytes: 134217728, inodes: 8192 };
const target = { ...plan, name: 'business', version: 2, cpu_percent: 200, memory_bytes: 536870912 };
const account = (i = 1) => ({ id: `host_${i}`, username: `tenant${i}`, hostname: `tenant${i}.example.test`, email: 'owner@example.test', plan_name: plan.name,
  plan_version: plan.version, plan: { ...plan }, lifecycle: 'ready', restrictions: [], created_at: '2026-12-08T00:00:00Z' });
const job = (change = {}) => ({ id: 'job_fixture', account_id: 'host_1', operation: 'apply', status: 'succeeded', attempts: 1, error: '', created_at: '2026-12-08T00:00:00Z', ...change });
const response = (data, page = 1, total = data.length) => ({ data, pagination: { page, per_page: 25, total, total_pages: Math.ceil(total / 25) } });
const request = (action, extra = {}) => ({ action, account: account(), idempotencyKey: 'frozen_key', ...extra });

test('quota changes invalidate stale preflight and package change requires explicit override reset on schema4 metadata',()=>{
 const before={...account(),disk_quota_override_bytes:9437184,quota_revision:1};
 assert.notEqual(m.actionAccountFingerprint(before),m.actionAccountFingerprint({...before,quota_revision:2}));
 const frozen=request('change-plan',{account:before,plan:target});
 const applied={...before,plan_name:target.name,plan_version:target.version,plan:target,quota_revision:2};
 assert.equal(m.accountActionObserved(frozen,applied),false);
 assert.equal(m.accountActionObserved(frozen,{...applied,disk_quota_override_bytes:null}),true);
});

test('native metadata validators bind account, job operation, accepted response and pagination', () => {
  assert.ok(m.validActionAccount(account(), 'host_1'));
  for (const patch of [{ id: 'host_foreign' }, { plan: null }, { restrictions: ['x', 'x'] }, { lifecycle: 'suspended' }, { plan_version: 2 }]) assert.equal(m.validActionAccount({ ...account(), ...patch }, 'host_1'), false);
  assert.ok(m.validActionAccounts(response(Array.from({ length: 25 }, (_, i) => account(i)), 2, 57), 2));
  assert.equal(m.validActionAccounts(response([account()], 2, 57), 2), false);
  assert.equal(m.validActionAccounts(response([account(), account()]), 1), false);
  assert.ok(m.validActionAccepted({ job_id: 'job_fixture', status: 'accepted' }, 'host_1'));
  for (const value of [null, { job_id: '', status: 'accepted' }, { job_id: 'job_fixture', status: 'succeeded' }, { job_id: 'job_fixture', account_id: 'foreign', status: 'accepted' }]) assert.equal(m.validActionAccepted(value, 'host_1'), false);
  assert.ok(m.validActionJob(job(), 'host_1', 'job_fixture', 'apply'));
  assert.equal(m.validActionJob(job(), 'foreign', 'job_fixture', 'apply'), false);
  assert.equal(m.validActionJob(job(), 'host_1', 'job_wrong', 'apply'), false);
  assert.equal(m.validActionJob(job(), 'host_1', 'job_fixture', 'delete'), false);
});

test('verification needs correct plan limits, independent restrictions and a deleted tombstone', () => {
  const before = { ...account(), restrictions: ['admin_suspended', 'billing_suspended'] };
  const change = request('change-plan', { account: before, plan: target });
  const applied = { ...before, plan_name: target.name, plan_version: target.version, plan: target };
  assert.ok(m.accountActionObserved(change, applied));
  assert.equal(m.accountActionObserved(change, { ...applied, lifecycle: 'provisioning' }), false);
  assert.equal(m.accountActionObserved(change, { ...applied, restrictions: [] }), false);
  assert.equal(m.accountActionObserved(change, { ...applied, plan: { ...target, cpu_percent: 100 } }), false);
  assert.ok(m.accountActionObserved(change, { ...applied, restrictions: [...before.restrictions, 'disk_over_limit'] }));
  const unlock = request('suspension', { account: before, reason: 'billing_suspended', suspend: false });
  assert.ok(m.accountActionObserved(unlock, { ...before, restrictions: ['admin_suspended'] }));
  assert.equal(m.accountActionObserved(unlock, { ...before, restrictions: [] }), false);
  assert.equal(m.accountActionObserved(request('terminate'), { ...account(), lifecycle: 'deleting' }), false);
  assert.ok(m.accountActionObserved(request('terminate'), { ...account(), lifecycle: 'deleted' }));
  assert.ok(m.accountActionBlocked('terminate', account(), [job({ status: 'queued' })]));
  assert.ok(m.accountActionBlocked('change-plan', { ...account(), lifecycle: 'deleting' }, []));
  assert.equal(m.accountActionBlocked('terminate', { ...account(), lifecycle: 'deleting' }, []), false);
});

test('dedicated headings and initial permission/loading states preserve the WHM contract', () => {
  for (const action of ['change-plan', 'suspension', 'terminate']) {
    const html = m.page({ action, plans: [plan, target], scopes: ['*'], csrfToken: 'csrf' });
    assert.ok(html.includes(`<h1>${m.ADMIN_ACCOUNT_ACTION_TITLES[action]}</h1>`)); assert.match(html, /Đang kiểm tra phiên/);
    assert.doesNotMatch(html, /Thông tin tài khoản|type="checkbox"/);
  }
  assert.match(m.page({ action: 'terminate', plans: [], scopes: ['hosting.read'], csrfToken: 'csrf' }), /Cần quyền đọc tài khoản/);
});

const harnessOutput = path.join(temp, 'harness.cjs');
await esbuild.build({ stdin: { contents: `export {AdminAccountActionsPage} from './src/pages/AdminAccountActionsPage';export * from 'hooks';export {api,ApiError} from 'mock-client';`, resolveDir: root }, bundle: true, platform: 'node', format: 'cjs', outfile: harnessOutput, loader: { '.css': 'empty' }, plugins: [{ name: 'action-hooks', setup(build) {
  build.onResolve({ filter: /^(react|react\/jsx-runtime|hooks|mock-client)$/ }, args => ({ path: args.path, namespace: 'mock' }));
  build.onResolve({ filter: /api\/client$/ }, () => ({ path: 'mock-client', namespace: 'mock' }));
  build.onLoad({ filter: /.*/, namespace: 'mock' }, args => ({ contents: args.path === 'mock-client' ? `let n=0;export const api={};export const newIdempotencyKey=()=>('fixture_key_'+ ++n);export class ApiError extends Error{constructor(status){super();this.status=status;}}` :
    args.path === 'react/jsx-runtime' ? `export const jsx=(type,props)=>({type,props});export const jsxs=jsx;export const Fragment='fragment';` :
      args.path === 'react' ? `export {useState,useRef,useEffect} from 'hooks';` :
        `let values=[],effects=[],cursor=0,pending=[];export function reset(){for(const e of effects)e?.cleanup?.();values=[];effects=[];pending=[];cursor=0;}
         export function useState(initial){const i=cursor++;if(!(i in values))values[i]=initial;return [values[i],v=>{values[i]=typeof v==='function'?v(values[i]):v;}];}
         export function useRef(initial){const i=cursor++;if(!(i in values))values[i]={current:initial};return values[i];}
         export function useEffect(fn,deps){const i=cursor++,old=effects[i];if(!old||deps.some((v,k)=>v!==old.deps[k])){old?.cleanup?.();effects[i]={deps};pending.push(()=>{effects[i].cleanup=fn();});}}
         export function render(component){cursor=0;const tree=component();const work=pending;pending=[];for(const fn of work)fn();return tree;}` }));
} }] });
const h = await import(pathToFileURL(harnessOutput).href);
const nodes = tree => tree == null || typeof tree !== 'object' ? [] : Array.isArray(tree) ? tree.flatMap(nodes) : [tree, ...nodes(tree.props?.children)];
const text = tree => tree == null || typeof tree === 'boolean' ? '' : typeof tree !== 'object' ? String(tree) : Array.isArray(tree) ? tree.map(text).join('') : text(tree.props?.children);
const button = (tree, label) => nodes(tree).find(n => n.type === 'button' && text(n) === label);
const buttons = (tree, label) => nodes(tree).filter(n => n.type === 'button' && text(n) === label);
const settle = () => new Promise(resolve => setImmediate(resolve));
let props, render, calls, accepted, completed, observed;
async function setup(action = 'change-plan', scopes = ['*']) {
  h.reset(); calls = []; accepted = []; completed = 0; observed = account();
  props = { action, scopes, csrfToken: 'csrf', plans: [plan, target], onJobAccepted: (...args) => accepted.push(args), onCompleted: () => completed++ };
  render = () => h.render(() => h.AdminAccountActionsPage(props));
  h.api.getSession = async () => ({ role: 'admin', scopes, csrf_token: props.csrfToken });
  h.api.listAccounts = async (_signal, params) => { calls.push(['list', params]); return response([account()]); };
  h.api.getAccount = async () => observed;
  h.api.listJobs = async () => ({ data: [] });
  h.api.getJob = async () => job();
  render(); await settle(); render(); await settle(); return render();
}
async function select(tree) { button(tree, 'Chọn tài khoản').props.onClick(); render(); await settle(); return render(); }
function choosePlan(tree, name = 'business') { nodes(tree).find(n => n.type === 'select').props.onChange({ target: { value: name } }); return render(); }
function submit(tree) { nodes(tree).filter(n => n.type === 'form').at(-1).props.onSubmit({ preventDefault() {} }); }

test('wrong roles and missing permissions never list accounts or mutate', async () => {
  assert.equal(m.accountActionAllowed('change-plan', ['hosting.read', 'hosting.change_plan']), false);
  assert.ok(m.accountActionAllowed('change-plan', ['hosting.read', 'hosting.change_plan', 'plans.read']));
  assert.ok(m.accountActionAllowed('suspension', ['hosting.read', 'hosting.suspend']));
  assert.equal(m.validActionAccount({ ...account(), plan: { ...plan, cpu_percent: 0 } }), false);
  let tree = await setup('terminate', ['hosting.read']); assert.equal(calls.length, 0); assert.match(text(tree), /Cần quyền/);
  tree = await setup('terminate'); h.api.getSession = async () => ({ role: 'user', hosting: account(), scopes: ['*'], csrf_token: 'new' });
  props = { ...props, csrfToken: 'new' }; render(); await settle(); tree = render();
  assert.match(text(tree), /Cần phiên quản trị toàn cục/); assert.doesNotMatch(text(tree), /Chọn tài khoản/);
  h.reset();
});

test('chooser uses server pagination and literal search, clears old rows and aborts superseded reads', async () => {
  let tree = await setup();
  const reads = []; h.api.listAccounts = (signal, params) => new Promise(resolve => reads.push({ signal, params, resolve }));
  nodes(tree).find(n => n.type === 'input' && n.props.type === 'search').props.onChange({ target: { value: '%_literal' } });
  tree = render(); nodes(tree).find(n => n.type === 'form').props.onSubmit({ preventDefault() {} }); tree = render();
  assert.equal(reads[0].params.q, '%_literal'); assert.equal(reads[0].params.per_page, 25); assert.doesNotMatch(text(tree), /tenant1\.example/);
  reads[0].resolve(response(Array.from({ length: 25 }, (_, i) => account(i + 1)), 1, 57)); await settle(); tree = render();
  button(tree, 'Trang sau').props.onClick(); tree = render(); assert.ok(reads[0].signal.aborted); assert.equal(reads[1].params.page, 2);
  assert.doesNotMatch(text(tree), /tenant1\.example/); reads[1].resolve(response(Array.from({ length: 25 }, (_, i) => account(i + 26)), 2, 57));
  await settle(); tree = render(); assert.match(text(tree), /tenant26/); assert.equal(buttons(tree, 'Chọn tài khoản').length, 25);
  h.reset();
});

test('uncertain mutation retries use frozen payload/key, block doubles and wait for job plus observed state', async () => {
  let tree = await select(await setup()); tree = choosePlan(tree); const mutations = [];
  h.api.changePlan = async (...args) => { mutations.push(args); if (mutations.length === 1) throw new TypeError('network'); return { job_id: 'job_fixture', account_id: 'host_1', status: 'accepted' }; };
  let finishJob; h.api.getJob = () => new Promise(resolve => { finishJob = resolve; });
  submit(tree); submit(tree); render(); await settle(); tree = render();
  assert.equal(mutations.length, 1); assert.match(text(tree), /Chưa xác định/); assert.equal(completed, 0);
  button(tree, 'Gửi lại cùng yêu cầu').props.onClick(); render(); await settle(); tree = render();
  assert.equal(mutations.length, 2); assert.deepEqual(mutations[0], mutations[1]); assert.equal(mutations[1][2], 'business'); assert.match(mutations[1][3], /fixture_key_/);
  assert.equal(accepted.length, 1); assert.equal(completed, 0); assert.doesNotMatch(text(tree), /Đã hoàn tất/);
  observed = { ...account(), plan_name: target.name, plan_version: target.version, plan: target };
  finishJob(job()); await settle(); tree = render(); assert.match(text(tree), /Đã hoàn tất/); assert.equal(completed, 1);
  h.reset();
});

test('stale account preflight and cross-account jobs cannot become success or send a new mutation', async () => {
  let tree = await select(await setup()); tree = choosePlan(tree); let mutations = 0;
  h.api.changePlan = async () => { mutations++; return { job_id: 'job_fixture', status: 'accepted' }; };
  observed = { ...account(), restrictions: ['admin_suspended'] }; submit(tree); render(); await settle(); tree = render();
  assert.equal(mutations, 0); assert.match(text(tree), /dữ liệu đã thay đổi/);
  tree = await select(await setup()); tree = choosePlan(tree); mutations = 0;
  h.api.changePlan = async () => { mutations++; return { job_id: 'job_fixture', status: 'accepted' }; };
  h.api.getJob = async () => job({ account_id: 'host_foreign' }); submit(tree); render(); await settle(); tree = render(); await settle(); tree = render();
  assert.equal(mutations, 1); assert.equal(completed, 0); assert.match(text(tree), /Đọc lại kết quả tác vụ/);
  button(tree, 'Đọc lại kết quả tác vụ').props.onClick(); render(); await settle(); render(); assert.equal(mutations, 1);
  h.reset();
});

test('suspension scopes preserve admin lock and termination requires exact username plus deleted readback', async () => {
  let tree = await select(await setup('suspension', ['hosting.read', 'hosting.suspend']));
  assert.equal(buttons(tree, 'Tạm khóa')[1].props.disabled, true);
  const mutations = []; h.api.suspendAccount = async (...args) => { mutations.push(args); return { job_id: 'job_fixture', status: 'accepted' }; };
  button(tree, 'Tạm khóa').props.onClick(); render(); await settle(); tree = render(); await settle(); tree = render();
  assert.equal(mutations[0][2], 'billing_suspended'); assert.equal(completed, 0); assert.match(text(tree), /Đọc lại kết quả tác vụ/);
  tree = await select(await setup('terminate')); let deleted = 0;
  h.api.deleteAccount = async () => { deleted++; return { job_id: 'job_fixture', status: 'accepted' }; };
  const confirm = value => { nodes(tree).find(n => n.type === 'input' && n.props.autoComplete === 'off').props.onChange({ target: { value } }); tree = render(); };
  confirm(' tenant1'); submit(tree); assert.equal(deleted, 0); confirm('tenant1');
  h.api.getJob = async () => job({ operation: 'delete' });
  submit(tree); render(); await settle(); tree = render(); await settle(); tree = render(); assert.equal(deleted, 1); assert.equal(completed, 0);
  observed = { ...account(), lifecycle: 'deleted' };
  button(tree, 'Đọc lại kết quả tác vụ').props.onClick(); render(); await settle(); tree = render();
  assert.equal(deleted, 1); assert.equal(completed, 1); assert.match(text(tree), /Đã hoàn tất/); h.reset();
});

test('late reads and accepted responses after unmount or action change are discarded', async () => {
  let tree = await select(await setup()); tree = choosePlan(tree);
  let resolveMutation; h.api.changePlan = () => new Promise(resolve => { resolveMutation = resolve; });
  submit(tree); render(); await settle(); h.reset(); resolveMutation({ job_id: 'job_fixture', status: 'accepted' }); await settle();
  assert.equal(accepted.length, 0); assert.equal(completed, 0);
  tree = await setup(); let finishDetail; h.api.getAccount = () => new Promise(resolve => { finishDetail = resolve; });
  button(tree, 'Chọn tài khoản').props.onClick(); render(); props = { ...props, action: 'terminate' }; render();
  finishDetail(account()); await settle(); tree = render(); assert.doesNotMatch(text(tree), /Áp dụng gói mới/); h.reset();
});

test('selection advances to the focused action step; switching accounts returns to a fresh chooser', async () => {
 let tree=await select(await setup());
 assert.equal(nodes(tree).filter(n=>n.type==='input'&&n.props.type==='search').length,0);
 assert.equal(buttons(tree,'Chọn tài khoản').length,0);
 button(tree,'Chọn tài khoản khác').props.onClick();render();await settle();tree=render();
 assert.equal(nodes(tree).filter(n=>n.type==='input'&&n.props.type==='search').length,1);
 assert.equal(buttons(tree,'Chọn tài khoản').length,1);h.reset();
});
