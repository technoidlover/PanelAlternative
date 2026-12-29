import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';
const root = fileURLToPath(new URL('..', import.meta.url));
const temp = fs.mkdtempSync(path.join(root, 'node_modules/.backup-run-'));
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));
const outfile = path.join(temp, 'run.cjs');
await esbuild.build({ entryPoints: [path.join(root, 'src/pages/AdminBackupRunPage.tsx')], bundle: true, platform: 'node', format: 'cjs', outfile, loader: { '.css': 'empty' } });
const m = await import(pathToFileURL(outfile).href);
const scopes = ['hosting.read', 'backups.manage', 'hosting.database_backups'];
const session = { role: 'admin', csrf_token: 'secret-csrf', scopes };
const plan = { name: 'basic', version: 1, active: true, cpu_percent: 100, memory_bytes: 268435456, tasks_max: 64, disk_bytes: 134217728, inodes: 8192 };
const account = { id: 'host_1', username: 'tenant1', hostname: 'tenant1.example.test', email: 'secret-email', plan_name: 'basic', plan_version: 1, plan, lifecycle: 'ready', restrictions: [], created_at: '2026-12-08T00:00:00Z' };
const files = { account_id: account.id, username: account.username, data: [], limits: { max_backups: 10, max_archive_bytes: 8388608, max_uncompressed_bytes: 33554432, max_entries: 1000 }, capabilities: { files_only: true, restore_to_private: true, overwrite_restore: false, download: false } };
const db = { lifecycle: 'ready', restrictions: [], data: [{ id: 'db_1', name: 'main', database_name: 'tenant1_main', engine: 'mariadb', state: 'present', db_user: 'secret-user' }] };
const backups = { data: [], limits: { max_present: 10, max_records: 40, max_archive_bytes: 67108864 }, capabilities: { postgresql: true, mariadb: true, local_only: true, restore_to_new_database: true, overwrite_restore: false, download: false } };
const steps = () => m.backupRunPlan(account, db, files, backups, 'abcdefghijkl', () => 'secret-key');
const signal = () => new AbortController().signal;
test('session, CSRF and all scopes fail closed before mutations', async () => {
 for (const patch of [{role:'user'}, {hosting:{}}, {csrf_token:'wrong'}, {scopes:scopes.slice(0,2)}]) {
  let writes=0;
  const rows=await m.executeBackupRun({getSession:async()=>({...session,...patch}),createAdminFileBackup:async()=>writes++},'secret-csrf',account,steps(),signal(),()=>{});
  assert.equal(writes,0); assert.equal(rows[0].status,'failed'); assert.equal(rows[1].status,'pending');
 }
});
test('ambiguous file failure stops without retries or later writes', async () => {
 let writes=0;
 const rows=await m.executeBackupRun({getSession:async()=>session,getAccount:async()=>account,createAdminFileBackup:async()=>{writes++;throw Error('network');}},'secret-csrf',account,steps(),signal(),()=>{});
 assert.equal(writes,1); assert.equal(rows[0].status,'uncertain'); assert.ok(rows.slice(1).every(r=>r.status==='pending'));
});
test('wrong job identity or operation never confirms accepted DB request', async () => {
 for (const patch of [{account_id:'host_other'}, {id:'job_other'}, {operation:'apply'}]) {
 let reads=0;
 const client={getSession:async()=>session,getAccount:async()=>account,createDatabaseBackup:async()=>({status:'accepted',job_id:'job_one',account_id:account.id}),getJob:async()=>({id:'job_one',account_id:account.id,operation:'database_backup',status:'succeeded',attempts:1,error:'',created_at:account.created_at,...patch}),listDatabaseBackups:async()=>{reads++;return backups;}};
 const rows=await m.executeBackupRun(client,'secret-csrf',account,steps().slice(3),signal(),()=>{},async()=>{});
 assert.equal(rows[0].status,'uncertain'); assert.equal(reads,0);
 }
});
test('inventory and keys frozen, receipt allowlists fields and omits secrets', () => {
 const frozen=steps(); assert.ok(Object.isFrozen(frozen)); assert.ok(Object.isFrozen(frozen[3]));
 assert.equal(frozen[0].label.length,24); assert.equal(frozen[3].target,'db_1');
 const changed=structuredClone(db); changed.data[0].id='db_other'; assert.equal(frozen[3].target,'db_1');
 assert.throws(()=>m.backupRunPlan(account,db,files,backups,'Bad'));
 const row={kind:'file',target:'app',label:'daily_app',status:'uncertain',csrf:'secret-csrf',key:'secret-key'};
 const json=JSON.stringify(m.backupRunReceipt(account,[row],'start','stop'));
 for(const secret of ['secret-csrf','secret-key','secret-user','secret-email']) assert.ok(!json.includes(secret));
 assert.match(json,/operator_readback_only/); assert.match(json,/"atomic":false/);
});
test('confirmed rows survive later ambiguity; receipt retains observed hash and ID', async () => {
 const inventory = steps(); let writes=0;
 const backup={id:'fbk_'+'a'.repeat(24),account_id:account.id,username:account.username,area:'public_html',label:inventory[0].label,status:'ready',size_bytes:128,entries:1,uncompressed_bytes:128,sha256:'b'.repeat(64),created_at:account.created_at};
 const receipt={operation_id:'fbop_'+'c'.repeat(24),action:'create',status:'ready',backup,restored_path:''};
 const client={getSession:async()=>session,getAccount:async()=>account,createAdminFileBackup:async()=>{if(++writes===1)return receipt;throw Error('network');},getAdminFileBackups:async()=>({...files,data:[backup]})};
 const rows=await m.executeBackupRun(client,'secret-csrf',account,inventory,signal(),()=>{});
 assert.equal(writes,2); assert.equal(rows[0].status,'completed'); assert.equal(rows[1].status,'uncertain'); assert.equal(rows[2].status,'pending');
 const exported=m.backupRunReceipt(account,rows,'start','stop'); assert.equal(exported.rows[0].backupId,backup.id); assert.equal(exported.rows[0].sha256,backup.sha256);
});
test('readback refusal after returned mutation is uncertain', async () => {
 const client={getSession:async()=>session,getAccount:async()=>account,createAdminFileBackup:async()=>({}),getAdminFileBackups:async()=>{throw Error('readback denied');}};
 const rows=await m.executeBackupRun(client,'secret-csrf',account,steps(),signal(),()=>{});
 assert.equal(rows[0].status,'uncertain'); assert.ok(rows.slice(1).every(r=>r.status==='pending'));
});
