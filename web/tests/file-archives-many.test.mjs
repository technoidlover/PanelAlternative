import test from 'node:test';import assert from 'node:assert/strict';import esbuild from 'esbuild';import {fileURLToPath} from 'node:url';
const build=await esbuild.build({stdin:{contents:`export {api} from './src/api/client';export * from './src/utils/archives';`,resolveDir:fileURLToPath(new URL('..',import.meta.url))},bundle:true,platform:'node',format:'esm',write:false});
const {api,archiveSourcesError}=await import('data:text/javascript;base64,'+Buffer.from(build.outputFiles[0].text).toString('base64'));
const sources=[{path:'folder',expected_version:'a'.repeat(64)},{path:'file.txt',expected_version:'b'.repeat(64)}];
test('multi-source ZIP requires unique sibling paths and rejects destination nesting or missing versions',()=>{
 assert.equal(archiveSourcesError(sources,'out.zip'),null);
 for(const bad of [[],[sources[0],sources[0]],[{...sources[0],path:'nested/folder'},sources[1]],[{...sources[0],expected_version:''}],[null]])assert.ok(archiveSourcesError(bad,'out.zip'));
 assert.ok(archiveSourcesError(sources,'folder/out.zip'));assert.ok(archiveSourcesError(sources,'out.tar'));
});
test('batch ZIP freezes exact ordered versions, forwards CSRF and rejects subset/reordered/mismatched success without retry',async()=>{
 const original=globalThis.fetch,calls=[];const input={area:'public_html',destination:'out.zip',sources};
 try {
  globalThis.fetch=async(url,options)=>{calls.push({url,options});return new Response(JSON.stringify({status:'compressed',...input}),{status:200});};
  await api.compressFiles('csrf','account/id',input);assert.equal(calls[0].url,'/api/v1/hosting-accounts/account%2Fid/files/operations');assert.equal(calls[0].options.headers['X-CSRF-Token'],'csrf');assert.deepEqual(JSON.parse(calls[0].options.body),{...input,operation:'compress_many'});
  for(const bad of [sources.slice(0,1),[sources[1],sources[0]],[{...sources[0],expected_version:'c'.repeat(64)},sources[1]],[null,sources[1]]]){
   globalThis.fetch=async()=>new Response(JSON.stringify({status:'compressed',...input,sources:bad}),{status:200});await assert.rejects(api.compressFiles('csrf','account',input));
  }
  let attempts=0;globalThis.fetch=async()=>{attempts++;throw new TypeError('lost reply');};await assert.rejects(api.compressFiles('csrf','account',input));assert.equal(attempts,1);
 }finally{globalThis.fetch=original;}
});
