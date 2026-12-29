import test from 'node:test';
import assert from 'node:assert/strict';
import esbuild from 'esbuild';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

const build = await esbuild.build({
  stdin: { resolveDir: fileURLToPath(new URL('..', import.meta.url)), contents: `
    import React from 'react';
    import {renderToStaticMarkup} from 'react-dom/server';
    import {FileCreateDialog} from './src/components/FileCreateDialog';
    import {FileToolbar} from './src/components/FileWorkspace';
    export {createEmptyDirectory} from './src/utils/fileCreation';
    export {ApiError} from './src/api/client';
    export const dialog = props => renderToStaticMarkup(React.createElement(FileCreateDialog, props));
    export const toolbar = props => renderToStaticMarkup(React.createElement(FileToolbar, props));
  ` },
  bundle: true, platform: 'node', format: 'cjs', write: false, loader: { '.css': 'empty' },
});
const module = { exports: {} };
new Function('require', 'module', 'exports', build.outputFiles[0].text)(createRequire(import.meta.url), module, module.exports);
const { createEmptyDirectory, ApiError, dialog, toolbar } = module.exports;

test('createEmptyDirectory POSTs exactly area/path with encoded account, CSRF, same-origin cookies and a timeout signal', async t => {
  const controller = new AbortController();
  const timeout = t.mock.method(AbortSignal, 'timeout', milliseconds => {
    assert.equal(milliseconds, 30_000);
    return controller.signal;
  });
  const fetch = t.mock.method(globalThis, 'fetch', async () => Response.json({ status: 'created' }));
  for (const [area, directory, name] of [
    ['public_html', '', 'assets'],
    ['app', 'src', '.cache'],
    ['private', 'Tài liệu/日本語', 'báo cáo 🐈'],
    ['tmp', '', ' e\u0301 '],
  ]) {
    const path = directory ? `${directory}/${name}` : name;
    const before = fetch.mock.callCount();
    assert.equal(await createEmptyDirectory('csrf-token', 'account/id ?#%', area, directory, name), path);
    assert.equal(fetch.mock.callCount(), before + 1, 'one mutation, with no preflight, retry or refresh');
    const [url, options] = fetch.mock.calls.at(-1).arguments;
    assert.equal(url, '/api/v1/hosting-accounts/account%2Fid%20%3F%23%25/files/directories');
    assert.equal(options.method, 'POST');
    assert.equal(options.credentials, 'same-origin');
    assert.equal(options.signal, controller.signal);
    const headers = new Headers(options.headers);
    assert.equal(headers.get('X-CSRF-Token'), 'csrf-token');
    assert.equal(headers.get('Content-Type'), 'application/json');
    assert.equal(headers.has('Idempotency-Key'), false);
    assert.deepEqual(JSON.parse(options.body), { area, path });
  }
  assert.equal(timeout.mock.callCount(), 4);
});

test('createEmptyDirectory rejects malformed HTTP 200 responses and non-200 successes without retrying', async t => {
  let response;
  const fetch = t.mock.method(globalThis, 'fetch', async () => response);
  const cases = [
    ...[null, {}, [], 'created', true, { status: null }, { status: 1 },
      { status: 'Created' }, { status: 'created ' }, { status: 'written' },
      { status: 'accepted' }, { size: 0, sha256: 'a'.repeat(64) }].map(body => ({ body, status: 200 })),
    { body: { status: 'created' }, status: 201 },
    { body: { status: 'created' }, status: 202 },
    { body: null, status: 204 },
  ];
  for (const { body, status } of cases) {
    response = status === 204 ? new Response(null, { status }) : Response.json(body, { status });
    const before = fetch.mock.callCount();
    await assert.rejects(createEmptyDirectory('csrf', 'id', 'app', '', 'new'), error => {
      assert.ok(error instanceof ApiError);
      assert.equal(error.code, 'invalid_response');
      return true;
    }, JSON.stringify({ body, status }));
    assert.equal(fetch.mock.callCount(), before + 1);
  }
  for (const body of ['{broken JSON', '']) {
    response = new Response(body, { status: 200 });
    const before = fetch.mock.callCount();
    await assert.rejects(createEmptyDirectory('csrf', 'id', 'app', '', 'new'), { code: 'invalid_response' });
    assert.equal(fetch.mock.callCount(), before + 1);
  }
});

test('createEmptyDirectory preserves 409 error details and transport error identity without retries', async t => {
  const fetch = t.mock.method(globalThis, 'fetch', async () => Response.json(
    { code: 'file_exists', error: 'Destination already exists' },
    { status: 409, headers: { 'X-Request-ID': 'directory-conflict' } },
  ));
  await assert.rejects(createEmptyDirectory('csrf', 'id', 'private', 'parent', 'existing'), error => {
    assert.ok(error instanceof ApiError);
    assert.equal(error.status, 409);
    assert.equal(error.code, 'file_exists');
    assert.equal(error.message, 'Destination already exists');
    assert.equal(error.requestId, 'directory-conflict');
    return true;
  });
  assert.equal(fetch.mock.callCount(), 1);
  const lost = new TypeError('response lost');
  fetch.mock.mockImplementation(async () => { throw lost; });
  await assert.rejects(createEmptyDirectory('csrf', 'id', 'private', '', 'new'), error => error === lost);
  assert.equal(fetch.mock.callCount(), 2);
});

test('directory timeout uses 30000 ms, aborts the request and reports ambiguous creation without retrying', async t => {
  const controller = new AbortController();
  const timeout = t.mock.method(AbortSignal, 'timeout', milliseconds => {
    assert.equal(milliseconds, 30_000);
    return controller.signal;
  });
  const fetch = t.mock.method(globalThis, 'fetch', (_url, options) => {
    assert.equal(options.signal, controller.signal);
    return new Promise((_resolve, reject) => options.signal.addEventListener('abort', () => {
      reject(new DOMException('Aborted', 'AbortError'));
    }, { once: true }));
  });
  const pending = createEmptyDirectory('csrf', 'id', 'private', '', 'new');
  controller.abort();
  await assert.rejects(pending, error => {
    assert.match(error.message, /Hết thời gian chờ tạo thư mục/);
    assert.match(error.message, /Thư mục có thể đã được tạo/);
    assert.match(error.message, /hủy hộp thoại và làm mới danh sách để kiểm tra trước khi thử lại/);
    return true;
  });
  assert.equal(controller.signal.aborted, true);
  assert.equal(timeout.mock.callCount(), 1);
  assert.equal(fetch.mock.callCount(), 1);
});

test('invalid directory paths and names fail before fetch or timeout allocation', async t => {
  const fetch = t.mock.method(globalThis, 'fetch', async () => assert.fail('unexpected fetch'));
  const timeout = t.mock.method(AbortSignal, 'timeout', () => assert.fail('unexpected timeout'));
  for (const [directory, name] of [
    ['', ''], ['', '.'], ['', '..'], ['', 'a/b'], ['', '../escape'], ['', '/absolute'],
    ['', 'a\\b'], ['', 'C:drive'], ['', 'a\0b'], ['', 'line\nbreak'],
    ['/root', 'x'], ['../outside', 'x'], ['a/../b', 'x'], ['./a', 'x'],
    ['a//b', 'x'], ['a/', 'x'], ['C:/root', 'x'], ['a\\b', 'x'],
    ['', '\ud800'], ['', '\udfff'], ['a\ud800', 'x'], ['a\udfff', 'x'],
    [null, 'x'], [undefined, 'x'], [0, 'x'], ['', null], ['', undefined], ['', 0],
    ['', 'é'.repeat(128)], [Array(32).fill('d').join('/'), 'x'],
    [Array(4).fill('a'.repeat(255)).join('/'), 'xx'],
  ]) {
    await assert.rejects(createEmptyDirectory('csrf', 'id', 'app', directory, name),
      undefined, JSON.stringify([directory, name]));
  }
  assert.equal(fetch.mock.callCount(), 0);
  assert.equal(timeout.mock.callCount(), 0);
});

const noop = () => {};
const dialogProps = {
  kind: 'directory', area: 'private', directory: 'parent', name: 'new folder',
  pending: false, disabled: false, error: null,
  onName: noop, onDirectory: noop, onSubmit: noop, onCancel: noop, onReturnFocus: noop,
};
const buttons = html => html.match(/<button\b[^>]*>[\s\S]*?<\/button>/g) ?? [];
const submit = html => buttons(html).find(item => /type="submit"/.test(item));
const isDisabled = html => /\sdisabled(?:="[^"]*")?(?=[\s>])/.test(html);

test('directory dialog SSR connects folder name, parent and title labels and escapes controlled values/errors', () => {
  const html = dialog({ ...dialogProps, name: '"<new>', directory: 'a&<b>', error: '<script>conflict</script>' });
  const titleId = html.match(/aria-labelledby="([^"]+)"/)[1];
  assert.ok(html.includes(`<h2 id="${titleId}">Tạo thư mục mới</h2>`));
  assert.match(submit(html), />Tạo thư mục mới<\/button>$/);
  assert.match(html, /aria-label="Đóng tạo thư mục"/);
  const inputs = html.match(/<input\b[^>]*>/g);
  assert.equal(inputs.length, 2);
  for (const [index, label] of ['Tên thư mục mới', 'Thư mục tạo thư mục trong private/'].entries()) {
    const id = inputs[index].match(/\bid="([^"]+)"/)[1];
    assert.ok(html.includes(`<label for="${id}">${label}</label>`));
    const help = inputs[index].match(/aria-describedby="([^"]+)"/)[1];
    assert.ok(html.includes(`id="${help}"`));
  }
  assert.match(inputs[0], /value="&quot;&lt;new&gt;"/);
  assert.match(inputs[1], /value="a&amp;&lt;b&gt;"/);
  assert.ok(html.includes('private/a&amp;&lt;b&gt;/&quot;&lt;new&gt;'));
  assert.match(html, /role="alert">&lt;script&gt;conflict&lt;\/script&gt;/);
  assert.doesNotMatch(html, /<script\b/);
  assert.match(html, /Thư mục mới rỗng, không ghi đè mục đã có/);
  assert.match(html, /Thư mục có thể đã được tạo; panel không tự gửi lại yêu cầu/);
  assert.doesNotMatch(html, /SHA(?:-?256)?|e3b0c442|Tệp mới rỗng|tạo tệp/i);
});

test('directory dialog retains name, parent and error through pending and re-enables controls afterward', () => {
  for (const pending of [false, true]) {
    const html = dialog({ ...dialogProps, pending, error: 'Destination already exists' });
    assert.match(html, /value="new folder"/);
    assert.match(html, /value="parent"/);
    assert.match(html, /role="alert">Destination already exists<\/p>/);
    const controls = html.match(/<(?:input|button)\b[^>]*>/g);
    assert.equal(controls.length, 5);
    for (const control of controls) assert.equal(isDisabled(control), pending, control);
    if (pending) assert.match(html, /role="status">Đang tạo thư mục…/);
    else assert.doesNotMatch(html, /role="status"/);
  }
});

test('directory dialog gates empty/invalid paths and externally disabled submissions', () => {
  for (const props of [{ name: '' }, { name: '..' }, { name: 'a/b' }, { directory: '../outside' }, { name: '\ud800' }]) {
    const html = dialog({ ...dialogProps, ...props });
    assert.equal(isDisabled(submit(html)), true, JSON.stringify(props));
    if (props.name !== '') {
      assert.match(html, /aria-invalid="true"/);
      assert.match(html, /role="alert"/);
    }
  }
  const html = dialog({ ...dialogProps, disabled: true });
  assert.equal(isDisabled(submit(html)), true);
  for (const input of html.match(/<input\b[^>]*>/g)) assert.equal(isDisabled(input), false);
});

test('omitting kind preserves the explicit file dialog SSR and file-specific copy', () => {
  const { kind, ...props } = { ...dialogProps, name: 'new.txt' };
  const html = dialog(props);
  assert.equal(html, dialog({ ...props, kind: 'file' }));
  assert.match(html, />Tạo tệp mới<\/h2>/);
  assert.match(html, />Tên tệp mới<\/label>/);
  assert.match(html, />Thư mục tạo tệp trong private\/<\/label>/);
  assert.match(html, /Tệp mới rỗng, không ghi đè mục đã có/);
  assert.match(html, /private\/parent\/new\.txt/);
  assert.equal(isDisabled(submit(html)), false);
});

test('existing toolbar onCreate exposes folder creation and gates it by write access and busy states', () => {
  const props = {
    selected: null, disabled: false, writeDisabled: false, canWrite: true,
    onOpen: noop, onDownload: noop, onDelete: noop, onOrganize: noop,
    onCreate: noop, onUpload: noop, onRefresh: noop,
  };
  const folderButton = html => buttons(html).find(item => item.endsWith('Thư mục</button>'));
  assert.equal(folderButton(toolbar({ ...props, canWrite: false })), undefined);
  for (const disabled of [false, true]) for (const writeDisabled of [false, true]) {
    const button = folderButton(toolbar({ ...props, disabled, writeDisabled }));
    assert.ok(button);
    assert.equal(isDisabled(button), disabled || writeDisabled);
  }
});
