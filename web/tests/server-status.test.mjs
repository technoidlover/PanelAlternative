import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const temp = fs.mkdtempSync(fileURLToPath(new URL('../node_modules/.server-status-test-', import.meta.url)));
const output = path.join(temp, 'server-status.cjs');
await esbuild.build({ stdin: {
  contents: `import React from 'react'; import {renderToStaticMarkup} from 'react-dom/server';
    import {ServerStatusPage} from './src/pages/ServerStatusPage';
    export {api, ApiError} from './src/api/client';
    export const initialPage = () => renderToStaticMarkup(React.createElement(ServerStatusPage));`,
  resolveDir: fileURLToPath(new URL('..', import.meta.url)),
}, bundle: true, platform: 'node', format: 'cjs', outfile: output });
const {api, initialPage} = await import(pathToFileURL(output).href);
test.after(() => fs.rmSync(temp, {recursive: true, force: true}));

const unavailable = () => ({status: 'unavailable', value: null});
const available = value => ({status: 'available', value});
const status = () => ({
  collected_at: '2026-12-05T07:00:00Z',
  host: {hostname: available('test-host'), os: 'linux', architecture: 'amd64', logical_cpus: 4,
    uptime_seconds: available(12.5), load_average: available([0, 0.25, 1.5]),
    memory: available({total_bytes: 4096, available_bytes: 0}), root_filesystem: unavailable()},
  process: {go_heap_alloc_bytes: 4096, go_heap_sys_bytes: 8192, goroutines: 3},
  database: {status: 'unavailable', connections: null},
  accounts: available({active: 0, deleted: 1, suspended: 2}), jobs: unavailable(),
  agent: {status: 'unconfigured'},
});

test('server status uses the real endpoint and preserves AbortSignal and legitimate zeros', async () => {
  const previous = globalThis.fetch;
  const controller = new AbortController();
  globalThis.fetch = async (url, options) => {
    assert.equal(url, '/api/v1/server/status');
    assert.equal(options.method, 'GET');
    assert.equal(options.credentials, 'same-origin');
    assert.equal(options.signal, controller.signal);
    assert.equal(options.body, undefined);
    return new Response(JSON.stringify(status()), {status: 200});
  };
  try {
    const result = await api.getServerStatus(controller.signal);
    assert.equal(result.accounts.value.active, 0);
    assert.equal(result.host.memory.value.available_bytes, 0);
    assert.equal(result.jobs.value, null);
  } finally { globalThis.fetch = previous; }
});

test('malformed successful responses cannot become fabricated zero measurements', async () => {
  const previous = globalThis.fetch;
  const malformed = [null, {}, {...status(), accounts: {status:'available',value:null}},
    {...status(), jobs: available({queued: -1, running: 0, failed: 0})},
    {...status(), host: {...status().host, memory: available({total_bytes: 1024, available_bytes: 2048})}},
    {...status(), host: {...status().host, load_average: available([0, 1])}},
    {...status(), database: {status:'available',connections:null}}];
  try {
    for (const value of malformed) {
      globalThis.fetch = async () => new Response(JSON.stringify(value), {status: 200});
      await assert.rejects(api.getServerStatus(), error => error.code === 'invalid_response');
    }
    globalThis.fetch = async () => new Response(JSON.stringify(status()), {status: 202});
    await assert.rejects(api.getServerStatus(), error => error.code === 'invalid_response');
  } finally { globalThis.fetch = previous; }
});

test('scope errors and request cancellation are propagated', async () => {
  const previous = globalThis.fetch;
  try {
    globalThis.fetch = async () => new Response('{"code":"forbidden","error":"missing scope: server.read"}', {status:403});
    await assert.rejects(api.getServerStatus(), error => error.status === 403 && error.code === 'forbidden');
    globalThis.fetch = (_url, {signal}) => new Promise((_resolve, reject) => {
      signal.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError')), {once: true});
    });
    const controller = new AbortController();
    const request = api.getServerStatus(controller.signal);
    controller.abort();
    await assert.rejects(request, error => error.name === 'AbortError');
  } finally { globalThis.fetch = previous; }
});

test('page starts with one Vietnamese h1, a disabled refresh control and a loading announcement', () => {
  const html = initialPage();
  assert.equal((html.match(/<h1>/g) ?? []).length, 1);
  assert.match(html, /<h1>Trạng thái máy chủ<\/h1>/);
  assert.match(html, /<button[^>]*disabled/);
  assert.match(html, /role="status"/);
  assert.doesNotMatch(html, /<svg|<canvas|setInterval/);
});
