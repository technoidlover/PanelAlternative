import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import {fileURLToPath,pathToFileURL} from 'node:url';
import esbuild from 'esbuild';
const root=fileURLToPath(new URL('..',import.meta.url)),dir=fs.mkdtempSync(path.join(root,'node_modules/.admin-csr-'));
test.after(()=>fs.rmSync(dir,{recursive:true,force:true}));
await esbuild.build({stdin:{contents:`export * from './src/utils/adminCSR';import React from 'react';import {renderToStaticMarkup} from 'react-dom/server';import {AdminCSRPage} from './src/pages/AdminCSRPage';export const render=(scopes,csrfToken)=>renderToStaticMarkup(React.createElement(AdminCSRPage,{scopes,csrfToken}));`,resolveDir:root},bundle:true,platform:'node',format:'cjs',outfile:path.join(dir,'test.cjs'),loader:{'.css':'empty'}});
const m=await import(pathToFileURL(path.join(dir,'test.cjs')));
test('CSR hostname and public response boundaries reject IP injection mismatched owners and private key framing',()=>{
 for(const name of ['example.com','mail.example.test','xn--bcher-kva.test'])assert.ok(m.validCSRHostname(name));
 for(const name of ['127.0.0.1','EXAMPLE.test','example.test.','a','*.example.test','bad;name.test','bad\n.test'])assert.equal(m.validCSRHostname(name),false);
 const base={id:'csr_'+'a'.repeat(24),hostname:'example.test',algorithm:'ECDSA-P256',csr_pem:'-----BEGIN CERTIFICATE REQUEST-----\nYWJj\n-----END CERTIFICATE REQUEST-----\n',sha256:'b'.repeat(64),created_at:'2026-12-13T14:00:00Z'};
 assert.ok(m.validAdminCSR(base,'example.test'));
 for(const change of [{hostname:'other.test'},{id:'csr_'+'a'.repeat(25)},{algorithm:'RSA'},{sha256:'a'},{csr_pem:'-----BEGIN PRIVATE KEY-----\na\n-----END PRIVATE KEY-----'},{created_at:'invalid'}])assert.equal(m.validAdminCSR({...base,...change},'example.test'),false);
});
test('CSR form requires dedicated scope and states CSR-only scope before generation',()=>{
 assert.match(m.render(['hosting.read'],'csrf'),/Cần quyền ssl.manage/);
 const markup=m.render(['ssl.manage'],'csrf');assert.match(markup,/ECDSA-P256/);assert.match(markup,/chưa xin chứng chỉ CA/);assert.match(markup,/Nhập lại hostname/);assert.match(markup,/disabled/);
});
