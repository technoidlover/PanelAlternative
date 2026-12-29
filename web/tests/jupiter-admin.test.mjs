import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const temp = fs.mkdtempSync(fileURLToPath(new URL('../node_modules/.jupiter-admin-', import.meta.url)));
const output = path.join(temp, 'admin.cjs');
await esbuild.build({ stdin: {
  contents: `import React from 'react'; import {renderToStaticMarkup} from 'react-dom/server';
    import {AdminToolsPage} from './src/pages/AdminToolsPage';
    export const render = props => renderToStaticMarkup(React.createElement(AdminToolsPage, props));`,
  resolveDir: fileURLToPath(new URL('..', import.meta.url)),
}, bundle: true, platform: 'node', format: 'cjs', outfile: output });
const { render } = await import(pathToFileURL(output).href);
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));

const base = { scopes: [], accounts: [], plans: [], accountsAvailable: false, plansAvailable: false, onSelect() {} };
test('admin tools honor read scopes and always offer session access', () => {
  const limited = render(base);
  assert.match(limited, /Mật khẩu &amp; bảo mật/);
  assert.match(limited, /chưa có quyền/);
  assert.doesNotMatch(limited, /<strong>Tài khoản hosting|<strong>Gói hosting/);
  const authorized = render({ ...base, scopes: ['hosting.read', 'plans.read'] });
  assert.match(authorized, /<strong>Danh sách tài khoản/);
  assert.match(authorized, /<strong>Quản lý gói/);
});

test('unavailable data is distinguished from real zero and excludes deleted accounts', () => {
  assert.match(render({ ...base, scopes: ['*'] }), /Chưa tải được tài khoản/);
  const loaded = render({ ...base, scopes: ['*'], accountsAvailable: true, plansAvailable: true,
    accounts: [{ id: 'a', username: 'removed', lifecycle: 'deleted' }, { id: 'b', username: 'ready', lifecycle: 'ready' }, { id: 'c', username: 'failed', lifecycle: 'failed' }],
    plans: [{ active: true }, { active: false }] });
  assert.match(loaded, /Đang quản lý <strong>ready/);
  assert.doesNotMatch(loaded, /\d+ tài khoản trong danh sách|\d+ gói đang cung cấp/);
  assert.doesNotMatch(loaded, /<option[^>]*>removed/);
  const empty = render({ ...base, scopes: ['*'], accountsAvailable: true, plansAvailable: true });
  assert.match(empty, /Tạo tài khoản hosting trước/);
  assert.doesNotMatch(empty, /Chưa có dữ liệu/);
  assert.match(empty, /Chưa có tài khoản/);
});

test('email shortcut requires account context and does not advertise public mail', () => {
  const html = render({ ...base, scopes: ['*'] });
  assert.match(html, /email/);
  assert.match(html, /Tài khoản email/);
  assert.match(html, /Chọn tài khoản/);
  assert.match(html, /disabled=""[^>]*><svg[^]*?<strong>Tài khoản email/);
  assert.doesNotMatch(html, /<button[^>]*>[^<]*(Mailbox|Webmail|Email)/);
  assert.doesNotMatch(html, /CPU đang dùng|RAM đang dùng|Gửi thư/);
});
