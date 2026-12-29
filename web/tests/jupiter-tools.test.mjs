import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const temp = fs.mkdtempSync(fileURLToPath(new URL('../node_modules/.jupiter-test-', import.meta.url)));
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));
const output = path.join(temp, 'jupiter.cjs');
await esbuild.build({
  stdin: {
    contents: `import React from 'react'; import {renderToStaticMarkup} from 'react-dom/server';
      import {UserPortalPage} from './src/pages/UserPortalPage';
      import {HostingToolsHome} from './src/components/HostingToolsHome';
      export {hostingTools} from './src/utils/tools';
      export const portal = props => renderToStaticMarkup(React.createElement(UserPortalPage, props));
      export const home = props => renderToStaticMarkup(React.createElement(HostingToolsHome, props));`,
    resolveDir: fileURLToPath(new URL('..', import.meta.url)),
  },
  bundle: true, platform: 'node', format: 'cjs', outfile: output,
});
const { hostingTools, portal, home } = await import(pathToFileURL(output).href);
const account = {
  id: 'hosting-jupiter', username: 'jupiter', hostname: 'jupiter.example.test', email: 'owner@example.test',
  plan_name: 'pinned', plan_version: 2,
  plan: { name: 'pinned', version: 2, cpu_percent: 37, memory_bytes: 134217728, tasks_max: 53, disk_bytes: 1073741824, inodes: 12345 },
  lifecycle: 'ready', restrictions: [], created_at: '2026-12-03T00:00:00Z',
  runtime: 'node', runtime_version: '24', entrypoint: 'server.js', node_port: 12001,
};
const props = { initialHosting: account, scopes: ['hosting.read', 'hosting.files.read'], onSelectTool() {}, onHostingUpdated() {} };

test('catalog gates files independently and never treats a write scope as read access', () => {
  const ids = scopes => hostingTools(scopes).map(tool => tool.id);
  assert.deepEqual(ids([]), []);
  assert.deepEqual(ids(['hosting.files.write', 'hosting.sftp.manage', 'plans.manage']), []);
  assert.deepEqual(ids(['hosting.files.read']), ['files']);
  assert.deepEqual(ids(['hosting.read']), ['sftp', 'databases', 'domains', 'dns', 'runtime', 'usage', 'limits', 'security', 'mailboxes', 'mail-domains']);
  assert.deepEqual(ids(['*']), ids(props.scopes));
  assert.equal(new Set(ids(['*'])).size, 11);
  for (const entry of hostingTools(['*'])) {
    assert.ok(entry.label && entry.category && entry.keywords.length && entry.icon);
  }
});

test('home exposes compact native disclosures and only available tool actions', () => {
  const html = home(props);
  for (const category of ['Tệp', 'Dữ liệu', 'Tên miền', 'Nâng cao', 'Phần mềm', 'Thống kê', 'An ninh', 'Email']) {
    assert.ok(html.includes(`<summary><h2>${category}</h2></summary>`));
  }
  assert.equal((html.match(/<details[^>]* open=""/g) ?? []).length, 8);
  assert.equal((html.match(/class="jupiter-tool-link"/g) ?? []).length, 11);
  const icons = html.match(/<svg\b[^>]*class="panel-icon"[^>]*>/g) ?? [];
  assert.equal(icons.length, 11);
  for (const icon of icons) {
    assert.match(icon, /aria-hidden="true"/);
    assert.match(icon, /focusable="false"/);
  }
  assert.doesNotMatch(home({ scopes: ['hosting.read'], onSelectTool() {} }), /Quản lý tệp/);
  assert.doesNotMatch(home({ scopes: [] }), /<button/);
  const disconnected = home({ scopes: ['hosting.files.read'] });
  assert.match(disconnected, /<button[^>]*disabled=""/);
});

test('email offers mailbox and DNS ownership tools without duplicate categories or public sending claims', () => {
  const html = home(props);
  const email = html.slice(html.indexOf('<summary><h2>Email</h2></summary>'));
  assert.match(email, /Tài khoản email/);
  assert.match(email, /Xác minh tên miền email/);
  assert.match(email, /IMAPS nội bộ chỉ qua SSH tunnel/);
  assert.match(email, /không có email công khai hoặc gửi thư SMTP/);
  assert.doesNotMatch(email, /phục vụ gửi thư|gửi thư từ ứng dụng/);
  assert.equal((email.match(/<button/g) ?? []).length, 2);
  assert.equal((html.match(/<summary><h2>Email<\/h2><\/summary>/g) ?? []).length, 1);
  assert.doesNotMatch(email, /<a\b|<input|<select/);
  assert.doesNotMatch(html, /href="#"|Email Accounts|Forwarders|Webmail/);
});

test('overview keeps real identity and pinned configured limits without mounting tool sections', () => {
  const html = portal(props);
  assert.match(html, /<h1>Hosting của tôi<\/h1>/);
  for (const value of [account.hostname, account.email, 'pinned v2', 'node', '24', '37%', '128 MiB', '53', '1 GiB', '12.345']) {
    assert.ok(html.includes(value), value);
  }
  assert.match(html, /không phải mức sử dụng thực tế/);
  assert.match(html, /Thống kê dung lượng/);
  assert.match(html, /Đang tải dung lượng/);
  assert.equal((html.match(/class="hosting-overview-panel"/g) ?? []).length, 3);
  assert.doesNotMatch(html, /class="card (usage|files|sftp)-section"|aria-label="Cơ sở dữ liệu"|aria-label="Tên miền"/);
  assert.doesNotMatch(html, /<input|<select|Tạo gói|\/home\/|10\.2\.66\.86|0%|<meter|<progress|12001|server\.js/);
});

test('missing snapshot is explained instead of supplying zero limits', () => {
  const html = portal({ ...props, initialHosting: { ...account, plan: undefined } });
  assert.match(html, /Không có dữ liệu phiên bản đã gán/);
  assert.doesNotMatch(html, /0%|0 MiB|0 GiB|<meter|<progress/);
});

test('direct selections enforce the same catalog scopes before mounting a section', () => {
  for (const activeTool of ['files', 'sftp', 'databases', 'domains', 'dns', 'mail-domains', 'mailboxes', 'usage', 'runtime', 'limits', 'security']) {
    const html = portal({ ...props, activeTool, scopes: [] });
    assert.match(html, /không có quyền truy cập công cụ này/);
    assert.match(html, /Tất cả công cụ/);
    assert.doesNotMatch(html, /class="card (usage|files|sftp)-section"|12001|server\.js|Thông tin phiên truy cập/);
  }
});

test('selected views mount the original section, with read-only snapshots kept separate', () => {
  for (const activeTool of ['files', 'sftp', 'databases', 'domains', 'dns', 'usage', 'runtime', 'limits', 'security']) {
    const html = portal({ ...props, activeTool });
    assert.match(html, /Tất cả công cụ/);
    assert.doesNotMatch(html, /class="jupiter-tool-groups"/);
    assert.equal(html.includes('class="card usage-section"'), activeTool === 'usage');
    assert.equal(html.includes('class="card files-section"'), activeTool === 'files');
    assert.equal(html.includes('class="card sftp-section"'), activeTool === 'sftp');
    if (activeTool === 'runtime') {
      assert.match(html, /server\.js/);
      assert.match(html, /12001/);
      assert.doesNotMatch(html, /<input|<select/);
    }
    if (activeTool === 'limits') {
      assert.match(html, /37%/);
      assert.equal((html.match(/aria-label="Thông số gói và giới hạn hiện tại"/g) ?? []).length, 1);
      assert.doesNotMatch(html, /<input|<select|Tạo gói/);
    }
  }
});

test('restrictions remain visible on home and detailed in security; deleted files retain access checks', () => {
  const restricted = { ...account, restrictions: ['billing'] };
  assert.match(portal({ ...props, initialHosting: restricted }), /Website sẽ trả về 503/);
  const security = portal({ ...props, initialHosting: restricted, activeTool: 'security' });
  assert.match(security, /Trạng thái hạn chế/);
  assert.match(security, /Thông tin phiên truy cập/);
  assert.match(security, /Chỉ các công cụ được cấp quyền/);
  assert.doesNotMatch(security, /hosting\.files\.read|CSRF/);
  assert.doesNotMatch(security, /<input|<select|csrf/);
  const deleted = portal({ ...props, initialHosting: { ...account, lifecycle: 'deleted' }, activeTool: 'files' });
  assert.match(deleted, /tài khoản chưa xóa để xem tệp/);
  assert.doesNotMatch(deleted, /<input|<textarea/);
});
