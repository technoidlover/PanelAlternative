import type { Account, Plan, MutationAccepted, Job } from '../api/types';
import type { BulkAccountRow, GuardedChangePlanInput } from '../api/adminBulkAccountsTypes';
import { actionAccountFingerprint, accountActionObserved, validActionAccount, validActionAccepted, validActionJob } from './adminAccountActions';
import { validPlan } from './plans';

export const BULK_LIMIT = 25;
export const bulkAllowed = (scopes: readonly string[]) => ['hosting.read','plans.read','hosting.change_plan'].every(s=>scopes.includes('*')||scopes.includes(s));
export function guardedPlanInput(a: Account,p: Plan): GuardedChangePlanInput {
  if(!validActionAccount(a)||!validPlan(p)||!p.active||!Number.isSafeInteger(a.quota_revision)||a.quota_revision! <0)throw Error('Không có trạng thái tài khoản/gói hợp lệ.');
  return {plan_name:p.name,expected_plan_name:a.plan_name,expected_plan_version:a.plan_version,expected_quota_revision:a.quota_revision!,expected_target_version:p.version};
}
export function freezeBulkAccounts(accounts: Account[],plan: Plan,key:()=>string): BulkAccountRow[]{
  if(!accounts.length||accounts.length>BULK_LIMIT||new Set(accounts.map(a=>a.id)).size!==accounts.length)throw Error('Chọn từ 1 đến 25 tài khoản khác nhau.');
  return accounts.map(a=>{guardedPlanInput(a,plan);return {account:structuredClone(a),plan:structuredClone(plan),key:key(),phase:'waiting'};});
}
interface BulkClient {
  getAccount(id:string,signal?:AbortSignal):Promise<Account>;
  changePlanGuarded(csrf:string,id:string,input:GuardedChangePlanInput,key:string,signal?:AbortSignal):Promise<MutationAccepted>;
  getJob(id:string,signal?:AbortSignal):Promise<Job>;
}
function sleep(ms:number,signal:AbortSignal){return new Promise<void>((resolve,reject)=>{
  if(signal.aborted){reject(Error('aborted'));return;}
  const stop=()=>{clearTimeout(timer);reject(Error('aborted'));};
  const timer=setTimeout(()=>{signal.removeEventListener('abort',stop);resolve();},ms);
  signal.addEventListener('abort',stop,{once:true});
});}
// The frozen request/key survives ambiguity. Known jobs are only read, never
// re-posted. Server CAS handles account and target-package races atomically.
export async function executeBulkRow(row:BulkAccountRow,client:BulkClient,csrf:string,signal:AbortSignal,onProgress:(row:BulkAccountRow)=>void):Promise<BulkAccountRow>{
  let next={...row};const ctl=new AbortController();const abort=()=>ctl.abort();signal.addEventListener('abort',abort,{once:true});if(signal.aborted)ctl.abort();const timer=setTimeout(abort,120000);
  try{
    if(!next.jobId){
      if(next.phase==='waiting'){
        const fresh=await client.getAccount(next.account.id,ctl.signal);
        if(!validActionAccount(fresh,next.account.id)||actionAccountFingerprint(fresh)!==actionAccountFingerprint(next.account))return {...next,phase:'skipped',message:'Tài khoản đã thay đổi; chưa gửi yêu cầu.'};
      }
      next={...next,phase:'sending',message:undefined};onProgress(next);
      const accepted=await client.changePlanGuarded(csrf,next.account.id,guardedPlanInput(next.account,next.plan),next.key,ctl.signal);
      if(!validActionAccepted(accepted,next.account.id))throw Error('invalid_acceptance');
      next={...next,jobId:accepted.job_id,phase:'polling'};onProgress(next);
    }
    for(;;){
      const job=await client.getJob(next.jobId!,ctl.signal);
      if(!validActionJob(job,next.account.id,next.jobId,'apply'))throw Error('invalid_job');
      if(job.status==='failed')return {...next,phase:'failed',message:'Tác vụ native thất bại. Kiểm tra tài khoản và Task Queue Monitor trước khi làm lại.'};
      if(job.status==='succeeded'){
        const fresh=await client.getAccount(next.account.id,ctl.signal);
        if(!accountActionObserved({action:'change-plan',account:next.account,plan:next.plan,idempotencyKey:next.key},fresh)||fresh.quota_revision!==next.account.quota_revision!+1)throw Error('unconfirmed_readback');
        return {...next,phase:'succeeded',message:'Đã áp dụng và đọc lại đúng phiên bản gói.'};
      }
      await sleep(1250,ctl.signal);
    }
  }catch(e){
    const status=e&&typeof e==='object'&&'status' in e?Number(e.status):0;
    return {...next,phase:!next.jobId&&[400,401,403,404,409].includes(status)?'failed':'uncertain',message:status===409?'Tài khoản hoặc gói đã thay đổi; máy chủ từ chối yêu cầu.':status===401||status===403?'Phiên hoặc quyền đã thay đổi.':'Chưa xác nhận được kết quả. Tiếp tục cùng yêu cầu để đọc hoặc khôi phục tác vụ; không tạo đợt mới.'};
  }finally{clearTimeout(timer);signal.removeEventListener('abort',abort);}
}
