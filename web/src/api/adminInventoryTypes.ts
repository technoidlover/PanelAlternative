export type AdminInventoryKind = 'domains' | 'subdomains' | 'aliases' | 'over-quota' | 'bandwidth';
export type AdminInventoryStatus = 'all' | 'present' | 'absent' | 'fresh' | 'stale';
export interface AdminInventoryParams {
  q?: string;
  status?: AdminInventoryStatus;
  page?: number;
  per_page?: number;
}
export interface AdminInventoryDomain {
  id: string;
  hostname: string;
  kind: 'primary' | 'alias';
  state: 'present' | 'absent';
  created_at: string;
  account_id: string;
  username: string;
  account_hostname: string;
  lifecycle: 'provisioning' | 'ready' | 'deleting' | 'deleted' | 'failed';
}
export interface AdminInventoryCoverage {
  total_accounts: number;
  sampled_accounts: number;
  missing_accounts: number;
  failed_accounts: number;
  stale_accounts: number;
  stale_after_seconds: number;
  evaluated_at: string;
}
export interface AdminInventoryQuota {
  account_id: string;
  username: string;
  account_hostname: string;
  lifecycle: AdminInventoryDomain['lifecycle'];
  disk_used_bytes: number;
  disk_limit_bytes: number;
  inodes_used: number;
  inodes_limit: number;
  sampled_at: string;
  stale: boolean;
  over_disk: boolean;
  over_inodes: boolean;
}
interface InventoryResponseBase {
  available: boolean;
  note: string;
  pagination: { page: number; per_page: number; total: number; total_pages: number };
}
export interface AdminDomainInventoryResponse extends InventoryResponseBase {
  kind: Exclude<AdminInventoryKind, 'over-quota'>;
  data: AdminInventoryDomain[];
}
export interface AdminQuotaInventoryResponse extends InventoryResponseBase {
  kind: 'over-quota';
  data: AdminInventoryQuota[];
  coverage: AdminInventoryCoverage;
}
export type AdminInventoryResponse = AdminDomainInventoryResponse | AdminQuotaInventoryResponse;
