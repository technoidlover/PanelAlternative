import type { Account, BrowserSession, PanelPasswordMetadata, TenantFeatures } from '../api/types';
import { ADMIN_FEATURE_KEYS } from '../api/adminFeatureTypes';

export const panelPasswordHint = '16 đến 128 ký tự ASCII hiển thị (! đến ~), không chứa khoảng trắng.';

export function validPanelPassword(password: string): boolean {
  return password.length >= 16 && password.length <= 128 && /^[\x21-\x7e]+$/.test(password);
}

export function validPanelPasswordMetadata(value: unknown): value is PanelPasswordMetadata {
  if (!value || typeof value !== 'object') return false;
  const m = value as PanelPasswordMetadata;
  if (Object.keys(m).sort().join(',') !== 'capabilities,enabled,revision,updated_at') return false;
  const c = m.capabilities;
  return typeof m.enabled === 'boolean' && Number.isInteger(m.revision) && m.revision >= 0 && m.revision <= 2147483646 &&
    (m.revision === 0 ? !m.enabled && m.updated_at === null : typeof m.updated_at === 'string' && Number.isFinite(Date.parse(m.updated_at))) &&
    !!c && Object.keys(c).sort().join(',') === 'admin_password_login,mfa,self_service_recovery,user_password_login' &&
    c.user_password_login === true && typeof c.admin_password_login === 'boolean' && c.mfa === false && c.self_service_recovery === false;
}

export function panelPasswordMutable(account: Pick<Account, 'lifecycle'>): boolean {
  return account.lifecycle !== 'deleting' && account.lifecycle !== 'deleted';
}

export function validTenantFeatures(value: unknown): value is TenantFeatures {
  return !!value && typeof value === 'object' && !Array.isArray(value) && Object.keys(value).length === ADMIN_FEATURE_KEYS.length &&
    ADMIN_FEATURE_KEYS.every(key => Object.prototype.hasOwnProperty.call(value, key) && typeof (value as TenantFeatures)[key] === 'boolean');
}

export const TENANT_SESSION_SCOPES = ['hosting.read', 'hosting.files.read', 'hosting.files.write', 'hosting.runtime', 'hosting.databases', 'hosting.database_users', 'hosting.database_backups', 'hosting.domains', 'hosting.mail_domains', 'hosting.mailboxes', 'hosting.sftp'] as const;

export function validPasswordSession(value: unknown): value is BrowserSession {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return false;
  const session = value as BrowserSession;
  return session.role === 'user' && typeof session.csrf_token === 'string' && /^[a-f0-9]{64}$/.test(session.csrf_token) &&
    Array.isArray(session.scopes) && session.scopes.length >= 1 && session.scopes.length <= TENANT_SESSION_SCOPES.length && new Set(session.scopes).size === session.scopes.length && session.scopes.includes('hosting.read') && session.scopes.every(scope => (TENANT_SESSION_SCOPES as readonly string[]).includes(scope)) &&
    (!Object.prototype.hasOwnProperty.call(session, 'features') || validTenantFeatures(session.features)) &&
    !!session.hosting && !Array.isArray(session.hosting) && typeof session.hosting.id === 'string' && !!session.hosting.id.trim() && typeof session.hosting.username === 'string' && !!session.hosting.username.trim() &&
    !!session.hosting.plan && typeof session.hosting.plan === 'object' && !Array.isArray(session.hosting.plan);
}
