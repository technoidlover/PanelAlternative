import type { Account, AccountUsage } from '../api/types';
import { hasActionScope, validActionAccount } from './adminAccountActions';

export type AdminAccountSettingsTool = 'quota' | 'password' | 'contact';
export type SettingsAccount = Account & { disk_quota_override_bytes?: number | null; quota_revision?: number };
export const SETTINGS_TITLES: Record<AdminAccountSettingsTool, string> = {
  quota: 'Quota Modification', password: 'Password Modification', contact: 'Modify an Account',
};
export function settingsAllowed(tool: AdminAccountSettingsTool, scopes: readonly string[]): boolean {
  return hasActionScope(scopes, 'hosting.read') && hasActionScope(scopes,
    tool === 'quota' ? 'hosting.quota' : tool === 'password' ? 'hosting.panel_passwords' : 'hosting.modify');
}
export function validQuotaBytes(value: unknown): value is number {
  return typeof value === 'number' && Number.isSafeInteger(value) && (value === 0 || value >= 8 * 1048576 && value <= 8192 * 1048576 && value % 1024 === 0);
}
export function quotaBytesFromMiB(input: string): number | null {
  // Decimal arithmetic avoids silently rounding a fractional byte into a valid quota.
  if (input.length > 32 || !/^\d{1,5}(?:\.\d{1,16})?$/.test(input)) return null;
  const [whole, fraction = ''] = input.split('.');
  const denominator = 10n ** BigInt(fraction.length);
  const numerator = BigInt(whole + fraction) * 1048576n;
  if (numerator % denominator !== 0n) return null;
  const bytes = Number(numerator / denominator);
  // Zero is selected explicitly through Unlimited, never inferred from this finite input.
  return bytes > 0 && validQuotaBytes(bytes) ? bytes : null;
}
export function validQuotaAccount(value: unknown, id?: string): value is SettingsAccount & { quota_revision: number; disk_quota_override_bytes: number | null } {
  if (!validActionAccount(value, id)) return false;
  const a = value as SettingsAccount;
  return typeof a.quota_revision === 'number' && Number.isSafeInteger(a.quota_revision) && a.quota_revision >= 0 && a.quota_revision < Number.MAX_SAFE_INTEGER &&
    (a.disk_quota_override_bytes === null || validQuotaBytes(a.disk_quota_override_bytes));
}
export function effectiveQuota(account: SettingsAccount): number {
  return account.disk_quota_override_bytes ?? account.plan.disk_bytes;
}
export interface FrozenQuotaRequest {
  account: SettingsAccount & { quota_revision: number; disk_quota_override_bytes: number | null };
  input: { expected_revision: number; disk_bytes: number | null };
  key: string;
}
export type SettingsUsage = AccountUsage & { applied_disk_limit_bytes?: number };
export function appliedQuota(usage: SettingsUsage): number | null {
  return validQuotaBytes(usage.applied_disk_limit_bytes) ? usage.applied_disk_limit_bytes : null;
}
export function validSettingsUsage(value: unknown): value is SettingsUsage {
  if (!value || typeof value !== 'object') return false;
  const v = value as SettingsUsage;
  return v.quota_scope === 'account_volume' && v.filesystem_quota === true && v.db_accounting === false && v.mail_accounting === false &&
    validQuotaBytes(v.disk_limit_bytes) &&
    (v.applied_disk_limit_bytes === undefined || validQuotaBytes(v.applied_disk_limit_bytes)) &&
    ['disk_used_bytes', 'inodes_used', 'inodes_limit', 'plan_disk_limit_bytes', 'plan_inodes_limit'].every(key => {
      const n = v[key as keyof AccountUsage]; return typeof n === 'number' && Number.isSafeInteger(n) && n >= (key.endsWith('_used') || key === 'disk_used_bytes' ? 0 : 1);
    }) && typeof v.over_limit === 'boolean' && typeof v.sampled_at === 'string' && Number.isFinite(Date.parse(v.sampled_at));
}
export function quotaObserved(request: FrozenQuotaRequest, value: unknown, usage: unknown): value is SettingsAccount {
  if (!validQuotaAccount(value, request.account.id) || !validSettingsUsage(usage) || value.lifecycle !== 'ready' ||
      value.quota_revision !== request.input.expected_revision + 1 || value.disk_quota_override_bytes !== request.input.disk_bytes ||
      value.plan_name !== request.account.plan_name || value.plan_version !== request.account.plan_version) return false;
  const original = request.account.plan;
  if (!(['cpu_percent', 'memory_bytes', 'tasks_max', 'disk_bytes', 'inodes'] as const).every(k => value.plan[k] === original[k])) return false;
  const locks = request.account.restrictions.filter(r => r !== 'disk_over_limit').sort();
  if (JSON.stringify(value.restrictions.filter(r => r !== 'disk_over_limit').sort()) !== JSON.stringify(locks)) return false;
  const expected = request.input.disk_bytes ?? original.disk_bytes;
  return usage.disk_limit_bytes === expected && appliedQuota(usage) === expected && usage.inodes_limit === original.inodes &&
    usage.plan_disk_limit_bytes === original.disk_bytes && usage.plan_inodes_limit === original.inodes;
}
