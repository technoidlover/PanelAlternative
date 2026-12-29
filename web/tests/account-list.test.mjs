import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const temp = fs.mkdtempSync(fileURLToPath(new URL('../node_modules/.account-list-test-', import.meta.url)));
const output = path.join(temp, 'accounts.cjs');
await esbuild.build({ stdin: {
  contents: `export {AccountsPage} from './src/pages/AccountsPage'; export {api} from './src/api/client';`,
  resolveDir: fileURLToPath(new URL('..', import.meta.url)),
}, bundle: true, platform: 'node', format: 'cjs', outfile: output,
plugins: [{ name: 'controlled-hook-scheduler', setup(build) {
  build.onResolve({ filter: /^react$/ }, args => args.importer.endsWith('AccountsPage.tsx') ? { path: 'hooks', namespace: 'account-test' } : undefined);
  build.onLoad({ filter: /.*/, namespace: 'account-test' }, () => ({ contents: `
    export const useState = value => globalThis.__accountHooks.state(value);
    export const useEffect = (fn, deps) => globalThis.__accountHooks.effect(fn, deps);
    export const useRef = value => globalThis.__accountHooks.ref(value);
    export const useId = () => globalThis.__accountHooks.id();`, loader: 'js' }));
} }] });
const { api, AccountsPage } = await import(pathToFileURL(output).href);
const realList = api.listAccounts;
const realExport = api.exportAccounts;
test.after(() => { delete globalThis.__accountHooks; fs.rmSync(temp, { recursive: true, force: true }); });
const account = (username = 'tenant') => ({ id: username, username, email: `${username}@example.test`, hostname: `${username}.test`, plan_name: 'basic', plan_version: 1, lifecycle: 'ready', restrictions: [], created_at: '2026-12-06T00:00:00Z' });
const response = (username = 'tenant', page = 1, total = 51) => ({ data: [account(username)], limit: 25, pagination: { page, per_page: 25, total, total_pages: Math.ceil(total / 25) } });
function nodes(tree) {
  if (Array.isArray(tree)) return tree.flatMap(nodes);
  if (!tree || typeof tree !== 'object') return [];
  return [tree, ...nodes(tree.props?.children)];
}
function text(tree) {
  if (Array.isArray(tree)) return tree.map(text).join('');
  if (tree === null || tree === undefined || typeof tree === 'boolean') return '';
  return typeof tree === 'object' ? text(tree.props?.children) : String(tree);
}
function mount(overrides = {}) {
  const slots = [], effects = []; let index = 0, dirty = true, tree;
  const props = { accounts: [], accountsLoading: false, accountsError: null, accountsRequestId: null, plans: [], scopes: ['hosting.read'], csrfToken: 'csrf', onRefresh() {}, onSelectAccount() {}, onJobAccepted() {}, ...overrides };
  const hooks = {
    ref(initial) { const i = index++; if (!(i in slots)) slots[i] = { current: initial }; return slots[i]; },
    state(initial) { const i = index++; if (!(i in slots)) slots[i] = typeof initial === 'function' ? initial() : initial; return [slots[i], value => { slots[i] = typeof value === 'function' ? value(slots[i]) : value; dirty = true; }]; },
    id() { return `test-${index++}`; },
    effect(fn, deps) { const i = index++, prev = slots[i]; if (!prev || deps.some((d, j) => !Object.is(d, prev.deps[j]))) { slots[i] = { deps, cleanup: prev?.cleanup }; effects.push(() => { slots[i].cleanup?.(); slots[i].cleanup = fn(); }); } },
  };
  const render = () => { globalThis.__accountHooks = hooks; let limit = 30; while (dirty) { assert.ok(limit--, 'render loop'); dirty = false; index = 0; tree = AccountsPage(props); effects.splice(0).forEach(fn => fn()); } return tree; };
  render();
  return { props, render, update(p) { Object.assign(props, p); dirty = true; render(); },
    all(predicate) { return nodes(render()).filter(predicate); },
    button(label) { const found = this.all(n => n.type === 'button' && text(n) === label); assert.equal(found.length, 1, label); return found[0]; },
    click(label) { const b = this.button(label); assert.ok(!b.props.disabled, `${label} disabled`); b.props.onClick?.(); render(); },
    field(type, value) { const input = this.all(n => n.type === 'input' && n.props.type === type)[0]; assert.ok(input); input.props.onChange({ target: { value } }); render(); },
    submitSearch() { this.all(n => n.type === 'form' && n.props.role === 'search')[0].props.onSubmit({ preventDefault() {} }); render(); },
    text() { return text(render()); },
    unmount() { for (const slot of slots) slot?.cleanup?.(); },
  };
}
function requests() {
  const calls = [];
  api.listAccounts = (signal, query) => new Promise((resolve, reject) => calls.push({ signal, query, resolve, reject }));
  return calls;
}
const settle = () => new Promise(resolve => setImmediate(resolve));

test('CSV API preserves filters and cancellation; rejects HTML, bad headers, oversize and partial success', async () => {
  const original = globalThis.fetch, calls = [], controller = new AbortController();
  let reply = () => new Response('id,username,domain,contact_email,package\r\nx,a,b,c,d\r\n', { headers: { 'Content-Type': 'text/csv; charset=utf-8' } });
  globalThis.fetch = async (url, options) => { calls.push({ url, options }); return reply(); };
  try {
    assert.ok((await realExport({ q: 'a&status=deleted', status: 'suspended' }, controller.signal)).size > 0);
    assert.match(calls[0].url, /q=a%26status%3Ddeleted&status=suspended/);
    assert.equal(calls[0].options.signal, controller.signal); assert.equal(calls[0].options.credentials, 'same-origin');
    for (const [body, status, type] of [['id,username,domain,contact_email,', 206, 'text/csv'], ['<html>Login</html>', 200, 'text/html'], ['incorrect', 200, 'text/csv'], ['x'.repeat(8*1024*1024+1), 200, 'text/csv']]) {
      reply = () => new Response(body, { status, headers: { 'Content-Type': type } });
      await assert.rejects(realExport({}), /hợp lệ|giới hạn/);
    }
    reply = () => new Response('private internal error', { status: 413 });
    await assert.rejects(realExport({}), /Thu hẹp bộ lọc/);
  } finally { globalThis.fetch = original; }
});

test('CSV UI binds submitted filters, guards double submit and aborts on unmount', async () => {
  const calls = requests(), saved = api.exportAccounts, oldWindow = globalThis.window;
  let request, exports = 0;
  globalThis.window = { setTimeout: () => 1, clearTimeout() {} };
  api.exportAccounts = (filters, signal) => { exports++; request = { filters, signal }; return new Promise(() => {}); };
  const view = mount();
  try {
    calls[0].resolve(response()); await settle();
    view.field('search', 'submitted'); view.submitSearch(); calls.at(-1).resolve(response()); await settle();
    view.field('search', 'unsubmitted');
    view.click('Xuất CSV');
    assert.deepEqual(request.filters, { q: 'submitted', status: 'all' });
    assert.equal(view.button('Đang xuất CSV…').props.disabled, true);
    view.button('Đang xuất CSV…').props.onClick(); assert.equal(exports, 1);
    view.unmount(); assert.equal(request.signal.aborted, true);
  } finally { api.exportAccounts = saved; globalThis.window = oldWindow; view.unmount(); }
});

test('listAccounts preserves legacy URL and signal, and safely serializes all server filters', async () => {
  const saved = globalThis.fetch, calls = [], controller = new AbortController();
  globalThis.fetch = async (url, options) => { calls.push({ url, options }); return new Response(JSON.stringify(response()), { status: 200, headers: { 'Content-Type': 'application/json' } }); };
  try {
    await realList(controller.signal);
    await realList(controller.signal, { status: 'all' });
    await realList(controller.signal, { q: '%_ A&B/đ', status: 'suspended', page: 9, per_page: 25 });
    assert.equal(calls[0].url, '/api/v1/hosting-accounts');
    assert.equal(calls[1].url, '/api/v1/hosting-accounts');
    const url = new URL(calls[2].url, 'https://local.test');
    assert.deepEqual(Object.fromEntries(url.searchParams), { q: '%_ A&B/đ', status: 'suspended', page: '9', per_page: '25' });
    assert.equal(calls[2].options.signal, controller.signal);
  } finally { globalThis.fetch = saved; }
});

test('initial fetch is 25 rows; typing waits for submit; changing filters aborts and hides old rows', async () => {
  const calls = requests(), view = mount();
  try {
    assert.deepEqual(calls[0].query, { q: '', status: 'all', page: 1, per_page: 25 });
    calls[0].resolve(response('first')); await settle();
    assert.match(view.text(), /first/); assert.match(view.text(), /51 tài khoản khớp/);
    view.field('search', '  percent%_  '); assert.equal(calls.length, 1);
    view.submitSearch(); assert.equal(calls.length, 2); assert.equal(calls[0].signal.aborted, true);
    assert.equal(calls[1].query.q, 'percent%_'); assert.doesNotMatch(view.text(), /first@example/);
    calls[1].resolve(response('second')); await settle();
    view.click('Trang sau'); assert.equal(calls[2].query.page, 2);
    calls[2].resolve(response('pageTwo', 2)); await settle();
    view.click('Đang khóa'); assert.equal(calls[3].query.page, 1); assert.equal(calls[3].query.status, 'suspended');
    assert.doesNotMatch(view.text(), /pageTwo/);
  } finally { view.unmount(); }
});

test('late responses cannot replace a newer query, even when the transport ignores abort', async () => {
  const calls = requests(), view = mount();
  try {
    view.click('Lỗi'); calls[1].resolve(response('newest')); await settle(); assert.match(view.text(), /newest/);
    calls[0].resolve(response('stale')); await settle(); assert.doesNotMatch(view.text(), /stale/); assert.match(view.text(), /newest/);
    view.click('Đã xóa'); view.click('Sẵn sàng');
    calls[2].reject(new Error('late failure')); calls[3].resolve(response('ready')); await settle();
    assert.match(view.text(), /ready/); assert.doesNotMatch(view.text(), /Không thể tải/);
  } finally { view.unmount(); }
});

test('failed queries clear rows and totals; retry and parent refresh fetch the active page and filter', async () => {
  let refreshes = 0; const calls = requests(), view = mount({ onRefresh() { refreshes++; } });
  try {
    calls[0].resolve(response('old')); await settle(); view.click('Đang khóa'); calls[1].reject(new Error('internal SQL detail must stay private')); await settle();
    assert.match(view.text(), /Không thể tải danh sách/); assert.doesNotMatch(view.text(), /internal SQL detail/); assert.doesNotMatch(view.text(), /old@example|51 tài khoản|Phân trang/);
    view.click('Thử lại'); assert.equal(refreshes, 1); assert.equal(calls[2].query.status, 'suspended');
    calls[2].resolve(response('refreshed')); await settle();
    view.update({ accountsLoading: true }); assert.doesNotMatch(view.text(), /refreshed/); assert.equal(calls[2].signal.aborted, true);
    view.update({ accountsLoading: false, accounts: [account('parent-update')] }); assert.equal(calls.length, 4); assert.equal(calls[3].query.status, 'suspended');
    calls[3].resolve(response('updated')); await settle(); assert.match(view.text(), /updated/);
  } finally { view.unmount(); }
});

test('empty pages offer backward navigation and clear filters resets search/status/page', async () => {
  const calls = requests(), view = mount();
  try {
    calls[0].resolve(response()); await settle(); view.click('Trang sau');
    calls[1].resolve({ ...response('unused', 2, 1), data: [] }); await settle();
    assert.match(view.text(), /Trang này không còn tài khoản/); assert.equal(view.button('Trang sau').props.disabled, true);
    view.click('Trang trước'); calls[2].resolve(response()); await settle();
    view.field('search', 'missing'); view.submitSearch(); calls[3].resolve({ ...response('unused', 1, 0), data: [] }); await settle();
    assert.match(view.text(), /Không tìm thấy tài khoản/); view.click('Xóa bộ lọc'); assert.deepEqual(calls[4].query, { q: '', status: 'all', page: 1, per_page: 25 });
  } finally { view.unmount(); }
});

test('initialCreate defaults closed, opens with permission, and never bypasses canCreate', () => {
  requests();
  for (const [initialCreate, scopes, expected] of [[undefined, ['hosting.create'], false], [true, ['hosting.create'], true], [true, ['hosting.read'], false]]) {
    const view = mount({ initialCreate, scopes });
    try { assert.equal(view.all(n => n.type === 'form' && n.props.noValidate).length, Number(expected)); assert.doesNotMatch(view.text(), /202 Accepted|control plane|Linux|hp_/); }
    finally { view.unmount(); }
  }
});

test('create retains validation, cleaned inputs, job notification, and refresh integration', async () => {
  requests(); let created, job, refreshes = 0;
  const saved = api.createAccount;
  api.createAccount = async (csrf, input) => { created = { csrf, input }; return { job_id: 'job', account_id: 'account' }; };
  const view = mount({ initialCreate: true, scopes: ['hosting.create'], onJobAccepted(...args) { job = args; }, onRefresh() { refreshes++; } });
  const submit = () => view.all(n => n.type === 'form' && n.props.noValidate)[0].props.onSubmit({ preventDefault() {} });
  try {
    await submit(); assert.equal(created, undefined); assert.match(view.text(), /Username phải/);
    const fields = view.all(n => n.type === 'input' && n.props.type !== 'search');
    [' tenant ', ' owner@example.test ', ' EXAMPLE.TEST ', ' basic '].forEach((value, i) => fields[i].props.onChange({ target: { value } })); view.render();
    await submit();
    assert.deepEqual(created, { csrf: 'csrf', input: { username: 'tenant', email: 'owner@example.test', hostname: 'example.test', plan_name: 'basic' } });
    assert.deepEqual(job, ['job', 'account', 'Tạo hosting tenant']); assert.equal(refreshes, 1);
    assert.equal(view.all(n => n.type === 'form' && n.props.noValidate).length, 0);
  } finally { api.createAccount = saved; view.unmount(); }
});

test('malformed pagination fails closed without rendering returned account rows', async () => {
  const calls = requests(), view = mount();
  try { calls[0].resolve({ ...response('unsafe'), pagination: { page: 1, per_page: 200, total: 999, total_pages: 1 } }); await settle(); assert.match(view.text(), /Không thể tải/); assert.doesNotMatch(view.text(), /unsafe|999 tài khoản/); }
  finally { view.unmount(); }
});

test('initial panel password is cleared from inputs and uncertain create replays the frozen payload/key despite catalog changes', async()=>{
 const old=api.createAccount,calls=[];const packagePlan={name:'basic',version:1,active:true,cpu_percent:100,memory_bytes:134217728,tasks_max:64,disk_bytes:134217728,inodes:4096};
 api.createAccount=async(csrf,input,key)=>{calls.push({csrf,input:{...input},key});if(calls.length===1)throw Error('offline');return{job_id:'job_fixture',account_id:'host_fixture',status:'accepted'};};
 const view=mount({initialCreate:true,plans:[packagePlan],scopes:['hosting.create','plans.read']});
 try{
  const inputs=view.all(n=>n.type==='input'&&['shop01','quantri@tenmien.test','shop01.example.test'].includes(n.props.placeholder));
  ['tenantpw','owner@example.test','tenantpw.example.test'].forEach((value,i)=>inputs[i].props.onChange({target:{value}}));view.render();
  view.all(n=>n.type==='input'&&n.props.type==='checkbox')[0].props.onChange({target:{checked:true}});view.render();
  const password='Fixture-Only-Password!123';view.all(n=>n.type==='input'&&n.props.type==='password').forEach(n=>n.props.onChange({target:{value:password}}));view.render();
  const submit=()=>view.all(n=>n.type==='form'&&n.props.noValidate)[0].props.onSubmit({preventDefault(){}});
  const first=submit();submit();await first;view.render();assert.equal(calls.length,1);assert.equal(calls[0].input.password,password);
  assert.ok(view.all(n=>n.type==='input'&&n.props.type==='password').every(n=>n.props.value===''));assert.match(view.text(),/Chưa xác định/);
  view.update({plans:[]});await submit();assert.equal(calls.length,2);assert.deepEqual(calls[0],calls[1]);assert.equal(view.all(n=>n.type==='form'&&n.props.noValidate).length,0);
 }finally{view.unmount();api.createAccount=old;}
});

test('credential change forgets the initial secret and discards an old create completion',async()=>{
 const old=api.createAccount;let finish,sent,accepted=0;
 api.createAccount=(csrf,input)=>{sent=input;return new Promise(resolve=>{finish=resolve;});};
 const view=mount({initialCreate:true,scopes:['hosting.create'],onJobAccepted(){accepted++;}});
 try{
  const fields=view.all(n=>n.type==='input'&&n.props.type!=='search'&&n.props.type!=='checkbox');['tenantpw','owner@example.test','tenantpw.example.test','basic'].forEach((value,i)=>fields[i].props.onChange({target:{value}}));view.render();
  view.all(n=>n.type==='input'&&n.props.type==='checkbox')[0].props.onChange({target:{checked:true}});view.render();view.all(n=>n.type==='input'&&n.props.type==='password').forEach(n=>n.props.onChange({target:{value:'Fixture-Only-Password!123'}}));view.render();
  const pending=view.all(n=>n.type==='form'&&n.props.noValidate)[0].props.onSubmit({preventDefault(){}});assert.ok(sent.password);view.update({csrfToken:'replacement'});assert.equal(sent.password,undefined);
  finish({job_id:'job_fixture',account_id:'host_fixture',status:'accepted'});await pending;view.render();assert.equal(accepted,0);assert.ok(view.all(n=>n.type==='input'&&n.props.type==='password').every(n=>!n.props.value));
 }finally{view.unmount();api.createAccount=old;}
});

test('navigation cannot discard an in-flight initial-password creation; guard releases after accepted result',async()=>{
 const old=api.createAccount;let guard,finish;api.createAccount=()=>new Promise(resolve=>{finish=resolve;});
 const view=mount({initialCreate:true,scopes:['hosting.create'],registerNavigationGuard(fn){guard=fn;return()=>{guard=undefined;};}});
 try{const fields=view.all(n=>n.type==='input'&&n.props.type!=='search'&&n.props.type!=='checkbox');['tenantguard','owner@example.test','tenantguard.example.test','basic'].forEach((value,i)=>fields[i].props.onChange({target:{value}}));view.render();const pending=view.all(n=>n.type==='form'&&n.props.noValidate)[0].props.onSubmit({preventDefault(){}});view.render();assert.equal(guard(),false);finish({job_id:'job_fixture',account_id:'host_fixture',status:'accepted'});await pending;view.render();assert.equal(guard(),true);}finally{view.unmount();api.createAccount=old;}
});

test('closing uncertain creation forces username lookup even when the same empty filter is already active',async()=>{
 const old=api.createAccount,calls=requests();api.createAccount=async()=>{throw Error('offline');};
 const view=mount({initialCreate:true,scopes:['hosting.create']});const empty={data:[],limit:25,pagination:{page:1,per_page:25,total:0,total_pages:0}};
 try{calls[0].resolve(empty);await settle();view.field('search','tenantlookup');view.submitSearch();calls.at(-1).resolve(empty);await settle();const fields=view.all(n=>n.type==='input'&&n.props.type!=='search'&&n.props.type!=='checkbox');['tenantlookup','owner@example.test','tenantlookup.example.test','basic'].forEach((value,i)=>fields[i].props.onChange({target:{value}}));view.render();await view.all(n=>n.type==='form'&&n.props.noValidate)[0].props.onSubmit({preventDefault(){}});view.render();const before=calls.length;view.click('Đóng và tra cứu tài khoản');assert.equal(calls.length,before+1);assert.equal(calls.at(-1).query.q,'tenantlookup');}finally{view.unmount();api.createAccount=old;}
});
