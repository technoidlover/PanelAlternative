import type { BrowserSession, Job } from '../api/types';
import { hasActionScope, validActionJob } from './adminAccountActions';

export type AdminDatabaseSection = 'databases' | 'users' | 'backups';
export const ADMIN_DATABASE_SECTIONS: Record<AdminDatabaseSection, string> = {
  databases: 'Cơ sở dữ liệu', users: 'Database users', backups: 'Sao lưu cơ sở dữ liệu',
};
export const databaseSectionScope = (section: AdminDatabaseSection) => ({
  databases: 'hosting.databases', users: 'hosting.database_users', backups: 'hosting.database_backups',
})[section];
export function databaseWorkspaceScopes(props: readonly string[], actual: readonly string[]): string[] {
  return ['hosting.read', 'hosting.databases', 'hosting.database_users', 'hosting.database_backups']
    .filter(scope => hasActionScope(props, scope) && hasActionScope(actual, scope));
}
export function databaseAdminSession(value: unknown, csrfToken: string): value is BrowserSession {
  if (!value || typeof value !== 'object') return false;
  const s = value as BrowserSession;
  return s.role === 'admin' && !s.hosting && !!csrfToken && s.csrf_token === csrfToken &&
    Array.isArray(s.scopes) && s.scopes.every(scope => typeof scope === 'string') && hasActionScope(s.scopes, 'hosting.read');
}
export function databaseJobMatches(job: unknown, accountId: string, jobId: string, section: AdminDatabaseSection): job is Job {
  return validActionJob(job, accountId, jobId) && (section === 'backups'
    ? ['database_backup', 'database_restore', 'database_backup_delete'].includes(job.operation)
    : job.operation === 'apply');
}
export function databaseJobTerminal(job: unknown, accountId: string, jobId: string, section: AdminDatabaseSection): job is Job {
  return databaseJobMatches(job, accountId, jobId, section) && (job.status === 'succeeded' || job.status === 'failed');
}
export const databaseWorkspaceLocked = (busy: boolean, pendingJobId?: string) => busy || !!pendingJobId;
