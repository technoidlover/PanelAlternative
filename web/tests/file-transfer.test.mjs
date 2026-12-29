import test from 'node:test';
import assert from 'node:assert/strict';
import esbuild from 'esbuild';
import {fileURLToPath} from 'node:url';
const built=await esbuild.build({entryPoints:[fileURLToPath(new URL('../src/api/client.ts',import.meta.url))],bundle:true,platform:'node',format:'esm',write:false});
const {api,ApiError}=await import('data:text/javascript;base64,'+Buffer.from(built.outputFiles[0].text).toString('base64'));
test('file organization sends own escaped account path, metadata guard and CSRF without auto retry',async()=>{
 const original=globalThis.fetch,calls=[];
 try{
  for(const operation of ['rename','copy','move']){
   const input={area:'public_html',path:'a',destination:'b',operation,expected_version:'a'.repeat(64)};
   globalThis.fetch=async(url,options)=>{calls.push({url,options});return new Response(JSON.stringify({area:'public_html',path:'a',destination:'b',status:{rename:'renamed',copy:'copied',move:'moved'}[operation]}),{status:200});};
   await api.organizeFile('csrf','account/id',input);
   const last=calls.at(-1);assert.equal(last.url,'/api/v1/hosting-accounts/account%2Fid/files/operations');assert.equal(last.options.method,'POST');assert.equal(last.options.credentials,'same-origin');assert.equal(last.options.headers['X-CSRF-Token'],'csrf');assert.deepEqual(JSON.parse(last.options.body),input);
  }
  assert.equal(calls.length,3);
  globalThis.fetch=async()=>{calls.push({});throw new TypeError('Connection lost');};
  await assert.rejects(api.organizeFile('csrf','account',{area:'app',path:'one',destination:'two',operation:'copy',expected_version:'a'.repeat(64)}));
  assert.equal(calls.length,4);
 }finally{globalThis.fetch=original;}
});
test('file organization rejects wrong destination in successful-looking responses and missing source versions',async()=>{
 const original=globalThis.fetch;let calls=0;
 const input={area:'app',path:'one',destination:'two',operation:'move',expected_version:'b'.repeat(64)};
 try{
  globalThis.fetch=async()=>{calls++;return new Response(JSON.stringify({area:'app',path:'one',destination:'other',status:'moved'}),{status:200});};
  await assert.rejects(api.organizeFile('csrf','account',input),error=>error instanceof ApiError);
  await assert.rejects(async()=>api.organizeFile('csrf','account',{...input,expected_version:''}));assert.equal(calls,1);
 }finally{globalThis.fetch=original;}
});
