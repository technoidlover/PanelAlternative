import type { Account, AccountsResponse, Job, MutationAccepted, Plan, SuspensionReason } from '../api/types';
import { validPlan } from './plans';

export type AdminAccountAction = 'change-plan' | 'suspension' | 'terminate';
export const ADMIN_ACCOUNT_ACTION_TITLES: Record<AdminAccountAction, string> = {
  'change-plan': 'Upgrade/Downgrade an Account', suspension: 'Manage Account Suspension', terminate: 'Terminate Accounts',
};
const object = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v);
const text = (v: unknown): v is string => typeof v === 'string' && v.length > 0 && v.length <= 256 && !/[\p{Cc}\p{Cf}\p{Cs}]/u.test(v);
const int = (v: unknown): v is number => typeof v === 'number' && Number.isSafeInteger(v) && v >= 0;
const timestamp = (v: unknown): v is string => typeof v === 'string' && /^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?(?:Z|[+-]\d\d:\d\d)$/.test(v) && Number.isFinite(Date.parse(v));
export const hasActionScope = (scopes: readonly string[], scope: string) => scopes.includes('*') || scopes.includes(scope);
export function accountActionAllowed(action: AdminAccountAction, scopes: readonly string[]): boolean {
  return hasActionScope(scopes, 'hosting.read') && (action !== 'change-plan' || hasActionScope(scopes, 'plans.read')) && hasActionScope(scopes,
    action === 'change-plan' ? 'hosting.change_plan' : action === 'terminate' ? 'hosting.delete' : 'hosting.suspend');
}
export function validActionAccount(v: unknown, id?: string): v is Account {
  return object(v) && text(v.id) && (id === undefined || v.id === id) && text(v.username) && text(v.hostname) &&
    typeof v.email === 'string' && text(v.plan_name) && int(v.plan_version) && v.plan_version > 0 &&
    object(v.plan) && validPlan({ ...v.plan, active: true }) && v.plan.name === v.plan_name && v.plan.version === v.plan_version &&
    ['provisioning', 'ready', 'failed', 'deleting', 'deleted'].includes(v.lifecycle as string) &&
    Array.isArray(v.restrictions) && v.restrictions.every(text) && new Set(v.restrictions).size === v.restrictions.length && timestamp(v.created_at);
}
export function validActionAccounts(v: unknown, page: number, perPage = 25): v is AccountsResponse {
  if (!object(v) || !object(v.pagination) || !Array.isArray(v.data)) return false;
  const p = v.pagination;
  return p.page === page && p.per_page === perPage && int(p.total) && int(p.total_pages) &&
    p.total_pages === Math.ceil(p.total / perPage) && v.data.length === Math.min(perPage, Math.max(0, p.total - (page - 1) * perPage)) &&
    v.data.every(a => validActionAccount(a)) && new Set(v.data.map(a => a.id)).size === v.data.length;
}
export function validActionJob(v: unknown, accountId: string, expectedId?: string, operation?: 'apply' | 'delete'): v is Job {
  return object(v) && text(v.id) && v.id.startsWith('job_') && (expectedId === undefined || v.id === expectedId) &&
    v.account_id === accountId && ['apply', 'delete', 'database_backup', 'database_restore', 'database_backup_delete'].includes(v.operation as string) &&
    (operation === undefined || v.operation === operation) && ['queued', 'running', 'succeeded', 'failed'].includes(v.status as string) &&
    int(v.attempts) && typeof v.error === 'string' && timestamp(v.created_at);
}
export function validActionJobs(v: unknown, accountId: string): v is { data: Job[] } {
  return object(v) && Array.isArray(v.data) && v.data.length <= 50 && v.data.every(j => validActionJob(j, accountId)) &&
    new Set(v.data.map(j => j.id)).size === v.data.length;
}
export function validActionAccepted(v: unknown, accountId: string): v is MutationAccepted {
  return object(v) && typeof v.job_id === 'string' && /^job_[a-zA-Z0-9_-]{1,128}$/.test(v.job_id) &&
    (v.account_id === undefined || v.account_id === accountId) && v.status === 'accepted';
}
export function actionAccountFingerprint(a: Account): string {
  return JSON.stringify([a.id, a.username, a.hostname, a.lifecycle, a.plan_name, a.plan_version, a.plan, [...a.restrictions].sort(), a.disk_quota_override_bytes, a.quota_revision]);
}
export interface FrozenAccountAction {
  action: AdminAccountAction;
  account: Account;
  idempotencyKey: string;
  plan?: Plan;
  reason?: SuspensionReason;
  suspend?: boolean;
}
export function accountActionBlocked(action: AdminAccountAction, account: Account, jobs: readonly Job[]): boolean {
  return account.lifecycle === 'deleted' || account.lifecycle === 'provisioning' ||
    (account.lifecycle === 'deleting' && action !== 'terminate') || jobs.some(j => j.status === 'queued' || j.status === 'running');
}
// Target metadata is updated before the worker runs. This predicate must only be
// used after a validated, account-bound job has reached succeeded.
export function accountActionObserved(request: FrozenAccountAction, account: Account): boolean {
  if (!validActionAccount(account, request.account.id)) return false;
  if (request.action === 'terminate') return account.lifecycle === 'deleted';
  if (account.lifecycle !== 'ready') return false;
  const expected = new Set(request.account.restrictions.filter(r => r !== 'disk_over_limit'));
  if (request.action === 'suspension' && request.reason) {
    if (request.suspend) expected.add(request.reason); else expected.delete(request.reason);
  }
  const actual = account.restrictions.filter(r => r !== 'disk_over_limit');
  if (actual.length !== expected.size || actual.some(r => !expected.has(r))) return false;
  if (request.action === 'suspension') return account.plan_name === request.account.plan_name && account.plan_version === request.account.plan_version;
  const plan = request.plan;
  if (Object.hasOwn(account, 'disk_quota_override_bytes') && account.disk_quota_override_bytes !== null) return false;
  return !!plan && account.plan_name === plan.name && account.plan_version === plan.version &&
    (['cpu_percent', 'memory_bytes', 'tasks_max', 'disk_bytes', 'inodes'] as const).every(field => account.plan[field] === plan[field]);
}
