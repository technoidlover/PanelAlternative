import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import {fileURLToPath,pathToFileURL} from 'node:url';
import esbuild from 'esbuild';

const temp=fs.mkdtempSync(fileURLToPath(new URL('../node_modules/.tenant-feature-policy-',import.meta.url)));
const output=path.join(temp,'policy.cjs');
await esbuild.build({stdin:{contents:`import React from 'react';import {renderToStaticMarkup} from 'react-dom/server';
import {UserPortalPage} from './src/pages/UserPortalPage';import {HostingOverview} from './src/components/HostingOverview';import {HostingToolsHome} from './src/components/HostingToolsHome';
export * from './src/utils/panelPassword';export * from './src/utils/tools';
export {validAdminPasswordSession} from './src/utils/adminPassword';export {api} from './src/api/client';
export const portal=props=>renderToStaticMarkup(React.createElement(UserPortalPage,props));
export const overview=props=>renderToStaticMarkup(React.createElement(HostingOverview,props));
export const home=props=>renderToStaticMarkup(React.createElement(HostingToolsHome,props));`,resolveDir:fileURLToPath(new URL('..',import.meta.url))},bundle:true,platform:'node',format:'cjs',outfile:output,loader:{'.css':'empty'}});
const m=await import(pathToFileURL(output).href);
test.after(()=>fs.rmSync(temp,{recursive:true,force:true}));
const enabled={file_manager:true,databases:true,database_backups:true,domains:true,mail:true,sftp:true};
const disabled=Object.fromEntries(Object.keys(enabled).map(key=>[key,false]));
const scopes=[...m.TENANT_SESSION_SCOPES];
const account={id:'host_a',username:'tenant',hostname:'example.test',email:'owner@example.test',lifecycle:'ready',restrictions:[],created_at:'2026-12-09T00:00:00Z',plan_name:'basic',plan_version:1,runtime:'static',plan:{name:'basic',version:1,cpu_percent:100,memory_bytes:134217728,tasks_max:64,disk_bytes:134217728,inodes:8192}};
const session={role:'user',csrf_token:'a'.repeat(64),scopes:['hosting.read'],hosting:account,features:disabled};

test('identity session accepts hosting.read alone and every safe tenant scope without requiring file manager',()=>{
 assert.equal(m.validPasswordSession(session),true);
 assert.equal(m.validPasswordSession({...session,scopes}),true);
 for(const scope of m.TENANT_SESSION_SCOPES)assert.equal(m.validPasswordSession({...session,scopes:[...new Set(['hosting.read',scope])]}),true,scope);
 for(const change of [{role:'admin'},{scopes:[]},{scopes:['hosting.runtime']},{scopes:['*']},{scopes:['hosting.read','features.manage']},{scopes:['hosting.read','hosting.delete']},{scopes:['hosting.read','hosting.read']},{scopes:['hosting.read',3]},{csrf_token:'bad'},{hosting:null}])assert.equal(m.validPasswordSession({...session,...change}),false,JSON.stringify(change));
 assert.equal(m.validAdminPasswordSession({role:'admin',csrf_token:'a'.repeat(64),scopes:['*'],admin:{username:'root'}}),true);
});
test('feature envelope accepts legacy absence but rejects partial, extra, coerced or null flags',()=>{
 const legacy={...session};delete legacy.features;assert.equal(m.validPasswordSession(legacy),true);
 assert.equal(m.validTenantFeatures(enabled),true);assert.equal(m.validTenantFeatures(disabled),true);
 for(const features of [null,undefined,[],{},Object.fromEntries(Object.entries(enabled).slice(1)),{...enabled,runtime:false},{...enabled,mail:0},{...enabled,mail:'false'}]){
  assert.equal(m.validTenantFeatures(features),false);assert.equal(m.validPasswordSession({...session,features}),false);
 }
 const inherited=Object.create({mail:true});Object.assign(inherited,{...enabled});delete inherited.mail;inherited.unknown=true;assert.equal(m.validTenantFeatures(inherited),false);
});
test('feature map removes shared-read tools while leaving runtime and identity tools available',()=>{
 const ids=features=>m.hostingTools(scopes,features).map(tool=>tool.id);
 assert.deepEqual(ids(disabled),['runtime','usage','limits','security']);
 assert.deepEqual(m.hostingTools(['hosting.read'],disabled).map(tool=>tool.id),['runtime','usage','limits','security']);
 assert.deepEqual(ids(undefined),ids(enabled));
 const groups={file_manager:['files'],databases:['databases'],database_backups:[],domains:['domains','dns'],mail:['mailboxes','mail-domains'],sftp:['sftp']};
 for(const [feature,hidden] of Object.entries(groups))assert.deepEqual(ids({...enabled,[feature]:false}),ids(enabled).filter(id=>!hidden.includes(id)),feature);
 assert.deepEqual(m.hostingTools([],enabled),[]);assert.equal(m.hostingTools(['hosting.read'],enabled).some(tool=>tool.id==='files'),false);
 assert.equal(m.hostingTools(['*'],disabled).some(tool=>tool.id==='runtime'),true);
});
test('overview, shortcuts and catalog hide disabled tools but preserve ordinary admin calls without policy',()=>{
 const markup=m.overview({account:{...account,restrictions:['disk_over_limit']},scopes,features:disabled,onSelectTool(){}});
 assert.doesNotMatch(markup,/Trình quản lý tệp|Cơ sở dữ liệu|Xác minh tên miền email|Tài khoản email|Theo dõi DNS|Truy cập SSH/);
 assert.match(markup,/Quản lý ứng dụng/);assert.match(markup,/Đạt hoặc vượt hạn mức lưu trữ/);
 const legacy=m.home({scopes:['*'],onSelectTool(){}});assert.match(legacy,/Trình quản lý tệp/);assert.match(legacy,/Tài khoản email/);
 const onlyMailOff=m.home({scopes,features:{...enabled,mail:false},onSelectTool(){}});assert.doesNotMatch(onlyMailOff,/Tài khoản email|Xác minh tên miền email/);assert.match(onlyMailOff,/Cơ sở dữ liệu/);
});
test('direct navigation to disabled tools never mounts its workspace and runtime remains reachable',()=>{
 for(const activeTool of ['files','databases','domains','dns','mailboxes','mail-domains','sftp']){
  const markup=m.portal({initialHosting:account,activeTool,scopes,features:disabled,onHostingUpdated(){}});
  assert.match(markup,/Công cụ không khả dụng/,activeTool);assert.match(markup,/không có quyền truy cập công cụ này/,activeTool);
  assert.doesNotMatch(markup,/user-database-workspace|files-workspace|sftp-keys/,activeTool);
 }
 const runtime=m.portal({initialHosting:account,activeTool:'runtime',scopes:['hosting.read','hosting.runtime'],features:disabled,onHostingUpdated(){}});
 assert.match(runtime,/Quản lý ứng dụng/);assert.doesNotMatch(runtime,/Công cụ không khả dụng/);
 const overview=m.portal({initialHosting:account,scopes,features:disabled,onHostingUpdated(){}});assert.doesNotMatch(overview,/Trình quản lý tệp|Tài khoản email/);assert.match(overview,/Quản lý ứng dụng/);
});
test('password login wrapper accepts effective disabled-feature sessions and rejects malformed feature maps',async()=>{
 const old=globalThis.fetch;let result=session;
 globalThis.fetch=async()=>new Response(JSON.stringify(result),{status:200});
 try{assert.deepEqual(await m.api.loginPassword('tenant','Example-Password!12345'),session);result={...session,features:{...disabled,runtime:false}};await assert.rejects(m.api.loginPassword('tenant','Example-Password!12345'),e=>e.code==='invalid_response');}
 finally{globalThis.fetch=old;}
});
