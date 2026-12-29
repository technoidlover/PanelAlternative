import {useEffect,useRef,useState,type FormEvent} from 'react';
import {api,ApiError,hasScope,newIdempotencyKey} from '../api/client';
import type {DiagnosticProcesses} from '../api/adminDiagnosticsTypes';
import type {AdminProcessInput,AdminProcessResult} from '../api/adminProcessTypes';
import {validBootID} from '../utils/adminProcess';
import {useFileNavigation} from './FileNavigationGuard';

interface Props{data:DiagnosticProcesses;csrfToken:string;scopes:string[];onRefresh:()=>void}
export function AdminProcessControl(props:Props){return <ProcessSession key={JSON.stringify([props.csrfToken,props.scopes])} {...props}/>;}
function ProcessSession({data,csrfToken,scopes,onRefresh}:Props){
 const allowed=hasScope(scopes,'server.processes.kill')&&!!csrfToken;
 const eligible=data.processes.filter(p=>p.uid>=1000&&p.username?.startsWith('hp_')&&Number.isSafeInteger(p.start_time_ticks)&&p.start_time_ticks!>0);
 const [pid,setPid]=useState(''),[signal,setSignal]=useState<'TERM'|'KILL'>('TERM'),[confirmation,setConfirmation]=useState('');
 const [frozen,setFrozen]=useState<{input:AdminProcessInput;key:string}|null>(null),[result,setResult]=useState<AdminProcessResult|null>(null),[busy,setBusy]=useState(false),[error,setError]=useState(''),[rejected,setRejected]=useState(false);
 const life=useRef<AbortController|null>(null),inflight=useRef(false);const {register}=useFileNavigation();const leave=useRef<()=>boolean>(()=>true);
 const unresolved=!!frozen&&!rejected&&result?.status!=='signal_delivered';
 const acknowledge=()=>window.confirm('Kết quả tín hiệu chưa được xác nhận. Đóng theo dõi không hủy yêu cầu đã gửi. Hãy kiểm tra tiến trình và nhật ký trước khi gửi một yêu cầu mới.');
 leave.current=()=>!inflight.current&&(!unresolved||acknowledge());
 useEffect(()=>register(()=>leave.current()),[register]);
 useEffect(()=>{const c=new AbortController();life.current=c;return()=>{c.abort();life.current=null;};},[]);
 async function send(e?:FormEvent){e?.preventDefault();if(inflight.current||!allowed||!life.current||!validBootID(data.boot_id))return;
  const process=eligible.find(p=>String(p.pid)===pid);
  if(!frozen&&(!process||confirmation!==pid))return;
  const request=frozen??{input:{pid:process!.pid,start_time_ticks:process!.start_time_ticks!,boot_id:data.boot_id,signal,confirmation},key:newIdempotencyKey()};
  setFrozen(request);setBusy(true);inflight.current=true;setError('');const abort=life.current.signal;
  const requestController=new AbortController(),cancel=()=>requestController.abort();
  abort.addEventListener('abort',cancel,{once:true});const timer=setTimeout(cancel,15000);
  try{const r=await api.createAdminProcessAction(csrfToken,request.input,request.key,requestController.signal);if(!abort.aborted){setResult(r);setRejected(r.status==='rejected');}}
  catch(e){if(!abort.aborted){setError(e instanceof ApiError&&[400,401,403,404,409,410].includes(e.status)?'Máy chủ từ chối tiến trình hoặc định danh đã thay đổi. Đọc lại danh sách trước khi chọn lại.':'Chưa xác nhận kết quả. Kiểm tra lại cùng yêu cầu; không gửi yêu cầu mới.');setRejected(e instanceof ApiError&&[400,401,403,404,409,410].includes(e.status));}}
  finally{clearTimeout(timer);abort.removeEventListener('abort',cancel);inflight.current=false;if(!abort.aborted)setBusy(false);}
 }
 return <section className="card" aria-labelledby="managed-process-control"><h2 id="managed-process-control">Quản lý tiến trình hosting</h2><p className="section-desc">Chỉ cho phép tiến trình thuộc hosting được quản lý; tiến trình hệ thống được bảo vệ. Tín hiệu đã gửi không đồng nghĩa ứng dụng đã dừng; service có thể tự khởi động lại.</p>
 {!allowed?<p>Chỉ đọc. Cần quyền server.processes.kill để gửi tín hiệu.</p>:!validBootID(data.boot_id)?<p>Không có định danh boot hợp lệ; chưa cho phép gửi tín hiệu.</p>:!eligible.length?<p>Không có tiến trình hosting phù hợp trong mẫu đã đọc.</p>:<form onSubmit={send} className="field"><fieldset disabled={busy||!!frozen} style={{border:0,padding:0,minWidth:0,display:'grid',gap:10}}><label htmlFor="managed-process-pid">Tiến trình</label><select id="managed-process-pid" className="input" value={pid} onChange={e=>{setPid(e.target.value);setConfirmation('');}}><option value="">Chọn PID</option>{eligible.map(p=><option key={`${p.pid}:${p.start_time_ticks}`} value={p.pid}>{p.pid} · {p.username} · {p.comm}</option>)}</select>
 <label htmlFor="managed-process-signal">Tín hiệu</label><select id="managed-process-signal" className="input" value={signal} onChange={e=>setSignal(e.target.value as 'TERM'|'KILL')}><option value="TERM">TERM — yêu cầu kết thúc</option><option value="KILL">KILL — buộc kết thúc</option></select><label htmlFor="managed-process-confirm">Nhập đúng PID để xác nhận</label><input id="managed-process-confirm" className="input" value={confirmation} onChange={e=>setConfirmation(e.target.value)} autoComplete="off" inputMode="numeric"/><button className="btn btn-primary" disabled={!pid||confirmation!==pid}>Gửi tín hiệu</button></fieldset></form>}
 {busy?<p role="status">Đang xác nhận kết quả…</p>:null}{error?<p role="alert">{error}</p>:null}
 {result?<><p role="status">{result.status==='signal_delivered'?'Đã gửi tín hiệu tới đúng định danh tiến trình. Đọc lại danh sách để kiểm tra trạng thái.':result.status==='accepted'?'Đã ghi nhận yêu cầu; chưa xác nhận tín hiệu đã được gửi.':result.status==='uncertain'?'Kết quả chưa xác định; kiểm tra nhật ký máy chủ trước khi thao tác thêm.':'Yêu cầu bị từ chối.'}</p><p>Mã thao tác: <code>{result.operation_id}</code></p></>:null}
 <div className="form-actions">{frozen&&!rejected&&(!result||result.status==='accepted')?<button className="btn" disabled={busy} onClick={()=>void send()}>Kiểm tra lại cùng yêu cầu</button>:null}<button className="btn" disabled={busy} onClick={()=>{if(!unresolved||acknowledge())onRefresh();}}>Đọc lại tiến trình</button></div>
 </section>;
}
