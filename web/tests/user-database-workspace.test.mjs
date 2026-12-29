import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import {fileURLToPath,pathToFileURL} from 'node:url';
import esbuild from 'esbuild';
const root=fileURLToPath(new URL('..',import.meta.url));
const temp=fs.mkdtempSync(path.join(root,'node_modules/.user-db-workspace-'));
await esbuild.build({stdin:{contents:`export {DatabasesSection,DatabaseList} from './src/components/DatabasesSection';export {DatabaseUsersSection,DatabaseUserList} from './src/components/DatabaseUsersSection';export {UserDatabaseWorkspace} from './src/components/UserDatabaseWorkspace';export {useJobPoller} from './src/hooks/useJobPoller';export {validPasswordSession} from './src/utils/panelPassword';export {reset,render,flushEffects} from 'react';`,resolveDir:root},bundle:true,define:{'process.env.NODE_ENV':'"production"'},platform:'node',format:'cjs',outfile:path.join(temp,'test.cjs'),plugins:[{name:'hooks',setup(build){
 build.onResolve({filter:/^react$/},()=>({path:'hooks',namespace:'test'}));
 build.onLoad({filter:/.*/,namespace:'test'},()=>({contents:`let states=[],cursor=0,effects=[],cleanups=[];
 export function reset(){for(const f of cleanups)f?.();states=[];cursor=0;effects=[];cleanups=[]}
 export function render(component,props){cursor=0;return component(props)}
 export function flushEffects(){const run=effects;effects=[];for(const f of run)f()}
 export function useState(initial){const i=cursor++;if(!(i in states))states[i]=typeof initial==='function'?initial():initial;return [states[i],v=>states[i]=typeof v==='function'?v(states[i]):v]}
 export function useRef(initial){return useState(()=>({current:initial}))[0]}
 export function useId(){return useState('db-test-'+cursor)[0]}
 export function useCallback(fn,deps){const i=cursor++;if(!states[i]||deps.some((v,j)=>v!==states[i].deps[j]))states[i]={fn,deps};return states[i].fn}
 export function useEffect(effect,deps){const i=cursor++;if(!states[i]||!deps||deps.some((v,j)=>v!==states[i][j])){states[i]=deps;effects.push(()=>{cleanups[i]?.();cleanups[i]=effect()})}}` }));
}}]});
const m=await import(pathToFileURL(path.join(temp,'test.cjs')).href);
const originalFetch=globalThis.fetch;
test.afterEach(()=>{m.reset();globalThis.fetch=originalFetch;});
test.after(()=>fs.rmSync(temp,{recursive:true,force:true}));
const account={id:'host/a',username:'owner',lifecycle:'ready',restrictions:[]};
const scopes=['hosting.read','hosting.databases','hosting.database_users'];
const db={id:'db/a',engine:'postgresql',name:'app',database_name:'hn_owner_app',db_user:'hp_owner',state:'present',created_at:'2026-12-05T00:00:00Z'};
const dbs={data:[db],lifecycle:'ready',restrictions:[],connection:{postgresql_socket:'/var/run/postgresql',postgresql_port:5433,mariadb_socket:'/run/mysqld/mysqld.sock'},limits:{password_auth:false,per_tenant_database_cgroup:false}};
const user={id:'dbu_'+'a'.repeat(24),database_id:db.id,engine:'postgresql',name:'app',db_user:'hnu_'+'a'.repeat(24),database_name:db.database_name,state:'present',revision:3,created_at:db.created_at};
const users={data:[user],connection:{authentication:'scram-sha-256',postgresql_socket:'/var/run/postgresql',postgresql_port:5433,public_listener:false},limits:{max_present:10,max_records:40},capabilities:{postgresql:true,mariadb:false,per_user_grants:false,read_write:true}};
const reply=(v,status=200)=>new Response(JSON.stringify(v),{status});
const walk=t=>!t||typeof t!=='object'?[]:Array.isArray(t)?t.flatMap(walk):[t,...walk(t.props?.children)];
const nodes=(t,type)=>walk(t).filter(n=>n.type===type);
const text=t=>t==null||typeof t==='boolean'?'':typeof t!=='object'?String(t):Array.isArray(t)?t.map(text).join(''):text(t.props?.children);
const settle=async()=>{for(let i=0;i<5;i++)await new Promise(r=>setImmediate(r));};
function mount(component,overrides={}){
 m.reset();const jobs=[],busy=[];
 const props={account,scopes,refreshSignal:0,selfService:{csrfToken:'csrf',busy:false,onBusyChange:v=>busy.push(v),onJobCreated:(...v)=>jobs.push(v)},...overrides};
 const render=()=>{const t=m.render(component,props);m.flushEffects();return t;};render();
 return {props,jobs,busy,render,change(type,value,index=0){nodes(render(),type)[index].props.onChange({target:{value}});},submit(index=0){nodes(render(),'form')[index].props.onSubmit({preventDefault(){}});}};
}
function mock(mutate){const calls=[];globalThis.fetch=async(url,options)=>{if(options.method&&options.method!=='GET'){calls.push({url,options});return mutate(url,options);}return reply(url.endsWith('database-engines')?{data:[{id:'postgresql',installed:true},{id:'mariadb',installed:false}]}:url.endsWith('database-users')?users:dbs);};return calls;}

test('password login accepts complete six scopes and legacy sessions, rejects duplicates and unknown grants',()=>{
 const required=['hosting.read','hosting.files.read','hosting.files.write'];const base={role:'user',csrf_token:'a'.repeat(64),hosting:{id:'host',username:'owner',plan:{}},scopes:required};
 for(const extra of [[],['hosting.runtime'],['hosting.runtime','hosting.databases','hosting.database_users']])assert.equal(m.validPasswordSession({...base,scopes:[...required,...extra]}),true);
 for(const grants of [[...required,'hosting.delete'],[...required,'hosting.databases','hosting.databases'],['hosting.files.read','hosting.files.write','hosting.databases']])assert.equal(m.validPasswordSession({...base,scopes:grants}),false);
});

test('own-context scope and CSRF gates protect both component mutations while admin compatibility remains',async()=>{
 mock(()=>reply({},202));
 for(const component of [m.DatabasesSection,m.DatabaseUsersSection]){
  for(const override of [{scopes:['hosting.read']},{selfService:undefined},{selfService:{csrfToken:'',busy:false,onBusyChange(){},onJobCreated(){}}}]){
   const s=mount(component,override);await settle();assert.equal(nodes(s.render(),'form').length,0);
  }
 }
 const denied=mount(m.DatabasesSection,{scopes:[]});await settle();assert.equal(nodes(denied.render(),'form').length,0);
 const admin={csrfToken:'csrf',busy:false,onBusyChange(){},onJobCreated(){}};
 const s=mount(m.DatabasesSection,{admin,selfService:undefined,scopes:[]});await settle();assert.equal(nodes(s.render(),'form').length,1);
});

test('database create validates name and installed engine, encodes own path, prevents duplicate submit and waits for terminal refresh',async()=>{
 let release;const calls=mock(()=>new Promise(r=>release=()=>r(reply({job_id:'job-db',account_id:account.id,status:'queued'},202))));
 const s=mount(m.DatabasesSection);await settle();
 s.change('select','mariadb');s.change('input','shop');s.submit();assert.equal(calls.length,0);
 s.change('select','postgresql');s.change('input','../bad');s.submit();assert.equal(calls.length,0);
 s.change('input','shop');s.submit();s.submit();assert.equal(calls.length,1);
 assert.equal(calls[0].url,'/api/v1/hosting-accounts/host%2Fa/databases');assert.equal(calls[0].options.headers['X-CSRF-Token'],'csrf');assert.ok(calls[0].options.headers['Idempotency-Key']);assert.deepEqual(JSON.parse(calls[0].options.body),{engine:'postgresql',name:'shop'});
 release();await settle();assert.equal(s.jobs.length,1);assert.match(text(s.render()),/Đang chờ/);s.change('input','other');s.submit();assert.equal(calls.length,1);
 s.props.refreshSignal++;s.render();await settle();s.submit();assert.equal(calls.length,2);
});

test('database deletion requires exact physical name and current present record',async()=>{
 const calls=mock(()=>reply({job_id:'delete-db',status:'queued'},202));const s=mount(m.DatabasesSection);await settle();
 walk(s.render()).find(n=>n.type===m.DatabaseList).props.onDelete(db);
 s.change('input','wrong',1);s.submit(1);assert.equal(calls.length,0);
 s.change('input',db.database_name,1);s.submit(1);await settle();assert.equal(calls[0].url,'/api/v1/hosting-accounts/host%2Fa/databases/db%2Fa');assert.equal(calls[0].options.method,'DELETE');
});

test('user create validates selected DB/password, clears secret and replays exact ambiguous request with same key',async()=>{
 let attempt=0;const calls=mock(()=>{if(!attempt++)throw new TypeError('secret echoed');return reply({job_id:'user-job',status:'queued'},202);});
 const s=mount(m.DatabaseUsersSection);await settle();s.change('select',db.id);s.change('input','shop');s.change('input','short',1);s.submit();assert.equal(calls.length,0);
 s.change('input','Safe-Password!12345',1);s.submit();await settle();assert.doesNotMatch(text(s.render()),/secret echoed/);assert.equal(nodes(s.render(),'input').length,0);
 const retry=nodes(s.render(),'button').find(n=>text(n)==='Thử lại cùng yêu cầu');retry.props.onClick();await settle();assert.equal(calls.length,2);assert.equal(calls[0].options.body,calls[1].options.body);assert.equal(calls[0].options.headers['Idempotency-Key'],calls[1].options.headers['Idempotency-Key']);assert.equal(s.jobs.length,1);assert.ok(nodes(s.render(),'input').every(n=>n.props.value!=='Safe-Password!12345'));
});

test('rotate and revoke use current revision, confirmation and safely redact backend errors',async()=>{
 const calls=mock(()=>reply({code:'conflict',error:'Safe-Password!12345'},409));
 const s=mount(m.DatabaseUsersSection);await settle();
 walk(s.render()).find(n=>n.type===m.DatabaseUserList).props.onAction(user,'password');s.change('input','Safe-Password!12345');s.submit();await settle();
 assert.equal(calls[0].url,`/api/v1/hosting-accounts/host%2Fa/database-users/${user.id}/password`);assert.deepEqual(JSON.parse(calls[0].options.body),{password:'Safe-Password!12345',expected_revision:3});assert.doesNotMatch(text(s.render()),/Safe-Password/);
 await settle();
 const current=s.render();
 walk(current).find(n=>n.type===m.DatabaseUserList).props.onAction(user,'delete');s.change('input','wrong');s.submit();assert.equal(calls.length,1);s.change('input',user.db_user);s.submit();await settle();assert.equal(calls[1].options.method,'DELETE');assert.deepEqual(JSON.parse(calls[1].options.body),{expected_revision:3});
});

test('local job poller deduplicates, refreshes on failure as well as success, and cancels on unmount',async()=>{
 const previousWindow=globalThis.window,previousDocument=globalThis.document;const timers=new Map();let id=0;const callbacks=[];const signals=[];
 globalThis.window={setTimeout:fn=>{timers.set(++id,fn);return id;},clearTimeout:i=>timers.delete(i)};
 globalThis.document={hidden:false,addEventListener(){},removeEventListener(){}};
 globalThis.fetch=async(url,options)=>{signals.push(options.signal);return reply({id:'job',account_id:account.id,status:'failed',attempts:1,error:'failure'});};
 try {let hook=m.render(m.useJobPoller,j=>callbacks.push(j));m.flushEffects();hook.trackJob('job',account.id,'Create');hook.trackJob('job',account.id,'Create');assert.equal(timers.size,1);const fn=[...timers.values()][0];timers.clear();fn();await settle();hook=m.render(m.useJobPoller,j=>callbacks.push(j));assert.equal(callbacks.length,1);assert.equal(hook.trackedJobs[0].job.status,'failed');assert.equal(timers.size,0);hook.trackJob('other',account.id,'Delete');assert.equal(timers.size,1);m.reset();assert.equal(timers.size,0);assert.equal(signals[0].aborted,true);}finally{globalThis.window=previousWindow;globalThis.document=previousDocument;}
});
