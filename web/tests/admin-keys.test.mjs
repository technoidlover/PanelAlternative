import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';
const temp = fs.mkdtempSync(fileURLToPath(new URL('../node_modules/.admin-keys-test-', import.meta.url)));
const output = path.join(temp, 'keys.cjs');
await esbuild.build({ stdin: { contents: `import React from 'react'; import {renderToStaticMarkup} from 'react-dom/server';
import {AdminKeysPage,AdminKeyTable,AdminKeyFields} from './src/pages/AdminKeysPage';
export * from './src/utils/adminKeys'; export {api} from './src/api/client';
export const page = props => renderToStaticMarkup(React.createElement(AdminKeysPage,props));
export const table = props => renderToStaticMarkup(React.createElement(AdminKeyTable,props));
export const fields = props => renderToStaticMarkup(React.createElement(AdminKeyFields,props));`, resolveDir: fileURLToPath(new URL('..', import.meta.url)) }, bundle:true,platform:'node',format:'cjs',outfile:output,loader:{'.css':'empty'} });
const m = await import(pathToFileURL(output).href);
test.after(() => fs.rmSync(temp,{recursive:true,force:true}));
const key = { id:'key_test',name:'Operations',scopes:['hosting.read'],cidrs:['127.0.0.1/32'],account_id:null,expires_at:null,revoked_at:null,created_at:'2026-12-01T00:00:00Z',status:'active',version:'a'.repeat(64) };
const response = data => ({ data,pagination:{page:1,per_page:25,total:data.length,total_pages:data.length ? 1 : 0} });
test('strict metadata rejects coercion, unknown scopes, duplicate scopes, controls, invalid dates and secret fields',()=>{
 assert.equal(m.validAdminKey(key),true);
 for(const change of [{version:123},{version:{toString(){return 'a'.repeat(64)}}},{name:'a\n'},{name:'界'.repeat(34)},{scopes:[]},{scopes:['hosting.read','hosting.read']},{scopes:['invented']},{cidrs:[]},{cidrs:['127.0.0.1']},{cidrs:['10.999.0.1/32']},{cidrs:Array(33).fill('::1/128')},{created_at:'2026-02-31T00:00:00Z'},{created_at:'December 1 2026'},{created_at:'2026-12-01T25:00:00Z'},{secret:'x'},{secret_hash:'x'},{hash:'x'},{id:'admkey_private'},{id:'bootstrap'},{account_id:'host_1',scopes:['*']},{expires_at:'invalid'}]) assert.equal(m.validAdminKey({...key,...change}),false,JSON.stringify(change));
 assert.equal(m.validAdminKey({...key,name:'界'.repeat(33)}),true);
 assert.equal(m.validTokenTimestamp('2024-02-29T23:59:59.123456Z'),true);
 assert.equal(m.validTokenTimestamp('2025-02-29T23:59:59Z'),false);
});
test('lifecycle validates revocation but trusts server expiry snapshot despite transit or client clock skew',()=>{
 for(const change of [{status:'revoked'},{status:'expired'},{status:'active',revoked_at:'2026-12-01T00:00:00Z'}]) assert.equal(m.validAdminKey({...key,...change}),false);
 assert.equal(m.validAdminKey({...key,status:'revoked',revoked_at:'2026-12-01T00:00:00Z'}),true);
 assert.equal(m.validAdminKey({...key,status:'expired',expires_at:'2000-01-01T00:00:00Z'}),true);
 assert.equal(m.validAdminKey({...key,status:'expired',expires_at:'2099-01-01T00:00:00Z'}),true);
 assert.equal(m.validAdminKey({...key,status:'active',expires_at:'2000-01-01T00:00:00Z'}),true);
});
test('pagination binds request and rejects mismatched totals, page lengths, duplicate IDs and oversized lists',()=>{
 const good=response([key]);assert.equal(m.validAdminKeysResponse(good,{page:1,per_page:25,status:'active'}),true);
 for(const change of [{page:2},{per_page:101},{total:2},{total_pages:2},{total:-1},{page:0}]) assert.equal(m.validAdminKeysResponse({...good,pagination:{...good.pagination,...change}}),false);
 assert.equal(m.validAdminKeysResponse(good,{page:2}),false);
 assert.equal(m.validAdminKeysResponse(good,{per_page:50}),false);
 assert.equal(m.validAdminKeysResponse(good,{status:'revoked'}),false);
 assert.equal(m.validAdminKeysResponse(response([key,key])),false);
 assert.equal(m.validAdminKeysResponse(response([])),true);
 assert.equal(m.validAdminKeysResponse({data:[],pagination:{page:2,per_page:25,total:1,total_pages:1}}),true);
 const many=Array.from({length:26},(_,n)=>({...key,id:`key_${n}`}));assert.equal(m.validAdminKeysResponse(response(many)),false);
});
test('draft validates backend bounds, scope delegation, binding and CIDR syntax',()=>{
 const f=m.adminKeyForm(key);assert.equal(m.validateAdminKeyForm(f,['*']),null);
 for(const change of [{name:'x\0'},{name:'界'.repeat(34)},{scopes:['*']},{scopes:['hosting.read','hosting.read']},{cidrs:'1.2.3.4'},{cidrs:'2001:::1/64'},{noExpiry:false,expiry:'2000-01-01T00:00'}]) assert.ok(m.validateAdminKeyForm({...f,...change},['hosting.read']));
 assert.ok(m.validateAdminKeyForm({...f,scopes:['plans.read']},['*'],true));
 for(const cidr of ['::1/128','2001:db8::/32','0.0.0.0/0','192.0.2.1/32']) assert.equal(m.validCIDR(cidr),true,cidr);
 for(const cidr of ['::/129','1.2.3.4/33','01.2.3.4/32','abc/0','::1%eth0/128']) assert.equal(m.validCIDR(cidr),false,cidr);
 const expires='2099-12-01T12:34:56.789Z';assert.equal(m.adminKeyInput({...f,noExpiry:false,expiry:m.localExpiry(expires)},['*']).expires_at,expires);
});
test('SSR denies missing permission and exposes loading state without secret or create form',()=>{
 const denied=m.page({csrfToken:'csrf',scopes:['hosting.read']});assert.match(denied,/Manage API Tokens/);assert.match(denied,/cần quyền keys.manage/);assert.doesNotMatch(denied,/>Tạo token</);
 const loading=m.page({csrfToken:'csrf',scopes:['keys.manage']});assert.match(loading,/Đang tải token/);assert.match(loading,/>Tạo token</);assert.doesNotMatch(loading,/Token vừa tạo/);
});
test('read-only rows escape metadata and exclude reserved IDs; revoked rows have no mutation actions',()=>{
 const html=m.table({data:[{...key,name:'<script>evil</script>',status:'revoked',revoked_at:'2026-12-01T00:00:00Z'},{...key,id:'admkey_hidden'},{...key,id:'bootstrap'}],onEdit(){},onRevoke(){}});
 assert.match(html,/&lt;script&gt;/);assert.match(html,/Chỉ đọc/);assert.doesNotMatch(html,/<script>|admkey_hidden|bootstrap|<button/);
 const editable=m.table({data:[key,{...key,id:'key_expired',status:'expired'}],onEdit(){},onRevoke(){}});assert.equal((editable.match(/Chỉnh sửa/g)||[]).length,2);
 const form=m.fields({form:m.adminKeyForm(key),scopes:['hosting.read'],bound:false,disabled:true,onChange(){}});assert.match(form,/<fieldset disabled/);assert.match(form,/IP \/ CIDR/);assert.doesNotMatch(form,/localStorage|secret/);
});

test('listing exposes WHM reference columns with real creation, expiry and revocation times in UTC+7',()=>{
 const html=m.table({data:[{...key,expires_at:'2099-12-01T12:34:56Z'},{...key,id:'key_revoked',status:'revoked',revoked_at:'2026-12-02T01:02:03Z'}]});
 const headings=[...html.matchAll(/<th scope="col">([^<]+)<\/th>/g)].map(match=>match[1]);
 assert.deepEqual(headings,['Name','Created','Expires','Whitelisted IPs','Quyền / Phạm vi','Trạng thái','Actions']);
 assert.match(html,/<time dateTime="2026-12-01T00:00:00Z">07:00:00 01\/12\/2026<\/time>/);
 assert.match(html,/<time dateTime="2099-12-01T12:34:56Z">19:34:56 01\/12\/2099<\/time>/);
 assert.match(html,/UTC\+7/);assert.match(html,/Không hết hạn/);assert.match(html,/127\.0\.0\.1\/32/);
 assert.doesNotMatch(html,/Invalid Date/);
});

test('expiry editor preserves stored instant and supports removing the expiry without mutating the original',()=>{
 const expiring={...key,expires_at:'2099-12-01T12:34:56.789Z'};
 const form=m.adminKeyForm(expiring);
 const html=m.fields({form,scopes:['*'],bound:false,disabled:false,onChange(){}});
 assert.match(html,/type="datetime-local"/);assert.match(html,/step="0\.001"/);
 assert.ok(html.includes(`value="${m.localExpiry(expiring.expires_at)}"`));
 assert.equal(m.adminKeyInput(form,['*']).expires_at,expiring.expires_at);
 assert.equal(m.adminKeyInput({...form,noExpiry:true},['*']).expires_at,null);
 assert.equal(expiring.expires_at,'2099-12-01T12:34:56.789Z');
 assert.doesNotMatch(m.fields({form:{...form,noExpiry:true},scopes:['*'],bound:false,disabled:false,onChange(){}}),/datetime-local/);
});
test('client sends encoded IDs, CSRF and exact optimistic body, keeps secrets out of GET',async()=>{
 const original=globalThis.fetch;const calls=[];let reply=response([key]);let status=200;
 globalThis.fetch=async(url,options)=>{calls.push({url,options});return new Response(status === 204 ? null : JSON.stringify(reply),{status,headers:{'Content-Type':'application/json'}})};
 try {await m.api.getAdminKeys({page:1,per_page:25,q:'ops & audit',status:'active'},new AbortController().signal);assert.match(calls[0].url,/q=ops/);assert.equal(calls[0].options.method,'GET');
 const input={name:key.name,scopes:key.scopes,cidrs:key.cidrs,expires_at:null,expected_version:key.version};
 const encodedID='key_a/b?x';reply={...key,id:encodedID};await m.api.updateAdminKey('csrf',encodedID,input);
 assert.match(calls[1].url,/key_a%2Fb%3Fx$/);assert.equal(calls[1].options.method,'PATCH');assert.equal(calls[1].options.headers['X-CSRF-Token'],'csrf');assert.deepEqual(JSON.parse(calls[1].options.body),input);
 reply={...key,name:'wrong'};await assert.rejects(()=>m.api.updateAdminKey('csrf',key.id,input));
 status=201;reply={id:'key_created',secret:'b'.repeat(64)};assert.equal((await m.api.createAdminKey('csrf',input)).secret,'b'.repeat(64));
 status=204;await m.api.revokeAdminKey('csrf',encodedID);assert.match(calls.at(-1).url,/key_a%2Fb%3Fx$/);assert.equal(calls.at(-1).options.method,'DELETE');
 }
 finally{globalThis.fetch=original;}
});

// Deterministic component-effect runner, including refs and cleanup, to cover
// pending mutations without a DOM dependency or live credential creation.
const harnessOutput=path.join(temp,'keys-harness.cjs');
await esbuild.build({stdin:{contents:`export {AdminKeysPage,AdminKeyFields} from './src/pages/AdminKeysPage'; export * from 'hooks'; export {api} from 'mock-client';`,resolveDir:fileURLToPath(new URL('..',import.meta.url))},bundle:true,platform:'node',format:'cjs',outfile:harnessOutput,loader:{'.css':'empty'},plugins:[{name:'key-hooks',setup(build){
 build.onResolve({filter:/^(react|react\/jsx-runtime|hooks|mock-client)$/},args=>({path:args.path,namespace:'mock'}));
 build.onResolve({filter:/api\/client$/},()=>({path:'mock-client',namespace:'mock'}));
 build.onLoad({filter:/.*/,namespace:'mock'},args=>({contents:args.path==='mock-client'?`export const api={};export const hasScope=(scopes,s)=>scopes.includes('*')||scopes.includes(s);`:
  args.path==='react/jsx-runtime'?`export const jsx=(type,props)=>({type,props});export const jsxs=jsx;export const Fragment='fragment';`:
  args.path==='react'?`export {useState,useRef,useEffect} from 'hooks';`:
  `let values=[],effects=[],cursor=0,pending=[];export function reset(){for(const e of effects)e?.cleanup?.();values=[];effects=[];pending=[];cursor=0;}
   export function useState(initial){const i=cursor++;if(!(i in values))values[i]=initial;return [values[i],v=>{values[i]=typeof v==='function'?v(values[i]):v;}];}
   export function useRef(initial){const i=cursor++;if(!(i in values))values[i]={current:initial};return values[i];}
   export function useEffect(fn,deps){const i=cursor++,old=effects[i];if(!old||deps.some((v,k)=>v!==old.deps[k])){old?.cleanup?.();effects[i]={deps};pending.push(()=>{effects[i].cleanup=fn();});}}
   export function render(component){cursor=0;const tree=component();const work=pending;pending=[];for(const fn of work)fn();return tree;}` }));
}}]});
const h=await import(pathToFileURL(harnessOutput).href);
const nodes=tree=>tree==null||typeof tree!=='object'?[]:Array.isArray(tree)?tree.flatMap(nodes):[tree,...nodes(tree.props?.children)];
const text=tree=>tree==null||typeof tree==='boolean'?'':typeof tree!=='object'?String(tree):Array.isArray(tree)?tree.map(text).join(''):text(tree.props?.children);
const button=(tree,label)=>nodes(tree).find(n=>n.type==='button'&&text(n)===label);
const component=(tree,name)=>nodes(tree).find(n=>typeof n.type==='function'&&n.type.name===name);
const settle=()=>new Promise(resolve=>setImmediate(resolve));

test('component edits expiry with optimistic version and suppresses late create secrets after credential change or unmount',async()=>{
 h.reset();let props={csrfToken:'csrf',scopes:['*']};const render=()=>h.render(()=>h.AdminKeysPage(props));
 h.api.getAdminKeys=async params=>{assert.equal(params.per_page,10);return {...response([key]),pagination:{page:params.page,per_page:params.per_page,total:1,total_pages:1}};};const updates=[];
 h.api.updateAdminKey=async(csrf,id,input)=>{updates.push({csrf,id,input});return {...key,expires_at:input.expires_at};};
 let tree=render();await settle();tree=render();component(tree,'AdminKeyTable').props.onEdit(key);tree=render();
 const fields=component(tree,'AdminKeyFields');let changed=fields.props.form;
 let fieldTree=h.AdminKeyFields({...fields.props,onChange:form=>{changed=form;}});
 nodes(nodes(fieldTree).find(n=>n.type==='label'&&text(n).includes('Không hết hạn'))).find(n=>n.type==='input').props.onChange({target:{checked:false}});
 fieldTree=h.AdminKeyFields({...fields.props,form:changed,onChange:form=>{changed=form;}});
 nodes(fieldTree).find(n=>n.type==='input'&&n.props.type==='datetime-local').props.onChange({target:{value:m.localExpiry('2099-12-01T12:34:56.789Z')}});
 fields.props.onChange(changed);tree=render();nodes(tree).find(n=>n.type==='form').props.onSubmit({preventDefault(){}});
 await settle();tree=render();assert.equal(updates[0].input.expires_at,'2099-12-01T12:34:56.789Z');assert.equal(updates[0].input.expected_version,key.version);
 assert.equal(updates[0].id,key.id);assert.equal(updates[0].csrf,'csrf');
 for(const cancel of ['credential','unmount']){
  let finish;h.api.createAdminKey=()=>new Promise(resolve=>{finish=resolve;});
  button(tree,'Tạo token').props.onClick();tree=render();const f=component(tree,'AdminKeyFields');
  f.props.onChange({...m.adminKeyForm(key),name:'Late token'});tree=render();nodes(tree).find(n=>n.type==='form').props.onSubmit({preventDefault(){}});tree=render();
  assert.equal(button(tree,'Đóng').props.disabled,true);
  if(cancel==='credential'){props={csrfToken:'replacement',scopes:['*']};render();}else h.reset();
  finish({id:'key_created',secret:'SENSITIVE_LATE_RESULT'});await settle();tree=render();
  assert.doesNotMatch(text(tree),/SENSITIVE_LATE_RESULT|Lưu token ngay/);
  await settle();tree=render();
 }
 h.reset();
});
