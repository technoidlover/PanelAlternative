import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const temp = fs.mkdtempSync(path.join(os.tmpdir(), 'hn-files-test-'));
const output = path.join(temp, 'files.cjs');
await esbuild.build({
  stdin: {
    contents: `import React from 'react'; import {renderToStaticMarkup} from 'react-dom/server'; import {FileList, FilesSection} from './src/components/FilesSection'; import {UserPortalPage} from './src/pages/UserPortalPage'; export * from './src/utils/files'; export * from './src/utils/fileEditor'; export {api, ApiError} from './src/api/client'; export const renderList = props => renderToStaticMarkup(React.createElement(FileList, props)); export const renderSection = props => renderToStaticMarkup(React.createElement(FilesSection, props)); export const renderPortal = props => renderToStaticMarkup(React.createElement(UserPortalPage, props));`,
    resolveDir: fileURLToPath(new URL('..', import.meta.url)),
  },
  bundle: true, platform: 'node', format: 'cjs', outfile: output,
});
const { api, ApiError, filePermissions, filePathError, childFilePath, bytesToBase64, contentBytes, editableText, fileDeleteConfirmed, prepareFileDelete, canLeaveFiles, sortFiles, saveTextFile, editorTextStatus, MAX_FILE_BYTES, MAX_EDIT_BYTES, renderList, renderSection, renderPortal } = await import(pathToFileURL(output).href);
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));

test('workspace selection is escaped and shared by desktop/mobile without duplicating per-row mutation menus', () => {
  const item={name:'<script>.txt',path:'<script>.txt',type:'file',size:1,modified_at:'2026-12-06T00:00:00Z',version:'a'.repeat(64)};
  const html=renderList({entries:[item],selectedPath:item.path,onSelect(){},disabled:false,canWrite:true,onOpen(){},onDownload(){},onDelete(){}});
  assert.equal((html.match(/checked=""/g)||[]).length,2);
  assert.ok(html.includes('&lt;script&gt;.txt'));assert.equal(html.includes('<script>'),false);
  assert.equal(html.includes('Thao tác khác'),false);assert.equal(html.includes('aria-label="Xóa '),false);
});
test('multiple selected rows remain checked in desktop and mobile layouts',()=>{
 const entries=['a','b'].map(name=>({name,path:name,type:'file',size:1,modified_at:'2026-12-06T00:00:00Z'}));
 const html=renderList({entries,selectedPaths:['a','b'],onSelect(){},disabled:false,canWrite:false,onOpen(){},onDownload(){},onDelete(){}});
 assert.equal((html.match(/checked=""/g)||[]).length,4);
});

const hash = 'a'.repeat(64);
const nextHash = 'b'.repeat(64);
const account = { id: 'account/id', username: 'tenant', lifecycle: 'ready', restrictions: [], created_at: '2026-12-03T00:00:00Z' };
const entry = { name: 'hello & x.txt', path: 'hello & x.txt', type: 'file', size: 3, modified_at: '2026-12-03T00:00:00Z' };
const content = { area: 'public_html', path: entry.path, content_base64: 'YWJj', sha256: hash, size: 3 };
const listing = { area: 'public_html', path: '', data: [entry], limits: { max_file_bytes: 8388608, max_edit_bytes: 262144, max_account_bytes: 33554432, max_entries: 4000, filesystem_quota: false } };
const rights = ['hosting.files.read', 'hosting.files.write'];

test('file scopes are independent; legacy hosting.read grants neither; recovery writes allow suspended/failed only when idle', () => {
  assert.deepEqual(filePermissions(account, ['hosting.read'], false), { read: false, write: false });
  assert.deepEqual(filePermissions(account, [rights[0]], false), { read: true, write: false });
  assert.deepEqual(filePermissions(account, [rights[1]], false), { read: false, write: true });
  assert.deepEqual(filePermissions(account, ['*'], false), { read: true, write: true });
  for (const lifecycle of ['ready', 'failed']) {
    assert.equal(filePermissions({ ...account, lifecycle, restrictions: ['admin_suspended', 'billing_suspended', 'disk_over_limit'] }, rights, false).write, true);
    assert.equal(filePermissions({ ...account, lifecycle }, rights, true).write, false);
  }
  assert.deepEqual(filePermissions({ ...account, lifecycle: 'provisioning' }, rights, false), { read: true, write: false });
  for (const lifecycle of ['deleting', 'deleted', 'unknown']) assert.equal(filePermissions({ ...account, lifecycle }, rights, false).write, false);
  for (const lifecycle of ['deleting', 'deleted']) assert.equal(filePermissions({ ...account, lifecycle }, rights, false).read, false);
});

test('relative paths enforce byte, segment and depth boundaries without rejecting hidden or Unicode files', () => {
  for (const value of ['', '/etc/passwd', '../x', 'a/./b', 'a//b', 'a/', 'a\\b', 'C:/temp', 'nul\0x', 'line\nx', 'x'.repeat(256), Array(33).fill('x').join('/'), 'é'.repeat(128)]) assert.ok(filePathError(value), JSON.stringify(value));
  assert.equal(filePathError('', true), null);
  for (const value of ['.env', 'tiếng Việt.txt', 'a'.repeat(255), Array(32).fill('x').join('/')]) assert.equal(filePathError(value), null);
  assert.equal(childFilePath('folder', 'a & b.txt'), 'folder/a & b.txt');
  for (const value of ['../bad', 'a/b', '.', '']) assert.throws(() => childFilePath('folder', value));
  assert.ok(filePathError(Array(5).fill('x'.repeat(255)).join('/')));
});

test('fatal UTF-8 detection and byte limits keep binary/NUL/oversized content download-only; BOM round trips', () => {
  assert.equal(editableText(new Uint8Array([0xc3, 0x28])), null);
  assert.equal(editableText(new Uint8Array([97, 0, 98])), null);
  assert.equal(editableText(new Uint8Array(MAX_EDIT_BYTES + 1).fill(97)), null);
  assert.equal(editableText(new Uint8Array(MAX_EDIT_BYTES).fill(97)).length, MAX_EDIT_BYTES);
  const text = '\ufeffXin chào\r\n<script>text only</script>';
  const bytes = new TextEncoder().encode(text);
  const response = { ...content, size: bytes.length, content_base64: bytesToBase64(bytes) };
  assert.deepEqual(contentBytes(response), bytes);
  assert.equal(editableText(contentBytes(response)), text);
  assert.equal(editableText(bytes, 2), null);
  assert.throws(() => contentBytes({ ...response, size: 0 }));
  assert.throws(() => contentBytes({ ...response, sha256: 'bad' }));
  assert.throws(() => contentBytes({ ...response, size: MAX_FILE_BYTES + 1 }));
  const binary = Uint8Array.from({ length: MAX_FILE_BYTES }, (_, index) => index % 256);
  assert.deepEqual(contentBytes({ ...content, size: binary.length, content_base64: bytesToBase64(binary) }), binary);
});

test('typed deletion requires exact relative path and current hash for regular files; blocked entries never operate', () => {
  for (const typed of ['', ` ${entry.path}`, `${entry.path} `, entry.path.toUpperCase()]) assert.equal(fileDeleteConfirmed(typed, entry, hash), false);
  assert.equal(fileDeleteConfirmed(entry.path, entry, hash), true);
  assert.equal(fileDeleteConfirmed(entry.path, entry, ''), false);
  assert.equal(fileDeleteConfirmed(entry.path, { ...entry, type: 'blocked' }, hash), false);
  assert.equal(fileDeleteConfirmed('folder', { ...entry, path: 'folder', type: 'directory' }, ''), true);
  assert.equal(fileDeleteConfirmed('', { ...entry, path: '', type: 'directory' }, ''), false);
});

test('navigation retains dirty edits on cancel and blocks leaving while file work is pending', () => {
  let confirms = 0;
  const no = () => { confirms++; return false; };
  assert.equal(canLeaveFiles(false, false, no), true);
  assert.equal(confirms, 0);
  assert.equal(canLeaveFiles(true, false, no), false);
  assert.equal(confirms, 1);
  assert.equal(canLeaveFiles(true, false, () => true), true);
  assert.equal(canLeaveFiles(true, true, no), false);
  assert.equal(canLeaveFiles(false, true, no), false);
  assert.equal(confirms, 1);
});

test('all file endpoints preserve envelopes, encode paths, send CSRF and return synchronous results without job/idempotency handling', async () => {
  const original = globalThis.fetch;
  const calls = [];
  const replies = [listing, content, { status: 'written', sha256: nextHash, size: 3 }, { status: 'created' }, { status: 'deleted' }];
  globalThis.fetch = async (url, options) => { calls.push({ url, options }); return new Response(JSON.stringify(replies[calls.length - 1]), { status: 200 }); };
  try {
    const controller = new AbortController();
    assert.deepEqual(await api.listFiles(account.id, 'public_html', '', controller.signal), listing);
    assert.deepEqual(await api.readFile(account.id, 'public_html', entry.path, controller.signal), content);
    assert.equal((await api.writeFile('csrf', account.id, { area: 'private', path: entry.path, content_base64: 'YWJj', expected_sha256: '' })).status, 'written');
    await api.createDirectory('csrf', account.id, 'app', 'folder');
    await api.deleteFile('csrf', account.id, 'public_html', entry.path, hash);
    assert.match(calls[0].url, /account%2Fid\/files\?area=public_html&path=$/);
    assert.match(calls[1].url, /content\?area=public_html&path=hello\+%26\+x.txt$/);
    assert.equal(calls[1].options.signal, controller.signal);
    assert.deepEqual(calls.map(({ options }) => options.method), ['GET', 'GET', 'PUT', 'POST', 'DELETE']);
    assert.equal(JSON.parse(calls[2].options.body).expected_sha256, '');
    assert.deepEqual(JSON.parse(calls[3].options.body), { area: 'app', path: 'folder' });
    assert.equal(new URL(calls[4].url, 'http://local').searchParams.get('expected_sha256'), hash);
    for (const { options } of calls) { assert.equal(options.credentials, 'same-origin'); assert.equal(options.headers['Idempotency-Key'], undefined); }
    for (const { options } of calls.slice(2)) assert.equal(options.headers['X-CSRF-Token'], 'csrf');
  } finally { globalThis.fetch = original; }
});

test('API failures and malformed/202/204 replies never turn into empty lists or successful file mutations', async () => {
  const original = globalThis.fetch;
  try {
    for (const status of [403, 404, 409, 413, 501, 503]) {
      globalThis.fetch = async () => new Response(JSON.stringify({ code: 'file_error', error: 'Unavailable' }), { status, headers: { 'X-Request-ID': 'files-request' } });
      await assert.rejects(api.listFiles(account.id, 'public_html', ''), (err) => err instanceof ApiError && err.status === status && err.requestId === 'files-request');
    }
    for (const bad of [{}, { data: [] }, { ...listing, path: 'wrong' }, { ...listing, limits: { ...listing.limits, filesystem_quota: 'true' } }, { ...listing, data: [{ ...entry, path: '/etc/passwd' }] }, { ...listing, data: Array(1001).fill(entry) }]) {
      globalThis.fetch = async () => new Response(JSON.stringify(bad), { status: 200 });
      await assert.rejects(api.listFiles(account.id, 'public_html', ''), (err) => err.code === 'invalid_response');
    }
    for (const status of [200, 202, 204]) {
      globalThis.fetch = async () => new Response(status === 204 ? null : JSON.stringify({ job_id: 'wrong-contract' }), { status });
      await assert.rejects(api.createDirectory('csrf', account.id, 'app', 'folder'), (err) => err.code === 'invalid_response');
      await assert.rejects(api.deleteFile('csrf', account.id, 'app', 'folder', ''), (err) => err.code === 'invalid_response');
      await assert.rejects(api.writeFile('csrf', account.id, { area: 'app', path: 'x', content_base64: '', expected_sha256: '' }), (err) => err.code === 'invalid_response');
    }
  } finally { globalThis.fetch = original; }
});

test('save carries the prior hash; conflicts preserve edits and only a confirmed write advances the editor baseline', async () => {
  const original = globalThis.fetch;
  const editor = { content, original: 'abc', text: 'Xin chào' };
  const snapshot = structuredClone(editor);
  let calls = 0;
  globalThis.fetch = async (_url, options) => {
    calls++;
    const body = JSON.parse(options.body);
    assert.equal(body.expected_sha256, hash);
    assert.equal(new TextDecoder().decode(Uint8Array.from(atob(body.content_base64), (char) => char.charCodeAt(0))), editor.text);
    return calls === 1 ? new Response(JSON.stringify({ code: 'conflict', error: 'Changed' }), { status: 409 }) : new Response(JSON.stringify({ status: 'written', sha256: nextHash, size: new TextEncoder().encode(editor.text).length }), { status: 200 });
  };
  try {
    await assert.rejects(saveTextFile('csrf', account.id, editor), (err) => err.status === 409);
    assert.deepEqual(editor, snapshot);
    const saved = await saveTextFile('csrf', account.id, editor);
    assert.equal(saved.original, editor.text);
    assert.equal(saved.content.sha256, nextHash);
    assert.deepEqual(editor, snapshot);
    for (const text of ['é'.repeat(MAX_EDIT_BYTES / 2 + 1), 'a\0b', '\ud800']) await assert.rejects(saveTextFile('csrf', account.id, { ...editor, text }));
    assert.equal(calls, 2, 'invalid edits never hit API');
  } finally { globalThis.fetch = original; }
});

test('real markup escapes filenames, includes mobile metadata, hides write actions from read-only sessions and never invents an empty listing', () => {
  const hostile = { ...entry, name: '<img src=x onerror=alert(1)>', path: '<img src=x onerror=alert(1)>' };
  const blocked = { ...entry, name: 'blocked', path: 'blocked', type: 'blocked' };
  const props = { entries: [hostile, blocked], disabled: false, canWrite: false, onOpen() {}, onDownload() {}, onDelete() {} };
  const html = renderList(props);
  assert.ok(html.includes('&lt;img'));
  assert.doesNotMatch(html, /<img|>Xóa<|dangerouslySetInnerHTML/);
  assert.match(html, /mobile-card-list/);
  assert.match(html, /3 B/);
  assert.match(html, /Không được thao tác/);
  const admin = renderList({ ...props, canWrite: true, writeDisabled: true });
  assert.equal((admin.match(/class="btn btn-sm btn-danger" disabled=""/g) ?? []).length, 2);
  const section = renderSection({ account, scopes: [rights[0]], csrfToken: '', refreshSignal: 0 });
  assert.match(section, /Đang tải danh sách tệp/);
  assert.match(section, /<option value="tmp">tmp<\/option>/);
  assert.match(section, /Bốn vùng/);
  assert.match(section, /Có thể đọc và xóa khi vượt quota/);
  assert.doesNotMatch(section, /Thư mục này trống|Tạo thư mục|type="file"|Xóa vĩnh viễn/);
  const legacy = renderPortal({ initialHosting: account, activeTool: 'files', scopes: ['hosting.read'], onHostingUpdated() {} });
  assert.match(legacy, /không có quyền truy cập công cụ này/);
  assert.doesNotMatch(legacy, /type="file"|Tạo thư mục/);
});

test('tmp supports listing, reading and deletion under enforced quota without job handling', async () => {
  const original = globalThis.fetch;
  const calls = [];
  const replies = [{ ...listing, area: 'tmp', limits: { ...listing.limits, filesystem_quota: true } }, { ...content, area: 'tmp' }, { status: 'deleted' }];
  globalThis.fetch = async (url, options) => { calls.push({ url, options }); return new Response(JSON.stringify(replies[calls.length - 1])); };
  try {
    assert.equal((await api.listFiles(account.id, 'tmp', '')).limits.filesystem_quota, true);
    assert.equal((await api.readFile(account.id, 'tmp', entry.path)).area, 'tmp');
    assert.equal((await api.deleteFile('csrf', account.id, 'tmp', entry.path, hash)).status, 'deleted');
    for (const call of calls) assert.equal(new URL(call.url, 'http://local').searchParams.get('area'), 'tmp');
    assert.equal(calls[2].options.method, 'DELETE');
    assert.equal(calls[2].options.headers['X-CSRF-Token'], 'csrf');
  } finally { globalThis.fetch = original; }
});

test('directory-first sorting does not mutate API data', () => {
  const values = [{ ...entry, name: 'z', type: 'directory' }, { ...entry, name: 'b' }, { ...entry, name: 'a' }];
  const original = structuredClone(values);
  assert.deepEqual(sortFiles(values).map((value) => value.name), ['z', 'a', 'b']);
  assert.deepEqual(values, original);
});

test('large-file recovery uses listing metadata only; small/8 MiB files keep content-hashed deletion', async () => {
  let reads = 0;
  const read = async () => { reads++; return { sha256: hash }; };
  const large = { ...entry, size: MAX_FILE_BYTES + 1, version: nextHash };
  assert.deepEqual(await prepareFileDelete(large, read), { expected_version: nextHash });
  assert.equal(fileDeleteConfirmed(entry.path, large, '', nextHash), true);
  assert.equal(fileDeleteConfirmed(entry.path, large, hash), false);
  for (const version of [undefined, '', 'bad', 'A'.repeat(64)]) await assert.rejects(prepareFileDelete({ ...large, version }, read));
  assert.equal(reads, 0);
  assert.deepEqual(await prepareFileDelete({ ...entry, version: nextHash }, read), { expected_sha256: hash });
  assert.deepEqual(await prepareFileDelete({ ...entry, size: MAX_FILE_BYTES, version: nextHash }, read), { expected_sha256: hash });
  assert.deepEqual(await prepareFileDelete({ ...entry, type: 'directory' }, read), { expected_sha256: '' });
  assert.equal(reads, 2);
  await assert.rejects(prepareFileDelete({ ...entry, type: 'blocked' }, read));
  assert.equal(fileDeleteConfirmed(entry.path, large, '', 'invalid'), false);
  assert.equal(fileDeleteConfirmed(entry.path + ' ', large, '', nextHash), false);
});

test('metadata guarded DELETE sends only expected_version, survives conflict, and never raises file upload budgets', async () => {
  const original = globalThis.fetch;
  const calls = [];
  globalThis.fetch = async (url, options) => { calls.push({ url, options }); return new Response(JSON.stringify(calls.length === 1 ? { code: 'conflict', error: 'Changed' } : { status: 'deleted' }), { status: calls.length === 1 ? 409 : 200 }); };
  try {
    await assert.rejects(api.deleteFile('csrf', account.id, 'tmp', entry.path, { expected_version: nextHash }), err => err.status === 409);
    assert.equal((await api.deleteFile('csrf', account.id, 'tmp', entry.path, { expected_version: hash })).status, 'deleted');
    for (const call of calls) {
      const params = new URL(call.url, 'http://local').searchParams;
      assert.ok(params.get('expected_version')); assert.equal(params.has('expected_sha256'), false);
      assert.equal(call.options.method, 'DELETE'); assert.equal(call.options.headers['X-CSRF-Token'], 'csrf');
    }
    for (const guard of [{ expected_version: 'bad' }, { expected_version: nextHash, expected_sha256: hash }]) assert.throws(() => api.deleteFile('csrf', account.id, 'tmp', entry.path, guard));
    assert.equal(calls.length, 2);
    assert.equal(MAX_FILE_BYTES, 8388608);
    const html = renderList({ entries: [{ ...entry, size: 12 * 1048576, version: nextHash }], disabled: false, canWrite: true, onOpen() {}, onDownload() {}, onDelete() {} });
    assert.match(html, /có thể đổi tên, di chuyển hoặc xóa/);
    assert.match(html, /disabled="" aria-label="Tải xuống/);
  } finally { globalThis.fetch = original; }
});


test('editor UTF8 byte gate handles boundaries, NUL, broken surrogates and preserves line endings', () => {
 assert.deepEqual(editorTextStatus('é'.repeat(MAX_EDIT_BYTES / 2)), {byteLength: MAX_EDIT_BYTES, valid: true});
 assert.deepEqual(editorTextStatus('é'.repeat(MAX_EDIT_BYTES / 2 + 1)), {byteLength: MAX_EDIT_BYTES + 2, valid: false});
 assert.equal(editorTextStatus('a\0b').valid, false);
 assert.equal(editorTextStatus('\ud800').valid, false);
 assert.equal(editorTextStatus('abcd', 3).valid, false);
 assert.deepEqual(editorTextStatus('a\r\nb\n'), {byteLength: 5, valid: true});
 assert.deepEqual(editorTextStatus(''), {byteLength: 0, valid: true});
});
