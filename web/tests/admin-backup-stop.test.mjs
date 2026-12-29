// Isolated tests: operator Stop in executeBackupRun. Before any mutation is sent the row stays pending (not failed);
// once a mutation may have been sent the row is uncertain and nothing is retried. In-memory fakes only; no network.
import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const root = fileURLToPath(new URL('..', import.meta.url));
const temp = fs.mkdtempSync(path.join(root, 'node_modules/.backup-stop-'));
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));
const outfile = path.join(temp, 'run.cjs');
const entry = path.join(temp, 'entry.ts');
fs.writeFileSync(entry, `export * from ${JSON.stringify(path.join(root, 'src/pages/AdminBackupRunPage.tsx'))};\nexport { ApiError } from ${JSON.stringify(path.join(root, 'src/api/client.ts'))};`);
await esbuild.build({ entryPoints: [entry], bundle: true, platform: 'node', format: 'cjs', outfile, loader: { '.css': 'empty' } });
const m = await import(pathToFileURL(outfile).href);

const CSRF = 'stop-csrf', CREATED = '2026-12-08T00:00:00Z';
const scopes = ['hosting.read', 'backups.manage', 'hosting.database_backups'];
const session = { role: 'admin', csrf_token: CSRF, scopes };
const plan = { name: 'basic', version: 1, active: true, cpu_percent: 100, memory_bytes: 268435456, tasks_max: 64, disk_bytes: 134217728, inodes: 8192 };
const account = { id: 'host_1', username: 'tenant1', hostname: 'tenant1.example.test', email: 'a@example.test', plan_name: 'basic', plan_version: 1, plan, lifecycle: 'ready', restrictions: [], created_at: CREATED };
const hex = (n, w = 24) => n.toString(16).padStart(w, '0');
const limits = { max_backups: 10, max_archive_bytes: 8388608, max_uncompressed_bytes: 33554432, max_entries: 1000 };
const emptyFiles = (data = []) => ({ account_id: account.id, username: account.username, data, limits, capabilities: { files_only: true, restore_to_private: true, overwrite_restore: false, download: false } });
const steps = (kinds) => kinds.map((k, i) => Object.freeze(k === 'file'
  ? { kind: 'file', target: ['public_html', 'app', 'private'][i], label: `stp_${i}`, key: `key-${i}` }
  : { kind: 'database', target: 'db_1', engine: 'mariadb', name: 'tenant1_db_1', label: `stp_${i}`, key: `key-${i}` }));
const never = () => new Promise(() => {});

function fake(o = {}) {
  const calls = { session: 0, account: 0, createFile: 0, createDb: 0, readback: 0, getJob: 0, listDb: 0, sigs: [] };
  let files = [];
  const client = {
    getSession: async (sig) => { calls.session++; calls.sigs.push(sig); return o.getSession ? o.getSession(calls.session, sig) : session; },
    getAccount: async (id, sig) => { calls.account++; return o.getAccount ? o.getAccount(calls.account, sig) : account; },
    createAdminFileBackup: async (csrf, id, body, key, sig) => {
      calls.createFile++;
      if (o.fileCreate) return o.fileCreate({ body, sig, calls });
      const n = calls.createFile;
      const backup = { id: `fbk_${hex(n)}`, account_id: account.id, username: account.username, area: body.area, label: body.label, status: 'ready', size_bytes: 1000 + n, entries: 3, uncompressed_bytes: 2048, sha256: hex(n, 64), created_at: CREATED };
      files.push(backup);
      return { operation_id: `fbop_${hex(n)}`, action: 'create', status: 'ready', backup, restored_path: '' };
    },
    getAdminFileBackups: async () => { calls.readback++; return o.fileList ? o.fileList(files, calls) : emptyFiles(files.map(f => ({ ...f }))); },
    createDatabaseBackup: async (csrf, id, body) => { calls.createDb++; return o.dbCreate({ body, calls }); },
    getJob: async () => { calls.getJob++; throw Error('unexpected job read'); },
    listDatabaseBackups: async () => { calls.listDb++; throw Error('unexpected db readback'); },
  };
  return { client, calls };
}

const run = async (client, st, ctrl, o = {}) => {
  const snapshots = [];
  const rows = await m.executeBackupRun(client, CSRF, account, st, ctrl.signal, r => { snapshots.push(r); o.onUpdate?.(r); }, async () => {});
  return { rows, snapshots };
};
const statuses = rows => rows.map(r => r.status);
const noFailedEver = snapshots => assert.ok(!snapshots.some(s => s.some(r => r.status === 'failed')), 'a stop must never be reported as failed');
const settle = () => new Promise(r => setTimeout(r, 20));

// ---- abort before any mutation is sent --------------------------------------------------------------

test('abort while getSession is pending: all rows stay pending, no account read, no mutation, never failed', async () => {
  const ctrl = new AbortController();
  const srv = fake({ getSession: () => { queueMicrotask(() => ctrl.abort()); return never(); } });
  const { rows, snapshots } = await run(srv.client, steps(['file', 'file', 'database']), ctrl);
  assert.deepEqual(statuses(rows), ['pending', 'pending', 'pending']);
  assert.equal(srv.calls.session, 1); assert.equal(srv.calls.account, 0);
  assert.equal(srv.calls.createFile + srv.calls.createDb, 0);
  assert.equal(srv.calls.sigs[0].aborted, true, 'pending read is cancelled via its signal');
  noFailedEver(snapshots);
  assert.ok(!snapshots.some(s => s.some(r => r.status === 'running')), 'never entered running');
  await settle(); assert.equal(srv.calls.session, 1, 'no retry');
});

test('abort while getAccount is pending: all rows stay pending, no mutation, never failed', async () => {
  const ctrl = new AbortController();
  const srv = fake({ getAccount: () => { queueMicrotask(() => ctrl.abort()); return never(); } });
  const { rows, snapshots } = await run(srv.client, steps(['file', 'file', 'database']), ctrl);
  assert.deepEqual(statuses(rows), ['pending', 'pending', 'pending']);
  assert.equal(srv.calls.session, 1); assert.equal(srv.calls.account, 1);
  assert.equal(srv.calls.createFile + srv.calls.createDb, 0);
  noFailedEver(snapshots);
  await settle(); assert.equal(srv.calls.account, 1, 'no retry'); assert.equal(srv.calls.createFile, 0);
});

test('abort during getSession/getAccount that later resolve successfully: still no mutation, row pending', async () => {
  for (const which of ['getSession', 'getAccount']) {
    const ctrl = new AbortController();
    let release;
    const gate = new Promise(r => { release = r; });
    const srv = fake({ [which]: async () => { queueMicrotask(() => ctrl.abort()); await gate; return which === 'getSession' ? session : account; } });
    const p = run(srv.client, steps(['file', 'database']), ctrl);
    const { rows, snapshots } = await p;
    release();
    await settle();
    assert.deepEqual(statuses(rows), ['pending', 'pending'], which);
    assert.equal(srv.calls.createFile + srv.calls.createDb, 0, which);
    noFailedEver(snapshots);
  }
});

test('abort at a later step before send: completed rows survive, current and later rows pending, no failed count', async () => {
  for (const phase of ['getSession', 'getAccount']) {
    const ctrl = new AbortController();
    const srv = fake({ [phase]: (n) => { if (n === 2) { queueMicrotask(() => ctrl.abort()); return never(); } return phase === 'getSession' ? session : account; } });
    const { rows, snapshots } = await run(srv.client, steps(['file', 'file', 'file']), ctrl);
    assert.deepEqual(statuses(rows), ['completed', 'pending', 'pending'], phase);
    assert.equal(srv.calls.createFile, 1, phase);
    noFailedEver(snapshots);
    const receipt = m.backupRunReceipt(account, rows, 's', 'f');
    assert.deepEqual(receipt.rows.map(r => r.status), ['completed', 'pending', 'pending'], phase);
    await settle(); assert.equal(srv.calls.createFile, 1, `${phase}: no late mutation`);
  }
});

test('regression: a non-abort failure before send is still failed (not pending)', async () => {
  const bad = fake({ getSession: () => ({ ...session, csrf_token: 'other' }) });
  const r1 = await run(bad.client, steps(['file', 'file']), new AbortController());
  assert.deepEqual(statuses(r1.rows), ['failed', 'pending']);
  const bad2 = fake({ getAccount: () => { throw Error('boom'); } });
  const r2 = await run(bad2.client, steps(['file', 'file']), new AbortController());
  assert.deepEqual(statuses(r2.rows), ['failed', 'pending']);
  assert.equal(bad2.calls.createFile, 0);
});

// ---- abort after a mutation may have been sent ------------------------------------------------------

test('abort after file create was sent (request pending): uncertain, request signal aborted, not failed, no retry', async () => {
  const ctrl = new AbortController();
  const srv = fake({ fileCreate: () => { queueMicrotask(() => ctrl.abort()); return never(); } });
  const { rows, snapshots } = await run(srv.client, steps(['file', 'file']), ctrl);
  assert.deepEqual(statuses(rows), ['uncertain', 'pending']);
  assert.ok(snapshots.some(s => s[0].status === 'running'), 'row reached running before send');
  assert.equal(srv.calls.createFile, 1); assert.equal(srv.calls.readback, 0);
  noFailedEver(snapshots);
  await settle(); assert.equal(srv.calls.createFile, 1, 'never auto retried');
});

test('abort right after the file receipt resolved (during readback): uncertain, never completed, no retry', async () => {
  const ctrl = new AbortController();
  const srv = fake({ fileList: () => { queueMicrotask(() => ctrl.abort()); return never(); } });
  const { rows, snapshots } = await run(srv.client, steps(['file', 'file']), ctrl);
  assert.deepEqual(statuses(rows), ['uncertain', 'pending']);
  assert.ok(!snapshots.some(s => s.some(r => r.status === 'completed')));
  assert.equal(srv.calls.createFile, 1); noFailedEver(snapshots);
  await settle(); assert.equal(srv.calls.createFile, 1);
});

test('abort while a non-abortable DB create is pending: uncertain even though server later accepts; no polling or retry', async () => {
  const ctrl = new AbortController();
  let resolveCreate;
  const srv = fake({ dbCreate: () => new Promise(r => { resolveCreate = r; queueMicrotask(() => ctrl.abort()); }) });
  const { rows, snapshots } = await run(srv.client, steps(['database', 'database']), ctrl);
  assert.deepEqual(statuses(rows), ['uncertain', 'pending']);
  noFailedEver(snapshots);
  resolveCreate({ status: 'accepted', job_id: 'job_late', account_id: account.id });
  await settle();
  assert.equal(srv.calls.createDb, 1); assert.equal(srv.calls.getJob, 0); assert.equal(srv.calls.listDb, 0);
  assert.equal(rows[0].jobId, undefined);
});

test('stop is uncertain after send but pending before send within the same run (previous completed row preserved)', async () => {
  const ctrl = new AbortController();
  const base = fake({});
  let n = 0;
  const client = { ...base.client, createAdminFileBackup: (...a) => (++n === 2 ? (queueMicrotask(() => ctrl.abort()), never()) : base.client.createAdminFileBackup(...a)) };
  const { rows, snapshots } = await run(client, steps(['file', 'file', 'file']), ctrl);
  assert.deepEqual(statuses(rows), ['completed', 'uncertain', 'pending']);
  noFailedEver(snapshots);
  assert.equal(n, 2);
});
