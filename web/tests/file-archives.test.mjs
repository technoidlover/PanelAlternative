import test from 'node:test';import assert from 'node:assert/strict';import esbuild from 'esbuild';import {fileURLToPath} from 'node:url';
const build=await esbuild.build({stdin:{contents:`export {api} from './src/api/client';export * from './src/utils/archives';`,resolveDir:fileURLToPath(new URL('..',import.meta.url))},bundle:true,platform:'node',format:'esm',write:false});
const {api,validArchivePreview,archiveDestinationError}=await import('data:text/javascript;base64,'+Buffer.from(build.outputFiles[0].text).toString('base64'));
const version='a'.repeat(64),preview={area:'public_html',path:'a.zip',version,format:'zip',entries:[{path:'dir',type:'directory',size:0},{path:'dir/a',type:'file',size:3}],total_bytes:3};
test('archive preview rejects unsafe paths, duplicates, file-parent collisions and false size totals',()=>{
 assert.equal(validArchivePreview(preview,'public_html','a.zip',version),true);
 for(const entries of [[{path:'../escape',type:'file',size:0}],[{path:'dir',type:'file',size:0},{path:'dir/a',type:'file',size:3}],[{path:'a',type:'file',size:0},{path:'a',type:'file',size:3}],[{path:'x',type:'symlink',size:3}],[{path:'x',type:'directory',size:3}]])assert.equal(validArchivePreview({...preview,entries},'public_html','a.zip',version),false);
 assert.equal(validArchivePreview({...preview,total_bytes:4},'public_html','a.zip',version),false);
 assert.ok(archiveDestinationError('dir','dir/out.zip','compress'));assert.ok(archiveDestinationError('a','out.tar','compress'));
});
test('ZIP preview uses read-only GET while mutations bind version/destination/CSRF and never auto retry',async()=>{
 const original=globalThis.fetch,calls=[];
 try {
  globalThis.fetch=async(url,options)=>{calls.push({url,options});return new Response(JSON.stringify(preview),{status:200});};
  await api.previewArchive('account/id','public_html','a.zip',version);
  assert.match(calls[0].url,/account%2Fid\/files\/archive\?/);assert.equal(calls[0].options.headers['X-CSRF-Token'],undefined);
  for(const operation of ['compress','extract']){
   const input={area:'public_html',path:'a.zip',destination:'out.zip',operation,expected_version:version};
   globalThis.fetch=async(url,options)=>{calls.push({url,options});return new Response(JSON.stringify({area:input.area,path:input.path,destination:input.destination,status:operation==='compress'?'compressed':'extracted'}),{status:200});};
   await api.archiveFile('csrf','account',input);assert.equal(calls.at(-1).options.headers['X-CSRF-Token'],'csrf');assert.deepEqual(JSON.parse(calls.at(-1).options.body),input);
  }
  let attempts=0;globalThis.fetch=async()=>{attempts++;throw new TypeError('lost reply');};await assert.rejects(api.archiveFile('csrf','account',{area:'public_html',path:'a',destination:'out.zip',operation:'compress',expected_version:version}));assert.equal(attempts,1);
 }finally{globalThis.fetch=original;}
});
