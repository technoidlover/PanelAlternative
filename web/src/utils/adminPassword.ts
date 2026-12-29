import type { AdminPasswordMetadata, BrowserSession } from '../api/types';

const object = (value: unknown): value is Record<string, unknown> =>
  !!value && typeof value === 'object' && !Array.isArray(value);

export function validAdminPasswordSession(value: unknown): value is BrowserSession {
  return object(value) && value.role === 'admin' && typeof value.csrf_token === 'string' &&
    /^[a-f0-9]{64}$/.test(value.csrf_token) && Array.isArray(value.scopes) &&
    value.scopes.every(scope => typeof scope === 'string') && object(value.admin) &&
    typeof value.admin.username === 'string' && value.admin.username.trim().length > 0;
}

export function validAdminPasswordMetadata(value: unknown): value is AdminPasswordMetadata {
  if (!object(value) || Object.keys(value).sort().join(',') !== 'enabled,revision,updated_at,username') return false;
  return typeof value.username === 'string' && value.username.trim().length > 0 &&
    typeof value.enabled === 'boolean' && typeof value.revision === 'number' &&
    Number.isInteger(value.revision) && value.revision >= 1 && value.revision <= 2147483646 &&
    typeof value.updated_at === 'string' && Number.isFinite(Date.parse(value.updated_at));
}
