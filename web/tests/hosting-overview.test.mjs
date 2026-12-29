import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';
const temp = fs.mkdtempSync(fileURLToPath(new URL('../node_modules/.overview-test-', import.meta.url)));
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));
const output = path.join(temp, 'overview.cjs');
await esbuild.build({ stdin: { contents: `import React from 'react'; import {renderToStaticMarkup} from 'react-dom/server'; import {HostingOverview,HostingUsageSummary,accountRestriction} from './src/components/HostingOverview'; import {UserPortalPage} from './src/pages/UserPortalPage'; export {hostingTools} from './src/utils/tools'; export {accountRestriction}; export const home = props => renderToStaticMarkup(React.createElement(HostingOverview, props)); export const usage = state => renderToStaticMarkup(React.createElement(HostingUsageSummary, {state})); export const portal = props => renderToStaticMarkup(React.createElement(UserPortalPage, props));`, resolveDir: fileURLToPath(new URL('..', import.meta.url)) }, bundle: true, platform: 'node', format: 'cjs', outfile: output });
const {home, usage, portal, hostingTools, accountRestriction} = await import(pathToFileURL(output).href);
const account = { id:'account', username:'owner', hostname:'site.example.test', email:'owner@example.test', lifecycle:'ready', restrictions:[], plan_name:'basic', plan_version:1, created_at:'2026-12-03T00:00:00Z', plan:{cpu_percent:50,memory_bytes:1048576,tasks_max:20,disk_bytes:10485760,inodes:500} };
const props = {account,scopes:['hosting.read','hosting.files.read'],onSelectTool(){}};
test('home has real account, scope-gated next actions, catalog and statistics without invented alerts', () => {
  const html = home(props);
  for (const text of ['Tổng quan tài khoản','Thông tin chung','Tác vụ tiếp theo','Trình quản lý tệp','Cơ sở dữ liệu','Tên miền','Thống kê',account.hostname,account.email]) assert.ok(html.includes(text),text);
  assert.doesNotMatch(html,/DNS not resolving|SSL|Terminal|<progress|<meter|Tạo cơ sở dữ liệu|hosting\.read|CSRF/);
  assert.doesNotMatch(home({...props,scopes:[]}),/<button/);
  assert.doesNotMatch(home({...props,scopes:['hosting.read']}),/Trình quản lý tệp/);
});
test('missing usage is a dash, errors discard stale data, real zero remains zero', () => {
  for (const status of ['loading','error','unavailable']) {
    const html = usage({status});
    assert.equal((html.match(/—/g)||[]).length,4);
    assert.doesNotMatch(html,/0 B|0 byte/);
  }
  const data={disk_used_bytes:0,disk_limit_bytes:10485760,inodes_used:12,inodes_limit:500,plan_disk_limit_bytes:10485760,plan_inodes_limit:500,sampled_at:'2026-12-03T00:00:00Z'};
  assert.match(usage({status:'loaded',data}),/0 B/);
  assert.match(usage({status:'loaded',data}),/12/);
  assert.doesNotMatch(usage({status:'error',data}),/10 MiB/);
  assert.match(usage({status:'loaded',data:{...data,plan_inodes_limit:100}}),/khác gói hiện tại/);
});
test('restrictions offer recovery within rights, unknown restrictions do not invent a diagnosis', () => {
  const restricted = {...props,account:{...account,restrictions:['disk_over_limit','billing_suspended']}};
  assert.match(home(restricted),/Xóa tệp không cần thiết/);
  assert.match(home(restricted),/Liên hệ nhà cung cấp/);
  assert.doesNotMatch(home({...restricted,scopes:['hosting.read']}),/Trình quản lý tệp/);
  assert.equal(accountRestriction('unknown').tool,undefined);
  assert.doesNotMatch(accountRestriction('unknown').detail,/DNS|SSL/);
});
test('catalog preserves read gates and searchable cPanel aliases', () => {
  assert.deepEqual(hostingTools(['hosting.files.write']),[]);
  assert.deepEqual(hostingTools(['hosting.files.read']).map(x=>x.id),['files']);
  for (const [id,alias] of [['files','file manager'],['runtime','application manager'],['mailboxes','email accounts'],['sftp','ssh access']]) assert.ok(hostingTools(['*']).find(x=>x.id===id).keywords.includes(alias));
  assert.doesNotMatch(hostingTools(['*']).map(x=>x.label).join(' '),/runtime|inode|Terminal/);
});
test('nonhome uses parent navigation and original read-only sections', () => {
  const base={initialHosting:account,scopes:props.scopes,onSelectTool(){},onHostingUpdated(){}};
  const html=portal({...base,activeTool:'databases'});
  assert.match(html,/aria-label="Đường dẫn công cụ"/);
  assert.match(html,/Tất cả công cụ/);
  assert.doesNotMatch(html,/hosting-overview-layout|Tạo cơ sở dữ liệu|Tạo người dùng/);
  assert.match(portal({...base,activeTool:'files',scopes:[]}),/không có quyền truy cập công cụ này/);
});

test('legacy home presents a static website and omits an absent plan version', () => {
  const html=home({...props,account:{...account,plan_version:undefined,runtime:undefined}});
  assert.match(html,/Website tĩnh/);
  assert.match(html,/>basic</);
  assert.doesNotMatch(html,/>static<|basic v|undefined/);
});

// Exercise the request effect with controlled hook state; no browser or extra renderer dependency.
const effectOutput=path.join(temp,'usage-effect.cjs');
await esbuild.build({stdin:{contents:`export {UsageSummary} from './src/components/HostingOverview';`,resolveDir:fileURLToPath(new URL('..',import.meta.url))},bundle:true,platform:'node',format:'cjs',outfile:effectOutput,plugins:[{name:'controlled-hooks',setup(build){
  build.onResolve({filter:/^react(?:\/jsx-runtime)?$/},args=>({path:args.path,namespace:'controlled-hooks'}));
  build.onLoad({filter:/.*/,namespace:'controlled-hooks'},args=>({contents:args.path==='react' ? `export const useState=(...args)=>globalThis.__hostingUsageHooks.useState(...args); export const useEffect=(...args)=>globalThis.__hostingUsageHooks.useEffect(...args);` : `export const Fragment='fragment'; export const jsx=(type,props)=>({type,props}); export const jsxs=jsx;`}));
}}]});
const {UsageSummary}=await import(pathToFileURL(effectOutput).href);
function mountUsage(props) {
  let values=[], effects=[], index=0, pending=[];
  const hooks={
    useState(initial){ const slot=index++; if(!(slot in values)) values[slot]=initial; return [values[slot],next=>{values[slot]=typeof next==='function'?next(values[slot]):next;}]; },
    useEffect(fn,deps){ const slot=index++; const old=effects[slot]; if(!old || deps.some((value,i)=>!Object.is(value,old.deps[i]))) pending.push(()=>{old?.cleanup?.(); effects[slot]={deps,cleanup:fn()};}); }
  };
  return {
    render(){globalThis.__hostingUsageHooks=hooks;index=0;pending=[];const tree=UsageSummary(props);pending.forEach(fn=>fn());return tree;},
    state(){return values[0];},
    unmount(){effects.forEach(effect=>effect?.cleanup?.());}
  };
}
test('home usage performs the real scoped GET, clears failed refreshes, and aborts late results', async () => {
  const original=globalThis.fetch;
  const calls=[];
  globalThis.fetch=(url,options)=>new Promise(resolve=>calls.push({url,options,resolve}));
  const mounted=[];
  const mount=props=>{const view=mountUsage(props);mounted.push(view);view.render();return view;};
  const base={account,canRead:true,onSelectTool(){}};
  const data={quota_scope:'account_volume',filesystem_quota:true,disk_used_bytes:256,disk_limit_bytes:10485760,inodes_used:12,inodes_limit:500,plan_disk_limit_bytes:10485760,plan_inodes_limit:500,over_limit:false,sampled_at:'2026-12-03T00:00:00Z',db_accounting:false,mail_accounting:false};
  const flush=()=>new Promise(resolve=>setImmediate(resolve));
  try {
    for(const props of [{...base,canRead:false},{...base,account:{...account,lifecycle:'deleted'}},{...base,account:{...account,lifecycle:'deleting'}}]) {
      const view=mount(props);assert.equal(view.state().status,'unavailable');
    }
    assert.equal(calls.length,0);
    const view=mount(base);
    assert.equal(calls.length,1);
    assert.equal(calls[0].url,'/api/v1/hosting-accounts/account/usage');
    assert.equal(calls[0].options.method,'GET');
    assert.equal(calls[0].options.credentials,'same-origin');
    assert.ok(calls[0].options.signal instanceof AbortSignal);
    calls[0].resolve(new Response(JSON.stringify(data)));await flush();
    assert.equal(view.state().status,'loaded');
    const tree=view.render();
    const refresh=tree.props.children[0].props.children[1];
    refresh.props.onClick();view.render();
    assert.equal(view.state().status,'loading');
    assert.equal(view.state().data,undefined);
    assert.equal(calls[0].options.signal.aborted,true);
    calls[1].resolve(new Response(JSON.stringify({code:'quota_unavailable',error:'Unavailable'}),{status:503}));await flush();
    assert.equal(view.state().status,'error');assert.equal(view.state().data,undefined);
    const retry=view.render().props.children[0].props.children[1];retry.props.onClick();view.render();
    assert.equal(calls.length,3);
    view.unmount();assert.equal(calls[2].options.signal.aborted,true);
    calls[2].resolve(new Response(JSON.stringify(data)));await flush();
    assert.equal(view.state().status,'loading');
    const newAccount=mount({...base,account:{...account,id:'next/account'}});
    assert.equal(newAccount.state().status,'loading');assert.equal(newAccount.state().data,undefined);
    assert.equal(calls[3].url,'/api/v1/hosting-accounts/next%2Faccount/usage');
  } finally {mounted.forEach(view=>view.unmount());globalThis.fetch=original;delete globalThis.__hostingUsageHooks;}
});
