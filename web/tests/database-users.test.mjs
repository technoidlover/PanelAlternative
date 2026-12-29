import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const temp = fs.mkdtempSync(fileURLToPath(new URL('../node_modules/.database-users-', import.meta.url)));
const output = path.join(temp, 'database-users.cjs');
await esbuild.build({ stdin: {
  contents: `import React from 'react'; import {renderToStaticMarkup} from 'react-dom/server';
    import {DatabaseUserList, DatabaseUsersSection} from './src/components/DatabaseUsersSection';
    export * from './src/utils/databaseUsers';
    export {databaseUserRetryNeeded} from './src/components/DatabaseUsersSection';
    export {api, ApiError, hasScope} from './src/api/client';
    export const list = props => renderToStaticMarkup(React.createElement(DatabaseUserList, props));
    export const section = props => renderToStaticMarkup(React.createElement(DatabaseUsersSection, props));`,
  resolveDir: fileURLToPath(new URL('..', import.meta.url)),
}, bundle: true, platform: 'node', format: 'cjs', outfile: output });
const m = await import(pathToFileURL(output).href);
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));

const account = { id: 'host/a', lifecycle: 'ready', restrictions: [] };
const scopes = ['hosting.read', 'hosting.database_users'];
const database = { id: 'db/a', engine: 'postgresql', name: 'app', database_name: 'hn_tenant_app', db_user: 'hp_tenant', state: 'present', created_at: '2026-12-05T00:00:00Z' };
const databases = { data: [database], lifecycle: 'ready', restrictions: [], connection: { authentication: 'unix_socket', postgresql_socket: '/var/run/postgresql', postgresql_port: 5433, mariadb_socket: '/run/mysqld/mysqld.sock' }, limits: { password_auth: false, per_tenant_database_cgroup: false } };
const user = { id: 'dbu_' + 'a'.repeat(24), database_id: database.id, engine: 'postgresql', name: 'app', db_user: 'hnu_' + 'a'.repeat(24), database_name: database.database_name, state: 'present', revision: 3, created_at: database.created_at };
const response = { data: [user], connection: { authentication: 'scram-sha-256', postgresql_socket: '/var/run/postgresql', postgresql_port: 5433, public_listener: false }, limits: { max_present: 10, max_records: 40 }, capabilities: { postgresql: true, mariadb: false, per_user_grants: false, read_write: true } };
const record = (index, state = 'present') => { const suffix = index.toString(16).padStart(24, '0'); return { ...user, id: `dbu_${suffix}`, db_user: `hnu_${suffix}`, name: `user_${index}`, state }; };
const mariaDatabase = { ...database, id: 'db/maria', engine: 'mariadb', database_name: 'hn_tenant_shop' };
const mariaUser = { ...record(2), engine: 'mariadb', database_id: mariaDatabase.id, database_name: mariaDatabase.database_name };
const mixed = { ...response, data: [user, mariaUser], connection: { ...response.connection, mariadb_socket: '/run/mysqld/mysqld.sock', mariadb_authentication: 'mysql_native_password' }, capabilities: { ...response.capabilities, mariadb: true } };

test('mixed engines validate exact identities, shared limits and required MariaDB metadata while old envelopes still work', () => {
  assert.equal(m.validDatabaseUsersResponse(mixed), true);
  assert.equal(m.validDatabaseUsersResponse(response), true);
  assert.equal(m.validDatabaseUsersResponse({ ...mixed, data: [] }), true);
  assert.equal(m.validDatabaseUsersResponse({ ...mixed, capabilities: response.capabilities, data: [user] }), true);
  for (const connection of [
    { ...mixed.connection, mariadb_socket: undefined },
    { ...mixed.connection, mariadb_authentication: undefined },
    { ...mixed.connection, mariadb_socket: '/tmp/mysql.sock' },
    { ...mixed.connection, mariadb_authentication: 'scram-sha-256' },
    { ...mixed.connection, authentication: 'mysql_native_password' },
    { ...mixed.connection, postgresql_port: 5432 },
    { ...mixed.connection, public_listener: true },
  ]) assert.equal(m.validDatabaseUsersResponse({ ...mixed, connection }), false);
  for (const db_user of ['hnu_wrong', mariaUser.db_user + '@localhost', 'hp_tenant', mariaUser.db_user + '\n']) {
    assert.equal(m.validDatabaseUsersResponse({ ...mixed, data: [{ ...mariaUser, db_user }] }), false);
  }
  for (const capabilities of [{ ...mixed.capabilities, mariadb: false }, { ...mixed.capabilities, mariadb: 'true' }]) {
    assert.equal(m.validDatabaseUsersResponse({ ...mixed, capabilities }), false);
  }
  assert.equal(m.validDatabaseUsersResponse({ ...mixed, data: [{ ...mariaUser, engine: 'mysql' }] }), false);
  const rows = Array.from({ length: 40 }, (_, i) => ({ ...record(i, i < 10 ? 'present' : 'absent'), engine: i % 2 ? 'mariadb' : 'postgresql' }));
  assert.equal(m.validDatabaseUsersResponse({ ...mixed, data: rows }), true);
  assert.equal(m.validDatabaseUsersResponse({ ...mixed, data: rows.map((row, i) => i === 10 ? { ...row, state: 'present' } : row) }), false);
  assert.equal(m.validDatabaseUsersResponse({ ...mixed, data: [...rows, record(40, 'absent')] }), false);
  assert.equal(m.validDatabaseUsersResponse({ ...mixed, data: [user, { ...mariaUser, name: user.name }] }), false);
});

test('creation selects the stored engine, gates MariaDB capability and shares all account bounds and labels', () => {
  const both = { ...databases, data: [database, mariaDatabase] };
  assert.equal(m.databaseUserDatabaseUsable(mariaDatabase, mixed), true);
  assert.equal(m.databaseUserDatabaseUsable(mariaDatabase, response), false);
  assert.equal(m.databaseUserDatabaseUsable({ ...mariaDatabase, state: 'absent' }, mixed), false);
  assert.equal(m.databaseUserCreateError('shop', mariaDatabase, both, mixed), null);
  assert.ok(m.databaseUserCreateError('shop', mariaDatabase, both, response));
  assert.ok(m.databaseUserCreateError('shop', mariaDatabase, databases, mixed));
  assert.ok(m.databaseUserCreateError('shop', mariaDatabase, { ...both, data: [database, { ...mariaDatabase, state: 'absent' }] }, mixed));
  // Eligibility comes from the matching database record, never a caller-supplied engine.
  assert.ok(m.databaseUserCreateError('shop', database, { ...databases, data: [{ ...database, engine: 'mariadb' }] }, response));
  for (const selected of [database, mariaDatabase]) {
    for (const [count, state] of [[10, 'present'], [40, 'absent']]) {
      const rows = Array.from({ length: count }, (_, i) => ({ ...record(i, state), engine: i % 2 ? 'mariadb' : 'postgresql' }));
      assert.ok(m.databaseUserCreateError('shop', selected, both, { ...mixed, data: rows }));
      assert.equal(m.databaseUserCreateError('shop', selected, both, { ...mixed, data: rows.slice(1) }), null);
    }
    assert.ok(m.databaseUserCreateError(mariaUser.name, selected, both, { ...mixed, data: [{ ...mariaUser, state: 'absent' }] }));
  }
});

test('mixed read-only rows name their engine and socket authentication without overstating MariaDB protection', () => {
  const html = m.list({ response: mixed });
  for (const expected of ['PostgreSQL', 'MariaDB', mariaUser.db_user + '@localhost', mariaDatabase.database_name, '/run/mysqld/mysqld.sock', 'mysql_native_password', 'SHA-1', 'SCRAM', 'view, routine, trigger', 'event', 'bảng tạm', 'khóa bảng', 'peer', 'unix_socket']) assert.ok(html.includes(expected), expected);
  assert.doesNotMatch(html, /<input|<select|<button|<form|idempotency/);
  const legacy = m.list({ response });
  assert.match(legacy, /chỉ hỗ trợ DB user bằng mật khẩu cho PostgreSQL/);
  assert.doesNotMatch(legacy, /Kết nối MariaDB bằng mật khẩu|mysql_native_password|undefined/);
  const mariaOnly = m.list({ response: { ...mixed, data: [mariaUser] } });
  assert.ok(mariaOnly.includes(`Nhãn: ${mariaUser.name} · MariaDB`));
  assert.doesNotMatch(mariaOnly, new RegExp(`Nhãn: ${mariaUser.name} · PostgreSQL`));
  assert.match(m.section({ account, scopes, refreshSignal: 0 }), /<h2>Database users<\/h2>/);
});

test('MariaDB uses the same API payloads, revisions and stable retry key with no engine or host input', async () => {
  const original = globalThis.fetch;
  const calls = [];
  globalThis.fetch = async (url, options) => {
    calls.push({ url, options });
    return new Response(JSON.stringify(options.method === 'GET' ? mixed : { job_id: 'job-maria', status: 'queued' }), { status: options.method === 'GET' ? 200 : 202 });
  };
  try {
    assert.deepEqual(await m.api.listDatabaseUsers(account.id), mixed);
    const input = { database_id: mariaDatabase.id, name: 'shop', password: 'Synthetic1234567!' };
    await m.api.createDatabaseUser('csrf', account.id, input, 'maria-retry');
    await m.api.createDatabaseUser('csrf', account.id, input, 'maria-retry');
    await m.api.rotateDatabaseUserPassword('csrf', account.id, mariaUser.id, { expected_revision: mariaUser.revision, password: input.password }, 'rotate');
    await m.api.deleteDatabaseUser('csrf', account.id, mariaUser.id, mariaUser.revision, 'delete');
    assert.deepEqual(calls.slice(1).map(call => JSON.parse(call.options.body)), [input, input, { expected_revision: 3, password: input.password }, { expected_revision: 3 }]);
    assert.equal(calls[1].options.headers['Idempotency-Key'], calls[2].options.headers['Idempotency-Key']);
    for (const { options } of calls.slice(1)) {
      assert.equal(options.headers['X-CSRF-Token'], 'csrf');
      assert.equal(options.credentials, 'same-origin');
    }
  } finally { globalThis.fetch = original; }
});

test('credential policy requires its own scope and global admin; parent account controls creation and recovery', () => {
  assert.deepEqual(m.databaseUserPolicy(account, scopes, true, false), { create: true, maintain: true });
  for (const restriction of ['admin_suspended', 'billing_suspended', 'over_plan', 'disk_over_limit']) {
    assert.deepEqual(m.databaseUserPolicy({ ...account, restrictions: [restriction] }, scopes, true, false), { create: false, maintain: true });
  }
  assert.deepEqual(m.databaseUserPolicy({ ...account, lifecycle: 'failed' }, scopes, true, false), { create: false, maintain: true });
  for (const lifecycle of ['provisioning', 'deleting', 'deleted']) assert.deepEqual(m.databaseUserPolicy({ ...account, lifecycle }, scopes, true, false), { create: false, maintain: false });
  for (const [s, admin, busy] of [[scopes, false, false], [scopes, true, true], [['hosting.read', 'hosting.databases'], true, false], [['hosting.database_users'], true, false]]) assert.deepEqual(m.databaseUserPolicy(account, s, admin, busy), { create: false, maintain: false });
  assert.equal(m.databaseUserPolicy(account, ['*'], true, false).create, true);
  assert.equal(m.hasScope(scopes, 'hosting.databases'), false);
});

test('creation uses present PostgreSQL of this account and counts all credentials across assigned databases', () => {
  assert.equal(m.databaseUserCreateError('another', database, databases, response), null);
  for (const db of [{ ...database, state: 'absent' }, { ...database, engine: 'mariadb' }]) {
    assert.equal(m.databaseUserDatabaseUsable(db), false);
    assert.ok(m.databaseUserCreateError('another', db, { ...databases, data: [db] }, response));
  }
  assert.ok(m.databaseUserCreateError('another', { ...database, id: 'other-account-db' }, databases, response));
  const full = Array.from({ length: 10 }, (_, index) => ({ ...record(index), database_id: `db-${index}` }));
  assert.ok(m.databaseUserCreateError('another', database, databases, { ...response, data: full }));
  assert.equal(m.databaseUserCreateError('another', database, databases, { ...response, data: full.slice(1) }), null);
  const history = Array.from({ length: 40 }, (_, index) => record(index, 'absent'));
  assert.ok(m.databaseUserCreateError('another', database, databases, { ...response, data: history }));
  assert.equal(m.databaseUserCreateError('another', database, databases, { ...response, data: history.slice(1) }), null);
  assert.ok(m.databaseUserNameError('app', { ...response, data: [{ ...user, database_id: 'other-db', state: 'absent' }] }));
});

test('name and password validation reject boundary, whitespace, control and Unicode values without normalizing', () => {
  for (const name of ['a', 'a_01', 'a'.repeat(24)]) assert.equal(m.databaseUserNameError(name, { ...response, data: [] }), null);
  for (const name of ['', 'A', '1app', 'app ', 'app\n', 'app\r', 'a'.repeat(25), 'é', 'a-b']) assert.ok(m.databaseUserNameError(name, response));
  for (const password of ['!'.repeat(16), '~'.repeat(128), 'Abcd1234!#$%^&*()']) assert.equal(m.databaseUserPasswordError(password), null);
  for (const password of ['!'.repeat(15), '!'.repeat(129), '!'.repeat(16) + '\n', '!'.repeat(16) + '\r', ' ' + '!'.repeat(16), '!'.repeat(16) + ' ', '!'.repeat(16) + '\x7f', '!'.repeat(16) + '\t', '!'.repeat(16) + 'é']) assert.ok(m.databaseUserPasswordError(password));
  assert.equal(m.databaseUserDeleteConfirmed(user.db_user, user), true);
  for (const typed of [user.name, user.database_name, user.db_user + ' ', user.db_user.toUpperCase(), '']) assert.equal(m.databaseUserDeleteConfirmed(typed, user), false);
  assert.equal(m.databaseUserDeleteConfirmed(user.db_user, { ...user, state: 'absent' }), false);
});

test('new response validation accepts the exact envelope without lifecycle and keeps legacy authentication separate', () => {
  assert.equal(m.validDatabaseUsersResponse(response), true);
  assert.equal(m.validDatabaseUsersResponse({ ...response, data: [] }), true);
  assert.equal(m.validDatabaseUsersResponse({ ...response, data: [record(0, 'absent')] }), true);
  for (const invalid of [null, {}, databases, { ...response, data: null }, { ...response, data: [null] }, { ...response, data: [user, user] },
    ...[{ id: 'dbu_short' }, { id: user.id + '\n' }, { db_user: database.db_user }, { engine: 'mariadb' }, { state: 'ready' }, { revision: 0 }, { revision: 1.2 }, { name: 'app\n' }, { database_id: '' }, { database_name: '' }, { created_at: 'invalid' }].map(change => ({ ...response, data: [{ ...user, ...change }] })),
    ...[{ authentication: 'unix_socket' }, { public_listener: true }, { postgresql_port: 5432 }, { postgresql_socket: '/tmp' }].map(change => ({ ...response, connection: { ...response.connection, ...change } })),
    ...[{ mariadb: true }, { per_user_grants: true }, { read_write: false }, { postgresql: false }].map(change => ({ ...response, capabilities: { ...response.capabilities, ...change } })),
    { ...response, limits: { max_present: 20, max_records: 40 } }, { ...response, limits: { max_present: 10, max_records: 41 } },
    { ...response, data: Array.from({ length: 11 }, (_, i) => record(i)) }, { ...response, data: Array.from({ length: 41 }, (_, i) => record(i, 'absent')) },
    { ...response, data: [record(0), { ...record(1), name: record(0).name }] },
  ]) assert.equal(m.validDatabaseUsersResponse(invalid), false, JSON.stringify(invalid));
});

test('API encodes account/user IDs and sends exact 202 payloads, revisions, CSRF and stable retry keys', async () => {
  const original = globalThis.fetch;
  const calls = [];
  const ctrl = new AbortController();
  globalThis.fetch = async (url, options) => { calls.push({ url, options }); return new Response(JSON.stringify(options.method === 'GET' ? (url.endsWith('/databases') ? databases : response) : { job_id: 'job-a', account_id: account.id, status: 'queued' }), { status: options.method === 'GET' ? 200 : 202 }); };
  try {
    assert.deepEqual(await m.api.listDatabaseUsers(account.id, ctrl.signal), response);
    assert.equal(calls[0].url, '/api/v1/hosting-accounts/host%2Fa/database-users');
    assert.equal(calls[0].options.signal, ctrl.signal);
    const input = { database_id: database.id, name: 'another', password: 'Synthetic1234567!' };
    for (let i = 0; i < 2; i++) assert.equal((await m.api.createDatabaseUser('csrf', account.id, input, 'same-create')).job_id, 'job-a');
    const rotate = { expected_revision: 3, password: input.password };
    await m.api.rotateDatabaseUserPassword('csrf', account.id, 'dbu/a', rotate, 'same-rotate');
    await m.api.deleteDatabaseUser('csrf', account.id, 'dbu/a', 3, 'same-delete');
    assert.deepEqual(calls.slice(1).map(call => JSON.parse(call.options.body)), [input, input, rotate, { expected_revision: 3 }]);
    assert.deepEqual(calls.map(call => call.options.method), ['GET', 'POST', 'POST', 'POST', 'DELETE']);
    assert.equal(calls[3].url, '/api/v1/hosting-accounts/host%2Fa/database-users/dbu%2Fa/password');
    assert.equal(calls[4].url, '/api/v1/hosting-accounts/host%2Fa/database-users/dbu%2Fa');
    assert.deepEqual(calls.slice(1).map(call => call.options.headers['Idempotency-Key']), ['same-create', 'same-create', 'same-rotate', 'same-delete']);
    for (const call of calls.slice(1)) assert.equal(call.options.headers['X-CSRF-Token'], 'csrf');
    for (const call of calls) assert.equal(call.options.credentials, 'same-origin');
    assert.deepEqual(await m.api.listDatabases(account.id), databases);
    assert.equal(databases.connection.authentication, 'unix_socket');
    assert.equal(databases.limits.password_auth, false);
  } finally { globalThis.fetch = original; }
});

test('API rejects malformed GET or acknowledgements and retains ambiguous retry classification', async () => {
  const original = globalThis.fetch;
  try {
    for (const body of [{}, databases, { ...response, connection: { ...response.connection, authentication: 'peer' } }]) {
      globalThis.fetch = async () => new Response(JSON.stringify(body));
      await assert.rejects(m.api.listDatabaseUsers(account.id), error => error instanceof m.ApiError && error.code === 'invalid_response');
    }
    for (const [status, ack] of [[200, { job_id: 'job', status: 'queued' }], [202, {}], [202, { job_id: '', status: 'queued' }], [202, { job_id: 'job', status: 'unknown' }], [202, { job_id: 'job', status: 'queued', account_id: 'other' }]]) {
      globalThis.fetch = async () => new Response(JSON.stringify(ack), { status });
      await assert.rejects(m.api.deleteDatabaseUser('csrf', account.id, user.id, 3, 'stable'), error => error instanceof m.ApiError && error.code === 'invalid_response');
    }
    for (const status of [408, 429, 500, 503]) assert.equal(m.databaseUserRetryNeeded(new m.ApiError(status, 'failed', '', '')), true);
    for (const status of [400, 401, 403, 404, 409]) assert.equal(m.databaseUserRetryNeeded(new m.ApiError(status, 'failed', '', '')), false);
    assert.equal(m.databaseUserRetryNeeded(new Error('offline')), true);
    assert.equal(m.databaseUserRetryNeeded(new m.ApiError(202, 'invalid_response', '', '')), true);
  } finally { globalThis.fetch = original; }
});

test('read-only listing shows generated users, assigned DB, history, revision and socket metadata with no mutation controls', () => {
  const html = m.list({ response: { ...response, data: [user, record(1, 'absent')] } });
  for (const expected of [user.db_user, user.database_name, 'Revision 3', 'present', 'absent', '/var/run/postgresql', '5433', 'scram-sha-256', 'CREATE', 'peer', '10 DB user', '40 bản ghi']) assert.ok(html.includes(expected), expected);
  assert.doesNotMatch(html, /<input|<select|<button|<form/);
  const admin = m.list({ response: { ...response, data: [user, record(1, 'absent')] }, onAction() {} });
  assert.equal((admin.match(/<button/g) ?? []).length, 2);
  assert.equal((admin.match(/disabled=""/g) ?? []).length, 2);
  assert.match(m.list({ response: { ...response, data: [] } }), /chưa có DB user/);
  const readonly = m.section({ account, scopes, refreshSignal: 0 });
  assert.match(readonly, /Chỉ đọc/);
  assert.match(readonly, /Đang tải DB user/);
  assert.doesNotMatch(readonly, /<input|<select|<form/);
  const denied = m.section({ account, scopes: ['hosting.database_users'], refreshSignal: 0 });
  assert.match(denied, /Cần quyền hosting.read/);
});
