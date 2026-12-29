export interface AdminProcessInput {pid:number;start_time_ticks:number;boot_id:string;signal:'TERM'|'KILL';confirmation:string}
export interface AdminProcessResult {operation_id:string;pid:number;start_time_ticks:number;boot_id:string;signal:'TERM'|'KILL';uid:number;username:string;account_id:string;status:'accepted'|'signal_delivered'|'rejected'|'uncertain';code?:string}
