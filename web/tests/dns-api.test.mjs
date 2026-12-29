import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';
const temp=fs.mkdtempSync(path.join(os.tmpdir(),'hn-dns-api-')),out=path.join(temp,'api.cjs');
await esbuild.build({stdin:{contents:`export {api} from './src/api/client';`,resolveDir:fileURLToPath(new URL('..',import.meta.url))},bundle:true,platform:'node',format:'cjs',outfile:out});
const {api}=await import(pathToFileURL(out).href);
test.after(()=>fs.rmSync(temp,{recursive:true,force:true}));
const valid=()=>({domain:'example.com',query_type:'A',queried_at:'2026-12-07T00:00:00Z',queries:[{type:'A',rcode:'NOERROR',status:'answer',truncated:false,records:[{name:'example.com.',type:'A',ttl:60,text:'example.com.\t60\tIN\tA\t192.0.2.1'}]}]});
test('DNS lookup sends normalized account-scoped GET with cancellation and rejects foreign responses',async()=>{
 const original=globalThis.fetch,controller=new AbortController();let calls=0;
 try{
  globalThis.fetch=async(url,options)=>{calls++;assert.equal(url,'/api/v1/hosting-accounts/own/dns/lookup?domain=example.com&type=A');assert.equal(options.credentials,'same-origin');assert.equal(options.signal,controller.signal);assert.equal(options.body,undefined);return new Response(JSON.stringify(valid()),{status:200});};
  assert.deepEqual(await api.lookupDNS('own','EXAMPLE.COM.','A',controller.signal),valid());assert.equal(calls,1);
  for(const change of [d=>d.domain='other.com',d=>d.query_type='MX',d=>d.queries=[],d=>d.queries[0].records=null,d=>d.queries[0].records[0].ttl=-1]){
   const data=valid();change(data);{
    globalThis.fetch=async()=>new Response(JSON.stringify(data),{status:200});await assert.rejects(api.lookupDNS('own','example.com','A'),e=>e.code==='invalid_response');
   }
  }
 }finally{globalThis.fetch=original;}
});
test('invalid DNS input never fetches; resolver errors are not changed to empty success or retried',async()=>{
 const original=globalThis.fetch;let calls=0;
 try{
  globalThis.fetch=async()=>{calls++;return new Response(JSON.stringify({code:'dns_unavailable',error:'Resolver unavailable'}),{status:502});};
  for(const domain of ['https://example.com','127.0.0.1','example.com\n','example.com:53'])await assert.rejects(api.lookupDNS('own',domain,'A'));
  await assert.rejects(api.lookupDNS('own','example.com','ANY'));assert.equal(calls,0);
  await assert.rejects(api.lookupDNS('own','example.com','A'),e=>e.status===502&&e.code==='dns_unavailable');assert.equal(calls,1);
 }finally{globalThis.fetch=original;}
});
