import {useEffect,useRef,useState,type FormEvent} from 'react';
import {api,hasScope,newIdempotencyKey} from '../api/client';
import {validCSRHostname,type AdminCSR} from '../utils/adminCSR';

export function AdminCSRPage(props:{csrfToken:string;scopes:string[]}) {
 return <CSRForm key={JSON.stringify(props)} {...props}/>;
}
function CSRForm({csrfToken,scopes}:{csrfToken:string;scopes:string[]}) {
 const [hostname,setHostname]=useState(''),[confirmation,setConfirmation]=useState(''),[error,setError]=useState(''),[busy,setBusy]=useState(false),[result,setResult]=useState<AdminCSR>();
 const [frozen,setFrozen]=useState<{input:{hostname:string;confirmation:string};key:string}>();
 const life=useRef<AbortController|null>(null),running=useRef(false);
 useEffect(()=>{const c=new AbortController();life.current=c;return()=>{c.abort();life.current=null}},[]);
 const allowed=!!csrfToken&&hasScope(scopes,'ssl.manage');
 async function send(request:{input:{hostname:string;confirmation:string};key:string}) {
  const lifetime=life.current;if(!allowed||running.current||!lifetime||lifetime.signal.aborted)return;
  const c=new AbortController(),abort=()=>c.abort();lifetime.signal.addEventListener('abort',abort,{once:true});const timer=setTimeout(abort,20000);
  running.current=true;setBusy(true);setError('');setFrozen(request);
  try{const session=await api.getSession(c.signal);if(session.role!=='admin'||session.hosting||session.csrf_token!==csrfToken||!hasScope(session.scopes,'ssl.manage'))throw Error('permission');const value=await api.createAdminCSR(csrfToken,request.input,request.key,c.signal);if(!lifetime.signal.aborted)setResult(value)}
  catch{if(!lifetime.signal.aborted)setError('Chưa xác nhận được CSR. Thử lại sẽ dùng đúng nội dung và mã yêu cầu cũ. Không có private key trong phản hồi.')}
  finally{clearTimeout(timer);lifetime.signal.removeEventListener('abort',abort);running.current=false;if(!lifetime.signal.aborted)setBusy(false)}
 }
 function submit(e:FormEvent){e.preventDefault();if(!allowed||busy||!validCSRHostname(hostname)||confirmation!==hostname)return;void send({input:Object.freeze({hostname,confirmation}),key:newIdempotencyKey()})}
 return <div><div className="page-header"><div><h1>Generate a Certificate Signing Request</h1><p className="page-sub">Tạo CSR ECDSA-P256 cho một hostname. Khóa riêng được giữ ở vùng root; chưa xin chứng chỉ CA, cài SSL hoặc gia hạn.</p></div></div>
 {!allowed?<p role="alert">Cần quyền ssl.manage toàn máy chủ.</p>:null}
 <form className="card" style={{padding:20,maxWidth:720}} onSubmit={submit}><fieldset disabled={!allowed||busy||!!frozen} style={{border:0,padding:0}}><legend>Certificate Signing Request</legend><label style={{display:'grid',gap:8,marginBlock:12}}>Hostname<input className="input" value={hostname} onChange={e=>setHostname(e.target.value)} spellCheck={false} autoComplete="off" placeholder="example.com" maxLength={253}/></label><label style={{display:'grid',gap:8,marginBlock:12}}>Nhập lại hostname để xác nhận<input className="input" value={confirmation} onChange={e=>setConfirmation(e.target.value)} spellCheck={false} autoComplete="off"/></label><button className="btn btn-primary" disabled={!validCSRHostname(hostname)||confirmation!==hostname}>Tạo CSR</button></fieldset></form>
 {busy?<p role="status">Đang tạo hoặc đọc lại CSR…</p>:null}{error?<p role="alert">{error}</p>:null}
 {frozen&&!busy&&!result?<div className="form-actions"><button className="btn" onClick={()=>void send(frozen)}>Thử lại cùng yêu cầu</button><button className="btn" onClick={()=>{setFrozen(undefined);setError('')}}>Chỉnh sửa yêu cầu</button></div>:null}
 {result?<section className="card" style={{padding:20,marginTop:20}}><h2>CSR đã tạo</h2><p>{result.hostname} · {result.id} · {result.algorithm}</p><p>SHA256: <code style={{overflowWrap:'anywhere'}}>{result.sha256}</code></p><label style={{display:'grid',gap:8}}>Public CSR<textarea className="input" aria-label="Public CSR" rows={12} value={result.csr_pem} readOnly spellCheck={false} style={{width:'100%',boxSizing:'border-box',fontFamily:'monospace'}}/></label><p>CSR là dữ liệu public để gửi CA; không phải chứng chỉ đã được CA cấp.</p><button className="btn" onClick={()=>{setResult(undefined);setFrozen(undefined);setConfirmation('')}}>Tạo yêu cầu khác</button></section>:null}
 </div>;
}
