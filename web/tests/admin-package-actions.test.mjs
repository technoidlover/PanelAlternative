import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import {fileURLToPath,pathToFileURL} from 'node:url';
import esbuild from 'esbuild';
const temp=fs.mkdtempSync(fileURLToPath(new URL('../node_modules/.package-actions-',import.meta.url)));
const output=path.join(temp,'page.cjs');
await esbuild.build({stdin:{contents:`export {AdminPackageActionsPage as Page} from './src/pages/AdminPackageActionsPage';export {api} from './src/api/client';`,resolveDir:fileURLToPath(new URL('..',import.meta.url))},bundle:true,platform:'node',format:'cjs',outfile:output,loader:{'.css':'empty'},plugins:[{name:'controlled-hooks',setup(build){
 build.onResolve({filter:/^react$/},args=>args.importer.endsWith('AdminPackageActionsPage.tsx')?{path:'hooks',namespace:'package-test'}:undefined);
 build.onLoad({filter:/.*/,namespace:'package-test'},()=>({contents:`export const useState=v=>globalThis.__packageHooks.state(v);export const useRef=v=>globalThis.__packageHooks.ref(v);export const useEffect=(f,d)=>globalThis.__packageHooks.effect(f,d);`}));
}}]});
const {Page,api}=await import(pathToFileURL(output).href);
const realDelete=api.deletePlan;
test.after(()=>{delete globalThis.__packageHooks;fs.rmSync(temp,{recursive:true,force:true});});
const plan={name:'testpackage',version:2,active:true,cpu_percent:100,memory_bytes:134217728,tasks_max:64,disk_bytes:16777216,inodes:256};
const nodes=t=>!t||typeof t!=='object'?[]:Array.isArray(t)?t.flatMap(nodes):[t,...nodes(t.props?.children)];
const text=t=>t==null||typeof t==='boolean'?'':typeof t!=='object'?String(t):Array.isArray(t)?t.map(text).join(''):text(t.props?.children);
function mount(overrides={}){
 const slots=[],effects=[];let index=0,dirty=true,tree;const props={action:'package-delete',csrfToken:'csrf',scopes:['plans.read','plans.manage'],...overrides};
 const hooks={state(initial){const i=index++;if(!(i in slots))slots[i]=typeof initial==='function'?initial():initial;return[slots[i],v=>{slots[i]=typeof v==='function'?v(slots[i]):v;dirty=true;}];},ref(initial){const i=index++;if(!(i in slots))slots[i]={current:initial};return slots[i];},effect(fn,deps){const i=index++,prev=slots[i];if(!prev||deps.some((d,j)=>!Object.is(d,prev.deps[j]))){slots[i]={deps,cleanup:prev?.cleanup};effects.push(()=>{slots[i].cleanup?.();slots[i].cleanup=fn();});}}};
 const render=()=>{globalThis.__packageHooks=hooks;let limit=25;while(dirty){assert.ok(limit--);dirty=false;index=0;tree=Page(props);effects.splice(0).forEach(f=>f());}return tree;};
 render();return{render,update(p){Object.assign(props,p);dirty=true;render();},all:p=>nodes(render()).filter(p),text:()=>text(render()),button(label){const b=nodes(render()).find(n=>n.type==='button'&&text(n)===label);assert.ok(b,label);return b;},click(label){this.button(label).props.onClick?.();render();},select(){this.all(n=>n.type==='select')[0].props.onChange({target:{value:plan.name}});render();},confirm(value){this.all(n=>n.type==='input')[0].props.onChange({target:{value}});render();},submit(){this.all(n=>n.type==='form')[0].props.onSubmit({preventDefault(){}});render();},unmount(){for(const s of slots)s?.cleanup?.();}};
}
const settle=()=>new Promise(r=>setImmediate(r));
test('delete API encodes name, sends exact version/confirmation/CSRF/idempotency and rejects false success',async()=>{
 const old=globalThis.fetch,calls=[];let result={name:plan.name,version:2,deleted:true};globalThis.fetch=async(url,options)=>{calls.push({url,options});return new Response(JSON.stringify(result),{status:200,headers:{'Content-Type':'application/json'}});};
 try{await realDelete('csrf',plan.name,{expected_version:2,confirm_name:plan.name},'frozen-123');assert.equal(calls[0].options.method,'DELETE');assert.equal(calls[0].options.headers['Idempotency-Key'],'frozen-123');assert.deepEqual(JSON.parse(calls[0].options.body),{expected_version:2,confirm_name:plan.name});
 for(const bad of [{...result,deleted:false},{...result,version:1},{...result,name:'other'},{...result,extra:true},null]){result=bad;await assert.rejects(realDelete('csrf',plan.name,{expected_version:2,confirm_name:plan.name},'frozen-123'),/xóa gói/);}}
 finally{globalThis.fetch=old;}
});
test('exact-name confirmation prevents mutation and ambiguous retry reuses frozen key; success requires fresh absence',async()=>{
 const oldList=api.listPlans,oldDelete=api.deletePlan;let calls=[],listed=0,deleted=false;
 api.listPlans=async()=>{listed++;return{data:deleted?[]:[plan]};};api.deletePlan=async(...args)=>{calls.push(args);if(calls.length===1)throw Error('network');deleted=true;return{name:plan.name,version:2,deleted:true};};
 const view=mount();try{await settle();view.select();view.confirm('wrong');view.submit();assert.equal(calls.length,0);view.confirm(plan.name);view.submit();await settle();assert.equal(calls.length,1);assert.match(view.text(),/Chưa xác định/);assert.equal(view.all(n=>n.type==='select')[0].props.disabled,true);view.click('Thử lại cùng yêu cầu');await settle();assert.equal(calls.length,2);assert.deepEqual(calls[1],calls[0]);assert.equal(listed,2);assert.match(view.text(),/danh mục máy chủ đã được đọc lại/);}finally{view.unmount();api.listPlans=oldList;api.deletePlan=oldDelete;}
});
test('known commit plus failed readback retries GET only; denied identity has no destructive form',async()=>{
 const oldList=api.listPlans,oldDelete=api.deletePlan;let calls=0,reads=0;api.listPlans=async()=>{reads++;if(reads===2)throw Error('offline');return{data:reads===1?[plan]:[]};};api.deletePlan=async()=>{calls++;return{name:plan.name,version:2,deleted:true};};
 const view=mount();try{await settle();view.select();view.confirm(plan.name);view.submit();await settle();assert.match(view.text(),/không gửi lại lệnh xóa/);view.click('Đọc lại danh mục');await settle();assert.equal(calls,1);assert.equal(reads,3);assert.match(view.text(),/Đã xóa gói/);}finally{view.unmount();api.listPlans=oldList;api.deletePlan=oldDelete;}
 const denied=mount({scopes:['plans.read']});try{await settle();assert.equal(denied.all(n=>n.type==='form').length,0);assert.match(denied.text(),/Cần quyền/);}finally{denied.unmount();}
});

test('credential replacement drops frozen deletion and ignores completion from the previous identity',async()=>{
 const oldList=api.listPlans,oldDelete=api.deletePlan;let finish;api.listPlans=async()=>({data:[plan]});api.deletePlan=()=>new Promise(resolve=>{finish=resolve;});
 const view=mount();try{await settle();view.select();view.confirm(plan.name);view.submit();assert.ok(finish);view.update({csrfToken:'replacement'});await settle();finish({name:plan.name,version:2,deleted:true});await settle();assert.doesNotMatch(view.text(),/Đã xóa gói|Thử lại cùng yêu cầu|Đọc lại danh mục/);assert.equal(view.all(n=>n.type==='select')[0].props.value,'');assert.equal(view.button('Làm mới').props.disabled,false);}finally{view.unmount();api.listPlans=oldList;api.deletePlan=oldDelete;}
});

test('create editor cannot be reset by header refresh; stale child callbacks cannot erase a replacement draft',async()=>{
 const old=api.listPlans;api.listPlans=async()=>({data:[plan]});const view=mount({action:'package-create'});
 try{await settle();assert.equal(view.all(n=>n.type==='button'&&text(n)==='Làm mới').length,0);const editor=view.all(n=>typeof n.type==='function'&&n.type.name==='PlanEditor')[0];view.update({csrfToken:'replacement'});await settle();editor.props.onSaved(plan);assert.doesNotMatch(view.text(),/Đã tạo gói/);const current=view.all(n=>typeof n.type==='function'&&n.type.name==='PlanEditor')[0];assert.equal(current.props.csrfToken,'replacement');}finally{view.unmount();api.listPlans=old;}
});
