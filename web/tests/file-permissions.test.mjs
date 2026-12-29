import test from 'node:test';
import assert from 'node:assert/strict';
import esbuild from 'esbuild';
import {fileURLToPath} from 'node:url';
const build=await esbuild.build({stdin:{contents:`export {api,ApiError} from './src/api/client';export * from './src/utils/filePermissions';`,resolveDir:fileURLToPath(new URL('..',import.meta.url))},bundle:true,platform:'node',format:'esm',write:false});
const {api,validPermissionMode,togglePermission}=await import('data:text/javascript;base64,'+Buffer.from(build.outputFiles[0].text).toString('base64'));
test('permission matrix maps owner/group/world without decimal conversion and rejects special bits',()=>{
 assert.equal(togglePermission('0644',0o020,true),'0664');
 assert.equal(togglePermission('0755',0o100,false),'0655');
 assert.equal(togglePermission('0000',0o400,true),'0400');
 for(const value of ['4755','1777','644','0788','0x44','-1',''])assert.equal(validPermissionMode(value),false);
 for(const value of ['0000','0777','0640'])assert.equal(validPermissionMode(value),true);
});
test('permission API binds mode/path/version/CSRF and rejects false success or invalid input without automatic retries',async()=>{
 const original=globalThis.fetch;const calls=[];
 const input={area:'public_html',path:'a',mode:'0600',expected_version:'a'.repeat(64)};
 try{
  globalThis.fetch=async(url,options)=>{calls.push({url,options});return new Response(JSON.stringify({status:'permissions_changed',area:'public_html',path:'a',mode:'0600'}),{status:200});};
  await api.changeFilePermissions('csrf','account/id',input);
  assert.equal(calls[0].url,'/api/v1/hosting-accounts/account%2Fid/files/operations');assert.equal(calls[0].options.credentials,'same-origin');assert.equal(calls[0].options.headers['X-CSRF-Token'],'csrf');assert.deepEqual(JSON.parse(calls[0].options.body),{...input,operation:'chmod'});
  await assert.rejects(async()=>api.changeFilePermissions('csrf','account',{...input,mode:'4755'}));
  await assert.rejects(async()=>api.changeFilePermissions('csrf','account',{...input,expected_version:''}));assert.equal(calls.length,1);
  globalThis.fetch=async()=>new Response(JSON.stringify({status:'permissions_changed',area:'public_html',path:'a',mode:'0777'}),{status:200});
  await assert.rejects(api.changeFilePermissions('csrf','account',input));
  let attempts=0;globalThis.fetch=async()=>{attempts++;throw new TypeError('lost response');};
  await assert.rejects(api.changeFilePermissions('csrf','account',input));assert.equal(attempts,1);
 }finally{globalThis.fetch=original;}
});
