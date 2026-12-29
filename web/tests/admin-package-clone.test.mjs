import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import {fileURLToPath,pathToFileURL} from 'node:url';
import esbuild from 'esbuild';
const temp=fs.mkdtempSync(fileURLToPath(new URL('../node_modules/.package-clone-',import.meta.url)));
const output=path.join(temp,'page.cjs');
await esbuild.build({stdin:{contents:`export {AdminPackageClonePage as Page} from './src/pages/AdminPackageClonePage';export {api} from './src/api/client';`,resolveDir:fileURLToPath(new URL('..',import.meta.url))},bundle:true,platform:'node',format:'cjs',outfile:output,loader:{'.css':'empty'},plugins:[{name:'controlled-hooks',setup(build){
 build.onResolve({filter:/^react$/},args=>args.importer.endsWith('AdminPackageClonePage.tsx')?{path:'hooks',namespace:'package-test'}:undefined);
 build.onLoad({filter:/.*/,namespace:'package-test'},()=>({contents:`export const useState=v=>globalThis.__packageHooks.state(v);export const useRef=v=>globalThis.__packageHooks.ref(v);export const useEffect=(f,d)=>globalThis.__packageHooks.effect(f,d);`}));
}}]});
const {Page,api}=await import(pathToFileURL(output).href);

test.after(()=>{delete globalThis.__packageHooks;fs.rmSync(temp,{recursive:true,force:true});});
const plan={name:'testpackage',version:2,active:true,cpu_percent:100,memory_bytes:134217728,tasks_max:64,disk_bytes:16777216,inodes:256};
const nodes=t=>!t||typeof t!=='object'?[]:Array.isArray(t)?t.flatMap(nodes):[t,...nodes(t.props?.children)];
const text=t=>t==null||typeof t==='boolean'?'':typeof t!=='object'?String(t):Array.isArray(t)?t.map(text).join(''):text(t.props?.children);
function mount(overrides={}){
 const slots=[],effects=[];let index=0,dirty=true,tree;const props={csrfToken:'csrf',scopes:['plans.read','plans.manage'],...overrides};
 const hooks={state(initial){const i=index++;if(!(i in slots))slots[i]=typeof initial==='function'?initial():initial;return[slots[i],v=>{slots[i]=typeof v==='function'?v(slots[i]):v;dirty=true;}];},ref(initial){const i=index++;if(!(i in slots))slots[i]={current:initial};return slots[i];},effect(fn,deps){const i=index++,prev=slots[i];if(!prev||deps.some((d,j)=>!Object.is(d,prev.deps[j]))){slots[i]={deps,cleanup:prev?.cleanup};effects.push(()=>{slots[i].cleanup?.();slots[i].cleanup=fn();});}}};
 const render=()=>{globalThis.__packageHooks=hooks;let limit=25;while(dirty){assert.ok(limit--);dirty=false;index=0;tree=Page(props);effects.splice(0).forEach(f=>f());}return tree;};
 render();return{render,update(p){Object.assign(props,p);dirty=true;render();},all:p=>nodes(render()).filter(p),text:()=>text(render()),button(label){const b=nodes(render()).find(n=>n.type==='button'&&text(n)===label);assert.ok(b,label);return b;},click(label){this.button(label).props.onClick?.();render();},select(){this.all(n=>n.type==='select')[0].props.onChange({target:{value:plan.name}});render();},confirm(value){this.all(n=>n.type==='input')[0].props.onChange({target:{value}});render();},submit(){this.all(n=>n.type==='form')[0].props.onSubmit({preventDefault(){}});render();},unmount(){for(const s of slots)s?.cleanup?.();}};
}
const settle=()=>new Promise(r=>setImmediate(r));

const session={role:'admin',csrf_token:'csrf',scopes:['plans.read','plans.manage']};
const target={...plan,name:'copybasic',version:1};
function setup(list,create,sessionFn=async()=>session){
 const originals={list:api.listPlans,create:api.createPlan,session:api.getSession};
 api.listPlans=list;api.createPlan=create;api.getSession=sessionFn;
 return()=>{api.listPlans=originals.list;api.createPlan=originals.create;api.getSession=originals.session;};
}
async function ready(){const v=mount();await settle();v.render();v.select();v.confirm(target.name);return v;}
test('canonical snapshot, frozen payload/key on ambiguity, replay ignored; success requires exact readback',async()=>{
 let reads=0,calls=[],changed=0;
 const restore=setup(async()=>({data:++reads<3?[{...plan,feature_binding:'ignored',runtime:'ignored'}]:[plan,target]}),async(...args)=>{calls.push(args);if(calls.length===1)throw Error('offline');return{plan:{...target,version:99}};});
 const v=mount({onChanged:()=>changed++});try{await settle();v.select();v.confirm(target.name);v.submit();await settle();assert.equal(calls.length,1);assert.equal(Object.isFrozen(calls[0][1]),true);assert.deepEqual(calls[0][1],{name:target.name,cpu_percent:100,memory_bytes:134217728,tasks_max:64,disk_bytes:16777216,inodes:256});assert.equal(v.all(n=>n.type==='input')[0].props.disabled,true);v.submit();await settle();assert.deepEqual(calls[1],calls[0]);assert.equal(changed,1);assert.match(v.text(),/Đã tạo bản sao copybasic v1; đã xác nhận đúng giới hạn từ danh mục máy chủ./);}finally{v.unmount();restore();}
});
test('backend name/limit validators reject malformed catalog and invalid names',async()=>{
 for(const invalid of ['UPPER','a b','1bad','a'.repeat(65),' padded ']){
 let creates=0;const restore=setup(async()=>({data:[plan]}),async()=>{creates++;});const v=await ready();try{v.confirm(invalid);v.submit();await settle();assert.equal(creates,0);}finally{v.unmount();restore();}}
 for(const bad of [{...plan,disk_bytes:8388609},{...plan,memory_bytes:1},{...plan,cpu_percent:1601},{...plan,name:' bad '},{...plan,version:0}]){
 const restore=setup(async()=>({data:[bad]}),async()=>assert.fail('mutation'));const v=mount();try{await settle();assert.match(v.text(),/Danh mục gói không hợp lệ/);assert.equal(v.button('Tạo bản sao').props.disabled,true);}finally{v.unmount();restore();}}
});
test('preflight rejects changed source version, fields, active status and existing target',async()=>{
 for(const fresh of [[{...plan,version:3}],[{...plan,tasks_max:128}],[{...plan,active:false}],[plan,target]]){
 let reads=0,creates=0;const restore=setup(async()=>({data:++reads===1?[plan]:fresh}),async()=>{creates++;});const v=await ready();try{v.submit();await settle();assert.equal(creates,0);assert.match(v.text(),/đã thay đổi|đã tồn tại/);}finally{v.unmount();restore();}}
});
test('global admin session and both scopes plus matching CSRF required before catalog',async()=>{
 for(const denied of [{...session,role:'customer'},{...session,hosting:{}},{...session,csrf_token:'other'},{...session,scopes:['plans.read']}]){
 let reads=0;const restore=setup(async()=>{reads++;return{data:[plan]};},async()=>assert.fail('mutation'),async()=>denied);const v=mount();try{await settle();assert.equal(reads,0);assert.equal(v.all(n=>n.type==='form').length,0);}finally{v.unmount();restore();}}
 for(const props of [{csrfToken:''},{scopes:['plans.read']},{scopes:['plans.manage']}]){
 let sessions=0;const restore=setup(async()=>assert.fail('catalog'),async()=>assert.fail('mutation'),async()=>{sessions++;return session;});const v=mount(props);try{await settle();assert.equal(sessions,0);assert.equal(v.all(n=>n.type==='form').length,0);}finally{v.unmount();restore();}}
});
test('readback mismatch or failure cannot announce success; known commit retries reads only',async()=>{
 let reads=0,creates=0,changed=0;const restore=setup(async()=>({data:++reads<3?[plan]:[plan,reads===3?{...target,version:2}:target]}),async()=>{creates++;return{plan:target};});
 const v=mount({onChanged:()=>changed++});try{await settle();v.select();v.confirm(target.name);v.submit();await settle();assert.equal(changed,0);assert.doesNotMatch(v.text(),/Đã tạo bản sao/);v.submit();await settle();assert.equal(creates,1);assert.equal(changed,1);}finally{v.unmount();restore();}
});
test('unmount while mutation session or preflight catalog is pending prevents create',async()=>{
 for(const stage of ['session','catalog']){
 let sessions=0,reads=0,finish,creates=0;
 const restore=setup(()=>{reads++;return stage==='catalog'&&reads===2?new Promise(r=>finish=()=>r({data:[plan]})):Promise.resolve({data:[plan]});},async()=>{creates++;return{plan:target};},()=>{sessions++;return stage==='session'&&sessions===2?new Promise(r=>finish=()=>r(session)):Promise.resolve(session);});
 const v=await ready();try{v.submit();await settle();assert.ok(finish);v.unmount();finish();await settle();assert.equal(creates,0);}finally{restore();}}
});
test('session replacement before preflight completion blocks stale create',async()=>{
 let reads=0,finish,creates=0;const restore=setup(()=>++reads===2?new Promise(r=>finish=()=>r({data:[plan]})):Promise.resolve({data:[plan]}),async()=>{creates++;});const v=await ready();try{v.submit();await settle();v.update({csrfToken:'replacement'});finish();await settle();assert.equal(creates,0);}finally{v.unmount();restore();}
});

