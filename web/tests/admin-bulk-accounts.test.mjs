import assert from 'node:assert/strict';
import test from 'node:test';
import esbuild from 'esbuild';
import {fileURLToPath} from 'node:url';
const result=await esbuild.build({entryPoints:[fileURLToPath(new URL('../src/utils/adminBulkAccounts.ts',import.meta.url))],bundle:true,platform:'node',format:'esm',write:false});
const m=await import('data:text/javascript;base64,'+Buffer.from(result.outputFiles[0].text).toString('base64'));
const p={name:'basic',version:1,active:true,cpu_percent:100,memory_bytes:268435456,tasks_max:64,disk_bytes:134217728,inodes:8192};
const target={...p,name:'business',version:2};
const a={id:'host_fixture',username:'tenant',hostname:'tenant.example.test',email:'owner@example.test',plan_name:p.name,plan_version:1,plan:p,lifecycle:'ready',restrictions:[],created_at:'2026-12-09T00:00:00Z',disk_quota_override_bytes:0,quota_revision:3};
const accepted={job_id:'job_fixture',account_id:a.id,status:'accepted'};
const job={id:accepted.job_id,account_id:a.id,operation:'apply',status:'succeeded',attempts:1,error:'',created_at:a.created_at};
const applied={...a,plan_name:target.name,plan_version:2,plan:target,disk_quota_override_bytes:null,quota_revision:4};
test('batch freezes identity, quota CAS and target version with unique per-account request keys',()=>{
 const rows=m.freezeBulkAccounts([a],target,()=> 'stable-key');a.email='changed@example.test';assert.equal(rows[0].account.email,'owner@example.test');a.email='owner@example.test';
 assert.deepEqual(m.guardedPlanInput(a,target),{plan_name:'business',expected_plan_name:'basic',expected_plan_version:1,expected_quota_revision:3,expected_target_version:2});
 assert.throws(()=>m.freezeBulkAccounts([a,a],target,()=> 'x'));assert.throws(()=>m.freezeBulkAccounts([] ,target,()=> 'x'));
 assert.throws(()=>m.freezeBulkAccounts([{...a,quota_revision:undefined}],target,()=> 'x'));
 assert.equal(m.bulkAllowed(['hosting.read','plans.read']),false);assert.equal(m.bulkAllowed(['*']),true);
});
test('ambiguous POST preserves key; retry replays it and confirms native job plus fresh readback',async()=>{
 const row=m.freezeBulkAccounts([a],target,()=> 'same-request')[0],calls=[];let fail=true,reads=0;
 const client={getAccount:async()=>++reads===1?a:applied,changePlanGuarded:async(_csrf,id,input,key)=>{calls.push({id,input,key});if(fail)throw Error('network lost');return accepted;},getJob:async()=>job};
 const uncertain=await m.executeBulkRow(row,client,'csrf',new AbortController().signal,()=>{});assert.equal(uncertain.phase,'uncertain');assert.equal(uncertain.key,row.key);
 fail=false;const done=await m.executeBulkRow(uncertain,client,'csrf',new AbortController().signal,()=>{});assert.equal(done.phase,'succeeded');assert.deepEqual(calls[0],calls[1]);
});
test('known jobs are only read and stale selected accounts are skipped before mutation',async()=>{
 let posts=0;const row=m.freezeBulkAccounts([a],target,()=> 'key-known')[0];
 const client={getAccount:async()=>applied,changePlanGuarded:async()=>{posts++;return accepted;},getJob:async()=>job};
 const resumed=await m.executeBulkRow({...row,jobId:job.id,phase:'uncertain'},client,'csrf',new AbortController().signal,()=>{});assert.equal(resumed.phase,'succeeded');assert.equal(posts,0);
 const stale=await m.executeBulkRow(row,client,'csrf',new AbortController().signal,()=>{});assert.equal(stale.phase,'skipped');assert.equal(posts,0);
});
test('native failure, forged job owner and unconfirmed quota revision cannot be reported as success',async()=>{
 const row={...m.freezeBulkAccounts([a],target,()=> 'key-result')[0],jobId:job.id,phase:'uncertain'};
 for(const [reply,fresh,phase] of [[{...job,status:'failed'},applied,'failed'],[{...job,account_id:'host_other'},applied,'uncertain'],[job,{...applied,quota_revision:5},'uncertain']]){
  const result=await m.executeBulkRow(row,{getJob:async()=>reply,getAccount:async()=>fresh,changePlanGuarded:async()=>{throw Error('must not post');}},'csrf',new AbortController().signal,()=>{});assert.equal(result.phase,phase);
 }
});
