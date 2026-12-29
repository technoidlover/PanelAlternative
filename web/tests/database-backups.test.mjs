import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const temp = fs.mkdtempSync(fileURLToPath(new URL('../node_modules/.database-backups-', import.meta.url)));
const output = path.join(temp, 'backups.cjs');
await esbuild.build({ stdin: {
  contents: `import React from 'react'; import {renderToStaticMarkup} from 'react-dom/server';
    import {DatabaseBackupList, DatabaseBackupsSection} from './src/components/DatabaseBackupsSection';
    import {ConfirmDeleteDialog} from './src/components/ConfirmDeleteDialog';
    export * from './src/utils/databaseBackups';
    export {backupRetryNeeded} from './src/components/DatabaseBackupsSection';
    export {api, ApiError} from './src/api/client';
    export const list = props => renderToStaticMarkup(React.createElement(DatabaseBackupList, props));
    export const section = props => renderToStaticMarkup(React.createElement(DatabaseBackupsSection, props));
    export const deleteDialog = props => renderToStaticMarkup(React.createElement(ConfirmDeleteDialog, props));`,
  resolveDir: fileURLToPath(new URL('..', import.meta.url)),
}, bundle: true, platform: 'node', format: 'cjs', outfile: output });
const m = await import(pathToFileURL(output).href);
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));

const account = { id: 'host/a', lifecycle: 'ready', restrictions: [] };
const scopes = ['hosting.read', 'hosting.database_backups'];
const backup = { id: 'bkp_' + 'a'.repeat(24), source_database_id: 'db_' + 'b'.repeat(24), engine: 'postgresql', source_database_name: 'hn_tenant_app', label: 'daily', status: 'ready', size_bytes: 1024, sha256: 'c'.repeat(64), created_at: '2026-12-05T00:00:00Z' };
const response = { data: [backup], limits: { max_present: 10, max_records: 40, max_archive_bytes: 67108864 }, capabilities: { postgresql: true, mariadb: true, local_only: true, restore_to_new_database: true, overwrite_restore: false, download: false } };
const db = { id: backup.source_database_id, engine: 'postgresql', name: 'app', database_name: backup.source_database_name, state: 'present' };
const databases = { data: [db], lifecycle: 'ready', restrictions: [] };
const record = (index, status = 'absent') => ({ ...backup, id: 'bkp_' + index.toString(16).padStart(24, '0'), label: 'backup_' + index, status });

test('backup management is independent of database and credential permissions and user role always wins', () => {
  assert.deepEqual(m.backupPolicy(account, scopes, true, false), { write: true, remove: true });
  assert.deepEqual(m.backupPolicy(account, ['*'], true, false), { write: true, remove: true });
  for (const s of [['hosting.database_backups'], ['hosting.read'], ['hosting.read', 'hosting.databases', 'hosting.database_users']]) {
    assert.deepEqual(m.backupPolicy(account, s, true, false), { write: false, remove: false });
  }
  assert.deepEqual(m.backupPolicy(account, ['*'], false, false), { write: false, remove: false });
  assert.deepEqual(m.backupPolicy(account, scopes, true, true), { write: false, remove: false });
  for (const restriction of ['admin_suspended', 'billing_suspended', 'disk_over_limit', 'plan_over_limit']) {
    assert.deepEqual(m.backupPolicy({ ...account, restrictions: [restriction] }, scopes, true, false), { write: false, remove: true });
  }
  assert.deepEqual(m.backupPolicy({ ...account, lifecycle: 'failed' }, scopes, true, false), { write: false, remove: true });
  for (const lifecycle of ['provisioning', 'deleting', 'deleted']) assert.deepEqual(m.backupPolicy({ ...account, lifecycle }, scopes, true, false), { write: false, remove: false });
});

test('the exact envelope rejects missing fields, contradictory capabilities and unsafe ready metadata', () => {
  assert.equal(m.validDatabaseBackupsResponse(response), true);
  assert.equal(m.validDatabaseBackupsResponse({ ...response, data: [] }), true);
  for (const status of ['queued', 'failed', 'deleting', 'absent']) {
    assert.equal(m.validDatabaseBackupsResponse({ ...response, data: [{ ...backup, status, size_bytes: 0, sha256: '' }] }), true);
  }
  for (const patch of [{ engine: 'mysql' }, { status: 'present' }, { source_database_id: '' }, { source_database_name: null }, { size_bytes: -1 }, { size_bytes: 0 }, { size_bytes: 67108865 }, { size_bytes: 1.5 }, { sha256: '' }, { sha256: 'c'.repeat(64) + '\n' }, { label: 'daily\n' }, { label: 'Daily' }, { id: backup.id + '\n' }, { created_at: 'invalid' }]) {
    assert.equal(m.validDatabaseBackupsResponse({ ...response, data: [{ ...backup, ...patch }] }), false, JSON.stringify(patch));
  }
  for (const field of Object.keys(backup)) {
    const item = { ...backup }; delete item[field];
    assert.equal(m.validDatabaseBackupsResponse({ ...response, data: [item] }), false, field);
  }
  for (const field of Object.keys(response.capabilities)) {
    assert.equal(m.validDatabaseBackupsResponse({ ...response, capabilities: { ...response.capabilities, [field]: !response.capabilities[field] } }), false, field);
  }
  for (const field of Object.keys(response.limits)) {
    assert.equal(m.validDatabaseBackupsResponse({ ...response, limits: { ...response.limits, [field]: response.limits[field] + 1 } }), false);
  }
  const rows = Array.from({ length: 40 }, (_, i) => record(i, i < 10 ? 'ready' : 'absent'));
  assert.equal(m.validDatabaseBackupsResponse({ ...response, data: rows }), true);
  assert.equal(m.validDatabaseBackupsResponse({ ...response, data: rows.map((item, i) => i === 10 ? { ...item, status: 'failed' } : item) }), false);
  assert.equal(m.validDatabaseBackupsResponse({ ...response, data: [...rows, record(40)] }), false);
  assert.equal(m.validDatabaseBackupsResponse({ ...response, data: [backup, backup] }), false);
});

test('create validates global label history, source ownership and shared bounds', () => {
  assert.equal(m.backupCreateError('fresh', db.id, databases, response), null);
  for (const label of ['daily', 'daily ', 'x\n', 'A', '_a', '1a', 'a'.repeat(25)]) assert.ok(m.backupCreateError(label, db.id, databases, response));
  for (const status of ['failed', 'absent']) assert.ok(m.backupCreateError('daily', db.id, databases, { ...response, data: [{ ...backup, status }] }));
  for (const history of [[], [{ ...db, state: 'absent' }], [{ ...db, id: 'not-owned' }]]) assert.ok(m.backupCreateError('fresh', db.id, { ...databases, data: history }, response));
  for (const [count, status] of [[10, 'ready'], [10, 'failed'], [10, 'queued'], [10, 'deleting'], [40, 'absent']]) {
    const data = Array.from({ length: count }, (_, i) => record(i, status));
    assert.ok(m.backupCreateError('fresh', db.id, databases, { ...response, data }));
    assert.equal(m.backupCreateError('fresh', db.id, databases, { ...response, data: data.slice(1) }), null);
  }
});

test('restore uses fresh same-engine history, including deleted records; source need not exist', () => {
  for (const engine of ['postgresql', 'mariadb']) {
    const source = { ...backup, engine };
    const history = { ...databases, data: [{ ...db, engine, state: 'absent' }] };
    assert.equal(m.backupRestoreError('clone', source, history), null);
    assert.ok(m.backupRestoreError('app', source, history));
    assert.equal(m.backupRestoreError('app', source, { ...history, data: [{ ...db, engine: engine === 'postgresql' ? 'mariadb' : 'postgresql' }] }), null);
    assert.equal(m.backupRestoreError('clone', source, { ...history, data: [] }), null);
    for (const name of ['', 'Clone', 'clone\n', 'clone ', 'a'.repeat(25)]) assert.ok(m.backupRestoreError(name, source, history));
    for (const status of ['queued', 'failed', 'deleting', 'absent']) assert.ok(m.backupRestoreError('clone', { ...source, status }, history));
    for (const [count, state] of [[20, 'present'], [40, 'absent']]) assert.ok(m.backupRestoreError('clone', source, { ...history, data: Array.from({ length: count }, (_, i) => ({ ...db, name: 'app_' + i, state })) }));
  }
  assert.equal(m.validBackupDatabaseHistory(databases), true);
  for (const data of [null, [{}], [{ ...db, name: '' }], [{ ...db, engine: 'mysql' }]]) assert.equal(m.validBackupDatabaseHistory({ ...databases, data }), false);
  assert.equal(m.validBackupDatabaseHistory({ data: [] }), false);
});

test('only ready or failed backups have exact label delete; rows preserve API metadata and never offer download/import', () => {
  for (const status of ['ready', 'failed']) {
    assert.equal(m.backupDeleteConfirmed('daily', { ...backup, status }), true);
    for (const typed of ['Daily', 'daily ', ' daily', backup.source_database_name, backup.id]) assert.equal(m.backupDeleteConfirmed(typed, { ...backup, status }), false);
  }
  for (const status of ['queued', 'deleting', 'absent']) {
    assert.equal(m.backupDeleteConfirmed('daily', { ...backup, status }), false);
    assert.doesNotMatch(m.list({ response: { ...response, data: [{ ...backup, status }] }, onAction() {} }), /<button/);
  }
  const html = m.list({ response });
  for (const value of [backup.label, backup.source_database_id, backup.source_database_name, backup.sha256, 'SHA-256', '64 MiB', '40', '10']) assert.ok(html.includes(value), value);
  assert.doesNotMatch(html, /<button|<input|<form|download|import/);
  const failed = m.list({ response: { ...response, data: [{ ...backup, status: 'failed' }] }, onAction() {} });
  assert.match(failed, /Xóa sao lưu daily/);
  assert.doesNotMatch(failed, /aria-label="Khôi phục/);
  const section = m.section({ account, scopes: ['*'], refreshSignal: 0 });
  assert.match(section, /không phải bản dự phòng ngoài máy chủ/);
  assert.match(section, /không sao chép hay tạo thông tin đăng nhập/);
  for (const text of ['bảng thường và sequence', 'schema public', 'InnoDB', 'view, routine, event, trigger', 'cột sinh', 'kiểu dữ liệu tùy chỉnh', 'phân vùng', 'ASCII', 'định danh không đơn giản']) assert.ok(section.includes(text), text);
  assert.match(html, /Tệp PostgreSQL không nén/);
  const failedHosting = m.section({ account: { ...account, lifecycle: 'failed' }, scopes, refreshSignal: 0, admin: { busy: false } });
  for (const text of ['Reconcile', 'kết quả chưa xác định', 'DB mới được giữ lại', 'nhãn khác', 'không chạy lại lượt nhập dang dở']) assert.ok(failedHosting.includes(text), text);
  assert.doesNotMatch(section, /<form|<input|<select/);
  const deletion = m.deleteDialog({ account: { ...account, username: 'tenant' }, submitting: false, onConfirm() {}, onCancel() {} });
  assert.match(deletion, /Tất cả tệp sao lưu cơ sở dữ liệu cục bộ của hosting cũng bị xóa vĩnh viễn/);
  assert.match(deletion, /không được giữ để khôi phục hosting sau khi xóa/);
});

test('API uses exact encoded paths, CSRF, stable retry keys, 202 job ack and bodyless DELETE', async () => {
  const original = globalThis.fetch, calls = [];
  const ack = { job_id: 'job-backup', account_id: account.id, status: 'queued' };
  globalThis.fetch = async (url, options) => { calls.push({ url, options }); return new Response(JSON.stringify(options.method === 'GET' ? response : ack), { status: options.method === 'GET' ? 200 : 202 }); };
  try {
    assert.deepEqual(await m.api.listDatabaseBackups(account.id), response);
    const input = { database_id: db.id, label: 'fresh' };
    await m.api.createDatabaseBackup('csrf', account.id, input, 'same-key');
    await m.api.createDatabaseBackup('csrf', account.id, input, 'same-key');
    assert.deepEqual(await m.api.restoreDatabaseBackup('csrf', account.id, 'backup/a', { name: 'clone' }, 'restore-key'), ack);
    await m.api.deleteDatabaseBackup('csrf', account.id, 'backup/a', 'delete-key');
    assert.equal(calls[0].url, '/api/v1/hosting-accounts/host%2Fa/database-backups');
    assert.equal(calls[3].url, calls[0].url + '/backup%2Fa/restore');
    assert.equal(calls[4].url, calls[0].url + '/backup%2Fa');
    assert.deepEqual(calls.slice(1, 4).map(call => JSON.parse(call.options.body)), [input, input, { name: 'clone' }]);
    assert.equal(calls[1].options.headers['Idempotency-Key'], calls[2].options.headers['Idempotency-Key']);
    assert.equal(calls[4].options.method, 'DELETE');
    assert.equal(calls[4].options.body, undefined);
    assert.equal(calls[4].options.headers['Content-Type'], undefined);
    for (const { options } of calls.slice(1)) { assert.equal(options.headers['X-CSRF-Token'], 'csrf'); assert.equal(options.credentials, 'same-origin'); }
    for (const [status, body] of [[200, ack], [202, {}], [202, { ...ack, account_id: 'other' }], [202, { ...ack, job_id: '' }], [202, { ...ack, status: 'ready' }], [204, undefined]]) {
      globalThis.fetch = async () => new Response(body ? JSON.stringify(body) : null, { status });
      await assert.rejects(m.api.deleteDatabaseBackup('csrf', account.id, backup.id, 'retry'), error => error.code === 'invalid_response' && m.backupRetryNeeded(error));
    }
    globalThis.fetch = async () => new Response(JSON.stringify({ data: [] }), { status: 200 });
    await assert.rejects(m.api.listDatabaseBackups(account.id), error => error.code === 'invalid_response');
  } finally { globalThis.fetch = original; }
});

test('ambiguous outcomes retry; definitive rejections release the pending request', () => {
  for (const status of [408, 429, 500, 503]) assert.equal(m.backupRetryNeeded(new m.ApiError(status, 'test', '', '')), true);
  for (const status of [400, 401, 403, 404, 409, 422]) assert.equal(m.backupRetryNeeded(new m.ApiError(status, 'test', '', '')), false);
  assert.equal(m.backupRetryNeeded(new TypeError('network')), true);
  assert.equal(m.databaseBackupJobLabel('database_restore'), 'Khôi phục DB mới');
});
