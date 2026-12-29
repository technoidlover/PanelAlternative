import assert from 'node:assert/strict';
import test from 'node:test';
import esbuild from 'esbuild';
import {fileURLToPath} from 'node:url';
const root=fileURLToPath(new URL('..',import.meta.url));
const built=await esbuild.build({stdin:{contents:"export * from './src/utils/adminProcess';export {api} from './src/api/client';",resolveDir:root},bundle:true,platform:'node',format:'esm',write:false});
const m=await import('data:text/javascript;base64,'+Buffer.from(built.outputFiles[0].text).toString('base64'));
const input={pid:9876,start_time_ticks:4567,boot_id:'01234567-89ab-cdef-0123-456789abcdef',signal:'TERM',confirmation:'9876'};
const reply={...input,operation_id:'prc_'+'a'.repeat(32),uid:65000,username:'proctenant',account_id:'host_'+'b'.repeat(24),status:'accepted'};
test('process acknowledgement binds complete PID identity and does not confuse acceptance with delivery',()=>{
 assert.ok(m.validAdminProcessResult(reply,input));assert.equal(reply.status,'accepted');
 for(const patch of [{pid:1},{boot_id:'11111111-1111-1111-1111-111111111111'},{start_time_ticks:4568},{signal:'KILL'},{uid:0},{status:'succeeded'},{operation_id:'prc_wrong'}])assert.equal(m.validAdminProcessResult({...reply,...patch},input),false);
});
test('manual process readback reuses exact request/key and preserves accepted versus delivered status',async()=>{
 const prior=globalThis.fetch,calls=[];
 globalThis.fetch=async(path,opts)=>{calls.push({path,headers:opts.headers,body:opts.body});return new Response(JSON.stringify({...reply,status:calls.length===1?'accepted':'signal_delivered'}),{status:calls.length===1?202:200});};
 try{
  assert.equal((await m.api.createAdminProcessAction('csrf',input,'frozen-process-key')).status,'accepted');
  assert.equal((await m.api.createAdminProcessAction('csrf',input,'frozen-process-key')).status,'signal_delivered');
  assert.deepEqual(calls[0],calls[1]);assert.equal(calls[0].headers['X-CSRF-Token'],'csrf');assert.equal(calls[0].headers['Idempotency-Key'],'frozen-process-key');
 }finally{globalThis.fetch=prior;}
});
