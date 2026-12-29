import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const temp = fs.mkdtempSync(fileURLToPath(new URL('../node_modules/.plans-test-', import.meta.url)));
const output = path.join(temp, 'plans.cjs');
await esbuild.build({ stdin: {
  contents: `import React from 'react'; import {renderToStaticMarkup} from 'react-dom/server';
    import {PlansPage} from './src/pages/PlansPage'; import {PlanEditor} from './src/components/PlanManagement';
    import {UserPortalPage} from './src/pages/UserPortalPage';
    export * from './src/utils/plans'; export {api, ApiError} from './src/api/client';
    export const catalog = props => renderToStaticMarkup(React.createElement(PlansPage, props));
    export const editor = props => renderToStaticMarkup(React.createElement(PlanEditor, props));
    export const portal = account => renderToStaticMarkup(React.createElement(UserPortalPage, {initialHosting:account,onHostingUpdated(){}}));`,
  resolveDir: fileURLToPath(new URL('..', import.meta.url)),
}, bundle: true, platform: 'node', format: 'cjs', outfile: output });
const { api, ApiError, activePlans, canApplyPlan, planForm, planInput, validatePlanForm, validPlan, catalog, editor, portal } = await import(pathToFileURL(output).href);
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));

const plan = { name: 'basic', active: true, version: 3, cpu_percent: 25, memory_bytes: 134217728, tasks_max: 64, disk_bytes: 1073741824, inodes: 8192 };
const account = { id: 'acc', username: 'tenant', hostname: 'tenant.test', email: 'tenant@example.test', plan_name: 'basic', plan_version: 1,
  plan: { ...plan, version: 1, cpu_percent: 17, memory_bytes: 67108864, disk_bytes: 536870912, inodes: 4096 }, lifecycle: 'ready', restrictions: [], created_at: '2026-12-03T00:00:00Z' };

test('plan validation rejects missing, nonpositive, fractional, exponential and unsafe limits without rounding bytes', () => {
  assert.deepEqual(validatePlanForm(planForm(plan)), {});
  assert.deepEqual(planInput({ ...planForm(plan), name: ' basic ' }), { name: plan.name, cpu_percent: 25, memory_bytes: 134217728, tasks_max: 64, disk_bytes: 1073741824, inodes: 8192 });
  assert.ok(validatePlanForm(planForm()).name);
  for (const field of ['cpu_percent', 'memory_bytes', 'tasks_max', 'disk_bytes', 'inodes']) {
    for (const value of ['', ' ', '0', '-1', '1.2', '1e3', 'Infinity', '12abc', '9007199254740992', '0x40', '+64', 'NaN']) {
      const form = { ...planForm(plan), [field]: value };
      assert.ok(validatePlanForm(form)[field], `${field}: ${JSON.stringify(value)}`);
      assert.match(validatePlanForm(form)[field], /số nguyên dương/);
      assert.throws(() => planInput(form));
    }
    assert.ok(validatePlanForm({ ...planForm(plan), [field]: String(Number.MAX_SAFE_INTEGER) })[field]);
  }
});

test('plan names match the backend ASCII regex after trimming, including 1 and 64 character boundaries', () => {
  for (const name of ['a', 'a'.repeat(64), 'a0_-', ' basic ', '\t a-b_9 \n']) {
    const form = { ...planForm(plan), name };
    assert.equal(validatePlanForm(form).name, undefined, JSON.stringify(name));
    assert.equal(planInput(form).name, name.trim());
    assert.equal(validPlan({ ...plan, name }), true);
  }
  for (const name of ['', ' ', 'a'.repeat(65), 'A', 'Basic', '1basic', '_basic', '-basic', 'básic', 'a.b', 'a/b', 'a b', 'a\nb', 'a\0b']) {
    const form = { ...planForm(plan), name };
    assert.match(validatePlanForm(form).name, /Tên gói phải gồm 1 đến 64 ký tự/, JSON.stringify(name));
    assert.throws(() => planInput(form));
    assert.equal(validPlan({ ...plan, name }), false);
  }
});

test('each resource accepts inclusive backend bounds and rejects adjacent out-of-range integers with field errors', () => {
  const ranges = [
    ['cpu_percent', 1, 1600, /CPU phải từ 1 đến 1600%/],
    ['memory_bytes', 67108864, 17179869184, /RAM phải từ 67108864 đến 17179869184 byte/],
    ['tasks_max', 16, 4096, /Tasks tối đa phải từ 16 đến 4096/],
    ['disk_bytes', 8388608, 8589934592, /Đĩa phải từ 8388608 đến 8589934592 byte/],
    ['inodes', 32, 1000000, /Inode phải từ 32 đến 1000000/],
  ];
  for (const [field, min, max, error] of ranges) {
    for (const value of [min, max]) {
      const form = { ...planForm(plan), [field]: ` ${value} ` };
      assert.deepEqual(validatePlanForm(form), {}, `${field}: ${value}`);
      assert.equal(planInput(form)[field], value);
      assert.equal(validPlan({ ...plan, [field]: value }), true);
    }
    for (const value of [min - 1, max + 1]) {
      const form = { ...planForm(plan), [field]: String(value) };
      assert.deepEqual(Object.keys(validatePlanForm(form)), [field]);
      assert.match(validatePlanForm(form)[field], value > 0 ? error : /số nguyên dương/);
      assert.throws(() => planInput(form));
      assert.equal(validPlan({ ...plan, [field]: value }), false);
    }
  }
});

test('disk requires exact 1024-byte alignment without rounding; RAM has no alignment restriction', () => {
  for (const disk of [8388608 + 1, 8388608 + 1023, 8589934592 - 1]) {
    const form = { ...planForm(plan), disk_bytes: String(disk) };
    assert.match(validatePlanForm(form).disk_bytes, /bội số của 1024 byte/);
    assert.throws(() => planInput(form));
    assert.equal(validPlan({ ...plan, disk_bytes: disk }), false);
  }
  for (const disk of [8388608 + 1024, 8589934592 - 1024]) {
    const form = { ...planForm(plan), disk_bytes: String(disk) };
    assert.deepEqual(validatePlanForm(form), {});
    assert.equal(planInput(form).disk_bytes, disk);
  }
  const form = { ...planForm(plan), memory_bytes: '67108865' };
  assert.deepEqual(validatePlanForm(form), {});
  assert.equal(planInput(form).memory_bytes, 67108865);
});

test('active-only selection preserves catalog and permits same-name upgrades but rejects same pinned version', () => {
  const inactive = { ...plan, name: 'retired', active: false };
  const plans = [inactive, plan];
  assert.deepEqual(activePlans(plans), [plan]);
  assert.equal(plans.length, 2);
  assert.equal(canApplyPlan(account, plan), true);
  assert.equal(canApplyPlan({ ...account, plan_version: 3 }, plan), false);
  assert.equal(canApplyPlan({ ...account, plan_version: 4 }, plan), true);
  assert.equal(canApplyPlan(account, { ...plan, name: 'other', version: 1 }), true);
  assert.equal(canApplyPlan(account, inactive), false);
  assert.equal(canApplyPlan(account, undefined), false);
  assert.deepEqual(activePlans([{ ...plan, active: undefined }]), []);
});

test('catalog keeps inactive plans visible and gates write controls by plans.manage', () => {
  const props = { plans: [plan, { ...plan, name: 'retired', active: false }], enforcement: {}, loading: false, error: null, requestId: null, onRefresh() {} };
  const readonly = catalog({ ...props, scopes: ['plans.read'] });
  assert.match(readonly, /retired/);
  assert.match(readonly, /2 gói · 1 đang cung cấp/);
  assert.match(readonly, /Ngừng cung cấp/);
  assert.match(readonly, /Lịch sử retired/);
  assert.doesNotMatch(readonly, /Tạo gói|Phiên bản mới|Kích hoạt lại/);
  const admin = catalog({ ...props, scopes: ['plans.read', 'plans.manage'] });
  assert.match(admin, /Tạo gói/);
  assert.match(admin, /Phiên bản mới basic/);
  assert.match(admin, /Kích hoạt lại retired/);
  assert.match(catalog({ ...props, scopes: ['*'] }), /Tạo gói/);
  assert.match(admin, /mobile-card-list/);
});

test('publish editor locks the name, preserves exact byte values and explains immutable account pins', () => {
  const callbacks = { csrfToken: 'csrf', onClose() {}, onSaved() {}, onConflict() {} };
  const html = editor({ ...callbacks, edit: { kind: 'publish', plan } });
  assert.match(html, /<input[^>]*disabled=""[^>]*value="basic"/);
  assert.match(html, /value="134217728"/);
  assert.match(html, /value="1073741824"/);
  assert.match(html, /RAM \(byte\)/);
  assert.match(html, /Dựa trên v3/);
  assert.match(html, /không thể sửa/);
  const retired = editor({ ...callbacks, edit: { kind: 'status', plan: { ...plan, active: false } } });
  assert.match(retired, /Kích hoạt lại/);
  assert.match(retired, /giữ nguyên phiên bản/);
  assert.doesNotMatch(retired, /<input/);
});

test('user summary uses pinned snapshot limits, including inactive catalog plans', () => {
  const { active, ...snapshot } = account.plan;
  const html = portal({ ...account, plan: snapshot });
  assert.match(html, /basic v1/);
  assert.match(html, /17%/);
  assert.match(html, /64 MiB/);
  assert.match(html, /512 MiB/);
  assert.match(html, /4.096/);
  assert.doesNotMatch(html, /25%|128 MiB|8.192|chưa cung cấp bảng thông số/);
  assert.doesNotMatch(html, /<input|<select|Tạo gói/);
});

test('history uses encoded names, cancellation and keyset cursor with limit 100', async () => {
  const original = globalThis.fetch;
  const calls = [];
  const controller = new AbortController();
  const page = { data: [plan], next_cursor: '2', limit: 100 };
  globalThis.fetch = async (url, options) => { calls.push({ url, options }); return new Response(JSON.stringify(page)); };
  try {
    assert.deepEqual(await api.listPlanVersions('plan/name', controller.signal), page);
    await api.listPlanVersions('plan/name', controller.signal, '2');
    assert.equal(calls[0].url, '/api/v1/plans/plan%2Fname/versions?limit=100');
    assert.equal(calls[1].url, '/api/v1/plans/plan%2Fname/versions?limit=100&before_version=2');
    assert.equal(calls[0].options.signal, controller.signal);
    assert.equal(calls[0].options.credentials, 'same-origin');
  } finally { globalThis.fetch = original; }
});

test('plan mutations use exact synchronous statuses, expected versions, CSRF and replayable unique keys', async () => {
  const original = globalThis.fetch;
  const calls = [];
  const { name, ...limits } = planInput(planForm(plan));
  globalThis.fetch = async (url, options) => {
    calls.push({ url, options });
    return new Response(JSON.stringify({ plan }), { status: options.method === 'PATCH' ? 200 : 201 });
  };
  try {
    await api.createPlan('csrf', { name, ...limits });
    await api.publishPlanVersion('csrf', 'plan/name', { expected_version: 3, ...limits });
    await api.setPlanActive('csrf', name, { expected_version: 3, active: false });
    await api.publishPlanVersion('csrf', name, { expected_version: 3, ...limits }, 'retry-same-key');
    await api.publishPlanVersion('csrf', name, { expected_version: 3, ...limits }, 'retry-same-key');
    assert.equal(calls[0].url, '/api/v1/plans');
    assert.equal(calls[1].url, '/api/v1/plans/plan%2Fname/versions');
    assert.equal(calls[2].options.method, 'PATCH');
    assert.deepEqual(JSON.parse(calls[1].options.body), { expected_version: 3, ...limits });
    assert.deepEqual(JSON.parse(calls[2].options.body), { expected_version: 3, active: false });
    for (const call of calls) {
      assert.equal(call.options.credentials, 'same-origin');
      assert.equal(call.options.headers['X-CSRF-Token'], 'csrf');
      assert.ok(call.options.headers['Idempotency-Key']);
    }
    assert.equal(new Set(calls.slice(0, 3).map(c => c.options.headers['Idempotency-Key'])).size, 3);
    assert.deepEqual(calls[3], calls[4]);
    for (const status of [200, 202]) {
      globalThis.fetch = async () => new Response(JSON.stringify({ plan }), { status });
      await assert.rejects(api.createPlan('csrf', { name, ...limits }), err => err.code === 'invalid_response');
    }
    for (const malformed of [null, {}, { plan: { ...plan, version: 0 } }]) {
      globalThis.fetch = async () => new Response(JSON.stringify(malformed), { status: 201 });
      await assert.rejects(api.createPlan('csrf', { name, ...limits }), err => err.code === 'invalid_response');
    }
    globalThis.fetch = async () => new Response(JSON.stringify({ code: 'version_conflict', error: 'Plan changed' }), { status: 409, headers: { 'X-Request-ID': 'plan-conflict' } });
    await assert.rejects(api.setPlanActive('csrf', name, { expected_version: 3, active: false }), err => err instanceof ApiError && err.status === 409 && err.requestId === 'plan-conflict');
  } finally { globalThis.fetch = original; }
});

test('change-plan keeps the plan_name-only contract when upgrading within the same name', async () => {
  const original = globalThis.fetch;
  globalThis.fetch = async (url, options) => {
    assert.equal(url, '/api/v1/hosting-accounts/acc/change-plan');
    assert.deepEqual(JSON.parse(options.body), { plan_name: 'basic' });
    return new Response(JSON.stringify({ job_id: 'upgrade', status: 'queued' }), { status: 202 });
  };
  try { await api.changePlan('csrf', account.id, plan.name); } finally { globalThis.fetch = original; }
});
