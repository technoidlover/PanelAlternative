import type { AdminKey, AdminKeysParams, AdminKeysResponse, CreateAdminKeyInput } from '../api/adminKeysTypes';
export const ADMIN_KEY_SCOPES = ['*', 'panel.login', 'admin.autologin', 'server.read', 'server.manage', 'server.processes.kill', 'dns.read', 'dns.manage', 'features.manage', 'backups.manage', 'ssl.manage', 'plugins.read', 'plugins.manage', 'plans.read', 'plans.manage', 'hosting.read', 'hosting.create', 'hosting.modify', 'hosting.runtime', 'hosting.databases', 'hosting.database_users', 'hosting.database_backups', 'hosting.panel_passwords', 'hosting.quota', 'hosting.domains', 'hosting.mail_domains', 'hosting.mailboxes', 'hosting.sftp', 'hosting.files.read', 'hosting.files.write', 'hosting.change_plan', 'hosting.suspend', 'hosting.admin_suspend', 'hosting.delete', 'hosting.autologin', 'keys.manage'] as const;
export const BOUND_KEY_SCOPES = ['hosting.read', 'hosting.runtime', 'hosting.databases', 'hosting.database_users', 'hosting.files.read', 'hosting.files.write'];
export function manageableKeyID(id: string): boolean { return id.startsWith('key_'); }
export interface AdminKeyForm { name: string; scopes: string[]; cidrs: string; expiry: string; noExpiry: boolean }
export function localExpiry(iso: string): string {
  const d = new Date(iso);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth()+1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}.${String(d.getMilliseconds()).padStart(3, '0')}`;
}
export function adminKeyForm(key?: AdminKey): AdminKeyForm { return { name: key?.name ?? '', scopes: key ? [...key.scopes] : [], cidrs: key?.cidrs.join('\n') ?? '', expiry: key?.expires_at ? localExpiry(key.expires_at) : '', noExpiry: !key?.expires_at }; }
export function validCIDR(value: string): boolean {
  const parts = value.split('/'); if (parts.length !== 2 || !/^\d{1,3}$/.test(parts[1])) return false;
  const [ip, prefix] = parts; const bits = Number(prefix);
  if (ip.includes(':')) {
    if (bits > 128 || ip.includes('%') || !/^[\da-f:.]+$/i.test(ip)) return false;
    // URL's IPv6 parser rejects malformed groups, compression and dotted suffixes.
    try { return new URL(`http://[${ip}]/`).hostname.startsWith('['); } catch { return false; }
  }
  return bits <= 32 && ip.split('.').length === 4 && ip.split('.').every(n => /^(0|[1-9]\d{0,2})$/.test(n) && Number(n) <= 255);
}
export function validateAdminKeyForm(form: AdminKeyForm, scopes: string[], bound = false, now = Date.now()): string | null {
  if (!form.name.trim() || new TextEncoder().encode(form.name).length > 100 || /\p{Cc}/u.test(form.name)) return 'Tên phải gồm 1–100 byte và không có ký tự điều khiển.';
  if (!form.scopes.length || form.scopes.length > 20 || new Set(form.scopes).size !== form.scopes.length) return 'Chọn từ 1 đến 20 quyền khác nhau.';
  if (form.scopes.some(s => !(ADMIN_KEY_SCOPES as readonly string[]).includes(s) || !(scopes.includes('*') || scopes.includes(s)) || (bound && !BOUND_KEY_SCOPES.includes(s)))) return 'Không thể cấp quyền đã chọn.';
  const cidrs = form.cidrs.split(/\r?\n/).map(s => s.trim()).filter(Boolean);
  if (!cidrs.length || cidrs.length > 32 || cidrs.some(c => !validCIDR(c))) return 'Nhập từ 1 đến 32 CIDR hợp lệ, mỗi dòng một CIDR (ví dụ 192.0.2.1/32).';
  if (!form.noExpiry && (!/^\d{4}-\d\d-\d\dT\d\d:\d\d/.test(form.expiry) || !Number.isFinite(new Date(form.expiry).getTime()) || new Date(form.expiry).getTime() <= now)) return 'Thời hạn phải ở tương lai.';
  return null;
}
export function adminKeyInput(form: AdminKeyForm, scopes: string[], bound = false): CreateAdminKeyInput {
  const error = validateAdminKeyForm(form, scopes, bound); if (error) throw new Error(error);
  return { name: form.name, scopes: [...form.scopes], cidrs: form.cidrs.split(/\r?\n/).map(s => s.trim()).filter(Boolean), expires_at: form.noExpiry ? null : new Date(form.expiry).toISOString() };
}
// Require a real calendar date and RFC3339 offset; Date.parse alone normalizes
// impossible dates such as February 31 and accepts non-RFC3339 strings.
export function validTokenTimestamp(value: unknown): value is string {
  if (typeof value !== 'string') return false;
  const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2}):(\d{2})(?:\.\d{1,9})?(Z|[+-]\d{2}:\d{2})$/.exec(value);
  if (!m) return false;
  const [, y, month, day, hour, minute, second, zone] = m;
  const year = Number(y), mon = Number(month), d = Number(day);
  const leap = year % 4 === 0 && (year % 100 !== 0 || year % 400 === 0);
  const days = [31, leap ? 29 : 28, 31,30,31,30,31,31,30,31,30,31];
  return mon >= 1 && mon <= 12 && d >= 1 && d <= days[mon-1] && Number(hour) < 24 && Number(minute) < 60 && Number(second) < 60 && (zone === 'Z' || (Number(zone.slice(1,3)) <= 23 && Number(zone.slice(4)) <= 59)) && Number.isFinite(Date.parse(value));
}
export function validAdminKey(value: unknown): value is AdminKey {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return false;
  const k = value as AdminKey;
  const allowed = ['id','name','scopes','cidrs','account_id','expires_at','revoked_at','created_at','status','version'];
  if (Object.keys(k).some(field => !allowed.includes(field))) return false;
  if (typeof k.id !== 'string' || !manageableKeyID(k.id) || k.id.length <= 4 || /\p{Cc}/u.test(k.id) || typeof k.name !== 'string' || !k.name.trim() || new TextEncoder().encode(k.name).length > 100 || /\p{Cc}/u.test(k.name)) return false;
  if (!Array.isArray(k.scopes) || k.scopes.length < 1 || k.scopes.length > 20 || new Set(k.scopes).size !== k.scopes.length || k.scopes.some(s => typeof s !== 'string' || !(ADMIN_KEY_SCOPES as readonly string[]).includes(s))) return false;
  if (!Array.isArray(k.cidrs) || k.cidrs.length < 1 || k.cidrs.length > 32 || k.cidrs.some(s => typeof s !== 'string' || !validCIDR(s))) return false;
  if (k.account_id !== null && (typeof k.account_id !== 'string' || !k.account_id || /\p{Cc}/u.test(k.account_id))) return false;
  if (k.account_id !== null && k.scopes.some(s => !BOUND_KEY_SCOPES.includes(s))) return false;
  if (!validTokenTimestamp(k.created_at) || (k.expires_at !== null && !validTokenTimestamp(k.expires_at)) || (k.revoked_at !== null && !validTokenTimestamp(k.revoked_at)) || typeof k.version !== 'string' || !/^[a-f0-9]{64}$/.test(k.version)) return false;
  if (k.revoked_at !== null) return k.status === 'revoked';
  if (k.status === 'revoked') return false;
  if (k.expires_at === null) return k.status === 'active';
  // Lifecycle is a server-snapshot fact. Comparing with the browser clock can
  // reject a valid response during transit or when the client clock is skewed.
  return k.status === 'active' || k.status === 'expired';
}
export function validAdminKeysResponse(value: unknown, params: AdminKeysParams = {}): value is AdminKeysResponse {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return false;
  const v = value as AdminKeysResponse, p = v.pagination;
  if (Object.keys(v).some(k => !['data','pagination'].includes(k)) || !p || typeof p !== 'object' || Object.keys(p).some(k => !['page','per_page','total','total_pages'].includes(k))) return false;
  if (![p.page,p.per_page].every(n => Number.isSafeInteger(n) && n >= 1) || p.page > 1000000 || p.per_page > 100 || ![p.total,p.total_pages].every(n => Number.isSafeInteger(n) && n >= 0) || p.total_pages !== Math.ceil(p.total / p.per_page)) return false;
  if ((params.page !== undefined && p.page !== params.page) || (params.per_page !== undefined && p.per_page !== params.per_page)) return false;
  const expectedRows = Math.min(p.per_page, Math.max(0, p.total - (p.page-1)*p.per_page));
  if (!Array.isArray(v.data) || v.data.length !== expectedRows || !v.data.every(k => validAdminKey(k)) || new Set(v.data.map(k => k.id)).size !== v.data.length) return false;
  return !params.status || params.status === 'all' || v.data.every(k => k.status === params.status);
}
