import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import {fileURLToPath,pathToFileURL} from 'node:url';
import esbuild from 'esbuild';

const temp=fs.mkdtempSync(fileURLToPath(new URL('../node_modules/.panel-password-',import.meta.url)));
const output=path.join(temp,'test.cjs');
await esbuild.build({stdin:{contents:`export * from './src/utils/panelPassword';export {api,ApiError} from './src/api/client';export {panelPasswordRetryNeeded} from './src/components/PanelPasswordSection';`,resolveDir:fileURLToPath(new URL('..',import.meta.url))},bundle:true,platform:'node',format:'cjs',outfile:output});
const m=await import(pathToFileURL(output).href);
test.after(()=>fs.rmSync(temp,{recursive:true,force:true}));
const metadata={enabled:true,revision:1,updated_at:'2026-12-05T00:00:00Z',capabilities:{user_password_login:true,admin_password_login:false,mfa:false,self_service_recovery:false}};
const session={role:'user',csrf_token:'a'.repeat(64),scopes:['hosting.read','hosting.files.read','hosting.files.write'],hosting:{id:'host_a',username:'tenant',plan:{name:'basic'}}};

test('password policy keeps original bytes, supports recovery lifecycle and rejects capability/secret drift',()=>{
  assert.equal(m.validPanelPassword('Safe-Password!12345'),true);
  for(const p of ['short',' Safe-Password!12345','Safe-Password!12345 ','Safe-Password!12345\n','Mật-khẩu-long12345'])assert.equal(m.validPanelPassword(p),false);
  for(const lifecycle of ['ready','failed','provisioning'])assert.equal(m.panelPasswordMutable({lifecycle}),true);
  for(const lifecycle of ['deleted','deleting'])assert.equal(m.panelPasswordMutable({lifecycle}),false);
  assert.equal(m.validPanelPasswordMetadata(metadata),true);
  assert.equal(m.validPanelPasswordMetadata({...metadata,enabled:false,revision:0,updated_at:null}),true);
  for(const item of [{...metadata,password:'leak'},{...metadata,revision:0},{...metadata,capabilities:{...metadata.capabilities,mfa:true}},{...metadata,updated_at:'invalid'}])assert.equal(m.validPanelPasswordMetadata(item),false);
});
test('password session acknowledges user-only browser scope and csrf envelope',()=>{
  assert.equal(m.validPasswordSession(session),true);
  assert.equal(m.validPasswordSession({...session,scopes:[...session.scopes,'hosting.runtime']}),true);
  assert.equal(m.validPasswordSession({...session,scopes:[...session.scopes,'hosting.runtime','hosting.delete']}),false);
  assert.equal(m.validPasswordSession({...session,scopes:[...session.scopes,'hosting.runtime','hosting.runtime']}),false);
  for(const item of [null,{}, {...session,role:'admin'},{...session,scopes:['*']},{...session,csrf_token:'bad'},{...session,hosting:null}])assert.equal(m.validPasswordSession(item),false);
});
test('API uses sensitive synchronous calls, revisions and stable admin retry keys without trimming passwords',async()=>{
  const original=globalThis.fetch,calls=[];
  globalThis.fetch=async(url,options)=>{calls.push({url,options});return new Response(JSON.stringify(url.endsWith('password-login')?session:metadata),{status:200})};
  try{
    await m.api.loginPassword('tenant','Safe-Password!12345');
    const input={expected_revision:0,password:'Safe-Password!12345'};
    await m.api.setPanelPassword('csrf','host/a',input,'stable-key','POST');
    await m.api.setPanelPassword('csrf','host/a',input,'stable-key','POST');
    assert.equal(calls[0].url,'/api/v1/browser/password-login');
    assert.deepEqual(JSON.parse(calls[0].options.body),{username:'tenant',password:'Safe-Password!12345'});
    assert.equal(calls[1].url,'/api/v1/hosting-accounts/host%2Fa/panel-password');
    assert.equal(calls[1].options.headers['Idempotency-Key'],calls[2].options.headers['Idempotency-Key']);
    assert.equal(calls[1].options.headers['X-CSRF-Token'],'csrf');
    assert.equal(calls[0].options.credentials,'same-origin');
    globalThis.fetch=async()=>new Response(null,{status:204});
    await m.api.changePanelPassword('csrf','old','new');
    globalThis.fetch=async()=>new Response(JSON.stringify({error:'Safe-Password!12345'}),{status:401});
    await assert.rejects(m.api.loginPassword('tenant','Safe-Password!12345'),e=>e.status===401&&!e.message.includes('Safe-Password'));
    globalThis.fetch=async()=>new Response(JSON.stringify({}),{status:200});
    await assert.rejects(m.api.loginPassword('tenant','Safe-Password!12345'),e=>e.code==='invalid_response');
  }finally{globalThis.fetch=original}
});
