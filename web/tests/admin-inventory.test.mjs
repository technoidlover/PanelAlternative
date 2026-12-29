import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const root = fileURLToPath(new URL('..', import.meta.url));
const temp = fs.mkdtempSync(path.join(root, 'node_modules/.admin-inventory-'));
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));
const output = path.join(temp, 'inventory.cjs');
await esbuild.build({ stdin: { contents: `export * from './src/utils/adminInventory';
  import React from 'react'; import {renderToStaticMarkup} from 'react-dom/server';
  import {AdminInventoryPage} from './src/pages/AdminInventoryPage';
  export const initialPage = kind => renderToStaticMarkup(React.createElement(AdminInventoryPage, {kind}));`, resolveDir: root },
  bundle: true, platform: 'node', format: 'cjs', outfile: output, loader: { '.css': 'empty' } });
const m = await import(pathToFileURL(output).href);
const row = (i = 1, kind = 'primary') => ({ id: `dom_${i}`, hostname: `host${i}.example.test`, kind,
  state: 'present', created_at: '2026-12-09T00:00:00Z', account_id: `acc_${i}`, username: `owner${i}`,
  account_hostname: `owner${i}.example.test`, lifecycle: 'ready' });
const response = (data, kind = 'domains', page = 1, total = data.length, per = 25) => ({ kind, available: true,
  note: 'Stored records only.', data, pagination: { page, per_page: per, total, total_pages: Math.ceil(total / per) } });

test('supported domain rows retain actual ownership, primary and alias kinds', () => {
  assert.ok(m.validAdminInventoryResponse(response([row(1), row(2, 'alias')]), 'domains'));
  assert.ok(m.validAdminInventoryResponse(response([row(1, 'alias')], 'aliases'), 'aliases'));
  for (const lifecycle of ['provisioning', 'ready', 'deleting', 'deleted', 'failed']) {
    assert.ok(m.validAdminInventoryResponse(response([{ ...row(), lifecycle }]), 'domains'));
  }
  for (const patch of [{ account_id: '' }, { username: null }, { account_hostname: '' }, { kind: 'subdomain' },
    { kind: 'addon' }, { kind: ['alias'] }, { state: ['present'] }, { lifecycle: ['ready'] },
    { state: 'active' }, { lifecycle: 'unknown' }, { created_at: 'yesterday' },
    { created_at: '2026-02-30T00:00:00Z' }, { created_at: '2026-12-09T24:00:00Z' }, { hostname: '<script>' }]) {
    assert.equal(m.validAdminInventoryResponse(response([{ ...row(), ...patch }]), 'domains'), false);
  }
  assert.equal(m.validAdminInventoryResponse(response([row()], 'aliases'), 'aliases'), false);
  assert.equal(m.validAdminInventoryResponse(response([row()]), 'aliases'), false);
});

test('pagination validates complete pages, finite counts, duplicates and selected filters', () => {
  assert.ok(m.validAdminInventoryResponse(response([], 'domains', 1, 0), 'domains'));
  assert.ok(m.validAdminInventoryResponse(response(Array.from({ length: 7 }, (_, i) => row(i)), 'domains', 3, 57), 'domains', { page: 3 }));
  assert.ok(m.validAdminInventoryResponse(response([], 'domains', 1000000, 57, 100), 'domains', { page: 1000000, per_page: 100 }));
  assert.equal(m.validAdminInventoryResponse(response([row()], 'domains', 1, 57), 'domains'), false);
  assert.equal(m.validAdminInventoryResponse(response([row(), row()]), 'domains'), false);
  assert.equal(m.validAdminInventoryResponse(response([row(), { ...row(2), hostname: row().hostname }]), 'domains'), false);
  assert.equal(m.validAdminInventoryResponse(response([row()]), 'domains', { status: 'absent' }), false);
  for (const patch of [{ total: Infinity }, { total: -1 }, { total: Number.MAX_SAFE_INTEGER + 1 }, { total_pages: 2 }, { per_page: 101 }, { page: 2 }]) {
    const value = response([row()]); value.pagination = { ...value.pagination, ...patch };
    assert.equal(m.validAdminInventoryResponse(value, 'domains'), false);
  }
});

test('unsupported inventories explicitly report unavailable without fabricated values', () => {
  for (const kind of ['subdomains', 'bandwidth']) {
    const value = { ...response([], kind), available: false, note: 'Source unavailable.' };
    assert.ok(m.validAdminInventoryResponse(value, kind));
    assert.equal(m.validAdminInventoryResponse({ ...value, available: true }, kind), false);
    assert.equal(m.validAdminInventoryResponse({ ...value, data: [row()] }, kind), false);
    assert.equal(m.validAdminInventoryResponse({ ...value, note: '' }, kind), false);
    assert.equal(m.validAdminInventoryResponse({ ...value, pagination: { ...value.pagination, total: 1, total_pages: 1 } }, kind), false);
    assert.ok(m.ADMIN_INVENTORY_UNAVAILABLE[kind]);
  }
});

test('query helper encodes literal search and rejects invalid or unsupported query parameters', () => {
  const query = new URL(m.adminInventoryPath('aliases', { q: "%_'&account_id=foreign", status: 'absent', page: 2, per_page: 100 }), 'http://local');
  assert.equal(query.pathname, '/api/v1/admin/inventory/aliases');
  assert.equal(query.searchParams.get('q'), "%_'&account_id=foreign");
  assert.equal(query.searchParams.has('account_id'), false);
  for (const params of [{ page: 0 }, { page: 1000001 }, { per_page: 101 }, { page: NaN }, { status: 'ready' },
    { q: '\u0000' }, { q: '\ud800' }, { q: '界'.repeat(129) }, { account_id: 'foreign' }]) {
    assert.throws(() => m.adminInventoryPath('domains', params));
  }
  assert.throws(() => m.adminInventoryPath('../accounts'));
  assert.equal(m.adminInventoryPath('domains'), '/api/v1/admin/inventory/domains');
});

test('initial UI has labeled filters and no fabricated rows or totals', () => {
  const page = m.initialPage('domains');
  assert.match(page, /<h1>Danh sách tên miền<\/h1>/);
  assert.match(page, /type="search"/);
  assert.match(page, /Trạng thái tên miền/);
  assert.match(page, /role="status"/);
  assert.doesNotMatch(page, /<tbody>|0 tên miền/);
  for (const kind of ['bandwidth', 'subdomains']) {
    const unavailable = m.initialPage(kind);
    assert.doesNotMatch(unavailable, /type="search"|0 tên miền|<tbody>/);
  }
  assert.match(m.initialPage('over-quota'), /Độ mới của mẫu đo/);
});

const quotaRow = (patch = {}) => ({ account_id: 'acc_1', username: 'owner1', account_hostname: 'owner1.example.test', lifecycle: 'ready',
  disk_used_bytes: 200, disk_limit_bytes: 100, inodes_used: 3, inodes_limit: 10, sampled_at: '2026-12-09T00:00:00Z', stale: false, over_disk: true, over_inodes: false, ...patch });
const quotaResponse = (data = [quotaRow()], patch = {}) => ({ ...response(data, 'over-quota'),
  coverage: { total_accounts: 4, sampled_accounts: 2, stale_accounts: 0, missing_accounts: 1, failed_accounts: 1, stale_after_seconds: 120, evaluated_at: '2026-12-09T00:00:10Z' }, ...patch });

test('measured quota requires bytes or inodes strictly above a finite desired limit', () => {
  assert.ok(m.validAdminInventoryResponse(quotaResponse(), 'over-quota'));
  assert.ok(m.validAdminInventoryResponse(quotaResponse([quotaRow({ disk_limit_bytes: 0, over_disk: false, inodes_used: 11, over_inodes: true })]), 'over-quota'));
  for (const patch of [{ disk_used_bytes: 100, over_disk: false }, { disk_used_bytes: 99 }, { disk_limit_bytes: 0, over_disk: false },
    { disk_used_bytes: -1 }, { inodes_used: NaN }, { over_disk: false }, { stale: true }, { account_id: '' }]) {
    assert.equal(m.validAdminInventoryResponse(quotaResponse([quotaRow(patch)]), 'over-quota'), false);
  }
  const stale = quotaResponse([quotaRow({ stale: true, sampled_at: '2026-12-08T23:00:00Z' })]); stale.coverage.stale_accounts = 1;
  assert.ok(m.validAdminInventoryResponse(stale, 'over-quota', { status: 'stale' }));
  assert.equal(m.validAdminInventoryResponse(stale, 'over-quota', { status: 'fresh' }), false);
  assert.equal(m.validAdminInventoryResponse(quotaResponse(), 'over-quota', { status: 'stale' }), false);
  assert.throws(() => m.adminInventoryPath('over-quota', { status: 'present' }));
  assert.throws(() => m.adminInventoryPath('domains', { status: 'fresh' }));
});

test('quota missing, failed and stale coverage never becomes fabricated available zero usage', () => {
  const value = quotaResponse([], { available: false, coverage: { total_accounts: 2, sampled_accounts: 0, missing_accounts: 1,
    failed_accounts: 1, stale_accounts: 0, stale_after_seconds: 120, evaluated_at: '2026-12-09T00:00:10Z' } });
  assert.ok(m.validAdminInventoryResponse(value, 'over-quota'));
  assert.equal(m.validAdminInventoryResponse({ ...value, available: true }, 'over-quota'), false);
  for (const patch of [{ missing_accounts: 0 }, { failed_accounts: -1 }, { stale_accounts: 1 }, { evaluated_at: 'bad' }, { stale_after_seconds: 0 }]) {
    assert.equal(m.validAdminInventoryResponse({ ...value, coverage: { ...value.coverage, ...patch } }, 'over-quota'), false);
  }
  assert.equal(m.validAdminInventoryResponse(quotaResponse([quotaRow(), quotaRow()]), 'over-quota'), false);
});
