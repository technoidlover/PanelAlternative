import type { AdminInventoryKind, AdminInventoryParams, AdminInventoryResponse } from '../api/adminInventoryTypes';

export const ADMIN_INVENTORY_KINDS: readonly AdminInventoryKind[] = ['domains', 'subdomains', 'aliases', 'over-quota', 'bandwidth'];
export const ADMIN_INVENTORY_TITLES: Record<AdminInventoryKind, string> = {
  domains: 'Danh sách tên miền', subdomains: 'Danh sách tên miền con', aliases: 'Danh sách tên miền bí danh',
  'over-quota': 'Tài khoản vượt hạn mức', bandwidth: 'Băng thông tài khoản',
};
export const ADMIN_INVENTORY_UNAVAILABLE: Partial<Record<AdminInventoryKind, string>> = {
  subdomains: 'Chưa hỗ trợ website tên miền con riêng. Hệ thống hiện chỉ lưu tên miền chính và bí danh; bí danh không được coi là website riêng.',
  'over-quota': 'Chưa có mẫu đo sử dụng khả dụng cho các tài khoản phù hợp. Số mẫu thiếu hoặc đọc lỗi được hiển thị bên dưới; không thể kết luận tài khoản có vượt hạn mức hay không.',
  bandwidth: 'Chưa có bộ đếm lưu lượng truyền thực tế. Không thể báo cáo băng thông tài khoản.',
};
const object = (v: unknown): v is Record<string, unknown> => v !== null && typeof v === 'object' && !Array.isArray(v);
const integer = (v: unknown): v is number => typeof v === 'number' && Number.isSafeInteger(v) && v >= 0;
const text = (v: unknown, max: number): v is string => typeof v === 'string' && v.length > 0 && [...v].length <= max && !/[\p{Cc}\p{Cf}\p{Cs}]/u.test(v);
const hostname = (v: unknown): v is string => typeof v === 'string' && v.length <= 253 && v === v.toLowerCase() &&
  v.split('.').length >= 2 && v.split('.').every(label => /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(label));
function timestamp(v: unknown): boolean {
  if (typeof v !== 'string' || v.length > 64) return false;
  const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2}):(\d{2})(?:\.\d+)?(?:Z|[+-](\d{2}):(\d{2}))$/.exec(v);
  if (!m || m[0] !== v) return false;
  const year = +m[1], month = +m[2], day = +m[3];
  const leap = year % 4 === 0 && (year % 100 !== 0 || year % 400 === 0);
  const days = [31, leap ? 29 : 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31];
  return month >= 1 && month <= 12 && day >= 1 && day <= days[month - 1] && +m[4] <= 23 &&
    +m[5] <= 59 && +m[6] <= 59 && +(m[7] ?? 0) <= 23 && +(m[8] ?? 0) <= 59 && Number.isFinite(Date.parse(v));
}

export function validAdminInventoryParams(params: AdminInventoryParams): boolean {
  const page = params.page ?? 1, per = params.per_page ?? 25;
  return Object.keys(params).every(k => ['q', 'status', 'page', 'per_page'].includes(k)) &&
    integer(page) && page >= 1 && page <= 1_000_000 && integer(per) && per >= 1 && per <= 100 &&
    ['all', 'present', 'absent', 'fresh', 'stale'].includes(params.status ?? 'all') &&
    (params.q === undefined || (typeof params.q === 'string' && [...params.q].length <= 128 && !/[\p{Cc}\p{Cs}]/u.test(params.q)));
}
function validKindStatus(kind: AdminInventoryKind, params: AdminInventoryParams): boolean {
  return (kind === 'over-quota' ? ['all', 'fresh', 'stale'] : ['all', 'present', 'absent']).includes(params.status ?? 'all');
}

export function adminInventoryPath(kind: AdminInventoryKind, params: AdminInventoryParams = {}): string {
  if (!ADMIN_INVENTORY_KINDS.includes(kind) || !validAdminInventoryParams(params) || !validKindStatus(kind, params)) throw new Error('invalid_inventory_query');
  const query = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) if (value !== undefined) query.set(key, String(value));
  return `/api/v1/admin/inventory/${encodeURIComponent(kind)}${query.size ? `?${query}` : ''}`;
}

export function validAdminInventoryResponse(value: unknown, kind: AdminInventoryKind, params: AdminInventoryParams = {}): value is AdminInventoryResponse {
  if (!ADMIN_INVENTORY_KINDS.includes(kind) || !validAdminInventoryParams(params) || !validKindStatus(kind, params) || !object(value) || value.kind !== kind ||
      typeof value.available !== 'boolean' || !text(value.note, 2048) || !Array.isArray(value.data) || !object(value.pagination)) return false;
  const p = value.pagination, page = params.page ?? 1, per = params.per_page ?? 25;
  if (p.page !== page || p.per_page !== per || !integer(p.total) || !integer(p.total_pages) || p.total_pages !== Math.ceil(p.total / per)) return false;
  if (kind === 'over-quota') return validQuotaInventory(value, params);
  if (!value.available) return value.data.length === 0 && p.total === 0 && p.total_pages === 0;
  if (kind !== 'domains' && kind !== 'aliases') return false;
  if (value.data.length !== Math.min(per, Math.max(0, p.total - (page - 1) * per))) return false;
  const seen = new Set<string>();
  const hostnames = new Set<string>();
  return Array.from(value.data).every(row => {
    if (!object(row) || !text(row.id, 256) || !text(row.account_id, 256) || !text(row.username, 256) ||
        !hostname(row.hostname) || !hostname(row.account_hostname) || !['primary', 'alias'].includes(row.kind as string) ||
        !['present', 'absent'].includes(row.state as string) || !['provisioning', 'ready', 'deleting', 'deleted', 'failed'].includes(row.lifecycle as string) ||
        !timestamp(row.created_at) ||
        (kind === 'aliases' && row.kind !== 'alias') || (params.status && params.status !== 'all' && row.state !== params.status) || seen.has(row.id) || hostnames.has(row.hostname)) return false;
    seen.add(row.id); hostnames.add(row.hostname);
    return true;
  });
}

function validQuotaInventory(value: Record<string, unknown>, params: AdminInventoryParams): boolean {
  if (!object(value.coverage) || !object(value.pagination) || !Array.isArray(value.data)) return false;
  const c = value.coverage, p = value.pagination;
  if (!integer(c.total_accounts) || !integer(c.sampled_accounts) || !integer(c.missing_accounts) || !integer(c.failed_accounts) || !integer(c.stale_accounts) ||
      c.sampled_accounts + c.missing_accounts + c.failed_accounts !== c.total_accounts || c.stale_accounts > c.sampled_accounts ||
      c.stale_after_seconds !== 120 || !timestamp(c.evaluated_at) || typeof c.evaluated_at !== 'string' ||
      value.available !== (c.total_accounts === 0 || c.sampled_accounts > 0) || !integer(p.total) || p.total > c.sampled_accounts) return false;
  const page = params.page ?? 1, per = params.per_page ?? 25;
  if (value.data.length !== Math.min(per, Math.max(0, p.total - (page - 1) * per))) return false;
  const seen = new Set<string>();
  return Array.from(value.data).every(row => {
    if (!object(row) || !text(row.account_id, 256) || seen.has(row.account_id) || !text(row.username, 256) || !hostname(row.account_hostname) ||
        !['provisioning', 'ready', 'failed'].includes(row.lifecycle as string) || !integer(row.disk_used_bytes) || !integer(row.disk_limit_bytes) ||
        !integer(row.inodes_used) || !integer(row.inodes_limit) || !timestamp(row.sampled_at) || typeof row.sampled_at !== 'string' ||
        typeof row.stale !== 'boolean' || typeof row.over_disk !== 'boolean' || typeof row.over_inodes !== 'boolean') return false;
    const overDisk = row.disk_limit_bytes > 0 && row.disk_used_bytes > row.disk_limit_bytes;
    const overInodes = row.inodes_limit > 0 && row.inodes_used > row.inodes_limit;
    const age = Date.parse(c.evaluated_at as string) - Date.parse(row.sampled_at);
    if ((!overDisk && !overInodes) || row.over_disk !== overDisk || row.over_inodes !== overInodes || age < -30_000 ||
        (Math.abs(age - 120_000) > 1 && row.stale !== (age > 120_000)) || (params.status === 'fresh' && row.stale) || (params.status === 'stale' && !row.stale)) return false;
    seen.add(row.account_id);
    return true;
  });
}
