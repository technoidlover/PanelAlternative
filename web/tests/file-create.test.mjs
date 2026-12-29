import test from 'node:test';
import assert from 'node:assert/strict';
import esbuild from 'esbuild';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

const resolveDir = fileURLToPath(new URL('..', import.meta.url));
const build = await esbuild.build({
  stdin: { resolveDir, contents: `
    import React from 'react';
    import {renderToStaticMarkup} from 'react-dom/server';
    import {FileCreateDialog} from './src/components/FileCreateDialog';
    import {FileToolbar} from './src/components/FileWorkspace';
    export * from './src/utils/fileCreation';
    export {ApiError} from './src/api/client';
    export const dialog = props => renderToStaticMarkup(React.createElement(FileCreateDialog, props));
    export const toolbar = props => renderToStaticMarkup(React.createElement(FileToolbar, props));
  ` },
  bundle: true, platform: 'node', format: 'cjs', write: false, loader: { '.css': 'empty' },
});
const module = { exports: {} };
new Function('require', 'module', 'exports', build.outputFiles[0].text)(createRequire(import.meta.url), module, module.exports);
const { newFilePath, createEmptyFile, EMPTY_FILE_SHA256, ApiError, dialog, toolbar } = module.exports;
const emptyHash = 'e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855';
const success = { status: 'written', size: 0, sha256: emptyHash };
test('creation timeout releases the request with an ambiguous-state message and never retries', async t => {
  const controller = new AbortController(); let calls = 0;
  t.mock.method(AbortSignal, 'timeout', milliseconds => { assert.equal(milliseconds, 30000); return controller.signal; });
  t.mock.method(globalThis, 'fetch', (_url, options) => {
    calls++; assert.equal(options.signal, controller.signal);
    return new Promise((_resolve, reject) => options.signal.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError')), { once: true }));
  });
  const pending = createEmptyFile('csrf', 'own', 'private', '', 'new.txt');
  controller.abort();
  await assert.rejects(pending, /Tệp có thể đã được tạo/);
  assert.equal(calls, 1);
});
const invalidPaths = [
  ['', ''], ['', '.'], ['', '..'], ['', 'a/b'], ['', '../escape'], ['', '/absolute'],
  ['', 'a\\b'], ['', 'C:drive'], ['', 'a\0b'], ['', 'line\nbreak'],
  ['/root', 'x'], ['../outside', 'x'], ['a/../b', 'x'], ['./a', 'x'],
  ['a//b', 'x'], ['a/', 'x'], ['C:/root', 'x'], ['a\\b', 'x'],
  ['', '\ud800'], ['', '\udfff'], ['a\ud800', 'x'],
  [null, 'x'], [undefined, 'x'], [0, 'x'], ['', null], ['', undefined], ['', 0],
];

test('newFilePath preserves root, nested directories, spaces and valid Unicode names', () => {
  for (const [directory, name, expected] of [
    ['', 'notes.txt', 'notes.txt'], ['a/b', '.env', 'a/b/.env'],
    ['Tài liệu/日本語', 'báo cáo 🐈.txt', 'Tài liệu/日本語/báo cáo 🐈.txt'],
    ['', ' e\u0301.txt ', ' e\u0301.txt '],
  ]) assert.equal(newFilePath(directory, name), expected);
});

test('newFilePath enforces UTF-8 byte limits for labels and complete paths plus depth', () => {
  const label = 'é'.repeat(127) + 'a';
  assert.equal(Buffer.byteLength(label), 255);
  assert.equal(newFilePath('', label), label);
  assert.throws(() => newFilePath('', label + 'é'));
  assert.throws(() => newFilePath('é'.repeat(128), 'x'));
  const directory = Array(3).fill('界'.repeat(85)).join('/') + '/d';
  const name = 'é'.repeat(127);
  const destination = `${directory}/${name}`;
  assert.equal(Buffer.byteLength(destination), 1024);
  assert.equal(newFilePath(directory, name), destination);
  assert.throws(() => newFilePath(directory, name + 'a'));
  assert.equal(newFilePath(Array(31).fill('d').join('/'), 'x').split('/').length, 32);
  assert.throws(() => newFilePath(Array(32).fill('d').join('/'), 'x'));
});

test('newFilePath rejects empty names, separators, traversal, absolute paths, nonstrings and lone surrogates', () => {
  for (const [directory, name] of invalidPaths) {
    assert.throws(() => newFilePath(directory, name), `${JSON.stringify([directory, name])} must fail`);
  }
});

test('createEmptyFile sends one guarded write with empty content, CSRF and same-origin cookies', async t => {
  const calls = [];
  t.mock.method(globalThis, 'fetch', async (url, options) => {
    calls.push({ url, options });
    return Response.json(success);
  });
  assert.equal(EMPTY_FILE_SHA256, emptyHash);
  for (const directory of ['', 'Tài liệu']) {
    const expected = directory ? `${directory}/mới.txt` : 'mới.txt';
    assert.equal(await createEmptyFile('csrf-token', 'account/id', 'private', directory, 'mới.txt'), expected);
    const { url, options } = calls.at(-1);
    assert.equal(url, '/api/v1/hosting-accounts/account%2Fid/files/content');
    assert.equal(options.method, 'PUT');
    assert.equal(options.credentials, 'same-origin');
    const headers = new Headers(options.headers);
    assert.equal(headers.get('X-CSRF-Token'), 'csrf-token');
    assert.equal(headers.get('Content-Type'), 'application/json');
    assert.equal(headers.has('Idempotency-Key'), false);
    assert.deepEqual(JSON.parse(options.body), { area: 'private', path: expected, content_base64: '', expected_sha256: '' });
  }
  assert.equal(calls.length, 2, 'no preflight read, overwrite, directory creation or refresh request');
});

test('createEmptyFile rejects malformed successes and any nonempty size or wrong empty-file hash without retries', async t => {
  let response, calls = 0;
  t.mock.method(globalThis, 'fetch', async () => { calls++; return response; });
  const malformed = [
    null, {}, { ...success, status: 'created' },
    { ...success, size: 1 }, { ...success, size: -1 }, { ...success, size: 0.5 },
    { ...success, size: '0' }, { ...success, size: null }, { ...success, size: 8388609 },
    { ...success, sha256: 'a'.repeat(64) }, { ...success, sha256: '' },
    { ...success, sha256: emptyHash.toUpperCase() }, { ...success, sha256: null },
  ];
  for (const body of malformed) {
    response = Response.json(body);
    const before = calls;
    await assert.rejects(createEmptyFile('csrf', 'id', 'app', '', 'new.txt'));
    assert.equal(calls, before + 1, JSON.stringify(body));
  }
  for (const status of [201, 202, 204]) {
    response = new Response(status === 204 ? null : JSON.stringify(success), { status });
    const before = calls;
    await assert.rejects(createEmptyFile('csrf', 'id', 'app', '', 'new.txt'));
    assert.equal(calls, before + 1);
  }
  response = new Response('{broken JSON', { status: 200 });
  await assert.rejects(createEmptyFile('csrf', 'id', 'app', '', 'new.txt'));
});

test('createEmptyFile propagates 409 details and transport errors with no retry or extra API call', async t => {
  const fetch = t.mock.method(globalThis, 'fetch', async () => Response.json(
    { code: 'file_exists', error: 'Already exists' },
    { status: 409, headers: { 'X-Request-ID': 'request-conflict' } },
  ));
  await assert.rejects(createEmptyFile('csrf', 'id', 'app', '', 'existing.txt'), error => {
    assert.ok(error instanceof ApiError);
    assert.equal(error.status, 409);
    assert.equal(error.code, 'file_exists');
    assert.equal(error.message, 'Already exists');
    assert.equal(error.requestId, 'request-conflict');
    return true;
  });
  assert.equal(fetch.mock.callCount(), 1);
  const lost = new TypeError('response lost');
  fetch.mock.mockImplementation(async () => { throw lost; });
  await assert.rejects(createEmptyFile('csrf', 'id', 'app', '', 'new.txt'), error => error === lost);
  assert.equal(fetch.mock.callCount(), 2);
});

test('createEmptyFile rejects invalid input before fetch', async t => {
  const fetch = t.mock.method(globalThis, 'fetch', async () => { throw new Error('unexpected fetch'); });
  for (const [directory, name] of [...invalidPaths, ['', 'é'.repeat(128)]]) {
    await assert.rejects(createEmptyFile('csrf', 'id', 'app', directory, name));
  }
  assert.equal(fetch.mock.callCount(), 0);
});

const noop = () => {};
const dialogProps = {
  area: 'public_html', directory: '', name: 'new.txt', pending: false, disabled: false, error: null,
  onName: noop, onDirectory: noop, onSubmit: noop, onCancel: noop, onReturnFocus: noop,
};
const buttons = html => html.match(/<button\b[^>]*>[\s\S]*?<\/button>/g) ?? [];
const button = (html, label) => buttons(html).find(item => item.endsWith(`${label}</button>`));
const isDisabled = html => /\sdisabled(?:="[^"]*")?(?=[\s>])/.test(html);
const submit = html => buttons(html).find(item => /type="submit"/.test(item));

test('FileCreateDialog SSR escapes controlled fields, destination and server errors and connects accessible labels', () => {
  const html = dialog({ ...dialogProps, directory: 'a&<b>', name: '"<img src=x>.txt', error: '<script>alert("x")</script>' });
  assert.match(html, /value="&quot;&lt;img src=x&gt;\.txt"/);
  assert.match(html, /value="a&amp;&lt;b&gt;"/);
  assert.ok(html.includes('public_html/a&amp;&lt;b&gt;/&quot;&lt;img src=x&gt;.txt'));
  assert.ok(html.includes('&lt;script&gt;alert(&quot;x&quot;)&lt;/script&gt;'));
  assert.doesNotMatch(html, /<img\b|<script\b/);
  const inputs = html.match(/<input\b[^>]*>/g);
  assert.equal(inputs.length, 2);
  for (const input of inputs) {
    const id = input.match(/\bid="([^"]+)"/)[1];
    assert.ok(html.includes(`for="${id}"`));
    const help = input.match(/aria-describedby="([^"]+)"/)[1];
    assert.ok(html.includes(`id="${help}"`));
  }
  assert.match(html, /<dialog\b[^>]*tabindex="-1"/);
  assert.equal(isDisabled(submit(html)), false);
});

test('FileCreateDialog disables empty or invalid submissions and exposes validation after typing', () => {
  for (const props of [{ name: '' }, { name: '..' }, { name: 'a/b' }, { directory: '../outside' }, { name: 'é'.repeat(128) }]) {
    const html = dialog({ ...dialogProps, ...props });
    assert.equal(isDisabled(submit(html)), true, JSON.stringify(props));
    if (props.name !== '') {
      assert.match(html, /aria-invalid="true"/);
      assert.match(html, /role="alert"/);
    }
  }
  const empty = dialog({ ...dialogProps, name: '' });
  assert.match(empty, /aria-invalid="false"/);
  assert.doesNotMatch(empty, /role="alert"/);
  assert.equal(isDisabled(submit(dialog({ ...dialogProps, disabled: true }))), true);
});

test('FileCreateDialog pending state disables every input, submit, close and cancel control', () => {
  const html = dialog({ ...dialogProps, pending: true });
  const controls = html.match(/<(?:input|button)\b[^>]*>/g);
  assert.equal(controls.length, 5);
  for (const control of controls) assert.equal(isDisabled(control), true, control);
  assert.match(html, /role="status">Đang tạo tệp…/);
  const idle = dialog(dialogProps);
  assert.equal(isDisabled(button(idle, 'Hủy')), false);
  assert.equal(isDisabled(submit(idle)), false);
});

const toolbarProps = {
  selected: null, disabled: false, writeDisabled: false, canWrite: true,
  onOpen: noop, onDownload: noop, onDelete: noop, onOrganize: noop,
  onCreate: noop, onCreateFile: noop, onUpload: noop, onRefresh: noop,
};
test('FileToolbar hides file creation for read-only access or absent callback and gates both busy states', () => {
  for (const props of [{ canWrite: false }, { onCreateFile: undefined }]) {
    assert.equal(button(toolbar({ ...toolbarProps, ...props }), 'Tệp'), undefined);
  }
  for (const disabled of [false, true]) for (const writeDisabled of [false, true]) {
    const html = toolbar({ ...toolbarProps, disabled, writeDisabled });
    const create = button(html, 'Tệp');
    assert.ok(create);
    assert.equal(isDisabled(create), disabled || writeDisabled);
  }
  assert.ok(button(toolbar({ ...toolbarProps, onCreateFile: undefined }), 'Thư mục'));
});

// Run the shared focus hook with fake refs/effects; SSR deliberately does not run effects.
const hookBuild = await esbuild.build({
  stdin: { resolveDir, contents: `
    export {useFileDialog} from './src/hooks/useFileDialog';
    export {effects, refs} from 'react';
  ` },
  bundle: true, platform: 'node', format: 'esm', write: false,
  plugins: [{ name: 'hook-lifecycle', setup(builder) {
    builder.onResolve({ filter: /^react$/ }, () => ({ path: 'react', namespace: 'hook-lifecycle' }));
    builder.onLoad({ filter: /.*/, namespace: 'hook-lifecycle' }, () => ({ contents: `
      export const effects = [], refs = [];
      export const useRef = current => { const ref = {current}; refs.push(ref); return ref; };
      export const useEffect = (effect, dependencies) => effects.push({effect, dependencies});
    ` }));
  } }],
});
const focusHook = await import('data:text/javascript;base64,' + Buffer.from(hookBuild.outputFiles[0].text).toString('base64'));

function installDocument(t, activeElement) {
  const original = Object.getOwnPropertyDescriptor(globalThis, 'document');
  Object.defineProperty(globalThis, 'document', { configurable: true, writable: true, value: { activeElement } });
  t.after(() => {
    if (original) Object.defineProperty(globalThis, 'document', original);
    else delete globalThis.document;
  });
}

test('shared dialog hook selects the name on mount, focuses pending/errors and restores focus on cleanup', t => {
  const events = [];
  const previous = {
    isConnected: true, hasAttribute: () => false, getClientRects: () => [1],
    focus: () => events.push('previous'),
  };
  installDocument(t, previous);
  for (const [pending, error] of [[false, null], [true, null], [false, 'conflict']]) {
    focusHook.effects.length = 0;
    focusHook.refs.length = 0;
    events.length = 0;
    const hook = focusHook.useFileDialog(pending, error, () => events.push('fallback'));
    hook.dialog.current = { showModal: () => events.push('open'), close: () => events.push('close'), focus: () => events.push('dialog') };
    hook.input.current = { select: () => events.push('select') };
    const cleanup = focusHook.effects[0].effect();
    focusHook.effects[1].effect();
    assert.deepEqual(events, pending || error ? ['open', 'select', 'dialog'] : ['open', 'select']);
    assert.deepEqual(focusHook.effects[1].dependencies, [pending, error]);
    cleanup();
    assert.deepEqual(events.slice(-2), ['close', 'previous']);
    for (const unavailable of [
      { isConnected: false }, { hasAttribute: () => true }, { getClientRects: () => [] },
    ]) {
      globalThis.document.activeElement = { ...previous, ...unavailable };
      const restore = focusHook.effects[0].effect();
      restore();
      assert.equal(events.at(-1), 'fallback');
    }
    globalThis.document.activeElement = previous;
  }
});

test('shared dialog hook traps Tab in both directions and retains focus when pending leaves no enabled fields', t => {
  const events = [];
  const first = { focus: () => events.push('first'), getClientRects: () => [1] };
  const hidden = { focus: () => assert.fail('hidden control received focus'), getClientRects: () => [] };
  const last = { focus: () => events.push('last'), getClientRects: () => [1] };
  installDocument(t, first);
  const { onKeyDown } = focusHook.useFileDialog(false, null, noop);
  const target = { querySelectorAll: () => [first, hidden, last], focus: () => events.push('dialog') };
  const key = (shiftKey = false, key = 'Tab') => onKeyDown({ key, shiftKey, currentTarget: target, preventDefault: () => events.push('prevent') });
  key(true);
  assert.deepEqual(events.splice(0), ['prevent', 'last']);
  globalThis.document.activeElement = last;
  key();
  assert.deepEqual(events.splice(0), ['prevent', 'first']);
  globalThis.document.activeElement = target;
  key(true);
  assert.deepEqual(events.splice(0), ['prevent', 'last']);
  globalThis.document.activeElement = first;
  key();
  key(false, 'Enter');
  assert.deepEqual(events, []);
  target.querySelectorAll = () => [];
  key();
  assert.deepEqual(events, ['prevent', 'dialog']);
});
