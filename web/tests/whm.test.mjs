import assert from 'node:assert/strict';
import test from 'node:test';
import esbuild from 'esbuild';
import {fileURLToPath} from 'node:url';
const result=await esbuild.build({entryPoints:[fileURLToPath(new URL('../src/utils/whm.ts',import.meta.url))],bundle:true,format:'esm',platform:'node',write:false});
const {whmTools,defaultWhmFavorites}=await import('data:text/javascript;base64,'+Buffer.from(result.outputFiles[0].text).toString('base64'));
test('WHM groups follow reference order, have unique keys, and unfinished tools stay non-actionable',()=>{
 const tools=whmTools(['*']);assert.equal(tools.length,255);assert.equal(new Set(tools.map(t=>t.id)).size,255);
 assert.equal(tools[0].group,'Server Configuration');assert.equal(tools.find(t=>t.label==='List Accounts').action,'accounts');
 assert.equal(tools.find(t=>t.label==='Feature Manager').action,'feature-manager');
 assert.ok(tools.find(t=>t.label==='MultiPHP Manager for WHM').note.includes('8.3'));
 assert.ok(defaultWhmFavorites(tools).every(id=>tools.find(t=>t.id===id)?.action));
});
test('limited WHM identities cannot discover global pending tools or action routes outside their scope',()=>{
 const read=whmTools(['hosting.read']);assert.ok(read.some(t=>t.label==='List Accounts'));
 for(const label of ['Create a New Account','Terminate Accounts','Server Information','Feature Manager','MultiPHP Manager for WHM'])assert.ok(!read.some(t=>t.label===label));
 assert.deepEqual(whmTools([]),[]);
});
