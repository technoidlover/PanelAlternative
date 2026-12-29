import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const root = fileURLToPath(new URL('..', import.meta.url));
const temp = fs.mkdtempSync(path.join(root, 'node_modules/.admin-file-backups-'));
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));
const outfile = path.join(temp, 'backups.cjs');
await esbuild.build({ stdin: { contents: `export * from './src/utils/adminFileBackups';
import React from 'react';import {renderToStaticMarkup} from 'react-dom/server';import {AdminFileBackupsPage} from './src/pages/AdminFileBackupsPage';
export const page=props=>renderToStaticMarkup(React.createElement(AdminFileBackupsPage,props));`, resolveDir: root }, bundle: true, platform: 'node', format: 'cjs', outfile, loader: { '.css': 'empty' } });
const m = await import(pathToFileURL(outfile).href);
const id = 'fbk_' + 'a'.repeat(24);
const backup = (change = {}) => ({ id, account_id: 'host_1', username: 'tenant1', area: 'public_html', label: 'daily_1', status: 'ready', size_bytes: 128,
  sha256: 'b'.repeat(64), entries: 2, uncompressed_bytes: 512, created_at: '2026-12-13T01:00:00Z', ...change });
const list = (data = [backup()]) => ({ account_id: 'host_1', username: 'tenant1', data,
  limits: { max_backups: 10, max_archive_bytes: 8388608, max_uncompressed_bytes: 33554432, max_entries: 1000 },
  capabilities: { files_only: true, restore_to_private: true, overwrite_restore: false, download: false } });
const request = action => m.freezeFileBackupRequest(action, 'host_1', 'tenant1', 'frozen-key', 'tenant1', 'public_html', 'daily_1', id);
const receipt = (action = 'create', change = {}) => ({ operation_id: 'fbop_' + 'c'.repeat(24), action,
  status: { create: 'ready', restore: 'restored', delete: 'absent' }[action],
  backup: backup(action === 'delete' ? { status: 'absent', size_bytes: 0, sha256: '' } : {}),
  restored_path: action === 'restore' ? 'private/recovered_' + 'd'.repeat(24) : '', ...change });

test('listing needs hosting.read only; mutation requires backups.manage and never server.read', () => {
  assert.equal(m.fileBackupsAllowed(['hosting.read']), true);
  assert.equal(m.fileBackupsAllowed(['hosting.read'], true), false);
  assert.equal(m.fileBackupsAllowed(['backups.manage'], true), false);
  assert.equal(m.fileBackupsAllowed(['server.read', 'backups.manage'], true), false);
  assert.equal(m.fileBackupsAllowed(['hosting.read', 'backups.manage'], true), true);
  assert.equal(m.fileBackupsAllowed(['*'], true), true);
  assert.equal(m.fileBackupsAllowed([]), false);
});
test('labels, areas and exact username confirmations fail closed without trimming', () => {
  for (const value of ['a', 'daily_1', 'a'.repeat(24)]) assert.equal(m.fileBackupLabelValid(value), true);
  for (const value of ['', 'a'.repeat(25), 'A', '1a', ' a', 'a ', 'a\n', '../a', 'é', 'a-b']) assert.equal(m.fileBackupLabelValid(value), false, value);
  for (const value of ['public_html', 'app', 'private']) assert.equal(m.fileBackupAreaValid(value), true);
  for (const value of ['../private', '/', '', null]) assert.equal(m.fileBackupAreaValid(value), false);
  assert.equal(m.fileBackupConfirmed('tenant1', 'tenant1'), true);
  for (const value of ['tenant1 ', 'Tenant1', '', 'tenant2']) assert.equal(m.fileBackupConfirmed(value, 'tenant1'), false);
  assert.equal(m.fileBackupConfirmed('', ''), false);
});
test('LIST binds all records to selected account and enforces native limits and capabilities', () => {
  assert.equal(m.validAdminFileBackups(list(), 'host_1', 'tenant1'), true);
  assert.equal(m.validAdminFileBackups(list([]), 'host_1', 'tenant1'), true);
  for (const change of [{ account_id: 'host_2' }, { username: 'tenant2' }, { id: id + '\n' }, { label: 'bad-label' }, { status: 'failed' }, { size_bytes: -1 },
    { size_bytes: 8388609 }, { size_bytes: 1.5 }, { entries: 1001 }, { uncompressed_bytes: 33554433 }, { sha256: '' }, { created_at: 'today' }]) {
    assert.equal(m.validAdminFileBackups(list([backup(change)]), 'host_1', 'tenant1'), false, JSON.stringify(change));
  }
  for (const [key, value] of Object.entries(list().limits)) assert.equal(m.validAdminFileBackups({ ...list(), limits: { ...list().limits, [key]: value + 1 } }, 'host_1', 'tenant1'), false);
  for (const [key, value] of Object.entries(list().capabilities)) assert.equal(m.validAdminFileBackups({ ...list(), capabilities: { ...list().capabilities, [key]: !value } }, 'host_1', 'tenant1'), false);
  assert.equal(m.validAdminFileBackups(list([backup(), backup()]), 'host_1', 'tenant1'), false);
  assert.equal(m.validFileBackup(backup({ status: 'absent', size_bytes: 0, sha256: '' }), 'host_1', 'tenant1'), true);
  assert.equal(m.validFileBackup(backup({ status: 'uncertain', size_bytes: 0, sha256: '' }), 'host_1', 'tenant1'), true);
});
test('frozen request preserves exactly the retry key, action and body', () => {
  const r = request('create'), encoded = JSON.stringify(r);
  assert.equal(Object.isFrozen(r), true); assert.equal(Object.isFrozen(r.input), true);
  assert.throws(() => { r.key = 'different'; }, TypeError);
  assert.throws(() => { r.input.label = 'different'; }, TypeError);
  assert.equal(JSON.stringify(r), encoded);
  assert.deepEqual(request('delete').input, { confirmation: 'tenant1' });
  assert.deepEqual(request('restore').input, { confirmation: 'tenant1' });
  assert.throws(() => m.freezeFileBackupRequest('create', 'host_1', 'tenant1', 'key', 'tenant2'));
  assert.throws(() => m.freezeFileBackupRequest('delete', 'host_1', 'tenant1', 'key', 'tenant1'));
});
test('create success requires receipt and independent matching LIST metadata', () => {
  const r = request('create'), result = receipt();
  assert.equal(m.fileBackupObserved(r, result, list()), true);
  assert.equal(m.fileBackupObserved(r, result, list([])), false);
  for (const change of [{ status: 'uncertain' }, { sha256: 'e'.repeat(64) }, { area: 'app' }, { entries: 3 }, { label: 'other' }, { created_at: '2026-12-12T01:00:00Z' }]) {
    assert.equal(m.fileBackupObserved(r, result, list([backup(change)])), false);
  }
  assert.equal(m.fileBackupObserved(r, { ...result, action: 'delete' }, list()), false);
  assert.equal(m.fileBackupObserved(r, { ...result, operation_id: 'bad' }, list()), false);
});
test('delete requires absent LIST record or removal, never ready or uncertain', () => {
  const r = request('delete'), result = receipt('delete');
  assert.equal(m.fileBackupObserved(r, result, list([])), true);
  assert.equal(m.fileBackupObserved(r, result, list([result.backup])), true);
  assert.equal(m.fileBackupObserved(r, result, list()), false);
  assert.equal(m.fileBackupObserved(r, result, list([backup({ status: 'uncertain' })])), false);
  assert.equal(m.fileBackupObserved(r, { ...result, backup: backup() }, list([])), false);
});
test('restore requires matching LIST and native private recovery path receipt', () => {
  const r = request('restore'), result = receipt('restore');
  assert.equal(m.fileBackupObserved(r, result, list()), true);
  assert.equal(m.fileBackupObserved(r, result, list([])), false);
  for (const restored_path of ['', 'public_html/recovered_' + 'd'.repeat(24), 'private/../public_html', result.restored_path + '\n']) {
    assert.equal(m.fileBackupObserved(r, { ...result, restored_path }, list()), false);
  }
});
test('page advertises only files and read-only requirements', () => {
  const html = m.page({ csrfToken: 'csrf', scopes: ['hosting.read'] });
  assert.match(html, /Sao lưu tệp tài khoản/); assert.match(html, /không khôi phục toàn bộ hosting/); assert.match(html, /Đang kiểm tra phiên/);
  assert.match(m.page({ csrfToken: 'csrf', scopes: ['backups.manage'] }), /Cần quyền hosting.read/);
});
