import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import {fileURLToPath, pathToFileURL} from 'node:url';
import esbuild from 'esbuild';
const temp = fs.mkdtempSync(fileURLToPath(new URL('../node_modules/.admin-diagnostics-', import.meta.url)));
const output = path.join(temp, 'test.cjs');
await esbuild.build({stdin: {contents: `import React from 'react'; import {renderToStaticMarkup} from 'react-dom/server';
import {AdminDiagnosticsPage, AdminDiagnosticsResult} from './src/pages/AdminDiagnosticsPage';
export {api} from './src/api/client';
export {validAdminDiagnostics, diagnosticProcessTree} from './src/utils/adminDiagnostics';
export const initial = kind => renderToStaticMarkup(React.createElement(AdminDiagnosticsPage, {kind}));
export const render = (result, query) => renderToStaticMarkup(React.createElement(AdminDiagnosticsResult, {result, query}));`, resolveDir: fileURLToPath(new URL('..', import.meta.url))}, bundle:true, platform:'node', format:'cjs', outfile:output, loader:{'.css':'empty'}});
const {api, validAdminDiagnostics: valid, diagnosticProcessTree: tree, initial, render} = await import(pathToFileURL(output));
test.after(() => fs.rmSync(temp, {recursive:true, force:true}));
const at = '2026-12-07T01:00:00Z';
const unavailable = {status:'unavailable',value:null};
const host = {hostname:unavailable,os:'linux',architecture:'amd64',logical_cpus:2,uptime_seconds:unavailable,load_average:{status:'available',value:[0,1,2]},memory:unavailable,root_filesystem:unavailable};
const units = ['hosting-panel','hosting-agent','nginx','mariadb','postgresql','php8.3-fpm','postfix','dovecot','ssh'];
const services = () => ({kind:'services',collected_at:at,data:{status:'partial',info:{cpu_model:{status:'available',value:'Fixture CPU'},kernel_release:{status:'available',value:'6.8-fixture'},os_release:{status:'available',value:'Fixture Linux'}},host:structuredClone(host),swap:structuredClone(unavailable),services:units.map(unit=>({unit:`${unit}.service`,status:'not_found',load:'not-found',active:'inactive',sub:'dead',main_pid:null,memory_bytes:null}))}});
const processes = () => ({kind:'processes',collected_at:at,data:{status:'partial',processes:[{pid:1,ppid:0,uid:0,username:'root',comm:'<script>private</script>',state:'S',rss_bytes:0,cpu_ticks:42,cpu_percent:12.5}],scanned:2,skipped:1,truncated:true,cpu_measurement:'sampled_percent_one_core',sample_duration_ms:250,cpu_logical_cpus:2}});
const disks = () => ({kind:'disks',collected_at:at,data:{status:'partial',mounts:[{path:'/',source:'/dev/sda1',filesystem:'ext4',status:'available',total_bytes:4096,free_bytes:0,available_bytes:0},{path:'/remote',source:'host:/share',filesystem:'nfs',status:'unavailable',total_bytes:null,free_bytes:null,available_bytes:null}],io:[{device:'sda',read_bytes:512,write_bytes:0,read_bytes_per_second:0,write_bytes_per_second:2048}],io_status:'available',truncated:false,io_measurement:'sampled_bytes_per_second',sample_duration_ms:250}});
test('all typed variants accept genuine zero and unavailable values',()=>{for(const v of [services(),processes(),disks()])assert.equal(valid(v,v.kind),true);});
test('rejects wrong kind, datetime, status, missing arrays and invalid numbers',()=>{
 const malformed=[null,{}, {...processes(),kind:'services'}, {...processes(),collected_at:'yesterday'}, {...processes(),collected_at:'2026-02-30T00:00:00Z'}, {...processes(),collected_at:'2026-12-07T24:00:00Z'}, {...processes(),collected_at:'2026-12-07'}, {...processes(),data:{...processes().data,status:'healthy'}}, {...processes(),data:{...processes().data,scanned:8193}}, {...processes(),data:{...processes().data,processes:null}}, {...processes(),data:{...processes().data,cpu_measurement:'percent'}}];
 for(const v of malformed)assert.equal(valid(v,'processes'),false,JSON.stringify(v));
 for(const key of ['pid','ppid','uid','rss_bytes','cpu_ticks']){const v=processes();v.data.processes[0][key]=-1;assert.equal(valid(v,'processes'),false);v.data.processes[0][key]=Number.MAX_SAFE_INTEGER+1;assert.equal(valid(v,'processes'),false);}
});
test('enforces row bounds, identity, order, statuses and capacities',()=>{
 let v=processes();v.data.processes=Array(501).fill(v.data.processes[0]);assert.equal(valid(v,'processes'),false);
 v=processes();v.data.processes.push({...v.data.processes[0]});assert.equal(valid(v,'processes'),false);
 let s=services();s.data.services[0].unit='arbitrary.service';assert.equal(valid(s,'services'),false);
 s=services();s.data.services[0].memory_bytes=0;assert.equal(valid(s,'services'),false);
 s=services();s.data.services[0].status='available';assert.equal(valid(s,'services'),false);
 s=services();s.data.host.load_average.value=[0,1];assert.equal(valid(s,'services'),false);
 let d=disks();d.data.mounts[0].available_bytes=1;assert.equal(valid(d,'disks'),false);
 d=disks();d.data.mounts[1].total_bytes=0;assert.equal(valid(d,'disks'),false);
 d=disks();d.data.mounts=Array(129).fill(d.data.mounts[0]);assert.equal(valid(d,'disks'),false);
 d=disks();d.data.io_status='healthy';assert.equal(valid(d,'disks'),false);
});
test('actual pages SSR with one heading, loading announcement and disabled refresh',()=>{
 for(const kind of ['services','processes','disks']){const html=initial(kind);assert.equal((html.match(/<h1>/g)||[]).length,1);assert.match(html,/role="status"/);assert.match(html,/<button[^>]*disabled/);assert.doesNotMatch(html,/<tbody>/);}
});
test('actual result SSR exposes partial limitations, parent links, escaped names and filtering',()=>{
 const html=render(processes());assert.match(html,/PPID/);assert.match(html,/CPU %/);assert.match(html,/12,5 %/);assert.match(html,/chưa có đối số, thao tác kill hoặc trace/);assert.match(html,/500/);assert.match(html,/8192/);assert.match(html,/đã bị cắt/);assert.doesNotMatch(html,/<script>/);assert.match(html,/&lt;script&gt;/);
 assert.match(render(processes(),'no-match'),/Không có kết quả/);
 assert.match(render(services()),/Không tìm thấy/);
 const disk=render(disks());assert.match(disk,/không phải tốc độ/);assert.match(disk,/Không khả dụng/);assert.match(disk,/không cộng tổng/);
});

test('parent API getter uses read-only endpoint, preserves cancellation and rejects malformed payloads', async()=>{
 const original=globalThis.fetch;
 try {
  const controller=new AbortController();
  globalThis.fetch=async(url,options)=>{assert.equal(url,'/api/v1/admin/diagnostics/processes');assert.equal(options.method,'GET');assert.equal(options.signal,controller.signal);assert.equal(options.body,undefined);assert.equal(options.credentials,'same-origin');return new Response(JSON.stringify(processes()),{status:200});};
  assert.equal((await api.getAdminDiagnostics('processes',controller.signal)).kind,'processes');
  globalThis.fetch=async()=>new Response(JSON.stringify(disks()),{status:200});
  await assert.rejects(api.getAdminDiagnostics('services'),e=>e.code==='invalid_response');
  for(const status of [403,501,503]){globalThis.fetch=async()=>new Response(JSON.stringify({code:'unavailable',error:'Unavailable'}),{status});await assert.rejects(api.getAdminDiagnostics('processes'),e=>e.status===status);}
  globalThis.fetch=(_url,{signal})=>new Promise((_resolve,reject)=>signal.addEventListener('abort',()=>reject(new DOMException('Aborted','AbortError')),{once:true}));
  const aborted=new AbortController();const request=api.getAdminDiagnostics('processes',aborted.signal);aborted.abort();await assert.rejects(request,e=>e.name==='AbortError');
 } finally {globalThis.fetch=original;}
});

test('swap validates bytes, real zero, missing data and renders used swap',()=>{
 const s=services();s.data.swap={status:'available',value:{total_bytes:4096,free_bytes:1024}};
 assert.equal(valid(s,'services'),true);assert.match(render(s),/4.096 B \/ 3.072 B \/ 1.024 B/);
 s.data.swap.value={total_bytes:0,free_bytes:0};assert.equal(valid(s,'services'),true);assert.match(render(s),/Chưa cấu hình swap/);
 for(const value of [{total_bytes:0,free_bytes:1},{total_bytes:-1,free_bytes:0},{total_bytes:4096},{total_bytes:Infinity,free_bytes:0}]){s.data.swap={status:'available',value};assert.equal(valid(s,'services'),false);}
 delete s.data.swap;assert.equal(valid(s,'services'),false);
});
test('disk source and derived usage distinguish reserved space, zero and unavailable',()=>{
 const d=disks();Object.assign(d.data.mounts[0],{total_bytes:4096,free_bytes:1024,available_bytes:512});
 const html=render(d);assert.match(html,/Thiết bị \/ nguồn/);assert.match(html,/3.072 B/);assert.match(html,/75 %/);assert.match(html,/Tốc độ được tính từ chênh lệch byte/);assert.match(render(d,'sda1'),/\/dev\/sda1/);
 d.data.mounts[0].free_bytes=4096;assert.match(render(d),/>0 %</);
 Object.assign(d.data.mounts[0],{total_bytes:0,free_bytes:0,available_bytes:0});assert.equal(valid(d,'disks'),true);assert.doesNotMatch(render(d),/NaN|Infinity/);
 d.data.mounts[0].source='';assert.equal(valid(d,'disks'),false);delete d.data.mounts[0].source;assert.equal(valid(d,'disks'),false);
});

test('sampled CPU and I/O validate null, genuine zero, bounds and reset partials without leaking argv',()=>{
 const p=processes();p.data.truncated=false;p.data.skipped=0;p.data.scanned=1;p.data.status='available';p.data.processes[0].cpu_percent=0;
 assert.equal(valid(p,'processes'),true);assert.match(render(p),/0,0 %/);
 for(const value of [-1,Infinity,NaN,201,'10']){const v=structuredClone(p);v.data.processes[0].cpu_percent=value;assert.equal(valid(v,'processes'),false);}
 p.data.processes[0].cpu_percent=null;p.data.status='partial';assert.equal(valid(p,'processes'),true);assert.match(render(p),/Không khả dụng/);
 p.data.sample_duration_ms=null;p.data.cpu_logical_cpus=null;assert.equal(valid(p,'processes'),true);
 p.data.processes[0].cpu_percent=0;assert.equal(valid(p,'processes'),false);
 for(const value of [null,0,99,4001,'250']){const v=processes();v.data.sample_duration_ms=value;assert.equal(valid(v,'processes'),false);}
 const exposed=processes();exposed.data.processes[0].argv='secret';assert.equal(valid(exposed,'processes'),false);
 const d=disks();assert.match(render(d),/2.048 B\/s/);assert.match(render(d),/0 B\/s/);
 for(const value of [-1,Infinity,'20',2**51]){const v=disks();v.data.io[0].read_bytes_per_second=value;assert.equal(valid(v,'disks'),false);}
 d.data.io[0].read_bytes_per_second=null;d.data.io[0].write_bytes_per_second=null;d.data.io_status='unavailable';assert.equal(valid(d,'disks'),true);assert.match(render(d),/Không đo được tốc độ/);
 d.data.io_status='available';assert.equal(valid(d,'disks'),false);
 const mixed=disks();mixed.data.io.push({device:'new',read_bytes:0,write_bytes:0,read_bytes_per_second:null,write_bytes_per_second:null});mixed.data.io_status='partial';assert.equal(valid(mixed,'disks'),true);
 mixed.data.io[1].device='sda';assert.equal(valid(mixed,'disks'),false);
});

test('PID tree keeps ancestry, missing parents and every bounded row; cycles never recurse indefinitely',()=>{
 const base=processes().data.processes[0];
 const rows=[{...base,pid:12,ppid:10,comm:'grandchild'},{...base,pid:10,ppid:1,comm:'parent'},{...base,pid:1,ppid:0,comm:'root'},{...base,pid:2,ppid:1,comm:'sibling'},{...base,pid:99,ppid:88,comm:'orphan'}];
 assert.deepEqual(tree(rows).map(r=>[r.process.pid,r.depth]),[[1,0],[2,1],[10,1],[12,2],[99,0]]);
 assert.deepEqual(tree(rows,'grandchild').map(r=>r.process.pid),[1,10,12]);
 assert.equal(tree(rows).at(-1).parentMissing,true);
 const cyclic=[{...base,pid:4,ppid:5},{...base,pid:5,ppid:4}];assert.equal(tree(cyclic).length,2);assert.equal(tree(cyclic)[0].cycle,true);
 const v=processes();v.data.processes=rows;const html=render(v,'grandchild');assert.match(html,/padding-inline-start:24px/);assert.match(html,/grandchild/);assert.match(html,/↳ parent/);assert.doesNotMatch(html,/>sibling/);
 assert.equal(tree(rows,'no matches').length,0);
});

test('server information uses separate nullable metrics and escapes model/release text',()=>{
 const s=services();s.data.info.cpu_model.value='<script>cpu</script>';assert.equal(valid(s,'services'),true);
 const html=render(s);assert.match(html,/Thông tin máy chủ/);assert.match(html,/6.8-fixture/);assert.match(html,/Fixture Linux/);assert.match(html,/&lt;script&gt;cpu/);assert.doesNotMatch(html,/<script>/);
 s.data.info.kernel_release={status:'unavailable',value:null};assert.equal(valid(s,'services'),true);
 delete s.data.info;assert.equal(valid(s,'services'),false);
 const bad=services();bad.data.info.os_release.value='bad\0release';assert.equal(valid(bad,'services'),false);
 bad.data.info={...services().data.info,environ:'SECRET'};assert.equal(valid(bad,'services'),false);
});
