import type {AdminProcessInput,AdminProcessResult} from '../api/adminProcessTypes';
export const validBootID=(v:unknown):v is string=>typeof v==='string'&&/^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/.test(v);
export function validAdminProcessResult(v:unknown,input:AdminProcessInput):v is AdminProcessResult{
 if(!v||typeof v!=='object'||Array.isArray(v))return false;const r=v as AdminProcessResult;
 return typeof r.operation_id==='string'&&/^prc_[a-f0-9]{32}$/.test(r.operation_id)&&r.pid===input.pid&&r.start_time_ticks===input.start_time_ticks&&r.boot_id===input.boot_id&&r.signal===input.signal&&Number.isSafeInteger(r.uid)&&r.uid>=1000&&typeof r.username==='string'&&/^[a-z][a-z0-9]{2,23}$/.test(r.username)&&typeof r.account_id==='string'&&/^host_[a-f0-9]{24}$/.test(r.account_id)&&['accepted','signal_delivered','rejected','uncertain'].includes(r.status)&&(r.code===undefined||typeof r.code==='string'&&/^[a-z_]{1,80}$/.test(r.code));
}
