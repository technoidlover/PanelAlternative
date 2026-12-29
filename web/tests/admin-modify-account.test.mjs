import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const root = fileURLToPath(new URL('..', import.meta.url));
const temp = fs.mkdtempSync(path.join(root, 'node_modules/.admin-modify-'));
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));
const entry = `export {AdminModifyAccountPage} from './src/pages/AdminModifyAccountPage';
export {AdminAccountSettingsPage} from './src/pages/AdminAccountSettingsPage';`;
const output = path.join(temp, 'ssr.cjs');
await esbuild.build({ stdin: { contents: `${entry}
import React from 'react'; import {renderToStaticMarkup} from 'react-dom/server';
import {AdminModifyAccountPage} from './src/pages/AdminModifyAccountPage';
export const page=props=>renderToStaticMarkup(React.createElement(AdminModifyAccountPage,props));`, resolveDir: root }, bundle: true, platform: 'node', format: 'cjs', outfile: output, loader: { '.css': 'empty' } });
const ssr = await import(pathToFileURL(output).href);

test('SSR renders three tabs, bounded capabilities and the real contact session check by default', () => {
  const html = ssr.page({ csrfToken: 'csrf', scopes: ['*'] });
  assert.match(html, /<h1>Modify an Account<\/h1>/);
  for (const label of ['Thông tin liên hệ', 'Hạn mức đĩa', 'Mật khẩu panel']) assert.ok(html.includes(label));
  assert.equal((html.match(/role="tab"/g) || []).length, 3);
  assert.match(html, /Chỉ sửa email liên hệ, quota đĩa và mật khẩu panel/);
  assert.match(html, /hostname, username, mail node hoặc mật khẩu hệ điều hành/);
  assert.match(html, /Mỗi tab có bộ chọn tài khoản riêng/);
  assert.match(html, /Đang kiểm tra phiên quản trị/);
  assert.match(html, /Sửa email liên hệ/);
});

test('SSR selects only permitted modes and denies missing read permission or CSRF', () => {
  for (const [scope, label] of [['hosting.modify', 'Thông tin liên hệ'], ['hosting.quota', 'Hạn mức đĩa'], ['hosting.panel_passwords', 'Mật khẩu panel']]) {
    const html = ssr.page({ csrfToken: 'csrf', scopes: ['hosting.read', scope] });
    assert.match(html, new RegExp(`aria-selected="true"[^>]*>${label}`));
    assert.equal((html.match(/disabled=""/g) || []).length, 2);
    assert.match(html, /Đang kiểm tra phiên quản trị/);
  }
  for (const props of [{ csrfToken: '', scopes: ['*'] }, { csrfToken: 'csrf', scopes: ['hosting.modify'] }, { csrfToken: 'csrf', scopes: ['hosting.read'] }]) {
    const html = ssr.page(props);
    assert.match(html, /role="alert"/);
    assert.doesNotMatch(html, /role="tabpanel"|Đang kiểm tra phiên quản trị/);
  }
});

const harness = path.join(temp, 'routing.cjs');
await esbuild.build({ stdin: { contents: `${entry} export * from 'fixture';`, resolveDir: root }, bundle: true, platform: 'node', format: 'cjs', outfile: harness, loader: { '.css': 'empty' }, plugins: [{ name: 'routing-hooks', setup(build) {
  build.onResolve({ filter: /^(react|react\/jsx-runtime|fixture)$/ }, args => ({ path: args.path, namespace: 'fixture' }));
  build.onResolve({ filter: /components\/FileNavigationGuard$/ }, () => ({ path: 'navigation', namespace: 'fixture' }));
  build.onLoad({ filter: /.*/, namespace: 'fixture' }, args => ({ contents:
    args.path === 'react/jsx-runtime' ? `export const jsx=(type,props,key)=>({type,props,key});export const jsxs=jsx;export const Fragment='fragment';` :
    args.path === 'react' ? `export {useState,useId,useEffect,useRef} from 'fixture';` :
    args.path === 'navigation' ? `import {navigation} from 'fixture'; export const useFileNavigation=()=>({allowNavigation:()=>{navigation.calls++;return navigation.allowed;}});` :
    `let selected='contact';export const navigation={allowed:true,calls:0};export const reset=()=>{selected='contact';navigation.allowed=true;navigation.calls=0;};export const useState=()=>[selected,value=>{selected=value;}];export const useId=()=> 'test';export const useEffect=()=>{};export const useRef=value=>({current:value});`
  }));
} }] });
const h = await import(pathToFileURL(harness).href);
const nodes = tree => !tree || typeof tree !== 'object' ? [] : Array.isArray(tree) ? tree.flatMap(nodes) : [tree, ...nodes(tree.props?.children)];

test('tab clicks route to one real keyed settings page and obey the existing navigation guard', () => {
  h.reset();
  let changes = 0;
  const props = { csrfToken: 'csrf', scopes: ['*'], onChanged: () => changes++ };
  const render = () => h.AdminModifyAccountPage(props);
  const child = tree => nodes(tree).filter(node => node.type === h.AdminAccountSettingsPage);
  const click = (tree, label) => nodes(tree).find(node => node.props?.role === 'tab' && node.props.children === label).props.onClick();
  let tree = render();
  assert.equal(child(tree).length, 1);
  assert.equal(child(tree)[0].props.tool, 'contact');
  const initialKey = child(tree)[0].key;
  click(tree, 'Thông tin liên hệ'); assert.equal(h.navigation.calls, 0);
  h.navigation.allowed = false;
  click(tree, 'Hạn mức đĩa'); tree = render();
  assert.equal(child(tree)[0].props.tool, 'contact');
  h.navigation.allowed = true;
  for (const [label, tool] of [['Hạn mức đĩa', 'quota'], ['Mật khẩu panel', 'password'], ['Thông tin liên hệ', 'contact']]) {
    click(tree, label); tree = render();
    assert.equal(child(tree).length, 1);
    assert.equal(child(tree)[0].props.tool, tool);
    assert.equal(child(tree)[0].props.csrfToken, props.csrfToken);
    assert.equal(child(tree)[0].props.scopes, props.scopes);
    if (tool !== 'contact') assert.notEqual(child(tree)[0].key, initialKey);
  }
  child(tree)[0].props.onChanged(); assert.equal(changes, 1);
  props.scopes = ['hosting.read', 'hosting.quota']; tree = render();
  assert.equal(child(tree)[0].props.tool, 'quota');
  const calls = h.navigation.calls;
  click(tree, 'Mật khẩu panel'); assert.equal(h.navigation.calls, calls);
  props.csrfToken = ''; assert.equal(child(render()).length, 0);
});
