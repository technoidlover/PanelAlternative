import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const temp = fs.mkdtempSync(path.join(os.tmpdir(), 'hn-domains-test-'));
const output = path.join(temp, 'domains.cjs');
await esbuild.build({
  stdin: {
    contents: `import React from 'react'; import { renderToStaticMarkup } from 'react-dom/server'; import { DomainList, DomainsSection } from './src/components/DomainsSection'; export { api, hasScope, ApiError } from './src/api/client'; export * from './src/utils/domains'; export const renderList = props => renderToStaticMarkup(React.createElement(DomainList, props)); export const renderSection = props => renderToStaticMarkup(React.createElement(DomainsSection, props));`,
    resolveDir: fileURLToPath(new URL('..', import.meta.url)),
  }, bundle: true, platform: 'node', format: 'cjs', outfile: output,
});
const { api, hasScope, ApiError, domainActions, domainHostnameError, domainDeleteConfirmed, renderList, renderSection } = await import(pathToFileURL(output).href);
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));

const account = { id: 'own-account', username: 'tenant', lifecycle: 'ready', restrictions: [] };
const primary = { id: 'primary', hostname: 'primary.example.test', kind: 'primary', state: 'present', created_at: '2026-12-03T00:00:00Z' };
const alias = { ...primary, id: 'alias', hostname: 'www.example.test', kind: 'alias' };
const absent = { ...alias, id: 'absent', hostname: 'old.example.test', state: 'absent' };
const response = { data: [primary, alias, absent], limits: { max_aliases: 20, max_records: 40 }, capabilities: { dns_management: false, website_tls: false, ownership_verification: false } };

test('domain GET preserves envelope and abort signal; mutations protect and encode account/domain paths', async () => {
  const original = globalThis.fetch;
  const calls = [];
  globalThis.fetch = async (url, options) => {
    calls.push({ url, options });
    return new Response(JSON.stringify(options.method === 'GET' ? response : { job_id: 'job', account_id: 'own/id', status: 'queued' }), { status: options.method === 'GET' ? 200 : 202 });
  };
  try {
    const controller = new AbortController();
    assert.deepEqual(await api.listDomains('own/id', controller.signal), response);
    assert.equal(calls[0].url, '/api/v1/hosting-accounts/own%2Fid/domains');
    assert.equal(calls[0].options.signal, controller.signal);
    assert.equal((await api.createDomain('csrf', 'own/id', { hostname: alias.hostname })).job_id, 'job');
    assert.equal((await api.deleteDomain('csrf', 'own/id', 'domain/id')).job_id, 'job');
    assert.equal(calls[1].url, calls[0].url);
    assert.equal(calls[2].url, '/api/v1/hosting-accounts/own%2Fid/domains/domain%2Fid');
    assert.equal(calls[1].options.method, 'POST');
    assert.equal(calls[2].options.method, 'DELETE');
    assert.deepEqual(JSON.parse(calls[1].options.body), { hostname: alias.hostname });
    assert.equal(calls[2].options.body, undefined);
    for (const { options } of calls) assert.equal(options.credentials, 'same-origin');
    for (const { options } of calls.slice(1)) {
      assert.equal(options.headers['X-CSRF-Token'], 'csrf');
      assert.ok(options.headers['Idempotency-Key'].length >= 8 && options.headers['Idempotency-Key'].length <= 128);
    }
    assert.notEqual(calls[1].options.headers['Idempotency-Key'], calls[2].options.headers['Idempotency-Key']);
    assert.equal(hasScope(['hosting.read', 'hosting.databases'], 'hosting.domains'), false);
    assert.equal(hasScope(['hosting.domains'], 'hosting.domains'), true);
  } finally { globalThis.fetch = original; }
});

test('list and mutation errors preserve status and request diagnostics', async () => {
  const original = globalThis.fetch;
  try {
    for (const status of [403, 404, 409, 503]) {
      globalThis.fetch = async () => new Response(JSON.stringify({ code: 'domain_error', error: 'Request failed' }), { status, headers: { 'X-Request-ID': 'domain-request' } });
      for (const request of [() => api.listDomains(account.id), () => api.createDomain('csrf', account.id, { hostname: alias.hostname }), () => api.deleteDomain('csrf', account.id, alias.id)]) {
        await assert.rejects(request(), (error) => error instanceof ApiError && error.status === status && error.requestId === 'domain-request');
      }
    }
  } finally { globalThis.fetch = original; }
});

test('canonical hostname validation rejects non-DNS input without silently normalizing it', () => {
  for (const name of ['www.example.test', 'xn--bcher-kva.example', 'a.b', '123.a1', 'a-b.example', `${'a'.repeat(63)}.example`, `${'a'.repeat(63)}.${'b'.repeat(63)}.${'c'.repeat(63)}.${'d'.repeat(61)}`]) assert.equal(domainHostnameError(name, []), null, name);
  for (const name of ['', 'localhost', 'Example.test', 'https://example.test', '*.example.test', '127.0.0.1', '[::1]', 'example.test:80', ' example.test', 'example.test ', 'example.test\n', 'example.test.', 'a_b.test', 'a..test', '-a.test', 'a-.test', 'é.test', 'a.123', 'a\\b.test', 'a;id.test', 'a$(id).test', `${'a'.repeat(64)}.test`, `${'a'.repeat(63)}.${'b'.repeat(63)}.${'c'.repeat(63)}.${'d'.repeat(62)}`]) assert.ok(domainHostnameError(name, []), name);
  for (const domain of response.data) assert.ok(domainHostnameError(domain.hostname, response.data));
});

test('creation and removal follow lifecycle, restrictions, busy state and alias-only limits', () => {
  assert.deepEqual(domainActions(account, response, false), { create: true, delete: true });
  assert.deepEqual(domainActions(account, response, true), { create: false, delete: false });
  assert.deepEqual(domainActions({ ...account, lifecycle: 'failed' }, response, false), { create: false, delete: true });
  for (const lifecycle of ['provisioning', 'deleting', 'deleted']) assert.deepEqual(domainActions({ ...account, lifecycle }, response, false), { create: false, delete: false });
  for (const restriction of ['admin_suspended', 'billing_suspended', 'over_plan']) assert.deepEqual(domainActions({ ...account, restrictions: [restriction] }, response, false), { create: false, delete: true });
  const records = (count, state) => Array.from({ length: count }, (_, id) => ({ ...alias, id: String(id), state }));
  assert.equal(domainActions(account, { ...response, data: [primary, ...records(19, 'present')] }, false).create, true);
  assert.equal(domainActions(account, { ...response, data: [primary, ...records(20, 'present')] }, false).create, false);
  assert.equal(domainActions(account, { ...response, data: [primary, ...records(39, 'absent')] }, false).create, true);
  assert.equal(domainActions(account, { ...response, data: [primary, ...records(40, 'absent')] }, false).create, false);
  assert.equal(domainActions(account, { ...response, limits: { max_aliases: 1, max_records: 2 } }, false).create, false);
});

test('confirmation requires exact present alias, never primary or tombstone', () => {
  for (const name of ['', alias.hostname.toUpperCase(), ` ${alias.hostname}`, `${alias.hostname} `]) assert.equal(domainDeleteConfirmed(name, alias), false);
  assert.equal(domainDeleteConfirmed(alias.hostname, alias), true);
  assert.equal(domainDeleteConfirmed(primary.hostname, primary), false);
  assert.equal(domainDeleteConfirmed(absent.hostname, absent), false);
});

test('read-only rendering includes primary, tombstones, desired state and honest capability disclosures', () => {
  const html = renderList({ response });
  for (const expected of [primary.hostname, alias.hostname, absent.hostname, 'present', 'absent', 'Không thể xóa', 'cùng website', 'DNS', 'TLS/ACME', 'xác minh quyền sở hữu', 'giữ chỗ', 'toàn hệ thống', '20', '40']) assert.ok(html.includes(expected), expected);
  assert.doesNotMatch(html, /<button|<input|<select/);
  const adminHtml = renderList({ response, onDelete: () => {}, deleteDisabled: true });
  assert.equal((adminHtml.match(/<button/g) ?? []).length, 1);
  assert.match(adminHtml, /disabled=""/);
  const loading = renderSection({ account, refreshSignal: 0 });
  assert.match(loading, /Đang tải tên miền/);
  assert.doesNotMatch(loading, /<input|Thêm alias/);
  assert.match(renderList({ response: { ...response, data: [] } }), /Chưa có bản ghi tên miền/);
});
