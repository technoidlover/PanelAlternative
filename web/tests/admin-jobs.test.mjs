import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const root = fileURLToPath(new URL('..', import.meta.url));
const temp = fs.mkdtempSync(path.join(root, 'node_modules/.admin-jobs-'));
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));
const output = path.join(temp, 'jobs.cjs');
await esbuild.build({ stdin: { contents: `export * from './src/utils/adminJobs'; export {api} from './src/api/client';
  import React from 'react'; import {renderToStaticMarkup} from 'react-dom/server';
  import {AdminJobsPage} from './src/pages/AdminJobsPage';
  export const initialPage = () => renderToStaticMarkup(React.createElement(AdminJobsPage));`, resolveDir: root },
  bundle: true, platform: 'node', format: 'cjs', outfile: output, loader: { '.css': 'empty' } });
const m = await import(pathToFileURL(output).href);
const job = (i = 1, status = 'queued') => ({ id: `job_${String(i).padStart(3, '0')}`, account_id: 'acc_retained',
  username: 'tenant', hostname: 'tenant.example.test', operation: 'apply', status, attempts: 0, error: '', generation: 0,
  created_at: '2026-12-07T00:00:00Z', updated_at: '2026-12-07T00:01:00Z', run_after: '2026-12-07T00:02:00Z', lease_until: null });
const response = (data, page = 1, total = data.length, perPage = 25) => ({ data,
  pagination: { page, per_page: perPage, total, total_pages: Math.ceil(total / perPage) } });

test('all exact statuses, nullable account metadata, generation zero and stored queue times validate', () => {
  for (const status of ['queued', 'running', 'succeeded', 'failed']) assert.ok(m.validAdminJob(job(1, status)));
  assert.ok(m.validAdminJob({ ...job(), username: null, hostname: null, lease_until: '2026-12-07T01:00:00+07:00' }, 'job_001'));
  assert.ok(m.validAdminJob({ ...job(), error: '界'.repeat(4096) }));
  assert.ok(m.validAdminJobsResponse(response([])));
  assert.ok(m.validAdminJobsResponse(response(Array.from({ length: 25 }, (_, i) => job(i)), 2, 57), { page: 2 }));
  assert.ok(m.validAdminJobsResponse(response([], 1_000_000, 57, 100), { page: 1_000_000, per_page: 100 }));
});

test('malformed detail cannot be accepted as another job or fabricated timestamps', () => {
  for (const change of [{ status: 'pending' }, { operation: 'apply\n' }, { attempts: -1 }, { generation: 1.2 },
    { generation: undefined }, { error: null }, { error: 'x'.repeat(4097) }, { error: '\u001bsecret' }, { error: '\ud800' },
    { account_id: '' }, { username: undefined }, { created_at: 'yesterday' }, { updated_at: undefined }, { run_after: '2026-02-30T00:00:00Z' },
    { lease_until: '2026-12-07T24:00:00Z' }, { lease_until: undefined }]) assert.equal(m.validAdminJob({ ...job(), ...change }), false, JSON.stringify(change));
  assert.equal(m.validAdminJob(job(), 'job_foreign'), false);
  assert.equal(m.validAdminJob(null), false);
});

test('response validation binds pagination and filters and rejects partial or duplicate rows', () => {
  const valid = response([job()]);
  for (const value of [null, {}, { data: [], pagination: valid.pagination },
    { ...valid, pagination: { ...valid.pagination, total_pages: 2 } },
    { ...valid, pagination: { ...valid.pagination, total: Number.MAX_SAFE_INTEGER + 1 } },
    response([job(), job()]), response([{ ...job(), status: 'unknown' }]),
    { ...valid, pagination: { ...valid.pagination, page: 2 } }, { ...valid, pagination: { ...valid.pagination, per_page: 100 } }]) {
    assert.equal(m.validAdminJobsResponse(value), false);
  }
  assert.equal(m.validAdminJobsResponse(valid, { status: 'failed' }), false);
  assert.equal(m.validAdminJobsResponse(valid, { operation: 'delete' }), false);
  assert.equal(m.validAdminJobsResponse(valid, { q: '界'.repeat(129) }), false);
  assert.equal(m.validAdminJobsResponse(valid, { page: 0 }), false);
  assert.equal(m.validAdminJobsResponse(valid, { per_page: 101 }), false);
});

test('initial page has accessible loading and explicit read-only controls', () => {
  const html = m.initialPage();
  assert.match(html, /<h1>Task Queue Monitor<\/h1>/);
  assert.match(html, /role="status"/);
  assert.match(html, /disabled=""[^>]*>Làm mới/);
  assert.doesNotMatch(html, /Mở tài khoản|retry|cancel|started_at/);
});

test('integrated client uses GET, encoded filters and detail IDs, and preserves cancellation and scope errors', async () => {
  const original = globalThis.fetch;
  const controller = new AbortController();
  try {
    globalThis.fetch = async (url, options) => {
      const parsed = new URL(url, 'http://localhost');
      assert.equal(parsed.pathname, '/api/v1/admin/jobs');
      assert.equal(parsed.searchParams.get('q'), '%_ literal');
      assert.equal(parsed.searchParams.get('status'), 'failed');
      assert.equal(parsed.searchParams.get('operation'), 'apply');
      assert.equal(parsed.searchParams.get('page'), '2');
      assert.equal(parsed.searchParams.get('per_page'), '25');
      assert.equal(options.signal, controller.signal);
      assert.equal(options.method, 'GET'); assert.equal(options.body, undefined);
      assert.equal(options.credentials, 'same-origin');
      return Response.json(response(Array.from({ length: 25 }, (_, i) => job(i, 'failed')), 2, 57));
    };
    await m.api.getAdminJobs({ q: '%_ literal', status: 'failed', operation: 'apply', page: 2, per_page: 25 }, controller.signal);
    globalThis.fetch = async (url, options) => {
      assert.equal(url, '/api/v1/admin/jobs/job_%2F%3F'); assert.equal(options.signal, controller.signal);
      return Response.json({ ...job(), id: 'job_/?' });
    };
    assert.equal((await m.api.getAdminJob('job_/?', controller.signal)).id, 'job_/?');
    globalThis.fetch = async () => Response.json(job(2));
    await assert.rejects(m.api.getAdminJob('job_001'), e => e.code === 'invalid_response');
    globalThis.fetch = async () => Response.json({ data: [] });
    await assert.rejects(m.api.getAdminJobs(), e => e.code === 'invalid_response');
    globalThis.fetch = async () => Response.json({ code: 'forbidden', error: 'missing scope' }, { status: 403 });
    await assert.rejects(m.api.getAdminJobs(), e => e.status === 403);
    globalThis.fetch = (_url, { signal }) => new Promise((_resolve, reject) => signal.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError')), { once: true }));
    const pending = m.api.getAdminJobs({}, controller.signal); controller.abort();
    await assert.rejects(pending, e => e.name === 'AbortError');
  } finally { globalThis.fetch = original; }
});

// Exercise component effects with a deterministic hook runner. No DOM library or
// additional dependencies are required; network completion is controlled by each test.
const harnessOutput = path.join(temp, 'harness.cjs');
await esbuild.build({ stdin: { contents: `export {AdminJobsPage} from './src/pages/AdminJobsPage'; export * from 'hooks'; export {api} from 'mock-client';`, resolveDir: root },
  bundle: true, platform: 'node', format: 'cjs', outfile: harnessOutput, loader: { '.css': 'empty' }, plugins: [{ name: 'hook-runner', setup(build) {
    build.onResolve({ filter: /^(react|react\/jsx-runtime|hooks|mock-client)$/ }, args => ({ path: args.path, namespace: 'mock' }));
    build.onResolve({ filter: /api\/client$/ }, () => ({ path: 'mock-client', namespace: 'mock' }));
    build.onLoad({ filter: /.*/, namespace: 'mock' }, args => ({ contents: args.path === 'mock-client'
      ? `export const api = {}; export class ApiError extends Error { constructor(status) { super(); this.status = status; } }`
      : args.path === 'react/jsx-runtime'
        ? `export const jsx=(type,props)=>({type,props}); export const jsxs=jsx; export const Fragment='fragment';`
        : args.path === 'react' ? `export {useState,useEffect} from 'hooks';`
          : `let values=[], effects=[], cursor=0, pending=[];
            export function reset(){for(const e of effects)e?.cleanup?.();values=[];effects=[];pending=[];cursor=0;}
            export function useState(initial){const i=cursor++;if(!(i in values))values[i]=initial;return [values[i],v=>{values[i]=typeof v==='function'?v(values[i]):v;}];}
            export function useEffect(fn,deps){const i=cursor++;const old=effects[i];if(!old||deps.some((v,k)=>v!==old.deps[k])){old?.cleanup?.();effects[i]={deps};pending.push(()=>{effects[i].cleanup=fn();});}}
            export function render(component){cursor=0;const tree=component();const work=pending;pending=[];for(const fn of work)fn();return tree;}` }));
  } }] });
const h = await import(pathToFileURL(harnessOutput).href);
const nodes = tree => tree == null || typeof tree !== 'object' ? [] : Array.isArray(tree)
  ? tree.flatMap(nodes) : [tree, ...nodes(tree.props?.children)];
const textOf = tree => tree == null || typeof tree === 'boolean' ? '' : typeof tree !== 'object' ? String(tree)
  : Array.isArray(tree) ? tree.map(textOf).join('') : textOf(tree.props?.children);
const button = (tree, text) => nodes(tree).find(n => n.type === 'button' && textOf(n) === text);
const settle = async () => { await new Promise(resolve => setImmediate(resolve)); };

test('server pages, search, detail identity, cancellation and refetch never show stale data', async () => {
  h.reset();
  const lists = [], details = [];
  h.api.getAdminJobs = (params, signal) => new Promise((resolve, reject) => lists.push({ params, signal, resolve, reject }));
  h.api.getAdminJob = (id, signal) => new Promise((resolve, reject) => details.push({ id, signal, resolve, reject }));
  const render = () => h.render(h.AdminJobsPage);
  let tree = render();
  assert.deepEqual(lists[0].params, { status: 'all', page: 1, per_page: 25 });
  lists[0].resolve(response(Array.from({ length: 25 }, (_, i) => job(57 - i)), 1, 57));
  await settle(); tree = render();
  assert.match(textOf(tree), /57 tác vụ/);
  button(tree, 'Trang sau').props.onClick(); tree = render();
  assert.ok(lists[0].signal.aborted);
  assert.equal(lists[1].params.page, 2);
  assert.doesNotMatch(textOf(tree), /job_057/);
  lists[1].resolve(response(Array.from({ length: 25 }, (_, i) => job(32 - i)), 2, 57));
  await settle(); tree = render();
  button(tree, 'job_032').props.onClick(); tree = render();
  assert.equal(details[0].id, 'job_032');
  assert.doesNotMatch(textOf(tree), /Không có lỗi được lưu/);
  button(tree, 'job_031').props.onClick(); tree = render();
  assert.ok(details[0].signal.aborted);
  details[0].resolve({ ...job(32), error: 'STALE_DETAIL' });
  details[1].resolve({ ...job(99), error: 'WRONG_ID' });
  await settle(); tree = render();
  assert.match(textOf(tree), /Không thể tải tác vụ/);
  assert.doesNotMatch(textOf(tree), /STALE_DETAIL|WRONG_ID/);
  button(tree, 'Làm mới').props.onClick(); tree = render();
  assert.doesNotMatch(textOf(tree), /job_031|job_032/);
  assert.ok(details[1].signal.aborted);
  lists[2].resolve(response([job(1)])); details[2].resolve({ ...job(31), error: 'stored failure' });
  await settle(); tree = render();
  assert.match(textOf(tree), /Cập nhật lúc|Chạy sau|Lease đến/);
  assert.match(textOf(tree), /stored failure/);
  assert.doesNotMatch(textOf(tree), /Mở tài khoản/);
  nodes(tree).find(n => n.type === 'input' && n.props.type === 'search').props.onChange({ target: { value: '%_literal' } });
  tree = render(); nodes(tree).find(n => n.type === 'form').props.onSubmit({ preventDefault() {} }); tree = render();
  assert.equal(lists[3].params.q, '%_literal');
  assert.equal(lists[3].params.page, 1);
  assert.ok(details[2].signal.aborted);
  assert.doesNotMatch(textOf(tree), /stored failure/);
  lists[3].resolve({ data: [job()], pagination: { page: 1, per_page: 25, total: 57, total_pages: 3 } });
  await settle(); tree = render();
  assert.match(textOf(tree), /Không thể tải tác vụ/);
  assert.doesNotMatch(textOf(tree), /job_001/);
  h.reset();
});
