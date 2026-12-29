import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const temp = fs.mkdtempSync(fileURLToPath(new URL('../node_modules/.admin-system-', import.meta.url)));
const output = path.join(temp, 'test.cjs');
await esbuild.build({
  stdin: {
    contents: `import React from 'react'; import {renderToStaticMarkup} from 'react-dom/server';
      import {AdminSystemPage, AdminSystemResult} from './src/pages/AdminSystemPage';
      export {validAdminSystemSnapshot, adminSystemStatus, filterAdminSystemRows, ADMIN_SYSTEM_TITLES} from './src/utils/adminSystem';
      export const initial = (kind, scopes = ['server.read']) => renderToStaticMarkup(React.createElement(AdminSystemPage, {kind, scopes}));
      export const render = (result, query) => renderToStaticMarkup(React.createElement(AdminSystemResult, {result, query}));`,
    resolveDir: fileURLToPath(new URL('..', import.meta.url)),
  },
  bundle: true, platform: 'node', format: 'cjs', outfile: output, loader: { '.css': 'empty' },
});
const { validAdminSystemSnapshot: valid, adminSystemStatus: status, filterAdminSystemRows: filter, ADMIN_SYSTEM_TITLES: titles, initial, render } = await import(pathToFileURL(output));
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));

const fixture = (kind = 'network') => ({
  kind, collected_at: '2026-12-13T12:34:56.123+07:00',
  sections: [{ id: 'interfaces', title: 'Network interfaces', status: 'ok', columns: ['Name', 'Address'], rows: [['eth0', '192.0.2.1'], ['lo', '127.0.0.1']], note: '' }],
});

test('all five kinds accept the display contract without role or authorization fields', () => {
  for (const kind of ['network', 'time', 'software', 'security', 'certificates']) {
    assert.equal(valid(fixture(kind), kind), true);
    assert.equal(valid(fixture(kind), 'other'), false);
  }
  assert.equal(valid(fixture('network'), 'time'), false);
});

test('rejects malformed envelopes, section fields, statuses and duplicate identifiers', () => {
  for (const value of [null, [], {}, { ...fixture(), sections: null }, { ...fixture(), sections: {} }]) assert.equal(valid(value, 'network'), false);
  for (const [key, value] of [['id', ''], ['id', null], ['title', 1], ['status', 'healthy'], ['note', null], ['columns', [null]], ['rows', null]]) {
    const payload = fixture(); payload.sections[0][key] = value;
    assert.equal(valid(payload, 'network'), false, key);
  }
  for (const key of ['id', 'title', 'status', 'columns', 'rows', 'note']) {
    const payload = fixture(); delete payload.sections[0][key];
    assert.equal(valid(payload, 'network'), false, `missing ${key}`);
  }
  const duplicate = fixture(); duplicate.sections.push(structuredClone(duplicate.sections[0]));
  assert.equal(valid(duplicate, 'network'), false);
});

test('enforces section, row and column boundaries and exact rectangular rows', () => {
  const payload = fixture();
  payload.sections = Array.from({ length: 12 }, (_, i) => ({ ...payload.sections[0], id: String(i), columns: Array(8).fill('Column'), rows: Array.from({ length: 64 }, () => Array(8).fill('')) }));
  assert.equal(valid(payload, 'network'), true);
  payload.sections.push({ ...payload.sections[0], id: 'overflow' });
  assert.equal(valid(payload, 'network'), false);
  for (const rows of [[['one']], [['one', 'two', 'three']], [[1, 'two']], ['not a row'], Array.from({ length: 65 }, () => ['one', 'two'])]) {
    const value = fixture(); value.sections[0].rows = rows;
    assert.equal(valid(value, 'network'), false);
  }
  const columns = fixture(); columns.sections[0].columns = Array(9).fill('Column'); columns.sections[0].rows = [Array(9).fill('value')];
  assert.equal(valid(columns, 'network'), false);
});

test('cell limit counts UTF-8 bytes, including multibyte and supplementary characters', () => {
  for (const [text, expected] of [['a'.repeat(2048), true], ['a'.repeat(2049), false], ['é'.repeat(1024), true], ['é'.repeat(1025), false], ['😀'.repeat(512), true], ['😀'.repeat(513), false]]) {
    const value = fixture(); value.sections[0].rows = [[text, '']];
    assert.equal(valid(value, 'network'), expected);
  }
});

test('validates RFC3339 timestamps with calendar dates and explicit offsets', () => {
  for (const collected_at of ['2026-12-13T00:00:00Z', '2026-12-13t00:00:00z', '2026-12-13T23:59:59.123456789-05:30', '2028-02-29T00:00:00Z']) assert.equal(valid({ ...fixture(), collected_at }, 'network'), true, collected_at);
  for (const collected_at of ['', 'yesterday', '2026-12-13', '2026-12-13T00:00:00', '2026-02-29T00:00:00Z', '2026-02-30T00:00:00Z', '2026-13-01T00:00:00Z', '2026-12-13T24:00:00Z', '2026-12-13T00:00:00+24:00', null]) assert.equal(valid({ ...fixture(), collected_at }, 'network'), false, String(collected_at));
});

test('aggregate status never reports mixed unavailable/partial sections as success', () => {
  const sections = (...statuses) => statuses.map(status => ({ ...fixture().sections[0], status }));
  assert.equal(status([]), 'empty');
  assert.equal(status(sections('ok', 'ok')), 'ok');
  assert.equal(status(sections('unavailable', 'unavailable')), 'unavailable');
  for (const states of [['ok', 'unavailable'], ['ok', 'partial'], ['partial'], ['unavailable', 'partial']]) assert.equal(status(sections(...states)), 'partial');
  assert.equal(valid({ ...fixture(), sections: [] }, 'network'), true);
  const noRows = fixture(); noRows.sections[0].rows = [];
  assert.equal(valid(noRows, 'network'), true);
});

test('all pages render exact titles, view-only scope, accessible loading and disabled refresh', () => {
  assert.deepEqual(Object.values(titles), ['Networking Setup', 'Server Time', 'Installed Software', 'Security Overview', 'SSL/TLS Certificates']);
  for (const kind of Object.keys(titles)) {
    const html = initial(kind);
    assert.equal((html.match(/<h1>/g) || []).length, 1);
    assert.ok(html.includes(titles[kind]));
    assert.match(html, /view-only/);
    assert.match(html, /Chưa hỗ trợ thao tác hệ thống hoặc chỉnh sửa cấu hình/);
    assert.match(html, /role="status"/);
    assert.match(html, /<button[^>]*disabled/);
    assert.doesNotMatch(html, /<tbody>/);
  }
  const denied = initial('security', ['hosting.read']);
  assert.match(denied, /role="alert"/);
  assert.match(denied, /server.read/);
  assert.doesNotMatch(denied, /Đang đọc thông tin/);
  assert.match(initial('security', ['*']), /Đang đọc thông tin/);
});

test('search filters literal cell text without mutating the snapshot or hiding unavailable sections', () => {
  const value = fixture();
  value.sections.push({ id: 'routes', title: 'Routes', status: 'unavailable', columns: [], rows: [], note: 'Collector unavailable' });
  const before = structuredClone(value);
  assert.deepEqual(filter(value.sections[0], ' ETH0 '), [['eth0', '192.0.2.1']]);
  assert.equal(filter(value.sections[0], '127.0.0.1').length, 1);
  const html = render(value, 'no match');
  assert.match(html, /Kết quả chưa đầy đủ/);
  assert.match(html, /Không có dòng phù hợp/);
  assert.match(html, /Routes/);
  assert.match(html, /Không khả dụng/);
  assert.match(html, /Collector unavailable/);
  assert.deepEqual(value, before);
});

test('results escape server-controlled text and expose timestamps, headers and empty states', () => {
  const value = fixture(); value.sections[0].rows[0][0] = '<script>alert(1)</script>';
  value.sections[0].title = '<img src=x onerror=alert(1)>'; value.sections[0].note = '<b>note</b>';
  const html = render(value);
  assert.doesNotMatch(html, /<script>|<img|<b>/);
  assert.match(html, /&lt;script&gt;/);
  assert.match(html, /&lt;b&gt;note/);
  assert.match(html, /<th scope="col">Name/);
  assert.match(html, /<time dateTime="2026-12-13T12:34:56.123\+07:00"/);
  assert.match(html, /UTC\+7/);
  assert.match(render({ ...fixture(), sections: [] }), /không trả về mục kiểm tra nào/);
  value.sections[0].status = 'unavailable'; value.sections[0].rows = [];
  assert.match(render(value), /Không đọc được dữ liệu của các mục/);
  assert.match(render(value), /Không có dữ liệu để hiển thị/);
});
