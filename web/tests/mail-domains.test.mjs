import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const temp=fs.mkdtempSync(fileURLToPath(new URL('../node_modules/.mail-domains-',import.meta.url)));
const output=path.join(temp,'mail.cjs');
await esbuild.build({stdin:{contents:`import React from 'react';import{renderToStaticMarkup}from'react-dom/server';
import{MailDomainList,MailDomainsSection}from'./src/components/MailDomainsSection';
export * from './src/components/MailDomainsSection';export{api,ApiError,validMailDomain}from'./src/api/client';
export const list=props=>renderToStaticMarkup(React.createElement(MailDomainList,props));
export const section=props=>renderToStaticMarkup(React.createElement(MailDomainsSection,props));`,resolveDir:fileURLToPath(new URL('..',import.meta.url))},bundle:true,platform:'node',format:'cjs',outfile:output});
const m=await import(pathToFileURL(output).href);
test.after(()=>fs.rmSync(temp,{recursive:true,force:true}));
const now=Date.parse('2026-12-04T00:00:00Z');
const domain={id:'maildom_a',domain_id:'dom_a',hostname:'shop.example.test',state:'pending',revision:1,ownership_verified:false,domain_present:true,challenge_valid:true,
 challenge:{name:'_hosting-native-mail.shop.example.test',value:'hosting-native-mail='+'a'.repeat(64),expires_at:new Date(now+86400000).toISOString()},verified_at:null,verification_expires_at:null,created_at:new Date(now).toISOString()};
const response={data:[domain],limits:{max_domains:20,max_records:40,challenge_hours:24,proof_days:7},capabilities:{domain_ownership_verification:true,mailboxes:false,delivery:false,sending:false}};
const account={id:'host/a',lifecycle:'ready',restrictions:[]};
const scopes=['hosting.read','hosting.mail_domains'];
const revoked={...domain,state:'revoked',revision:2,challenge:null,challenge_valid:false};

test('mail domain permissions distinguish proof verification and recovery from user read-only access',()=>{
 assert.deepEqual(m.mailDomainPolicy(account,scopes,true,false),{verify:true,maintain:true});
 for(const a of [{...account,lifecycle:'failed'},{...account,restrictions:['billing_suspended']}])assert.deepEqual(m.mailDomainPolicy(a,scopes,true,false),{verify:false,maintain:true});
 for(const state of ['deleting','deleted','provisioning'])assert.deepEqual(m.mailDomainPolicy({...account,lifecycle:state},scopes,true,false),{verify:false,maintain:false});
 for(const [s,admin,busy]of [[scopes,false,false],[['hosting.read'],true,false],[scopes,true,true]])assert.deepEqual(m.mailDomainPolicy(account,s,admin,busy),{verify:false,maintain:false});
});
test('owned-domain selection excludes absent or already registered names and honors both capacity limits',()=>{
 const websites=[{id:'dom_a',hostname:domain.hostname,state:'present'},{id:'dom_b',hostname:'new.example.test',state:'present'},{id:'dom_c',hostname:'absent.example.test',state:'absent'}];
 assert.deepEqual(m.availableMailWebsiteDomains(websites,[revoked]),[websites[1]]);
 assert.equal(m.canCreateMailDomain(account,scopes,true,false,response),true);
 for(const records of [Array.from({length:20},()=>domain),Array.from({length:40},()=>revoked)])assert.equal(m.canCreateMailDomain(account,scopes,true,false,{...response,data:records}),false);
});
test('proof status needs server approval plus an unexpired proof; a TXT challenge never means delivery',()=>{
 assert.equal(m.mailChallengeUsable(domain,now),true);
 for(const d of [revoked,{...domain,domain_present:false},{...domain,challenge_valid:false},{...domain,challenge:{...domain.challenge,expires_at:new Date(now).toISOString()}}])assert.equal(m.mailChallengeUsable(d,now),false);
 const verified={...domain,state:'verified',ownership_verified:true,verified_at:new Date(now).toISOString(),verification_expires_at:new Date(now+604800000).toISOString()};
 assert.equal(m.mailProofStatus(verified,now).tone,'pos');
 for(const d of [domain,revoked,{...verified,ownership_verified:false},{...verified,domain_present:false},{...verified,verification_expires_at:new Date(now).toISOString()}])assert.notEqual(m.mailProofStatus(d,now).tone,'pos');
 const html=m.list({response,now});
 assert.match(html,/Mục này chỉ xác minh quyền sở hữu tên miền bằng DNS TXT/);
 assert.match(html,/không có email công khai hoặc gửi thư SMTP/);
 assert.match(html,/_hosting-native-mail.shop.example.test/);
 assert.doesNotMatch(html,/<button|<input|<select/);
});
test('revoked record can be rechallenged without duplicate creation and stays disabled at active capacity',()=>{
 const props={response:{...response,data:[revoked]},now,onAction(){},maintainDisabled:false};
 const html=m.list(props);
 assert.match(html,/Tạo lại challenge/);assert.doesNotMatch(html,/aria-label="Kiểm tra DNS TXT|aria-label="Thu hồi xác minh/);
 assert.doesNotMatch(html,/<button[^>]*disabled/);
 const full=m.list({...props,response:{...response,data:[revoked,...Array.from({length:20},(_,i)=>({...domain,id:'active'+i,hostname:'active'+i+'.test'}))]}});
 assert.match(full,/<button[^>]*disabled=""[^>]*aria-label="Đổi challenge shop.example.test"/);
 assert.equal(m.mailDomainConfirmed(domain.hostname,domain),true);
 for(const typed of [domain.hostname+' ',domain.hostname.toUpperCase(),'other.test'])assert.equal(m.mailDomainConfirmed(typed,domain),false);
});
test('response validation rejects inconsistent proof and unsupported mail capabilities',async()=>{
 assert.equal(m.validMailDomain(domain),true);assert.equal(m.validMailDomain(revoked),true);
 for(const d of [{...domain,ownership_verified:true},{...domain,revision:0},{...domain,challenge:null},{...domain,challenge:{...domain.challenge,value:'invalid'}},{...revoked,challenge_valid:true},{...domain,verified_at:new Date(now).toISOString()}])assert.equal(m.validMailDomain(d),false);
 const original=globalThis.fetch;
 try{
  for(const body of [{...response,capabilities:{...response.capabilities,mailboxes:true}},{...response,data:[{...domain,revision:0}]}]){
   globalThis.fetch=async()=>new Response(JSON.stringify(body),{status:200});
   await assert.rejects(m.api.listMailDomains(account.id),error=>error.code==='invalid_response');
  }
 }finally{globalThis.fetch=original;}
});
test('synchronous mutation requests keep revision, CSRF and idempotency keys and reject job acknowledgements',async()=>{
 const original=globalThis.fetch,calls=[];
 const methods=[()=>m.api.createMailDomain('csrf',account.id,domain.hostname,'stable-key'),()=>m.api.rotateMailDomainChallenge('csrf',account.id,domain.id,1,'stable-key'),()=>m.api.verifyMailDomain('csrf',account.id,domain.id,1,'stable-key'),()=>m.api.revokeMailDomain('csrf',account.id,domain.id,1,'stable-key')];
 try{
  globalThis.fetch=async(url,options)=>{calls.push({url,options});return new Response(JSON.stringify({mail_domain:domain}),{status:calls.length===1?201:200});};
  for(const call of methods)await call();
  assert.deepEqual(calls.map(c=>c.options.method),['POST','POST','POST','DELETE']);
  for(const [i,{url,options}]of calls.entries()){
   assert.ok(url.startsWith('/api/v1/hosting-accounts/host%2Fa/mail-domains'));
   assert.equal(options.credentials,'same-origin');assert.equal(options.headers['X-CSRF-Token'],'csrf');assert.equal(options.headers['Idempotency-Key'],'stable-key');
   assert.deepEqual(JSON.parse(options.body),i===0?{hostname:domain.hostname}:{expected_revision:1});
  }
  globalThis.fetch=async()=>new Response(JSON.stringify({job_id:'wrong',status:'accepted'}),{status:202});
  for(const call of methods)await assert.rejects(call(),error=>error.code==='invalid_response');
 }finally{globalThis.fetch=original;}
});
test('unknown outcomes preserve retries, while definitive DNS failure asks for fresh state',()=>{
 assert.equal(m.mailDomainRetryNeeded(new Error('network')),true);
 for(const [status,code,expected]of [[503,'dns_unavailable',false],[409,'dns_not_verified',false],[409,'revision_conflict',false],[500,'internal_error',true],[201,'invalid_response',true],[429,'rate_limited',true]])assert.equal(m.mailDomainRetryNeeded(new m.ApiError(status,code,'error','req')),expected);
});

test('mail-domain mutations preserve optional apply jobs without changing endpoint capability validation', async () => {
 const original=globalThis.fetch;
 try {
  globalThis.fetch=async()=>new Response(JSON.stringify({mail_domain:domain,job_id:'proof-apply'}),{status:200});
  for(const call of [()=>m.api.rotateMailDomainChallenge('csrf',account.id,domain.id,1,'key'),()=>m.api.verifyMailDomain('csrf',account.id,domain.id,1,'key'),()=>m.api.revokeMailDomain('csrf',account.id,domain.id,1,'key')]) assert.equal((await call()).job_id,'proof-apply');
  for(const job_id of ['',null,123]) {
   globalThis.fetch=async()=>new Response(JSON.stringify({mail_domain:domain,job_id}),{status:200});
   await assert.rejects(m.api.verifyMailDomain('csrf',account.id,domain.id,1,'key'),error=>error.code==='invalid_response');
  }
 } finally { globalThis.fetch=original; }
});
