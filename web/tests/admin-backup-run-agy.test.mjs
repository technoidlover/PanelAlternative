// AGY QA: isolated tests for AdminBackupRunPage exports (executeBackupRun, backupRunPlan).
// No network, no real credentials. All client calls are in-memory fakes with real-shape payloads.
import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const root = fileURLToPath(new URL('..', import.meta.url));
const temp = fs.mkdtempSync(path.join(root, 'node_modules/.backup-run-agy-'));
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));
const outfile = path.join(temp, 'run.cjs');
const entry = path.join(temp, 'entry.ts');
fs.writeFileSync(entry, [`export * from ${JSON.stringify(path.join(root, 'src/pages/AdminBackupRunPage.tsx'))};`, `export { ApiError } from ${JSON.stringify(path.join(root, 'src/api/client.ts'))};`].join('\n'));
await esbuild.build({ entryPoints: [entry], bundle: true, platform: 'node', format: 'cjs', outfile, loader: { '.css': 'empty' } });
const m = await import(pathToFileURL(outfile).href);

const CSRF = 'agy-csrf';
const PREFIX = 'agyrun';
const scopes = ['hosting.read', 'backups.manage', 'hosting.database_backups'];
const session = { role: 'admin', csrf_token: CSRF, scopes };
const plan = { name: 'basic', version: 1, active: true, cpu_percent: 100, memory_bytes: 268435456, tasks_max: 64, disk_bytes: 134217728, inodes: 8192 };
const CREATED = '2026-12-08T00:00:00Z';
const account = { id: 'host_1', username: 'tenant1', hostname: 'tenant1.example.test', email: 'a@example.test', plan_name: 'basic', plan_version: 1, plan, lifecycle: 'ready', restrictions: [], created_at: CREATED };
const emptyFiles = () => ({ account_id: account.id, username: account.username, data: [], limits: { max_backups: 10, max_archive_bytes: 8388608, max_uncompressed_bytes: 33554432, max_entries: 1000 }, capabilities: { files_only: true, restore_to_private: true, overwrite_restore: false, download: false } });
const emptyBackups = () => ({ data: [], limits: { max_present: 10, max_records: 40, max_archive_bytes: 67108864 }, capabilities: { postgresql: true, mariadb: true, local_only: true, restore_to_new_database: true, overwrite_restore: false, download: false } });
const dbRow = (id, engine, state = 'present') => ({ id, name: id.replace('db_', 'n'), database_name: `tenant1_${id}`, engine, state });
const dbs = (...rows) => ({ lifecycle: 'ready', restrictions: [], data: rows });
const stdDbs = () => dbs(dbRow('db_1', 'mariadb'), dbRow('db_2', 'postgresql'), dbRow('db_old', 'mariadb', 'absent'));

let keyN = 0;
const planFor = (o = {}) => m.backupRunPlan(o.account ?? account, o.db ?? stdDbs(), o.files ?? emptyFiles(), o.backups ?? emptyBackups(), o.prefix ?? PREFIX, () => `key-${++keyN}`);
const hex = (n, width = 24) => n.toString(16).padStart(width, '0');

// A stateful in-memory fake of the backend surface used by executeBackupRun.
function fakeServer(opts = {}) {
  const events = [];
  const files = [];
  const dbBackups = [];
  const jobs = new Map();
  let fileSeq = 0, dbSeq = 0, jobSeq = 0;
  const calls = { session: 0, account: 0, createFile: 0, createDb: 0, getJob: 0, listDb: 0, listFiles: 0, signals: [] };
  const client = {
    getSession: async () => { calls.session++; return session; },
    getAccount: async () => { calls.account++; return account; },
    createAdminFileBackup: async (csrf, id, body, key, sig) => {
      calls.createFile++; calls.signals.push(sig); events.push(`file:create:${body.area}`);
      assert.equal(csrf, CSRF); assert.equal(id, account.id); assert.equal(body.confirmation, account.username);
      if (opts.fileCreate) return opts.fileCreate({ body, files, sig, calls });
      const n = ++fileSeq;
      const backup = { id: `fbk_${hex(n)}`, account_id: account.id, username: account.username, area: body.area, label: body.label, status: 'ready', size_bytes: 1000 + n, entries: 3, uncompressed_bytes: 2048, sha256: hex(n, 64), created_at: CREATED };
      files.push(backup);
      return { operation_id: `fbop_${hex(n)}`, action: 'create', status: 'ready', backup, restored_path: '' };
    },
    getAdminFileBackups: async () => {
      calls.listFiles++; events.push('file:readback');
      return opts.fileList ? opts.fileList(files) : { ...emptyFiles(), data: files.map(f => ({ ...f })) };
    },
    createDatabaseBackup: async (csrf, id, body) => {
      calls.createDb++; events.push(`db:create:${body.database_id}`);
      assert.equal(csrf, CSRF); assert.equal(id, account.id);
      if (opts.dbCreate) return opts.dbCreate({ body, calls });
      const n = ++dbSeq, jobId = `job_${++jobSeq}`;
      const src = stdDbs().data.find(d => d.id === body.database_id);
      const rec = { id: `bkp_${hex(n)}`, source_database_id: src.id, engine: src.engine, source_database_name: src.database_name, label: body.label, status: 'queued', size_bytes: 0, sha256: '', created_at: CREATED };
      dbBackups.push(rec);
      jobs.set(jobId, { rec, polls: 0 });
      return { status: 'accepted', job_id: jobId, account_id: account.id };
    },
    getJob: async jobId => {
      calls.getJob++;
      const j = jobs.get(jobId);
      j.polls++;
      const status = opts.job ? opts.job(j.polls) : (j.polls === 1 ? 'queued' : j.polls === 2 ? 'running' : 'succeeded');
      events.push(`job:${jobId}:${status}`);
      if (status === 'succeeded' && !opts.keepQueued) Object.assign(j.rec, { status: 'ready', size_bytes: 4096 + dbSeq, sha256: hex(dbSeq, 64) });
      if (status === 'failed') j.rec.status = 'failed';
      return { id: jobId, account_id: account.id, operation: 'database_backup', status, attempts: 1, error: status === 'failed' ? 'dump failed' : '', created_at: CREATED };
    },
    listDatabaseBackups: async () => {
      calls.listDb++; events.push('db:readback');
      return opts.dbList ? opts.dbList(dbBackups) : { ...emptyBackups(), data: dbBackups.map(b => ({ ...b })) };
    },
  };
  return { client, events, calls, files, dbBackups };
}

const run = (client, steps, o = {}) => {
  const ctrl = o.controller ?? new AbortController();
  const snapshots = [];
  const done = new Set();
  const update = rows => {
    snapshots.push(rows);
    rows.forEach(r => { if (r.status === 'completed' && !done.has(r.label)) { done.add(r.label); o.onCompleted?.(r); } });
    o.onUpdate?.(rows, ctrl);
  };
  return m.executeBackupRun(client, CSRF, account, steps, ctrl.signal, update, o.pause ?? (async () => {})).then(rows => ({ rows, snapshots, ctrl }));
};

test('happy path: 3 file areas + MariaDB + PostgreSQL complete only after receipt/job/readback evidence', async () => {
  const srv = fakeServer();
  const steps = planFor();
  assert.deepEqual(steps.map(s => s.kind), ['file', 'file', 'file', 'database', 'database']);
  assert.deepEqual(steps.slice(0, 3).map(s => s.target), ['public_html', 'app', 'private']);
  assert.deepEqual(steps.slice(3).map(s => s.engine), ['mariadb', 'postgresql']);
  assert.ok(!steps.some(s => s.target === 'db_old'), 'absent database must not be backed up');

  const completionEvents = [];
  const { rows, snapshots } = await run(srv.client, steps, { onCompleted: r => { completionEvents.push(r.label); srv.events.push(`completed:${r.label}`); } });
  assert.deepEqual(rows.map(r => r.status), Array(5).fill('completed'));
  assert.equal(srv.calls.createFile, 3); assert.equal(srv.calls.createDb, 2);
  assert.equal(srv.calls.getJob, 6, 'each DB job polled queued -> running -> succeeded');

  const ev = srv.events, at = s => ev.indexOf(s);
  for (const area of ['public_html', 'app', 'private']) {
    const label = `${PREFIX}_${area}`;
    assert.ok(at(`file:create:${area}`) < at('completed:' + label), area);
    // a readback must sit between the receipt and the completion of this row
    const between = ev.slice(at(`file:create:${area}`), at('completed:' + label));
    assert.ok(between.includes('file:readback'), `${area} needs readback before completed`);
  }
  for (const [i, jobId] of [[1, 'job_1'], [2, 'job_2']]) {
    const label = `${PREFIX}_d${i}`, done = at('completed:' + label);
    const succeeded = at(`job:${jobId}:succeeded`);
    assert.ok(succeeded > -1 && succeeded < done, `${label}: terminal job precedes completed`);
    const rb = ev.indexOf('db:readback', succeeded);
    assert.ok(rb > succeeded && rb < done, `${label}: readback after terminal job precedes completed`);
    assert.ok(!ev.slice(0, succeeded).includes('completed:' + label));
  }
  // No snapshot ever shows a DB row completed while its job id was absent.
  for (const snap of snapshots) for (const r of snap.filter(r => r.kind === 'database' && r.status === 'completed')) assert.ok(r.jobId && r.backupId && r.sha256);
  // Evidence carried into rows matches what the server returned.
  assert.deepEqual(rows.slice(0, 3).map(r => r.backupId), srv.files.map(f => f.id));
  assert.deepEqual(rows.slice(0, 3).map(r => r.sha256), srv.files.map(f => f.sha256));
  assert.deepEqual(rows.slice(3).map(r => r.backupId), srv.dbBackups.map(b => b.id));
  assert.deepEqual(rows.slice(3).map(r => r.sizeBytes), srv.dbBackups.map(b => b.size_bytes));
  assert.deepEqual(rows.slice(3).map(r => r.jobId), ['job_1', 'job_2']);
  // Rows are strictly sequential: step N+1 is never running before step N completed.
  for (const snap of snapshots) { const firstOpen = snap.findIndex(r => r.status !== 'completed'); if (firstOpen >= 0) assert.ok(snap.slice(firstOpen + 1).every(r => r.status === 'pending')); }
  const receipt = m.backupRunReceipt(account, rows, 's', 'f');
  assert.equal(receipt.rows.length, 5); assert.equal(receipt.restorable_full_backup_manifest, false);
  assert.ok(!JSON.stringify(receipt).includes('key-'));
});

test('DB row never completes when job is terminal but readback is not a matching ready record', async () => {
  const mk = base => ({ ...emptyBackups(), data: base });
  const cases = {
    'record still queued': { keepQueued: true },
    'record has wrong engine': { dbList: l => mk(l.map(b => ({ ...b, engine: b.engine === 'mariadb' ? 'postgresql' : 'mariadb' }))) },
    'record has wrong source id': { dbList: l => mk(l.map(b => ({ ...b, source_database_id: 'db_other' }))) },
    'record has wrong source name': { dbList: l => mk(l.map(b => ({ ...b, source_database_name: 'other_name' }))) },
    'record has wrong label': { dbList: l => mk(l.map(b => ({ ...b, label: 'zzz_other' }))) },
    'readback is empty': { dbList: () => mk([]) },
    'readback fails shape validation (ready without sha)': { dbList: l => mk(l.map(b => ({ ...b, status: 'ready', sha256: '', size_bytes: 0 }))) },
  };
  for (const [name, o] of Object.entries(cases)) {
    const srv = fakeServer(o);
    const { rows } = await run(srv.client, planFor().slice(3), {});
    assert.equal(rows[0].status, 'uncertain', name);
    assert.equal(rows[1].status, 'pending', name);
    assert.equal(rows[0].backupId, undefined, name);
    assert.equal(srv.calls.createDb, 1, `${name}: no retry or next mutation`);
  }
});

test('DB job failed is a definitive failure; never-terminal job is uncertain after bounded polling; neither reads back', async () => {
  const failed = fakeServer({ job: n => (n === 1 ? 'running' : 'failed') });
  const r1 = await run(failed.client, planFor().slice(3));
  assert.equal(r1.rows[0].status, 'failed'); assert.equal(r1.rows[1].status, 'pending');
  assert.equal(failed.calls.listDb, 0); assert.equal(failed.calls.createDb, 1);

  const stuck = fakeServer({ job: () => 'running' });
  const r2 = await run(stuck.client, planFor().slice(3));
  assert.equal(r2.rows[0].status, 'uncertain'); assert.equal(r2.rows[1].status, 'pending');
  assert.equal(stuck.calls.getJob, 60, 'poll limit is bounded'); assert.equal(stuck.calls.listDb, 0);
  assert.equal(r2.rows[0].jobId, 'job_1', 'job id retained so the operator can inspect it');
});

test('file row never completes unless receipt matches request and readback contains an identical ready record', async () => {
  const cases = {
    'readback missing the backup': { fileList: () => emptyFiles() },
    'readback sha differs': { fileList: l => ({ ...emptyFiles(), data: l.map(f => ({ ...f, sha256: 'f'.repeat(64) })) }) },
    'readback size differs': { fileList: l => ({ ...emptyFiles(), data: l.map(f => ({ ...f, size_bytes: f.size_bytes + 1 })) }) },
    'readback still uncertain': { fileList: l => ({ ...emptyFiles(), data: l.map(f => ({ ...f, status: 'uncertain' })) }) },
    'readback for another account': { fileList: l => ({ ...emptyFiles(), account_id: 'host_other', data: l }) },
    'receipt area differs from request': { fileCreate: ({ body, files }) => { const b = { id: 'fbk_' + 'a'.repeat(24), account_id: account.id, username: account.username, area: body.area === 'app' ? 'private' : 'app', label: body.label, status: 'ready', size_bytes: 10, entries: 1, uncompressed_bytes: 10, sha256: 'b'.repeat(64), created_at: CREATED }; files.push(b); return { operation_id: 'fbop_' + 'c'.repeat(24), action: 'create', status: 'ready', backup: b, restored_path: '' }; } },
    'receipt label differs from request': { fileCreate: ({ body, files }) => { const b = { id: 'fbk_' + 'a'.repeat(24), account_id: account.id, username: account.username, area: body.area, label: 'other_label', status: 'ready', size_bytes: 10, entries: 1, uncompressed_bytes: 10, sha256: 'b'.repeat(64), created_at: CREATED }; files.push(b); return { operation_id: 'fbop_' + 'c'.repeat(24), action: 'create', status: 'ready', backup: b, restored_path: '' }; } },
  };
  for (const [name, o] of Object.entries(cases)) {
    const srv = fakeServer(o);
    const { rows, snapshots } = await run(srv.client, planFor());
    assert.equal(rows[0].status, 'uncertain', name);
    assert.ok(rows.slice(1).every(r => r.status === 'pending'), name);
    assert.ok(!snapshots.some(s => s.some(r => r.status === 'completed')), `${name}: never emitted completed`);
    assert.equal(srv.calls.createFile, 1, name); assert.equal(srv.calls.createDb, 0, name);
  }
});

test('definite 4xx rejection before a file create resolves is failed; 408/429/5xx/non-ApiError are uncertain; none continue', async () => {
  const cases = [[400, 'failed'], [403, 'failed'], [409, 'failed'], [408, 'uncertain'], [429, 'uncertain'], [500, 'uncertain'], [503, 'uncertain']];
  for (const [status, expected] of cases) {
    const srv = fakeServer({ fileCreate: () => { throw new m.ApiError(status, 'code', 'msg', 'req'); } });
    const { rows } = await run(srv.client, planFor());
    assert.equal(rows[0].status, expected, String(status));
    assert.equal(srv.calls.createFile, 1, String(status));
    assert.ok(rows.slice(1).every(r => r.status === 'pending'), String(status));
  }
  // a plain Error carrying a status field is not a trustworthy HTTP verdict
  const plain = fakeServer({ fileCreate: () => { throw Object.assign(Error('x'), { status: 400 }); } });
  assert.equal((await run(plain.client, planFor())).rows[0].status, 'uncertain');
});
// ---- Stop / abort guards -------------------------------------------------------------------------------

const never = () => new Promise(() => {});

test('abort while a file mutation is in flight: row uncertain, request signal aborted, nothing further sent', async () => {
  const srv = fakeServer({ fileCreate: ({ sig }) => { queueMicrotask(() => ctrl.abort()); return never(); } });
  const ctrl = new AbortController();
  const { rows } = await run(srv.client, planFor(), { controller: ctrl });
  assert.equal(rows[0].status, 'uncertain');
  assert.ok(rows.slice(1).every(r => r.status === 'pending'));
  assert.equal(srv.calls.signals[0].aborted, true, 'pending file request is cancelled via its signal');
  assert.equal(srv.calls.createFile, 1); assert.equal(srv.calls.listFiles, 0); assert.equal(srv.calls.createDb, 0);
});

test('abort between steps: completed rows survive, no later session/account read or mutation occurs', async () => {
  const srv = fakeServer();
  const ctrl = new AbortController();
  const { rows } = await run(srv.client, planFor(), { controller: ctrl, onCompleted: r => { if (r.target === 'public_html') ctrl.abort(); } });
  assert.deepEqual(rows.map(r => r.status), ['completed', 'pending', 'pending', 'pending', 'pending']);
  assert.equal(srv.calls.session, 1); assert.equal(srv.calls.account, 1);
  assert.equal(srv.calls.createFile, 1); assert.equal(srv.calls.createDb, 0);
  await new Promise(r => setTimeout(r, 20));
  assert.equal(srv.calls.createFile, 1, 'no late mutation after stop');
});

test('already-aborted signal performs zero client calls', async () => {
  const srv = fakeServer();
  const ctrl = new AbortController(); ctrl.abort();
  const { rows } = await run(srv.client, planFor(), { controller: ctrl });
  assert.ok(rows.every(r => r.status === 'pending'));
  assert.deepEqual(srv.calls.session + srv.calls.account + srv.calls.createFile + srv.calls.createDb, 0);
});

test('abort before the mutation is sent (during account re-read): no mutation, row is not completed/uncertain', async () => {
  const srv = fakeServer();
  const ctrl = new AbortController();
  const orig = srv.client.getAccount;
  srv.client.getAccount = async (...a) => { const r = await orig(...a); ctrl.abort(); return r; };
  const { rows } = await run(srv.client, planFor(), { controller: ctrl });
  assert.equal(srv.calls.createFile, 0); assert.equal(srv.calls.createDb, 0);
  assert.ok(rows.every(r => r.status !== 'completed' && r.status !== 'uncertain'), 'nothing was sent, so nothing may be uncertain/completed');
  assert.ok(rows.slice(1).every(r => r.status === 'pending'));
});

test('abort during DB job polling: no further job reads, no readback, no later mutation, never completed', async () => {
  const srv = fakeServer();
  const ctrl = new AbortController();
  const { rows } = await run(srv.client, planFor(), { controller: ctrl, pause: async () => { ctrl.abort(); } });
  assert.deepEqual(rows.map(r => r.status), ['completed', 'completed', 'completed', 'uncertain', 'pending']);
  assert.equal(rows[3].jobId, 'job_1', 'accepted job id retained for operator follow-up');
  assert.equal(srv.calls.createDb, 1); assert.equal(srv.calls.getJob, 1); assert.equal(srv.calls.listDb, 0);
  await new Promise(r => setTimeout(r, 20));
  assert.equal(srv.calls.getJob, 1); assert.equal(srv.calls.createDb, 1);
});

test('abort while a non-abortable DB create is pending; late server response triggers no polling or follow-up mutation', async () => {
  let resolveCreate;
  const srv = fakeServer({ dbCreate: () => new Promise(r => { resolveCreate = r; queueMicrotask(() => ctrl.abort()); }) });
  const ctrl = new AbortController();
  const { rows } = await run(srv.client, planFor().slice(3), { controller: ctrl });
  assert.equal(rows[0].status, 'uncertain'); assert.equal(rows[1].status, 'pending');
  resolveCreate({ status: 'accepted', job_id: 'job_late', account_id: account.id });
  await new Promise(r => setTimeout(r, 20));
  assert.equal(srv.calls.getJob, 0); assert.equal(srv.calls.listDb, 0); assert.equal(srv.calls.createDb, 1);
  assert.equal(rows[0].jobId, undefined);
});

// ---- Preflight refusals -------------------------------------------------------------------------------

const fileRec = (i, status = 'ready', label = `old${i}`, area = 'app') => ({ id: `fbk_${hex(i)}`, account_id: account.id, username: account.username, area, label, status, size_bytes: status === 'absent' ? 0 : 100, entries: 1, uncompressed_bytes: 100, sha256: status === 'absent' ? '' : hex(i + 1000, 64), created_at: CREATED });
const dbRec = (i, status = 'ready', label = `old${i}`, srcId = 'db_1') => ({ id: `bkp_${hex(i)}`, source_database_id: srcId, engine: 'mariadb', source_database_name: 'tenant1_db_1', label, status, size_bytes: status === 'ready' ? 100 : 0, sha256: status === 'ready' ? hex(i + 1000, 64) : '', created_at: CREATED });

test('preflight capacity refusal: file limit (10 present incl. 3 new), exact boundary allowed', () => {
  const at = n => ({ ...emptyFiles(), data: Array.from({ length: n }, (_, i) => fileRec(i + 1)) });
  assert.equal(planFor({ files: at(7) }).length, 5, '7 present + 3 = 10 is allowed');
  assert.throws(() => planFor({ files: at(8) }), /capacity/);
  // absent history does not consume present capacity
  const mixed = { ...emptyFiles(), data: [...Array.from({ length: 7 }, (_, i) => fileRec(i + 1)), ...Array.from({ length: 3 }, (_, i) => fileRec(i + 50, 'absent'))] };
  assert.equal(planFor({ files: mixed }).length, 5);
  // uncertain records still count as present
  const unc = { ...emptyFiles(), data: Array.from({ length: 8 }, (_, i) => fileRec(i + 1, 'uncertain')) };
  assert.throws(() => planFor({ files: unc }), /capacity/);
});

test('preflight capacity refusal: DB backup present limit, record history limit, DB count and duplicate ids', () => {
  const two = stdDbs(); // 2 present DBs
  const bk = (n, absent = 0) => ({ ...emptyBackups(), data: [...Array.from({ length: n }, (_, i) => dbRec(i + 1)), ...Array.from({ length: absent }, (_, i) => dbRec(i + 100, 'absent', `gone${i}`))] });
  assert.equal(planFor({ db: two, backups: bk(8) }).length, 5, '8 present + 2 = 10 allowed');
  assert.throws(() => planFor({ db: two, backups: bk(9) }), /capacity/);
  // history: 38 absent + 2 new = 40 allowed; 39 absent + 2 = 41 refused
  assert.equal(planFor({ db: two, backups: bk(0, 38) }).length, 5);
  assert.throws(() => planFor({ db: two, backups: bk(0, 39) }), /capacity/);
  // more than 20 present databases
  const many = dbs(...Array.from({ length: 21 }, (_, i) => dbRow(`db_${i + 1}`, i % 2 ? 'postgresql' : 'mariadb')));
  assert.throws(() => planFor({ db: many }), /capacity/);
  // duplicate database ids are refused, not silently deduplicated
  assert.throws(() => planFor({ db: dbs(dbRow('db_1', 'mariadb'), dbRow('db_1', 'postgresql')) }), /capacity/);
  // no present DB: only 3 file steps
  assert.equal(planFor({ db: dbs(dbRow('db_old', 'mariadb', 'absent')) }).length, 3);
});

test('preflight label collision refusal: file and DB labels, including absent/failed history', () => {
  for (const area of ['public_html', 'app', 'private']) {
    const f = { ...emptyFiles(), data: [fileRec(1, 'ready', `${PREFIX}_${area}`, area)] };
    assert.throws(() => planFor({ files: f }), /collision/, `ready ${area}`);
    const gone = { ...emptyFiles(), data: [fileRec(2, 'absent', `${PREFIX}_${area}`, area)] };
    assert.throws(() => planFor({ files: gone }), /collision/, `absent ${area} history still blocks label reuse`);
  }
  for (const [status, d] of [['ready', 1], ['failed', 2], ['absent', 1]]) {
    const b = { ...emptyBackups(), data: [dbRec(1, status, `${PREFIX}_d${d}`)] };
    assert.throws(() => planFor({ backups: b }), /collision/, `${status} d${d}`);
  }
  // a DB label colliding does not trip when no such DB step exists (d3 with only two present DBs)
  assert.equal(planFor({ backups: { ...emptyBackups(), data: [dbRec(1, 'ready', `${PREFIX}_d3`)] } }).length, 5);
  // different prefix: no collision
  assert.equal(planFor({ prefix: 'other', files: { ...emptyFiles(), data: [fileRec(1, 'ready', `${PREFIX}_app`)] } }).length, 5);
});

test('preflight refuses unsafe account, DB, prefix and malformed inventory before any step is produced', () => {
  assert.throws(() => planFor({ account: { ...account, lifecycle: 'failed' } }), /preflight/);
  assert.throws(() => planFor({ account: { ...account, restrictions: ['suspended'] } }), /preflight/);
  assert.throws(() => planFor({ db: { ...stdDbs(), lifecycle: 'provisioning' } }), /preflight/);
  assert.throws(() => planFor({ db: { ...stdDbs(), restrictions: ['x'] } }), /preflight/);
  for (const prefix of ['', 'Abc', '1abc', 'has-dash', 'abcdefghijklm', 'a b']) assert.throws(() => planFor({ prefix }), /preflight/, prefix);
  assert.throws(() => planFor({ files: { ...emptyFiles(), account_id: 'host_other' } }), /preflight/);
  assert.throws(() => planFor({ files: { ...emptyFiles(), username: 'someone' } }), /preflight/);
  assert.throws(() => planFor({ backups: { ...emptyBackups(), capabilities: { ...emptyBackups().capabilities, mariadb: false } } }), /preflight/);
  assert.throws(() => planFor({ backups: { ...emptyBackups(), data: [{ ...dbRec(1), sha256: 'zz' }] } }), /preflight/);
});
