import assert from 'node:assert/strict';
import test from 'node:test';
import { fileURLToPath, pathToFileURL } from 'node:url';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import esbuild from 'esbuild';
import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';

async function bundle(relativePath) {
  const result = await esbuild.build({
    entryPoints: [fileURLToPath(new URL(relativePath, import.meta.url))],
    bundle: true, format: 'esm', platform: 'node', write: false,
  });
  return import('data:text/javascript;base64,' + Buffer.from(result.outputFiles[0].text).toString('base64'));
}

const { api, hasScope, ApiError } = await bundle('../src/api/client.ts');
const { defaultEntrypoint, entrypointError, runtimeInput } = await bundle('../src/utils/runtime.ts');
const { RuntimeChoices } = await bundle('../src/components/RuntimeManager.tsx');

test('every supported runtime is offered without package filtering; only absent binaries are disabled', () => {
  const options = [['static', ''], ['php', '8.3'], ['node', '24'], ['java', '21'], ['dotnet', '10.0']]
    .map(([id, version]) => ({ id, version, installed: true }));
  const html = renderToStaticMarkup(React.createElement(RuntimeChoices, { options, value: '', disabled: false, id: 'runtime', onChange() {} }));
  for (const label of ['Website tĩnh', 'PHP 8.3', 'Node.js 24', 'Java 21', '.NET 10.0']) assert.ok(html.includes(label));
  assert.equal((html.match(/disabled=""/g) || []).length, 1); // Placeholder only.
  const absent = renderToStaticMarkup(React.createElement(RuntimeChoices, { options: options.map(o => ({ ...o, installed: o.id !== 'java' })), value: '', disabled: false, id: 'runtime', onChange() {} }));
  assert.match(absent, /disabled="">Java 21 — chưa cài trên máy chủ/);
  assert.ok(absent.includes('Node.js 24'));
});

test('ambiguous runtime submission can replay the exact body and idempotency key', async () => {
  const original = globalThis.fetch, calls = [];
  globalThis.fetch = async (_url, options) => {
    calls.push(options);
    if (calls.length === 1) throw new TypeError('Connection lost');
    return new Response(JSON.stringify({ job_id: 'same-job', account_id: 'owner', status: 'queued' }), { status: 202 });
  };
  const input = { runtime: 'java', runtime_version: '21', entrypoint: 'app.jar' };
  try {
    await assert.rejects(api.configureRuntime('csrf', 'owner', input, 'same-request'));
    assert.equal((await api.configureRuntime('csrf', 'owner', input, 'same-request')).job_id, 'same-job');
    assert.equal(calls[0].body, calls[1].body);
    assert.equal(calls[0].headers['Idempotency-Key'], calls[1].headers['Idempotency-Key']);
  } finally { globalThis.fetch = original; }
});

test('runtime success must return an accepted job for the requested account', async () => {
  const original = globalThis.fetch;
  try {
    for (const [body, status] of [[{},202], [{job_id:'job',account_id:'other'},202], [{job_id:'job'},200]]) {
      globalThis.fetch = async () => new Response(JSON.stringify(body), { status });
      await assert.rejects(api.configureRuntime('csrf', 'owner', { runtime: 'static' }), error => error instanceof ApiError && error.code === 'invalid_response');
    }
  } finally { globalThis.fetch = original; }
});

test('TCP runtimes use their own defaults and preserve the catalog version in API bodies', async () => {
  for (const [id, version, entrypoint] of [['node', '24', 'server.js'], ['java', '21', 'app.jar'], ['dotnet', '10.0', 'App.dll']]) {
    const option = { id, version, installed: true };
    assert.equal(defaultEntrypoint(id), entrypoint);
    assert.deepEqual(runtimeInput(option, ''), { runtime: id, runtime_version: version, entrypoint });
    assert.deepEqual(runtimeInput(option, `release/${entrypoint}`), { runtime: id, runtime_version: version, entrypoint: `release/${entrypoint}` });
  }
  assert.deepEqual(runtimeInput({ id: 'static', version: '', installed: true }, 'App.dll'), { runtime: 'static' });
  assert.deepEqual(runtimeInput({ id: 'php', version: '8.3', installed: true }, 'app.jar'), { runtime: 'php', runtime_version: '8.3' });
});

test('entrypoint validation rejects unsafe paths, wrong extensions and oversized names', () => {
  for (const [runtime, extension] of [['node', '.js'], ['java', '.jar'], ['dotnet', '.dll']]) {
    for (const prefix of ['../', '/app/', 'a/../', 'a//', './', 'a\\', 'a b', 'a;', 'a$', 'a%', 'a\n', 'a\r', 'a\0', 'a..b', 'é']) {
      assert.ok(entrypointError(runtime, `${prefix}App${extension}`), `${runtime}: ${JSON.stringify(prefix)}`);
    }
    assert.equal(entrypointError(runtime, ''), null);
    assert.equal(entrypointError(runtime, 'a'.repeat(128 - extension.length) + extension), null);
    assert.ok(entrypointError(runtime, 'a'.repeat(129 - extension.length) + extension));
    assert.ok(entrypointError(runtime, `App${extension.toUpperCase()}`));
    assert.equal(entrypointError(runtime, `release-1.0/App${extension}`), null);
  }
  assert.ok(entrypointError('java', 'App.dll'));
  assert.ok(entrypointError('dotnet', 'app.jar'));
  assert.throws(() => runtimeInput({ id: 'java', version: '21', installed: true }, 'a..b.jar'));
});

test('runtime catalog and configuration use browser credentials, CSRF and unique idempotency keys', async () => {
  const originalFetch = globalThis.fetch;
  const calls = [];
  const catalog = { data: [{ id: 'node', version: '24', installed: false }] };
  globalThis.fetch = async (url, options) => {
    calls.push({ url, options });
    return new Response(JSON.stringify(options.method === 'GET' ? catalog : { job_id: 'job-runtime', status: 'queued' }), { status: options.method === 'GET' ? 200 : 202 });
  };
  try {
    assert.deepEqual(await api.listRuntimes(), catalog);
    const accepted = await api.configureRuntime('csrf-runtime', 'account/id', { runtime: 'node', runtime_version: '24', entrypoint: 'src/server.mjs' });
    await api.configureRuntime('csrf-runtime', 'account/id', { runtime: 'static' });
    assert.equal(calls[0].url, '/api/v1/runtimes');
    assert.equal(calls[0].options.method, 'GET');
    assert.equal(calls[0].options.credentials, 'same-origin');
    assert.equal(calls[1].url, '/api/v1/hosting-accounts/account%2Fid/runtime');
    assert.equal(calls[1].options.method, 'POST');
    assert.equal(calls[1].options.credentials, 'same-origin');
    assert.equal(calls[1].options.headers['X-CSRF-Token'], 'csrf-runtime');
    assert.equal(calls[1].options.headers['Content-Type'], 'application/json');
    assert.ok(calls[1].options.headers['Idempotency-Key']);
    assert.notEqual(calls[1].options.headers['Idempotency-Key'], calls[2].options.headers['Idempotency-Key']);
    assert.deepEqual(JSON.parse(calls[1].options.body), { runtime: 'node', runtime_version: '24', entrypoint: 'src/server.mjs' });
    assert.deepEqual(JSON.parse(calls[2].options.body), { runtime: 'static' });
    assert.equal(accepted.job_id, 'job-runtime');
    assert.equal(hasScope(['hosting.change_plan', 'hosting.create'], 'hosting.runtime'), false);
    assert.equal(hasScope(['hosting.runtime'], 'hosting.runtime'), true);
    assert.equal(hasScope(['*'], 'hosting.runtime'), true);
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test('catalog failures preserve API diagnostics for inline recovery', async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async () => new Response(JSON.stringify({ code: 'agent_unavailable', error: 'Catalog unavailable' }), { status: 503, headers: { 'X-Request-ID': 'catalog-request' } });
  try {
    await assert.rejects(api.listRuntimes(), (err) => err instanceof ApiError && err.code === 'agent_unavailable' && err.requestId === 'catalog-request');
  } finally {
    globalThis.fetch = originalFetch;
  }
});

// Bundle React and the renderer together to exercise the real portal markup.
const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'hn-runtime-test-'));
const portalOutput = path.join(tmpDir, 'portal.cjs');
await esbuild.build({
  stdin: {
    contents: `import React from 'react'; import { renderToStaticMarkup } from 'react-dom/server'; import { UserPortalPage } from './src/pages/UserPortalPage'; export const render = (hosting) => renderToStaticMarkup(React.createElement(UserPortalPage, {initialHosting: hosting, activeTool: 'runtime', scopes: ['hosting.read'], onHostingUpdated: () => {}}));`,
    resolveDir: fileURLToPath(new URL('..', import.meta.url)),
  },
  bundle: true, format: 'cjs', platform: 'node', outfile: portalOutput,
});
const { render } = await import(pathToFileURL(portalOutput).href);
test.after(() => fs.rmSync(tmpDir, { recursive: true, force: true }));

test('portal defaults legacy accounts to static and shows assigned Node configuration read-only', () => {
  const legacy = { id: 'acc', username: 'tenant', hostname: 'tenant.test', plan_name: 'basic', lifecycle: 'ready', restrictions: [], created_at: '2026-12-02T00:00:00Z' };
  const staticHtml = render(legacy);
  assert.match(staticHtml, />static</);
  assert.doesNotMatch(staticHtml, /Static HTML qua Nginx|<select|<input/);
  const nodeHtml = render({ ...legacy, runtime: 'node', runtime_version: '24', node_port: 20001 });
  assert.match(nodeHtml, /node 24/);
  assert.match(nodeHtml, /server\.js/);
  assert.match(nodeHtml, /20001/);
  assert.match(nodeHtml, /loopback/);
  assert.match(nodeHtml, /aria-label="Thông tin ứng dụng"/);
  assert.match(nodeHtml, /Tất cả công cụ/);
  assert.doesNotMatch(nodeHtml, /class="card usage-section"|Đang tải dung lượng/);
  assert.doesNotMatch(nodeHtml, /Chưa thực thi disk quota/);
  assert.doesNotMatch(nodeHtml, /Thông tin chung và giới hạn cấu hình/);
  assert.doesNotMatch(nodeHtml, /<select|<input|Áp dụng runtime/);
});

test('portal shows Java/.NET artifacts and shared ports read-only, including retained reservations', () => {
  const account = { id: 'acc', username: 'tenant', hostname: 'tenant.test', plan_name: 'basic', lifecycle: 'ready', restrictions: [], created_at: '2026-12-02T00:00:00Z' };
  for (const [runtime, version, entrypoint] of [['java', '21', 'app.jar'], ['dotnet', '10.0', 'App.dll']]) {
    const html = render({ ...account, runtime, runtime_version: version, node_port: 20005 });
    assert.ok(html.includes(`${runtime} ${version}`));
    assert.ok(html.includes(entrypoint));
    assert.match(html, /Cổng nội bộ được cấp/);
    assert.match(html, /20005/);
    assert.match(html, /loopback/);
    assert.match(html, /không tự build hoặc tạo ứng dụng chào mừng/);
    assert.doesNotMatch(html, /<select|<input|Áp dụng runtime/);
    const custom = render({ ...account, runtime, entrypoint: `release/${entrypoint}` });
    assert.ok(custom.includes(`release/${entrypoint}`));
    assert.match(custom, /Chưa được cấp/);
    if (runtime === 'dotnet') {
      assert.match(html, /runtimeconfig.json, deps.json/);
      assert.match(html, /framework-dependent/);
    } else assert.match(html, /PORT và HOST/);
  }
  assert.match(render({ ...account, runtime: 'static', node_port: 20005 }), /giữ đến khi xóa tài khoản/);
});
