export type AdminDNSRecordType = 'A' | 'AAAA' | 'CNAME' | 'MX' | 'NS' | 'TXT' | 'SRV' | 'CAA';
export interface AdminDNSRecord { name: string; type: AdminDNSRecordType; ttl: number; value: string; priority?: number; weight?: number; port?: number; flags?: number; tag?: string }
export interface AdminDNSZone {
  name: string;
  primary_ns: string;
  hostmaster: string;
  serial: number;
  records: AdminDNSRecord[];
}
export interface AdminDNSManagedZone {
  zone: AdminDNSZone;
  version: string;
  applied_version: string;
  status: 'pending' | 'ready' | 'failed' | 'uncertain';
  created_at: string;
  updated_at: string;
}
export interface AdminDNSZonesResponse {
  data: AdminDNSManagedZone[];
  record_types: AdminDNSRecordType[];
  max_zones: number;
  max_records: number;
}
export interface AdminDNSZoneInput { name: string; primary_ns: string; hostmaster: string; records: AdminDNSRecord[] }
export interface AdminDNSZoneUpdateInput extends AdminDNSZoneInput { expected_version: string }
export interface AdminDNSZoneDeleteInput { expected_version: string; confirmation: string }
export interface AdminDNSRecoverInput { confirmation: string }
export interface AdminDNSAccepted { operation_id: string; status: 'queued'; zone_name: string; version: string }
export interface AdminDNSRecoveryAccepted { operation_id: string; status: 'queued'; zone_name: string }
export type AdminDNSOperationStatus = 'queued' | 'running' | 'succeeded' | 'failed' | 'uncertain';
export interface AdminDNSOperation {
  id: string;
  zone_name: string;
  action: 'upsert' | 'delete';
  status: AdminDNSOperationStatus;
  error: string;
  created_at: string;
  updated_at: string;
}
export interface AdminDNSOperationsResponse { data: AdminDNSOperation[] }
export type AdminDNSMutation =
  | { kind: 'create'; name: string; key: string; input: AdminDNSZoneInput }
  | { kind: 'update'; name: string; key: string; input: AdminDNSZoneUpdateInput }
  | { kind: 'delete'; name: string; key: string; input: AdminDNSZoneDeleteInput }
  | { kind: 'recover'; name: string; key: string; id: string; action: 'upsert' | 'delete'; version?: string; input: AdminDNSRecoverInput };

/** Shared client wrappers are integrated by the parent; no direct fetch in the page. */
export interface AdminDNSClient {
  getAdminDNSZones(signal?: AbortSignal): Promise<AdminDNSZonesResponse>;
  getAdminDNSZone(name: string, signal?: AbortSignal): Promise<AdminDNSManagedZone>;
  createAdminDNSZone(csrfToken: string, input: AdminDNSZoneInput, key: string, signal?: AbortSignal): Promise<AdminDNSAccepted>;
  updateAdminDNSZone(csrfToken: string, name: string, input: AdminDNSZoneUpdateInput, key: string, signal?: AbortSignal): Promise<AdminDNSAccepted>;
  deleteAdminDNSZone(csrfToken: string, name: string, input: AdminDNSZoneDeleteInput, key: string, signal?: AbortSignal): Promise<AdminDNSAccepted>;
  getAdminDNSOperations(limit?: number, signal?: AbortSignal): Promise<AdminDNSOperationsResponse>;
  getAdminDNSOperation(id: string, signal?: AbortSignal): Promise<AdminDNSOperation>;
  recoverAdminDNSOperation(csrfToken: string, id: string, input: AdminDNSRecoverInput, key: string, signal?: AbortSignal): Promise<AdminDNSRecoveryAccepted>;
}
