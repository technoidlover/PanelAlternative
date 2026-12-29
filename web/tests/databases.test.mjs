import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const temp = fs.mkdtempSync(path.join(os.tmpdir(), 'hn-databases-test-'));
const output = path.join(temp, 'database-tests.cjs');
await esbuild.build({
  stdin: {
    contents: `import React from 'react'; import { renderToStaticMarkup } from 'react-dom/server'; import { DatabaseList, DatabasesSection } from './src/components/DatabasesSection'; export { api, hasScope, ApiError } from './src/api/client'; export * from './src/utils/databases'; export const renderList = props => renderToStaticMarkup(React.createElement(DatabaseList, props)); export const renderSection = props => renderToStaticMarkup(React.createElement(DatabasesSection, props));`,
    resolveDir: fileURLToPath(new URL('..', import.meta.url)),
  },
  bundle: true, platform: 'node', format: 'cjs', outfile: output,
});
const { api, hasScope, ApiError, databaseActions, databaseNameError, databaseDeleteConfirmed, renderList, renderSection } = await import(pathToFileURL(output).href);
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));

const account = { id: 'own-account', username: 'tenant', lifecycle: 'ready', restrictions: [] };
const present = { id: 'db-present', engine: 'postgresql', name: 'app', database_name: 'hn_tenant_app', db_user: 'hp_tenant', state: 'present', created_at: '2026-12-02T00:00:00Z' };
const absent = { ...present, id: 'db-absent', engine: 'mariadb', name: 'archive', database_name: 'hn_tenant_archive', state: 'absent' };
const response = {
  data: [present, absent],
  connection: { authentication: 'unix_socket', postgresql_socket: '/var/run/postgresql', postgresql_port: 5433, mariadb_socket: '/run/mysqld/mysqld.sock' },
  limits: { per_tenant_database_cgroup: false, password_auth: false },
  lifecycle: 'ready', restrictions: [],
};

test('database API preserves the full list envelope, scopes account paths, and protects both mutations', async () => {
  const original = globalThis.fetch;
  const calls = [];
  const engines = { data: [{ id: 'postgresql', installed: false }, { id: 'mariadb', installed: false }] };
  globalThis.fetch = async (url, options) => {
    calls.push({ url, options });
    return new Response(JSON.stringify(options.method === 'GET' ? (url === '/api/v1/database-engines' ? engines : response) : { job_id: 'db-job', account_id: 'own/id', status: 'queued' }), { status: options.method === 'GET' ? 200 : 202 });
  };
  try {
    assert.deepEqual(await api.listDatabaseEngines(), engines);
    const controller = new AbortController();
    assert.deepEqual(await api.listDatabases('own/id', controller.signal), response);
    assert.equal(calls[1].url, '/api/v1/hosting-accounts/own%2Fid/databases');
    assert.equal(calls[1].options.signal, controller.signal);
    assert.equal((await api.createDatabase('csrf-db', 'own/id', { engine: 'postgresql', name: 'app' })).job_id, 'db-job');
    assert.equal((await api.deleteDatabase('csrf-db', 'own/id', 'db/id')).job_id, 'db-job');
    assert.equal(calls[2].url, calls[1].url);
    assert.equal(calls[3].url, '/api/v1/hosting-accounts/own%2Fid/databases/db%2Fid');
    assert.equal(calls[2].options.method, 'POST');
    assert.equal(calls[3].options.method, 'DELETE');
    assert.deepEqual(JSON.parse(calls[2].options.body), { engine: 'postgresql', name: 'app' });
    assert.equal(calls[3].options.body, undefined);
    for (const { options } of calls) assert.equal(options.credentials, 'same-origin');
    for (const { options } of calls.slice(2)) {
      assert.equal(options.headers['X-CSRF-Token'], 'csrf-db');
      assert.ok(options.headers['Idempotency-Key']);
    }
    assert.notEqual(calls[2].options.headers['Idempotency-Key'], calls[3].options.headers['Idempotency-Key']);
    assert.equal(hasScope(['hosting.read', 'hosting.runtime'], 'hosting.databases'), false);
    assert.equal(hasScope(['hosting.databases'], 'hosting.databases'), true);
  } finally { globalThis.fetch = original; }
});

test('catalog and list errors retain diagnostics instead of returning a fake empty list', async () => {
  const original = globalThis.fetch;
  globalThis.fetch = async () => new Response(JSON.stringify({ code: 'agent_unavailable', error: 'DB agent unavailable' }), { status: 503, headers: { 'X-Request-ID': 'db-request' } });
  try {
    for (const request of [() => api.listDatabaseEngines(), () => api.listDatabases(account.id)]) {
      await assert.rejects(request(), (error) => error instanceof ApiError && error.status === 503 && error.requestId === 'db-request');
    }
  } finally { globalThis.fetch = original; }
});

test('create requires ready, unsuspended and idle; delete allows suspended/failed recovery only while idle', () => {
  assert.deepEqual(databaseActions(account, response, false), { create: true, delete: true });
  assert.deepEqual(databaseActions(account, response, true), { create: false, delete: false });
  for (const lifecycle of ['failed', 'provisioning']) {
    assert.deepEqual(databaseActions({ ...account, lifecycle }, { ...response, lifecycle }, false), { create: false, delete: true });
  }
  for (const lifecycle of ['deleting', 'deleted']) {
    assert.deepEqual(databaseActions({ ...account, lifecycle }, response, false), { create: false, delete: false });
    assert.deepEqual(databaseActions(account, { ...response, lifecycle }, false), { create: false, delete: false });
  }
  for (const restriction of ['admin_suspended', 'billing_suspended', 'over_plan']) {
    assert.deepEqual(databaseActions({ ...account, restrictions: [restriction] }, response, false), { create: false, delete: true });
    assert.deepEqual(databaseActions(account, { ...response, restrictions: [restriction] }, false), { create: false, delete: true });
  }
  const full = { ...response, data: Array.from({ length: 20 }, (_, index) => ({ ...present, id: `db-${index}` })) };
  assert.equal(databaseActions(account, full, false).create, false);
  assert.equal(databaseActions(account, { ...full, data: full.data.map((database, index) => index === 0 ? { ...database, state: 'absent' } : database) }, false).create, true);
});

test('total record bound counts tombstones and blocks create at 40 without blocking delete', () => {
  const records = Array.from({ length: 39 }, (_, index) => ({ ...absent, id: `db-${index}` }));
  assert.deepEqual(databaseActions(account, { ...response, data: records }, false), { create: true, delete: true });
  assert.deepEqual(databaseActions(account, { ...response, data: [...records, present] }, false), { create: false, delete: true });
  assert.equal(databaseActions(account, { ...response, data: [...records, absent] }, false).create, false);
  assert.equal(databaseActions(account, { ...response, data: [...records, absent, present] }, false).create, false);
});

test('names reject unsafe labels and tombstone reuse, but allow the same label on a different engine', () => {
  for (const label of ['', 'Upper', '1app', 'a-b', '../app', 'app;drop', 'a'.repeat(25), 'app ']) {
    assert.ok(databaseNameError(label, 'postgresql', []), label);
  }
  assert.equal(databaseNameError('a'.repeat(24), 'postgresql', []), null);
  assert.ok(databaseNameError('app', 'postgresql', response.data));
  assert.ok(databaseNameError('archive', 'mariadb', response.data));
  assert.equal(databaseNameError('app', 'mariadb', response.data), null);
});

test('destructive confirmation requires the exact physical database name and a present target', () => {
  for (const typed of [present.name, '', `${present.database_name} `, present.database_name.toUpperCase()]) {
    assert.equal(databaseDeleteConfirmed(typed, present), false);
  }
  assert.equal(databaseDeleteConfirmed(present.database_name, present), true);
  assert.equal(databaseDeleteConfirmed(absent.database_name, absent), false);
});

test('read-only list retains tombstones, desired-state wording, actual socket metadata and shared-service limitations', () => {
  const html = renderList({ response, username: account.username });
  for (const expected of ['hn_tenant_app', 'hn_tenant_archive', 'present', 'absent', 'hp_tenant', '/var/run/postgresql', '5433', '/run/mysqld/mysqld.sock', 'peer', 'unix_socket', 'không được tính vào cgroup', 'Chưa có mật khẩu']) assert.ok(html.includes(expected), expected);
  assert.doesNotMatch(html, /<button|<input|<select|đã áp dụng thành công\.<\/p>/);
  const adminHtml = renderList({ response, username: account.username, onDelete: () => {}, deleteDisabled: true });
  assert.equal((adminHtml.match(/<button/g) ?? []).length, 1);
  assert.match(adminHtml, /disabled=""/);
  const loading = renderSection({ account, refreshSignal: 0 });
  assert.match(loading, /Đang tải cơ sở dữ liệu/);
  assert.doesNotMatch(loading, /<input|<select|Tạo cơ sở dữ liệu|hn_tenant/);
});
