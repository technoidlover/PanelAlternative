import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const root = fileURLToPath(new URL('..', import.meta.url));
const temp = fs.mkdtempSync(path.join(root, 'node_modules/.admin-services-'));
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));
const output = path.join(temp, 'services.cjs');
await esbuild.build({ stdin: { contents: `export * from './src/utils/adminServices'; export {api} from './src/api/client';
 import React from 'react'; import {renderToStaticMarkup} from 'react-dom/server';
 import {AdminServicesPage,ServiceTable} from './src/pages/AdminServicesPage';
 export const page=p=>renderToStaticMarkup(React.createElement(AdminServicesPage,p));
 export const table=rows=>renderToStaticMarkup(React.createElement(ServiceTable,{rows,disabled:false,onAction:()=>{}}));`, resolveDir: root },
 bundle: true, platform: 'node', format: 'cjs', outfile: output, loader: { '.css': 'empty' } });
const m = await import(pathToFileURL(output).href);
const date = '2026-12-09T00:00:00Z';
const service = (change = {}) => ({ id: 'nginx', label: 'NGINX Web Server', unit: 'nginx.service', load: 'loaded', active: 'active', sub: 'running', enabled: 'enabled', status: 'available', actions: ['start', 'stop', 'restart', 'reload'], ...change });
const op = (status = 'queued', change = {}) => ({ id: 'svc_fixture', service: 'nginx', action: 'restart', status, error: '', created_at: date, updated_at: date, ...change });

test('service and operation metadata validate without fabricating state', () => {
 assert.ok(m.validAdminServicesResponse({ data: [], collected_at: date }));
 assert.ok(m.validAdminServicesResponse({ data: [service()], collected_at: date }));
 for (const value of [null, {}, { data: [service(), service()], collected_at: date }, { data: [service({ active: null })], collected_at: date }, { data: [], collected_at: 'today' }]) assert.equal(m.validAdminServicesResponse(value), false);
 for (const status of ['queued', 'running', 'succeeded', 'failed', 'uncertain']) assert.ok(m.validAdminServiceAction(op(status), 'svc_fixture'));
 assert.equal(m.validAdminServiceAction(op(), 'foreign'), false);
 assert.equal(m.validAdminServiceAction(op('done')), false);
 assert.equal(m.validAdminServiceAction(op('queued', { action: 'enable' })), false);
 assert.ok(m.validAdminServiceActionsResponse({ data: [op()] }));
 assert.equal(m.validAdminServiceActionsResponse({ data: [op(), op()] }), false);
 assert.equal(m.validAdminServiceActionAccepted({ operation_id: 'svc_fixture', status: 'succeeded' }), false);
 assert.ok(m.validAdminServiceActionAccepted({ operation_id: 'svc_fixture', status: 'queued' }));
});
test('allowed actions honor backend metadata, native availability and reload restrictions', () => {
 assert.deepEqual(m.allowedServiceActions(service({ actions: ['stop', 'future'] })), ['stop']);
 assert.deepEqual(m.allowedServiceActions(service({ actions: [] })), []);
 for (const status of ['unavailable', 'not_found']) assert.deepEqual(m.allowedServiceActions(service({ status })), []);
 for (const id of ['hosting-control', 'native-agent']) assert.deepEqual(m.allowedServiceActions(service({ id })), []);
 assert.deepEqual(m.allowedServiceActions(service({ id: 'mariadb', actions: ['start','stop','restart'] })), ['start', 'stop', 'restart']);
 assert.ok(m.allowedServiceActions(service({ id: 'postfix' })).includes('reload'));
 assert.deepEqual(m.allowedServiceActions(service({id:'postgresql',actions:['start','reload']})),['start','reload']);
 assert.deepEqual(m.allowedServiceActions(service({actions:undefined})),[]);
 assert.equal(m.allowedServiceActions(service({ actions: undefined })).includes('reload'), false);
 assert.deepEqual(m.filterAdminServices([service(), service({ id: 'postfix', active: 'failed' })], 'postfix', 'failed').map(s => s.id), ['postfix']);
 assert.equal(m.filterAdminServices([service()], '', 'inactive').length, 0);
});
test('every mutation requires exact service confirmation, read/manage scopes and CSRF', () => {
 for (const action of ['start', 'stop', 'restart', 'reload']) {
  assert.ok(m.canSubmitServiceAction(service(), action, 'nginx', ['server.read', 'server.manage'], 'csrf'));
  for (const typed of ['', 'NGINX', 'nginx ', ' nginx']) assert.equal(m.canSubmitServiceAction(service(), action, typed, ['*'], 'csrf'), false);
  for (const scopes of [[], ['hosting.read', 'hosting.manage'], ['server.read'], ['server.manage']]) assert.equal(m.canSubmitServiceAction(service(), action, 'nginx', scopes, 'csrf'), false);
  assert.equal(m.canSubmitServiceAction(service(), action, 'nginx', ['*'], ''), false);
 }
 assert.match(m.page({ scopes: [], csrfToken: '' }), /Cần quyền server.read/);
 assert.doesNotMatch(m.page({ scopes: ['server.read'], csrfToken: '' }), /Xác nhận/);
 const html = m.table([service(), service({ id: 'missing', status: 'not_found' })]);
 assert.match(html, /scope="col"/); assert.match(html, /data-label="Thao tác"/);
 assert.match(html, /Không tìm thấy/); assert.match(html, /Không có thao tác khả dụng/);
 assert.doesNotMatch(html, /type="checkbox"|monitor/i);
});
test('202 queued is not completion: polling observes native success before returning', async () => {
 const states = ['queued', 'running', 'succeeded'], updates = [], delays = [];
 const result = await m.pollServiceOperation(async () => op(states.shift()), { id: 'svc_fixture', service: 'nginx', action: 'restart' }, new AbortController().signal,
  value => updates.push(value.status), { delay: async ms => { delays.push(ms); } });
 assert.equal(result.status, 'succeeded'); assert.deepEqual(updates, ['queued', 'running', 'succeeded']); assert.deepEqual(delays, [1500, 1500]);
});
test('polling is bounded; errors, failures and uncertain journals never cause automatic resend', async () => {
 let reads = 0;
 await assert.rejects(m.pollServiceOperation(async () => { reads++; return op(); }, { id: 'svc_fixture' }, new AbortController().signal, () => {}, { maxReads: 3, delay: async () => {} }), /poll_limit/);
 assert.equal(reads, 3);
 for (const status of ['failed', 'uncertain']) {
  reads = 0;
  const result = await m.pollServiceOperation(async () => { reads++; return op(status, { error: 'native journal error' }); }, { id: 'svc_fixture' }, new AbortController().signal, () => {});
  assert.equal(reads, 1); assert.equal(result.status, status);
 }
 reads = 0;
 await assert.rejects(m.pollServiceOperation(async () => { reads++; throw new Error('forbidden'); }, { id: 'svc_fixture' }, new AbortController().signal, () => {}), /forbidden/);
 assert.equal(reads, 1);
 await assert.rejects(m.pollServiceOperation(async () => op('succeeded', { service: 'postfix' }), { id: 'svc_fixture', service: 'nginx' }, new AbortController().signal, () => {}), /invalid_response/);
});
test('credential changes/unmount cancel pending reads and sleep; hanging reads time out', async () => {
 const controller = new AbortController(); let requestSignal;
 const pending = m.serviceRead(signal => { requestSignal = signal; return new Promise(() => {}); }, controller.signal);
 controller.abort(); await assert.rejects(pending, /read_aborted/); assert.equal(requestSignal.aborted, true);
 const timeout = new AbortController();
 await assert.rejects(m.serviceRead(() => new Promise(() => {}), timeout.signal, 5), /read_timeout/);
 const sleepController = new AbortController(); const sleep = m.servicePollDelay(60000, sleepController.signal); sleepController.abort(); await assert.rejects(sleep, /poll_aborted/);
 let calls = 0;
 await assert.rejects(m.pollServiceOperation(async () => { calls++; return op(); }, { id: 'svc_fixture' }, controller.signal, () => {}), /poll_aborted/);
 assert.equal(calls, 0);
});

test('integrated API client uses exact 202, frozen input/key, CSRF, safe URLs and abort signals', async () => {
 const original = globalThis.fetch, signal = new AbortController().signal;
 try {
  globalThis.fetch = async (url, options) => {
   assert.equal(url, '/api/v1/admin/services'); assert.equal(options.method, 'GET'); assert.equal(options.signal, signal); assert.equal(options.credentials, 'same-origin');
   return Response.json({ data: [service()], collected_at: date });
  };
  await m.api.getAdminServices(signal);
  globalThis.fetch = async (url, options) => {
   assert.equal(url, '/api/v1/admin/service-actions?limit=25'); assert.equal(options.signal, signal);
   return Response.json({ data: [op()] });
  };
  await m.api.getAdminServiceActions(25, signal);
  globalThis.fetch = async (url, options) => {
   assert.equal(url, '/api/v1/admin/service-actions/svc_fixture'); assert.equal(options.signal, signal);
   return Response.json(op());
  };
  await m.api.getAdminServiceAction('svc_fixture', signal);
  const input = Object.freeze({ service: 'nginx', action: 'restart', confirmation: 'nginx' });
  globalThis.fetch = async (url, options) => {
   assert.equal(url, '/api/v1/admin/service-actions'); assert.equal(options.method, 'POST');
   assert.equal(options.headers['X-CSRF-Token'], 'csrf'); assert.equal(options.headers['Idempotency-Key'], 'frozen-key'); assert.deepEqual(JSON.parse(options.body), input);
   return Response.json({ operation_id: 'svc_fixture', status: 'queued' }, { status: 202 });
  };
  assert.equal((await m.api.createAdminServiceAction('csrf', input, 'frozen-key')).status, 'queued');
  globalThis.fetch = async () => Response.json({ operation_id: 'svc_fixture', status: 'queued' });
  await assert.rejects(m.api.createAdminServiceAction('csrf', input, 'frozen-key'), e => e.code === 'invalid_response');
  globalThis.fetch = async () => Response.json({ code: 'forbidden', error: 'scope denied' }, { status: 403 });
  await assert.rejects(m.api.getAdminServices(), e => e.status === 403);
 } finally { globalThis.fetch = original; }
});

// Optional real-browser integration: set ADMIN_SERVICES_PLAYWRIGHT to a Playwright
// module path. Nothing is installed and no shared application files are modified.
test('desktop/mobile UI: confirmation, role, fresh reads, errors, terminal journal and stale credentials', { skip: !process.env.ADMIN_SERVICES_PLAYWRIGHT }, async () => {
 const { chromium } = await import(pathToFileURL(process.env.ADMIN_SERVICES_PLAYWRIGHT).href);
 const bundle = path.join(temp, 'browser.js');
 await esbuild.build({ stdin: { contents: `import React from 'react';import {createRoot} from 'react-dom/client';import {AdminServicesPage} from './src/pages/AdminServicesPage';
 const root=createRoot(document.getElementById('root'));window.renderServices=props=>root.render(React.createElement(AdminServicesPage,props));window.unmountServices=()=>root.unmount();`, resolveDir: root },
  bundle: true, format: 'iife', outfile: bundle, loader: { '.css': 'css' }, plugins: [{ name: 'fixture-client', setup(build) {
   build.onResolve({ filter: /api\/client$/ }, () => ({ path: 'client', namespace: 'fixture' }));
   build.onLoad({ filter: /.*/, namespace: 'fixture' }, () => ({ contents: `export class ApiError extends Error {constructor(status,code,message){super(message);this.status=status;this.code=code;}}
export const hasScope=(scopes,s)=>scopes.includes('*')||scopes.includes(s);export const newIdempotencyKey=()=>crypto.randomUUID();export const api=new Proxy({}, {get:(_,name)=>(...args)=>window.__client[name](...args)});` }));
  } }] });
 const browser = await chromium.launch({ channel: 'chrome', headless: true });
 try {
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
  await page.route('http://localhost/services-fixture', route => route.fulfill({ contentType: 'text/html', body: '<div id="root"></div>' }));
  await page.goto('http://localhost/services-fixture');
  page.setDefaultTimeout(10000);
  await page.setContent('<meta name="viewport" content="width=device-width"><div id="root"></div>');
  for (const css of ['app.css', 'themes.css', 'whm-shell.css']) await page.addStyleTag({ path: path.join(root, 'src/styles', css) });
  await page.addStyleTag({ content: 'body{margin:24px;overflow:auto}#root{min-width:0}.data-table{table-layout:fixed}.sr-only{position:absolute;width:1px;height:1px;overflow:hidden}' });
  await page.addStyleTag({ path: path.join(temp, 'browser.css') });
  await page.evaluate(({ row, operation, date }) => {
   window.fixture = { row, operation, date, role: 'admin', csrf: 'csrf', scopes: ['*'], states: ['queued', 'running', 'succeeded'], posts: [], reads: 0, serviceReads: 0, history: [], empty: false, failRead: false, holdFresh: false };
   const f = window.fixture;
   window.__client = {
    getSession: async () => ({ role: f.role, csrf_token: f.csrf, scopes: f.scopes }),
    getAdminServices: async () => { f.serviceReads++; if(f.holdFresh && f.serviceReads >= 3) await new Promise(resolve => { f.releaseFresh=resolve; }); return { data: f.empty ? [] : [f.row], collected_at: date }; },
    getAdminServiceActions: async () => ({ data: f.history }),
    getAdminServiceAction: async (_, signal) => { f.reads++; if(f.failRead) throw Error('read failure'); if(f.holdOp) { f.opSignal=signal; await new Promise(resolve => {f.releaseOp=resolve;}); } return { ...f.operation, status: f.states.length > 1 ? f.states.shift() : f.states[0] }; },
    createAdminServiceAction: async (...args) => { f.posts.push(args); return { operation_id: f.operation.id, status: 'queued' }; },
   };
  }, { row: service(), operation: op(), date });
  await page.addScriptTag({ path: bundle });
  const render = props => page.evaluate(props => window.renderServices(props), props);
  const props = { scopes: ['*'], csrfToken: 'csrf' };
  await render(props);
  await page.getByRole('button', { name: 'Khởi động lại NGINX Web Server', exact: true }).waitFor();
  await page.evaluate(() => { window.fixture.holdFresh = true; });
  await page.getByRole('button', { name: 'Khởi động lại NGINX Web Server', exact: true }).click();
  await page.getByLabel('Mã dịch vụ', { exact: true }).fill('nginx ');
  assert.equal(await page.getByRole('button', { name: 'Xác nhận khởi động lại', exact: true }).isDisabled(), true);
  await page.getByLabel('Mã dịch vụ', { exact: true }).fill('nginx');
  await page.getByRole('button', { name: 'Xác nhận khởi động lại', exact: true }).click();
  await page.waitForFunction(() => window.fixture.reads >= 1);
  assert.doesNotMatch(await page.locator('#root').innerText(), /Thành công\. Đã đọc lại/);
  await page.waitForFunction(() => !!window.fixture.releaseFresh);
  assert.equal(await page.getByRole('button', { name: 'Làm mới', exact: true }).isDisabled(), true);
  await page.evaluate(() => window.fixture.releaseFresh());
  await page.getByText('Thành công. Đã đọc lại trạng thái dịch vụ mới từ máy chủ.', { exact: true }).waitFor();
  const posts = await page.evaluate(() => window.fixture.posts);
  assert.equal(posts.length, 1); assert.equal(posts[0][0], 'csrf'); assert.deepEqual(posts[0][1], { service: 'nginx', action: 'restart', confirmation: 'nginx' }); assert.match(posts[0][2], /^[0-9a-f-]{36}$/);
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
  if (process.env.ADMIN_SERVICES_REVIEW_DIR) { fs.mkdirSync(process.env.ADMIN_SERVICES_REVIEW_DIR, { recursive: true }); await page.screenshot({ path: path.join(process.env.ADMIN_SERVICES_REVIEW_DIR, 'services-desktop.png'), fullPage: true }); }
  await page.setViewportSize({ width: 390, height: 844 });
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
  assert.equal(await page.locator('tbody tr').evaluate(el => getComputedStyle(el).display), 'block');
  if (process.env.ADMIN_SERVICES_REVIEW_DIR) await page.screenshot({ path: path.join(process.env.ADMIN_SERVICES_REVIEW_DIR, 'services-mobile.png'), fullPage: true });
  await page.evaluate(() => { window.fixture.history=[{...window.fixture.operation,status:'uncertain',error:'journal interrupted'}];window.fixture.holdFresh=false; });
  await page.getByRole('button', { name: 'Đọc lại lịch sử', exact: true }).click();
  await page.getByText('Cần kiểm tra thủ công; không gửi lại.', { exact: true }).waitFor();
  await page.evaluate(() => { window.fixture.role='user';window.fixture.csrf='next'; });
  await render({ ...props, csrfToken: 'next' });
  await page.getByRole('alert').waitFor();
  assert.equal(await page.getByRole('button', { name: 'Khởi động lại NGINX Web Server', exact: true }).count(), 0);
  await page.evaluate(() => { window.fixture.role='admin';window.fixture.csrf='empty';window.fixture.empty=true; });
  await render({ ...props, csrfToken: 'empty' });
  await page.getByText('Máy chủ chưa trả về dịch vụ nào.', { exact: true }).waitFor();
  await page.evaluate(() => { window.fixture.csrf='error';window.fixture.empty=false;window.fixture.states=['running'];window.fixture.failRead=true; });
  await render({ ...props, csrfToken: 'error' });
  await page.getByRole('button', { name: 'Khởi động lại NGINX Web Server', exact: true }).click();
  await page.getByLabel('Mã dịch vụ', { exact: true }).fill('nginx');
  await page.getByRole('button', { name: 'Xác nhận khởi động lại', exact: true }).click();
  await page.getByRole('button', { name: 'Đọc lại kết quả', exact: true }).waitFor();
  assert.equal((await page.evaluate(() => window.fixture.posts)).length, 2);
  await page.evaluate(() => { window.fixture.failRead=false;window.fixture.states=['uncertain']; });
  await page.getByRole('button', { name: 'Đọc lại kết quả', exact: true }).click();
  await page.getByText('Kết quả chưa chắc chắn. Cần kiểm tra máy chủ và nhật ký thủ công; không gửi lại.', { exact: true }).waitFor();
  assert.equal((await page.evaluate(() => window.fixture.posts)).length, 2);
  assert.equal(await page.getByRole('button', { name: 'Đọc lại kết quả', exact: true }).count(), 0);
  await page.evaluate(() => { window.fixture.csrf='pending';window.fixture.holdOp=true;window.fixture.states=['succeeded']; });
  await render({ ...props, csrfToken: 'pending' });
  await page.getByRole('button', { name: 'Khởi động lại NGINX Web Server', exact: true }).click();
  await page.getByLabel('Mã dịch vụ', { exact: true }).fill('nginx');
  await page.getByRole('button', { name: 'Xác nhận khởi động lại', exact: true }).click();
  await page.waitForFunction(() => !!window.fixture.releaseOp);
  await render({ scopes: ['server.read'], csrfToken: 'pending' });
  await page.waitForFunction(() => window.fixture.opSignal.aborted);
  await page.evaluate(() => window.fixture.releaseOp());
  await page.getByText('Chỉ đọc. Cần quyền server.manage và phiên hợp lệ để thao tác.', { exact: true }).waitFor();
  assert.doesNotMatch(await page.locator('#root').innerText(), /Thành công\. Đã đọc lại/);
  await page.evaluate(() => { window.fixture.csrf='unmount';window.fixture.releaseOp=null; });
  await render({ ...props, csrfToken: 'unmount' });
  await page.getByRole('button', { name: 'Khởi động lại NGINX Web Server', exact: true }).click();
  await page.getByLabel('Mã dịch vụ', { exact: true }).fill('nginx');
  await page.getByRole('button', { name: 'Xác nhận khởi động lại', exact: true }).click();
  await page.waitForFunction(() => !!window.fixture.releaseOp);
  await page.evaluate(() => window.unmountServices());
  assert.equal(await page.evaluate(() => window.fixture.opSignal.aborted), true);
  await page.evaluate(() => window.fixture.releaseOp());
 } finally { await browser.close(); }
});
