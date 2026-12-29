import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import {fileURLToPath,pathToFileURL} from 'node:url';
import esbuild from 'esbuild';
const temp=fs.mkdtempSync(fileURLToPath(new URL('../node_modules/.admin-features-',import.meta.url)));
const output=path.join(temp,'page.cjs');
await esbuild.build({stdin:{contents:`export * from './src/utils/adminFeatures'; export * from './src/api/adminFeatureTypes'; export * from './src/pages/AdminFeatureManagerPage'; export {api} from './src/api/client';`,resolveDir:fileURLToPath(new URL('..',import.meta.url))},bundle:true,platform:'node',format:'cjs',outfile:output,loader:{'.css':'empty'},plugins:[{name:'controlled-hooks',setup(build){
 build.onResolve({filter:/^react$/},args=>args.importer.endsWith('AdminFeatureManagerPage.tsx')?{path:'hooks',namespace:'feature-test'}:undefined);
 build.onLoad({filter:/.*/,namespace:'feature-test'},()=>({contents:`export const useState=v=>globalThis.__featureHooks.state(v);export const useRef=v=>globalThis.__featureHooks.ref(v);export const useEffect=(f,d)=>globalThis.__featureHooks.effect(f,d);`}));
}}]});
const m=await import(pathToFileURL(output).href),{api}=m;
test.after(()=>{delete globalThis.__featureHooks;fs.rmSync(temp,{recursive:true,force:true});});
const flags=Object.fromEntries(m.ADMIN_FEATURE_KEYS.map(k=>[k,true]));
const list={id:'fl_1',name:'Standard',features:flags,version:'a'.repeat(64)};
const lists=data=>({definitions:m.ADMIN_FEATURE_KEYS.map(key=>({key,label:key})),data});
const binding={plan_id:'Basic',plan_name:'Basic',plan_version:1,feature_list_id:null};
const bindings=data=>({revision:'b'.repeat(64),data});
const nodes=t=>!t||typeof t!=='object'?[]:Array.isArray(t)?t.flatMap(nodes):typeof t.type==='function'?nodes(t.type(t.props)):[t,...nodes(t.props?.children)];
const text=t=>t==null||typeof t==='boolean'?'':typeof t!=='object'?String(t):Array.isArray(t)?t.map(text).join(''):typeof t.type==='function'?text(t.type(t.props)):text(t.props?.children);
function mount(overrides={}){
 const slots=[],effects=[];let index=0,dirty=true,tree;const props={csrfToken:'csrf',scopes:['features.manage','plans.manage'],...overrides};
 const hooks={state(initial){const i=index++;if(!(i in slots))slots[i]=typeof initial==='function'?initial():initial;return[slots[i],v=>{slots[i]=typeof v==='function'?v(slots[i]):v;dirty=true;}];},ref(initial){const i=index++;if(!(i in slots))slots[i]={current:initial};return slots[i];},effect(fn,deps){const i=index++,prev=slots[i];if(!prev||deps.some((d,j)=>!Object.is(d,prev.deps[j]))){slots[i]={deps,cleanup:prev?.cleanup};effects.push(()=>{slots[i].cleanup?.();slots[i].cleanup=fn();});}}};
 const render=()=>{globalThis.__featureHooks=hooks;let limit=25;while(dirty){assert.ok(limit--);dirty=false;index=0;tree=m.AdminFeatureManagerPage(props);effects.splice(0).forEach(f=>f());}return tree;};
 render();return{render,update(p){Object.assign(props,p);dirty=true;render();},all:p=>nodes(render()).filter(p),text:()=>text(render()),button(label){const b=nodes(render()).find(n=>n.type==='button'&&text(n)===label);assert.ok(b,label);return b;},click(label){const b=this.button(label);assert.equal(!!b.props.disabled,false,label);b.props.onClick?.();render();},input(value){this.all(n=>n.type==='input'&&n.props.type!=='checkbox')[0].props.onChange({target:{value}});render();},select(value){this.all(n=>n.type==='select')[0].props.onChange({target:{value}});render();},submit(){this.all(n=>n.type==='form')[0].props.onSubmit({preventDefault(){}});render();},unmount(){for(const s of slots)s?.cleanup?.();}};
}
const settle=()=>new Promise(r=>setImmediate(r));
const original={...api};
function stub(){api.getAdminFeatureLists=async()=>lists([list]);api.getAdminFeatureBindings=async()=>bindings([binding]);}
test.afterEach(()=>{for(const key of Object.keys(api))if(!(key in original))delete api[key];Object.assign(api,original);});

test('strict six-feature whitelist keeps runtime out and rejects malformed versions, names and flags',()=>{
 assert.equal(m.validAdminFeatureList(list),true);
 for(const change of [{version:'1'},{version:3},{features:{...flags,runtime:false}},{features:{file_manager:true}},{features:{...flags,mail:1}},{name:'a\n'},{name:' padded '},{name:'界'.repeat(34)}])assert.equal(m.validAdminFeatureList({...list,...change}),false,JSON.stringify(change));
 assert.equal(m.featureNameError('界'.repeat(33)),null);assert.ok(m.featureNameError(''));
 assert.equal(m.validAdminFeatureLists(lists([list,list])),false);
 assert.equal(m.validAdminFeatureLists({...lists([]),definitions:[]}),false);
 assert.equal(m.validAdminFeatureBindings(bindings([binding])),true);
 for(const change of [{plan_version:0},{plan_version:'1'},{feature_list_id:''}])assert.equal(m.validAdminFeatureBindings(bindings([{...binding,...change}])),false);
 assert.equal(m.validAdminFeatureBindings(bindings([binding,binding])),false);
 assert.equal(m.validAdminFeatureBindings({...bindings([]),revision:1}),false);
 const form=m.featureListForm(list);form.features.mail=false;assert.equal(list.features.mail,true);
});
test('scope and CSRF guard actions, while recoverable loading does not invent empty data',async()=>{
 let calls=0;api.getAdminFeatureLists=async()=>{calls++;throw Error('offline');};
 const denied=mount({scopes:[]});assert.match(denied.text(),/cần quyền features.manage/);assert.equal(calls,0);denied.unmount();
 const view=mount({scopes:['features.manage'],csrfToken:''});assert.match(view.text(),/Đang tải danh sách/);await settle();assert.match(view.text(),/offline/);assert.doesNotMatch(view.text(),/Chưa có danh sách/);assert.equal(view.button('Tạo danh sách').props.disabled,true);assert.match(view.text(),/plans.manage/);view.unmount();
});
test('ambiguous creation freezes payload and key across retry, then requires valid readback',async()=>{
 stub();let rows=[list],calls=[];api.getAdminFeatureLists=async()=>lists(rows);
 api.createAdminFeatureList=async(...args)=>{calls.push(args);if(calls.length===1)throw Error('network');rows=[list,{...list,id:'fl_new',name:'New'}];};
 const view=mount();try{await settle();view.click('Tạo danh sách');view.input('New');view.submit();await settle();assert.equal(calls.length,1);assert.match(view.text(),/network/);assert.match(view.text(),/cố định/);view.submit();await settle();assert.deepEqual(calls[1],calls[0]);assert.equal(calls[0][0],'csrf');assert.equal(calls[0][1].name,'New');assert.ok(calls[0][2]);assert.match(view.text(),/Đã đọc lại và xác nhận/);assert.equal(view.all(n=>n.type==='form').length,0);}finally{view.unmount();}
});
test('exact delete confirmation and version are mandatory; false readback retains editor',async()=>{
 stub();let calls=[];api.deleteAdminFeatureList=async(...args)=>{calls.push(args);};
 const view=mount();try{await settle();view.all(n=>n.type==='button'&&n.props['aria-label']==='Xóa Standard')[0].props.onClick();view.render();view.input('standard');view.submit();assert.equal(calls.length,0);view.input('Standard');view.submit();await settle();assert.equal(calls.length,1);assert.deepEqual(calls[0].slice(0,3),['csrf','fl_1',{expected_version:list.version,confirmation:'Standard'}]);assert.match(view.text(),/chưa xác nhận thay đổi/);assert.equal(view.all(n=>n.type==='form').length,1);api.getAdminFeatureLists=async()=>lists([]);view.click('Kiểm tra lại trạng thái');await settle();assert.match(view.text(),/Đã đọc lại và xác nhận/);assert.equal(calls.length,1);}finally{view.unmount();}
});
test('binding reset sends explicit null and expected revision; same-plan readback must match',async()=>{
 stub();let rows=[{...binding,feature_list_id:list.id}],calls=[];api.getAdminFeatureBindings=async()=>bindings(rows);api.setAdminFeatureBinding=async(...args)=>{calls.push(args);};
 const view=mount();try{await settle();view.click('Đổi danh sách');view.select('');view.submit();await settle();assert.deepEqual(calls[0][1],{plan_id:'Basic',plan_version:1,feature_list_id:null,expected_revision:'b'.repeat(64)});assert.match(view.text(),/chưa xác nhận thay đổi/);rows=[binding];view.click('Kiểm tra lại trạng thái');await settle();assert.match(view.text(),/Đã đọc lại và xác nhận/);}finally{view.unmount();}
});
test('credential changes and unmount ignore stale mutation completions',async()=>{
 stub();let resolve,changed=0;api.createAdminFeatureList=()=>new Promise(r=>{resolve=r;});
 const view=mount({onChanged:()=>changed++});await settle();view.click('Tạo danh sách');view.input('New');view.submit();view.update({csrfToken:'new-csrf',scopes:[]});resolve();await settle();assert.equal(changed,0);assert.match(view.text(),/cần quyền features.manage/);assert.doesNotMatch(view.text(),/Đã đọc lại và xác nhận/);view.unmount();
});
test('editing sends expected version, preserves conflict draft and retains all six flags',async()=>{
 stub();let calls=[];api.updateAdminFeatureList=async(...args)=>{calls.push(args);throw Object.assign(Error('conflict'),{status:409});};
 const view=mount();try{await settle();view.all(n=>n.type==='button'&&n.props['aria-label']==='Chỉnh sửa Standard')[0].props.onClick();view.render();view.input('Renamed');view.submit();await settle();assert.equal(calls[0][1],list.id);assert.deepEqual(calls[0][2],{name:'Renamed',features:flags,expected_version:list.version});assert.match(view.text(),/Bản nháp được giữ lại/);assert.equal(view.all(n=>n.type==='input'&&n.props.type!=='checkbox')[0].props.value,'Renamed');assert.equal(view.all(n=>n.type==='input'&&n.props.type==='checkbox').length,6);view.submit();await settle();assert.deepEqual(calls[1],calls[0]);}finally{view.unmount();}
});
test('binding inspection is allowed without plans.manage but binding writes are disabled',async()=>{
 stub();let called=0;api.getAdminFeatureBindings=async()=>{called++;return bindings([binding]);};
 const view=mount({scopes:['features.manage']});try{await settle();assert.equal(called,1);assert.match(view.text(),/Basic/);assert.match(view.text(),/kể cả tài khoản giữ phiên bản gói cũ/);assert.equal(view.button('Đổi danh sách').props.disabled,true);assert.match(view.text(),/Runtime ứng dụng luôn được mở cho mọi người dùng/);}finally{view.unmount();}
});
test('malformed readback never reports success and unmount suppresses callbacks',async()=>{
 stub();let created=false,changed=0;api.createAdminFeatureList=async()=>{created=true;};api.getAdminFeatureLists=async()=>created?{data:[]}:lists([list]);
 const view=mount({onChanged:()=>changed++});try{await settle();view.click('Tạo danh sách');view.input('New');view.submit();await settle();assert.equal(changed,0);assert.match(view.text(),/Không đọc được danh sách hợp lệ/);assert.equal(view.all(n=>n.type==='form').length,1);}finally{view.unmount();}
 stub();let resolve;api.createAdminFeatureList=()=>new Promise(r=>{resolve=r;});const unmounted=mount({onChanged:()=>changed++});await settle();unmounted.click('Tạo danh sách');unmounted.input('New');unmounted.submit();unmounted.unmount();resolve();await settle();assert.equal(changed,0);
});
