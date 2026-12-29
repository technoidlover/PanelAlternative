export type AdminServiceAction = 'start' | 'stop' | 'restart' | 'reload';
export type AdminServiceStatus = 'available' | 'unavailable' | 'not_found';
export type AdminServiceActionStatus = 'queued' | 'running' | 'succeeded' | 'failed' | 'uncertain';

export interface AdminService {
  id: string;
  label: string;
  unit: string;
  load: string;
  active: string;
  sub: string;
  enabled: string;
  status: AdminServiceStatus;
  actions?: string[];
}
export interface AdminServicesResponse { data: AdminService[]; collected_at: string }
export interface AdminServiceActionInput { service: string; action: AdminServiceAction; confirmation: string }
export interface AdminServiceActionAccepted { operation_id: string; status: 'queued' }
export interface AdminServiceOperation {
  id: string;
  service: string;
  action: AdminServiceAction;
  status: AdminServiceActionStatus;
  error: string;
  created_at: string;
  updated_at: string;
}
export interface AdminServiceActionsResponse { data: AdminServiceOperation[] }
