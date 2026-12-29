import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const temp = fs.mkdtempSync(path.join(os.tmpdir(), 'hn-usage-test-'));
const output = path.join(temp, 'usage.cjs');
await esbuild.build({ stdin: {
  contents: `import React from 'react'; import {renderToStaticMarkup} from 'react-dom/server'; import {UsageDetails, UsageSection} from './src/components/UsageSection'; import {PlansPage} from './src/pages/PlansPage'; import {UserPortalPage} from './src/pages/UserPortalPage'; export {api, ApiError} from './src/api/client'; export {restrictionLabel, lifecycleLabel, accountFilterState} from './src/utils/format'; export const details = state => renderToStaticMarkup(React.createElement(UsageDetails, {state})); export const section = props => renderToStaticMarkup(React.createElement(UsageSection, props)); export const plans = props => renderToStaticMarkup(React.createElement(PlansPage, props)); export const portal = props => renderToStaticMarkup(React.createElement(UserPortalPage, props));`,
  resolveDir: fileURLToPath(new URL('..', import.meta.url)),
}, bundle: true, platform: 'node', format: 'cjs', outfile: output });
const { api, ApiError, details, section, plans, portal, restrictionLabel, lifecycleLabel, accountFilterState } = await import(pathToFileURL(output).href);
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));

const account = { id: 'account/id', username: 'tenant', plan_name: 'basic', lifecycle: 'ready', restrictions: ['disk_over_limit', 'billing_suspended'], created_at: '2026-12-03T00:00:00Z' };
const usage = { quota_scope: 'account_volume', filesystem_quota: true, disk_used_bytes: 9437184, disk_limit_bytes: 33554432, inodes_used: 129, inodes_limit: 1024, plan_disk_limit_bytes: 8388608, plan_inodes_limit: 128, over_limit: true, sampled_at: '2026-12-03T00:00:00Z', db_accounting: false, mail_accounting: false };

test('usage GET preserves applied and desired limits, browser credentials, account encoding and cancellation', async () => {
  const original = globalThis.fetch;
  const controller = new AbortController();
  globalThis.fetch = async (url, options) => {
    assert.equal(url, '/api/v1/hosting-accounts/account%2Fid/usage');
    assert.equal(options.method, 'GET');
    assert.equal(options.credentials, 'same-origin');
    assert.equal(options.signal, controller.signal);
    assert.equal(options.body, undefined);
    assert.deepEqual(options.headers, {});
    return new Response(JSON.stringify(usage));
  };
  try { assert.deepEqual(await api.getUsage(account.id, controller.signal), usage); }
  finally { globalThis.fetch = original; }
});

test('unavailable, forbidden and missing usage retain diagnostics; malformed success never becomes zeros', async () => {
  const original = globalThis.fetch;
  try {
    for (const status of [403, 404, 503]) {
      globalThis.fetch = async () => new Response(JSON.stringify({ code: 'quota_unavailable', error: 'Quota unavailable' }), { status, headers: { 'X-Request-ID': 'quota-request' } });
      await assert.rejects(api.getUsage(account.id), error => error instanceof ApiError && error.status === status && error.code === 'quota_unavailable' && error.requestId === 'quota-request');
    }
    const malformed = [null, {}, { ...usage, quota_scope: 'root_volume' }, { ...usage, filesystem_quota: false }, { ...usage, db_accounting: true }, { ...usage, mail_accounting: true }, { ...usage, sampled_at: 'bad' }, { ...usage, over_limit: undefined }];
    for (const key of ['disk_used_bytes', 'disk_limit_bytes', 'inodes_used', 'inodes_limit', 'plan_disk_limit_bytes', 'plan_inodes_limit']) {
      for (const value of [undefined, -1, 0.5, '12', Number.MAX_SAFE_INTEGER + 1]) malformed.push({ ...usage, [key]: value });
    }
    for (const result of malformed) {
      globalThis.fetch = async () => new Response(JSON.stringify(result));
      await assert.rejects(api.getUsage(account.id), error => error.code === 'invalid_response');
    }
    for (const status of [202, 204]) {
      globalThis.fetch = async () => new Response(status === 204 ? null : JSON.stringify(usage), { status });
      await assert.rejects(api.getUsage(account.id), error => error.code === 'invalid_response');
    }
  } finally { globalThis.fetch = original; }
});

test('usage markup shows exact byte/inode values, scope, sample time, applied versus desired and recovery', () => {
  const html = details({ status: 'loaded', data: usage });
  for (const number of [9437184, 33554432, 8388608, 129, 1024, 128]) assert.ok(html.includes(number.toLocaleString('vi-VN')));
  for (const text of ['cứng đã áp dụng', 'gói mục tiêu', 'khác gói mục tiêu', 'volume tài khoản', 'Kernel đang thực thi', 'Maildir được quản lý dùng chung quota filesystem theo UID', 'Database nằm ngoài quota', '/run', '07:00:00', 'Có thể đọc và xóa', 'disk_over_limit']) assert.ok(html.includes(text), text);
  assert.doesNotMatch(html, /<input|<select|<meter|<progress/);
  const zero = details({ status: 'loaded', data: { ...usage, disk_used_bytes: 0, inodes_used: 0, disk_limit_bytes: usage.plan_disk_limit_bytes, inodes_limit: usage.plan_inodes_limit, over_limit: false } });
  assert.match(zero, /0 byte/);
  assert.match(zero, /Dưới hạn mức/);
  assert.doesNotMatch(zero, /khác gói mục tiêu|Có thể đọc và xóa/);
});

test('loading and error show no invented quota values or enforcement; scope and lifecycle states stay read-only', () => {
  assert.match(details({ status: 'loading' }), /Đang tải dung lượng/);
  const error = details({ status: 'error', message: 'Quota unavailable (quota_unavailable, quota-request)' });
  assert.match(error, /role="alert"/);
  assert.match(error, /quota-request/);
  assert.doesNotMatch(error, /0 byte|Kernel đang thực thi|Dưới hạn mức/);
  const allowed = section({ account, scopes: ['hosting.read'] });
  assert.match(allowed, /Đang tải dung lượng/);
  assert.match(allowed, /disabled=""/);
  assert.match(section({ account, scopes: ['*'] }), /Đang tải dung lượng/);
  const denied = section({ account, scopes: ['hosting.files.read'] });
  assert.match(denied, /Cần quyền hosting.read/);
  assert.doesNotMatch(denied, /<button|Đang tải dung lượng/);
  for (const lifecycle of ['deleting', 'deleted']) assert.doesNotMatch(section({ account: { ...account, lifecycle }, scopes: ['*'] }), /<button|Đang tải dung lượng/);
  const usageView = portal({ initialHosting: account, activeTool: 'usage', scopes: ['hosting.read'], onHostingUpdated() {} });
  assert.match(usageView, /class="card usage-section"/);
  assert.match(usageView, /Đang tải dung lượng/);
  assert.match(usageView, /Tất cả công cụ/);
  assert.doesNotMatch(usageView, /0 byte|Kernel đang thực thi|Dưới hạn mức|<input|<select|<meter|<progress/);
  const overview = portal({ initialHosting: account, scopes: ['hosting.read'], onHostingUpdated() {} });
  assert.match(overview, /Đang tải dung lượng/);
  assert.match(overview, /Thống kê dung lượng/);
  assert.doesNotMatch(overview, /class="card usage-section"|0 byte|Kernel đang thực thi/);
});

test('managed disk restriction participates in labels and suspended filter without becoming a manual action', () => {
  assert.match(restrictionLabel('disk_over_limit').title, /đĩa \/ inode/);
  assert.match(restrictionLabel('disk_over_limit').detail, /tự gỡ/);
  assert.equal(lifecycleLabel('ready', ['disk_over_limit']).text, 'Đang khóa');
  assert.equal(accountFilterState({ lifecycle: 'ready', restrictions: ['disk_over_limit'] }), 'suspended');
  assert.equal(accountFilterState({ lifecycle: 'deleted', restrictions: ['disk_over_limit'] }), 'deleted');
});

test('plan desktop and mobile markup shows disk/inodes and requires explicit filesystem enforcement evidence', () => {
  const props = { plans: [{ name: 'basic', version: 1, cpu_percent: 25, memory_bytes: 134217728, tasks_max: 64, disk_bytes: 134217728, inodes: 8192 }], enforcement: {}, loading: false, error: null, requestId: null, onRefresh() {} };
  const unknown = plans(props);
  assert.match(unknown, /<th class="n">Đĩa/);
  assert.match(unknown, /Đĩa: 128 MiB/);
  assert.match(unknown, /Inode: 8.192/);
  assert.doesNotMatch(unknown, /Đang thực thi/);
  assert.match(plans({ ...props, enforcement: { filesystem_quota: true } }), /Đang thực thi/);
  assert.match(plans({ ...props, enforcement: { disk_quota: true, quota_scope: 'account_volume' } }), /Đang thực thi/);
  assert.match(plans({ ...props, enforcement: { filesystem_quota: false } }), /Chưa thực thi/);
});
