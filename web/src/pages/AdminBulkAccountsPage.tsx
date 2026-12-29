import { useEffect, useRef, useState, type FormEvent } from 'react';
import { api, newIdempotencyKey } from '../api/client';
import type { Account, AccountsResponse, Plan } from '../api/types';
import type { BulkAccountRow } from '../api/adminBulkAccountsTypes';
import { bulkAllowed, BULK_LIMIT, executeBulkRow, freezeBulkAccounts } from '../utils/adminBulkAccounts';
import { validActionAccounts } from '../utils/adminAccountActions';
import { validPlan } from '../utils/plans';
import { useFileNavigation } from '../components/FileNavigationGuard';
import './AdminBulkAccountsPage.css';

interface Props {csrfToken:string;scopes:string[];onChanged?:()=>void}
const labels={waiting:'Chưa gửi',sending:'Đang gửi',polling:'Đang áp dụng',succeeded:'Thành công',failed:'Thất bại',uncertain:'Chưa xác định',skipped:'Đã bỏ qua'};
export function AdminBulkAccountsPage(props:Props){return <BulkSession key={JSON.stringify([props.csrfToken,props.scopes])} {...props}/>;}
function BulkSession({csrfToken,scopes,onChanged}:Props){
  const allowed=bulkAllowed(scopes)&&!!csrfToken;
  const [records,setRecords]=useState<AccountsResponse|null>(null),[plans,setPlans]=useState<Plan[]>([]),[error,setError]=useState('');
  const [query,setQuery]=useState(''),[search,setSearch]=useState(''),[page,setPage]=useState(1),[revision,setRevision]=useState(0),[loading,setLoading]=useState(true);
  const [selected,setSelected]=useState<Record<string,Account>>({}),[target,setTarget]=useState(''),[confirmation,setConfirmation]=useState('');
  const [batch,setBatch]=useState<BulkAccountRow[]|null>(null),[running,setRunning]=useState(false),[pausing,setPausing]=useState(false);
  const rowsRef=useRef<BulkAccountRow[]|null>(null),busy=useRef(false),pause=useRef(false),lifetime=useRef<AbortController|null>(null);
  const {register}=useFileNavigation();
  const leaveGuard=useRef<()=>boolean>(()=>true);
  leaveGuard.current=()=>!busy.current&&!rowsRef.current?.some(r=>r.phase==='uncertain')&&(!Object.keys(selected).length||!!rowsRef.current||window.confirm('Bỏ danh sách tài khoản đang chọn?'));
  useEffect(()=>register(()=>leaveGuard.current()),[register]);
  useEffect(()=>{const c=new AbortController();lifetime.current=c;return()=>{c.abort();lifetime.current=null;};},[]);
  useEffect(()=>{
    const c=new AbortController();setLoading(true);setRecords(null);setError('');
    if(!allowed){setLoading(false);return()=>c.abort();}
    Promise.all([api.listAccounts(c.signal,{q:search,page,per_page:25,status:'all'}),api.listPlans(c.signal)]).then(([a,p])=>{
      if(c.signal.aborted)return;if(!validActionAccounts(a,page)||!Array.isArray(p.data)||!p.data.every(validPlan))throw Error('invalid_response');setRecords(a);setPlans(p.data);
    }).catch(()=>{if(!c.signal.aborted)setError('Không thể đọc danh sách tài khoản và gói. Hãy thử lại.');}).finally(()=>{if(!c.signal.aborted)setLoading(false);});
    return()=>c.abort();
  },[allowed,search,page,revision]);
  const replace=(i:number,row:BulkAccountRow)=>{const next=rowsRef.current!.map((r,n)=>n===i?row:r);rowsRef.current=next;setBatch(next);};
  async function run(frozen:BulkAccountRow[]){
    if(busy.current||!lifetime.current)return;
    const signal=lifetime.current.signal;busy.current=true;pause.current=false;setRunning(true);setPausing(false);setError('');
    try{
      const s=await api.getSession(signal);
      if(s.role!=='admin'||s.hosting||s.csrf_token!==csrfToken||!bulkAllowed(s.scopes))throw Error('session_changed');
      for(let i=0;i<frozen.length;i++){
        if(signal.aborted||pause.current)break;
        const row=rowsRef.current![i];if(!['waiting','uncertain'].includes(row.phase))continue;
        const result=await executeBulkRow(row,api,csrfToken,signal,value=>{if(!signal.aborted)replace(i,value);});
        if(signal.aborted)return;replace(i,result);
        if(result.phase==='uncertain'||result.message?.startsWith('Phiên'))break;
      }
      if(!signal.aborted&&rowsRef.current?.some(r=>r.phase==='succeeded'))onChanged?.();
    }catch{if(!signal.aborted)setError('Phiên hoặc quyền đã thay đổi. Chưa gửi tiếp các tài khoản còn lại.');}
    finally{busy.current=false;if(!signal.aborted){setRunning(false);setPausing(false);}}
  }
  function submit(e:FormEvent){e.preventDefault();const plan=plans.find(p=>p.name===target&&p.active);if(!plan||busy.current||batch||confirmation!==`CHANGE ${Object.keys(selected).length} TO ${target}`)return;
    try{const frozen=freezeBulkAccounts(Object.values(selected),plan,newIdempotencyKey);rowsRef.current=frozen;setBatch(frozen);void run(frozen);}catch(e){setError(e instanceof Error?e.message:'Không thể bắt đầu đợt xử lý.');}}
  const unresolved=batch?.some(r=>['waiting','uncertain','sending','polling'].includes(r.phase));
  return <div className="bulk-accounts"><div className="page-header"><div><h1>Modify/Upgrade Multiple Accounts</h1><p className="page-sub">Đổi gói tối đa {BULK_LIMIT} tài khoản mỗi đợt, xử lý tuần tự và xác nhận riêng từng tác vụ native.</p></div></div>
    {!allowed?<p role="alert">Cần quyền hosting.read, plans.read và hosting.change_plan toàn máy chủ.</p>:<>
    <p className="section-desc">Đổi gói sẽ bỏ quota đĩa riêng để dùng quota gói. Các khóa tài khoản độc lập được giữ lại. Mỗi tài khoản được cập nhật riêng, không có rollback cả đợt. Nếu đóng trang, hãy kiểm tra Task Queue Monitor trước khi làm lại.</p>
    {error?<p role="alert" className="banner error">{error}<button className="btn" disabled={running} onClick={()=>setRevision(v=>v+1)}>Đọc lại danh sách</button></p>:null}
    {!batch?<form onSubmit={submit}>
      <fieldset disabled={loading}><legend className="sr-only">Chọn tài khoản và gói đích</legend>
      <div className="bulk-account-filters"><label htmlFor="bulk-account-search">Tìm tài khoản</label><input id="bulk-account-search" type="search" className="input" value={query} maxLength={128} onKeyDown={e=>{if(e.key==="Enter"&&!e.nativeEvent.isComposing){e.preventDefault();setSearch(query);setPage(1);setRevision(v=>v+1);}}} onChange={e=>setQuery(e.target.value)}/><button className="btn" type="button" onClick={()=>{setSearch(query);setPage(1);setRevision(v=>v+1);}}>Tìm kiếm</button></div>
      {loading?<p role="status">Đang tải tài khoản và gói…</p>:null}
      {records?<><div className="bulk-account-table-wrap"><table className="data-table"><caption>Chọn tối đa {BULK_LIMIT} tài khoản · Đang chọn {Object.keys(selected).length}</caption><thead><tr><th>Chọn</th><th>Tên đăng nhập</th><th>Tên miền</th><th>Gói hiện tại</th><th>Trạng thái</th></tr></thead><tbody>{records.data.map(a=><tr key={a.id}><td><input type="checkbox" aria-label={`Chọn ${a.username}`} checked={!!selected[a.id]} disabled={!['ready','failed'].includes(a.lifecycle)||!Number.isSafeInteger(a.quota_revision)||(!selected[a.id]&&Object.keys(selected).length>=BULK_LIMIT)} onChange={e=>{const checked=e.target.checked;setSelected(old=>{const next={...old};if(checked)next[a.id]=a;else delete next[a.id];return next;});setConfirmation('');}}/></td><td>{a.username}</td><td>{a.hostname}</td><td>{a.plan_name} · v{a.plan_version}</td><td>{a.lifecycle}</td></tr>)}</tbody></table></div>{!records.data.length?<p>Không có tài khoản phù hợp.</p>:null}
      <nav aria-label="Phân trang tài khoản" className="form-actions"><button className="btn" type="button" disabled={page<=1} onClick={()=>setPage(p=>p-1)}>Trang trước</button><span>Trang {page} / {Math.max(1,records.pagination.total_pages)}</span><button className="btn" type="button" disabled={page>=records.pagination.total_pages} onClick={()=>setPage(p=>p+1)}>Trang sau</button></nav></>:null}
      <div className="bulk-account-target"><label htmlFor="bulk-target-plan">Gói đích</label><select id="bulk-target-plan" className="input" value={target} onChange={e=>{setTarget(e.target.value);setConfirmation('');}}><option value="">Chọn gói</option>{plans.filter(p=>p.active).map(p=><option key={p.name} value={p.name}>{p.name} · v{p.version}</option>)}</select>
      {Object.keys(selected).length?<p>Đã chọn: {Object.values(selected).map(a=>a.username).join(', ')}</p>:null}
      <label htmlFor="bulk-confirm">Xác nhận đợt xử lý</label><p id="bulk-confirm-hint">Nhập chính xác <code>CHANGE {Object.keys(selected).length} TO {target||'tên_gói'}</code>.</p><input id="bulk-confirm" className="input" value={confirmation} onChange={e=>setConfirmation(e.target.value)} aria-describedby="bulk-confirm-hint" autoComplete="off"/>
      <button className="btn btn-primary" disabled={!Object.keys(selected).length||!target||confirmation!==`CHANGE ${Object.keys(selected).length} TO ${target}`}>Bắt đầu đổi gói</button></div>
      </fieldset></form>:<section aria-label="Kết quả đổi gói hàng loạt">
      <p role="status">{running?(pausing?'Sẽ tạm dừng sau tài khoản đang xử lý.':'Đang xử lý…'):unresolved?'Đợt xử lý chưa hoàn tất. Tiếp tục để đọc tác vụ đã biết hoặc thử lại cùng yêu cầu.':'Đã kết thúc đợt xử lý.'} · Thành công {batch.filter(r=>r.phase==='succeeded').length} / {batch.length}</p>
      <div className="bulk-account-table-wrap"><table className="data-table"><thead><tr><th>Tài khoản</th><th>Gói đích</th><th>Kết quả</th><th>Tác vụ</th></tr></thead><tbody>{batch.map(row=><tr key={row.account.id}><th scope="row">{row.account.username}</th><td>{row.plan.name} · v{row.plan.version}</td><td>{labels[row.phase]}<small>{row.message}</small></td><td>{row.jobId??'Chưa xác nhận tác vụ'}</td></tr>)}</tbody></table></div>
      <div className="form-actions">{running?<button className="btn" disabled={pausing} onClick={()=>{pause.current=true;setPausing(true);}}>Tạm dừng sau tài khoản này</button>:unresolved?<button className="btn btn-primary" onClick={()=>void run(rowsRef.current!)}>Tiếp tục cùng đợt xử lý</button>:<button className="btn" onClick={()=>{rowsRef.current=null;setBatch(null);setSelected({});setConfirmation('');setRevision(v=>v+1);}}>Tạo đợt xử lý mới</button>}</div>
    </section>}
    </>}
  </div>;
}
