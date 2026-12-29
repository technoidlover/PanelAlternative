import type { AdminSystemKind, AdminSystemResponse, AdminSystemSection, AdminSystemStatus } from '../api/adminSystemTypes';

export const ADMIN_SYSTEM_TITLES: Record<AdminSystemKind, string> = {
  network: 'Networking Setup',
  time: 'Server Time',
  software: 'Installed Software',
  security: 'Security Overview',
  certificates: 'SSL/TLS Certificates',
};

type Obj = Record<string, unknown>;
const obj = (value: unknown): value is Obj => value !== null && typeof value === 'object' && !Array.isArray(value);
const encoder = new TextEncoder();
const cell = (value: unknown): value is string => typeof value === 'string' && value.length <= 2048 && encoder.encode(value).byteLength <= 2048;

function timestamp(value: unknown): value is string {
  if (typeof value !== 'string' || !/^\d{4}-\d{2}-\d{2}[Tt](?:[01]\d|2[0-3]):[0-5]\d:[0-5]\d(?:\.\d+)?(?:[Zz]|[+-](?:[01]\d|2[0-3]):[0-5]\d)$/.test(value)) return false;
  const normalized = value.replace('t', 'T').replace('z', 'Z');
  if (!Number.isFinite(Date.parse(normalized))) return false;
  return new Date(`${value.slice(0, 10)}T00:00:00Z`).toISOString().slice(0, 10) === value.slice(0, 10);
}

function section(value: unknown): value is AdminSystemSection {
  return obj(value) && typeof value.id === 'string' && value.id.trim().length > 0
    && typeof value.title === 'string' && typeof value.note === 'string'
    && (value.status === 'ok' || value.status === 'partial' || value.status === 'unavailable')
    && Array.isArray(value.columns) && value.columns.length <= 8 && value.columns.every(v => typeof v === 'string')
    && Array.isArray(value.rows) && value.rows.length <= 64
    && value.rows.every(row => Array.isArray(row) && row.length === (value.columns as string[]).length && row.every(cell));
}

/** Validate the bounded display contract; global-admin authorization belongs to the backend. */
export function validAdminSystemSnapshot(value: unknown, kind: AdminSystemKind): value is AdminSystemResponse {
  return Object.hasOwn(ADMIN_SYSTEM_TITLES, kind) && obj(value) && value.kind === kind
    && timestamp(value.collected_at) && Array.isArray(value.sections) && value.sections.length <= 12
    && value.sections.every(section) && new Set(value.sections.map(s => s.id)).size === value.sections.length;
}

export const validAdminSystem = validAdminSystemSnapshot;

/** Empty is distinct from successful collection, and mixed unavailable sections stay partial. */
export function adminSystemStatus(sections: AdminSystemSection[]): AdminSystemStatus | 'empty' {
  if (!sections.length) return 'empty';
  if (sections.every(s => s.status === 'unavailable')) return 'unavailable';
  return sections.every(s => s.status === 'ok') ? 'ok' : 'partial';
}

export function filterAdminSystemRows(section: AdminSystemSection, query: string): string[][] {
  const term = query.trim().toLocaleLowerCase('vi-VN');
  return section.rows.filter(row => !term || row.some(value => value.toLocaleLowerCase('vi-VN').includes(term)));
}
