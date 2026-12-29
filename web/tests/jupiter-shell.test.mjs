import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const temp = fs.mkdtempSync(fileURLToPath(new URL('../node_modules/.jupiter-shell-test-', import.meta.url)));
const output = path.join(temp, 'shell.cjs');
await esbuild.build({ stdin: {
  contents: `import React from 'react'; import {renderToStaticMarkup} from 'react-dom/server';
    import {ShellLayout} from './src/components/ShellLayout'; import {PanelIcon} from './src/components/PanelIcon';
    import {LoginView} from './src/pages/LoginView'; export * from './src/components/ShellLayout';
    export const shell = props => renderToStaticMarkup(React.createElement(ShellLayout, props));
    export const login = props => renderToStaticMarkup(React.createElement(LoginView, props));
    export const icon = name => renderToStaticMarkup(React.createElement(PanelIcon, {name}));`,
  resolveDir: fileURLToPath(new URL('..', import.meta.url)),
}, bundle: true, platform: 'node', format: 'cjs', outfile: output });
const { normalizeToolQuery, toolSearchResults, selectFirstToolResult, toolSearchShortcutAllowed, navPanelIcon, shell, login, icon } = await import(pathToFileURL(output).href);
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));

const entries = [
  { id: 'files', label: 'Quản lý tệp', category: 'Tệp', keywords: 'file manager upload', onSelect() {} },
  { id: 'usage', label: 'Dung lượng và inode', category: 'Thống kê', keywords: 'disk quota CPU RAM', onSelect() {} },
  { id: 'domains', label: 'Tên miền', category: 'Tên miền', keywords: 'hostname alias', onSelect() {} },
];

test('search normalizes Vietnamese accents, crossed d, case and whitespace in labels/categories/keywords', () => {
  assert.equal(normalizeToolQuery('  ĐĨA   Đang\tDÙNG  '), 'dia dang dung');
  assert.equal(normalizeToolQuery('Te\u0302\u0323p'), 'tep');
  assert.deepEqual(toolSearchResults(entries, ' QUAN LY TEP '), [entries[0]]);
  assert.deepEqual(toolSearchResults(entries, 'thong ke quota'), [entries[1]]);
  assert.deepEqual(toolSearchResults(entries, 'MIỀN alias'), [entries[2]]);
  assert.deepEqual(toolSearchResults(entries, 'quan quota'), []);
});

test('search returns only current supplied entries, preserves their order and caps results at ten', () => {
  const authorized = entries.filter(entry => entry.id !== 'files');
  assert.deepEqual(toolSearchResults(authorized, 'upload'), []);
  assert.deepEqual(toolSearchResults([], ''), []);
  const many = Array.from({ length: 12 }, (_, i) => ({ ...entries[0], id: `file-${i}` }));
  assert.deepEqual(toolSearchResults(many, 'file'), many.slice(0, 10));
  assert.deepEqual(toolSearchResults(many, '  '), many.slice(0, 10));
  assert.equal(many.length, 12);
  assert.deepEqual(toolSearchResults(entries, ''), entries);
});

test('Enter selection invokes exactly the first matching authorized callback and does nothing on no match', () => {
  const selected = [];
  const current = entries.map(entry => ({ ...entry, onSelect: () => selected.push(entry.id) }));
  assert.equal(selectFirstToolResult(current, 'tep'), true);
  assert.deepEqual(selected, ['files']);
  assert.equal(selectFirstToolResult(current, 'quota'), true);
  assert.deepEqual(selected, ['files', 'usage']);
  assert.equal(selectFirstToolResult(current, 'unknown'), false);
  assert.equal(selectFirstToolResult([], ''), false);
  assert.deepEqual(selected, ['files', 'usage']);
});

test('slash shortcut respects modifiers, cancelled events, editable ancestors and native typing controls', () => {
  const base = { key: '/', ctrlKey: false, metaKey: false, altKey: false, shiftKey: false, defaultPrevented: false, target: null };
  assert.equal(toolSearchShortcutAllowed(base), true);
  assert.equal(toolSearchShortcutAllowed({ ...base, target: { isContentEditable: false, closest: () => null } }), true);
  for (const modifier of ['ctrlKey', 'metaKey', 'altKey', 'shiftKey', 'defaultPrevented']) {
    assert.equal(toolSearchShortcutAllowed({ ...base, [modifier]: true }), false, modifier);
  }
  for (const key of ['?', 'Enter', 'Escape', 'a']) assert.equal(toolSearchShortcutAllowed({ ...base, key }), false);
  assert.equal(toolSearchShortcutAllowed({ ...base, target: { isContentEditable: true } }), false);
  for (const selector of ['input', 'textarea', 'select', '[contenteditable]', '[role="textbox"]', '[role="combobox"]']) {
    const target = { closest(query) {
      assert.ok(query.includes(selector === '[contenteditable]' ? '[contenteditable]' : selector));
      return this;
    } };
    assert.equal(toolSearchShortcutAllowed({ ...base, target }), false, selector);
  }
});

test('shell renders supplied navigation, account context, native labelled search and real task state', () => {
  const props = { role: 'admin', scopes: ['plans.read'], navItems: [{ id: 'home', label: 'Công cụ' }, { id: 'plans', label: 'Gói hosting', count: 2 }],
    activeNav: 'plans', accountLabel: 'tenant <example>', onSelectNav() {}, onLogout() {}, loggingOut: false, activePollCount: 0, children: 'Current content' };
  const html = shell(props);
  assert.match(html, /Hosting Native/);
  assert.match(html, /tenant &lt;example&gt;/);
  assert.match(html, /Quản trị máy chủ/);
  assert.match(html, /Giờ Việt Nam · UTC\+7/);
  assert.match(html, /aria-current="page"/);
  assert.match(html, /role="search" aria-label="Tìm công cụ"/);
  assert.match(html, /<label[^>]*>Tìm công cụ<\/label>/);
  assert.match(html, /type="search"/);
  assert.match(html, /aria-controls="sidebar-nav"/);
  assert.match(html, /aria-expanded="false"/);
  assert.match(html, /id="main-content"/);
  assert.doesNotMatch(html, /Thông báo|Cài đặt|cPanel|tác vụ đang chạy|role="dialog"/);
  const running = shell({ ...props, activePollCount: 3, loggingOut: true });
  assert.match(running, /3 tác vụ đang chạy/);
  assert.match(running, /disabled=""[^>]*>Đang đăng xuất/);
});

test('all panel icons are decorative local SVG paths and navigation has a safe fallback', () => {
  for (const name of ['tools', 'accounts', 'plans', 'session', 'files', 'sftp', 'database', 'domains', 'runtime', 'usage', 'security', 'mail', 'backup', 'search', 'menu', 'close', 'chevron', 'limits']) {
    const html = icon(name);
    assert.match(html, /width="30" height="30"/);
    assert.match(html, /aria-hidden="true" focusable="false"/);
    assert.match(html, /<path|<circle|<rect|<ellipse/);
    assert.doesNotMatch(html, /<image|<use|https?:|<title/);
  }
  assert.equal(navPanelIcon('accounts'), 'accounts');
  assert.equal(navPanelIcon('databases'), 'database');
  assert.equal(navPanelIcon('unmapped'), 'tools');
});

test('login retains role-specific credential forms, collapsed alternatives and helpful loading/errors', () => {
  const props = { health: { status: 'ok', role: 'admin' }, healthError: null, healthLoading: false, exchangingBootToken: false,
    bootExchangeError: null, onRetryHealth() {}, onAuthenticated() {} };
  const admin = login(props);
  assert.match(admin, /auth-brand/);
  assert.match(admin, /Đăng nhập quản trị/);
  assert.match(admin, /Khóa API quản trị/);
  assert.match(admin, /auth-alternative/);
  assert.match(admin, /Dùng khóa API do quản trị viên cung cấp\./);
  assert.equal((admin.match(/<details\b/g) ?? []).length, 2);
  assert.doesNotMatch(admin, /<details\b[^>]*\bopen\b/);
  assert.match(admin, /<button[^>]*type="submit"[^>]*>Đăng nhập<\/button>/);
  assert.equal((admin.match(/type="password"/g) ?? []).length, 3);
  const user = login({ ...props, health: { status: 'ok', role: 'user' } });
  assert.match(user, /Đăng nhập người dùng/);
  assert.doesNotMatch(user, /Khóa API quản trị/);
  assert.equal((user.match(/<details\b/g) ?? []).length, 1);
  assert.match(user, /<details[^>]*><summary>Đăng nhập bằng mã một lần<\/summary>/);
  assert.doesNotMatch(user, /<details\b[^>]*\bopen\b/);
  assert.equal((user.match(/type="password"/g) ?? []).length, 2);
  assert.match(user, /Tên đăng nhập hosting/);
  assert.match(user, /<button[^>]*type="submit"[^>]*>Đăng nhập<\/button>/);
  for (const html of [admin, user]) assert.doesNotMatch(html, /MFA|khôi phục|\/healthz|Request:/);
  const loading = login({ ...props, healthLoading: true, exchangingBootToken: true });
  assert.match(loading, /Đang kết nối\.\.\./);
  assert.match(loading, /Đang xác thực liên kết đăng nhập/);
  assert.doesNotMatch(loading, /<form\b|<input\b/);
  const failed = login({ ...props, healthError: 'Service unavailable', bootExchangeError: 'Token expired' });
  assert.match(failed, /Chưa kết nối được với dịch vụ/);
  assert.match(failed, /Liên kết đăng nhập không hợp lệ hoặc đã hết hạn/);
  assert.match(failed, /Đăng nhập bằng mật khẩu hoặc yêu cầu liên kết mới\./);
  assert.doesNotMatch(failed, /Service unavailable|Token expired/);
  assert.match(failed, /Thử lại/);
});
