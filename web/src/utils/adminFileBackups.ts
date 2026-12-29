import type { AdminFileBackupResult, AdminFileBackupsResponse, FileBackup, FileBackupArea } from '../api/adminFileBackupTypes';

const object = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object';
const integer = (v: unknown, max: number) => Number.isSafeInteger(v) && (v as number) >= 0 && (v as number) <= max;
export const fileBackupLabelValid = (v: string) => /^[a-z][a-z0-9_]{0,23}$/.test(v) && !/[\r\n]/.test(v);
export const fileBackupAreaValid = (v: unknown): v is FileBackupArea => ['public_html', 'app', 'private'].includes(v as string);
export const fileBackupsAllowed = (scopes: readonly string[], mutation = false) =>
  (scopes.includes('*') || scopes.includes('hosting.read')) && (!mutation || scopes.includes('*') || scopes.includes('backups.manage'));
export const fileBackupConfirmed = (confirmation: string, username: string) => !!username && confirmation === username;
export function validFileBackup(v: unknown, accountId: string, username: string): v is FileBackup {
  return object(v) && typeof v.id === 'string' && /^fbk_[a-f0-9]{24}$/.test(v.id) && v.id.length === 28 &&
    v.account_id === accountId && v.username === username && fileBackupAreaValid(v.area) && typeof v.label === 'string' && fileBackupLabelValid(v.label) &&
    ['ready', 'absent', 'uncertain'].includes(v.status as string) && integer(v.size_bytes, 8388608) && integer(v.entries, 1000) && integer(v.uncompressed_bytes, 33554432) &&
    typeof v.sha256 === 'string' && (v.sha256 === '' || (v.sha256.length === 64 && /^[a-f0-9]{64}$/.test(v.sha256))) &&
    (v.status !== 'ready' || ((v.size_bytes as number) > 0 && v.sha256.length === 64)) &&
    (v.status !== 'absent' || (v.size_bytes === 0 && v.sha256 === '')) &&
    typeof v.created_at === 'string' && /^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?(?:Z|[+-]\d\d:\d\d)$/.test(v.created_at) && Number.isFinite(Date.parse(v.created_at));
}
export function validAdminFileBackups(v: unknown, accountId: string, username: string): v is AdminFileBackupsResponse {
  if (!object(v) || !object(v.limits) || !object(v.capabilities) || !Array.isArray(v.data)) return false;
  const l = v.limits, c = v.capabilities;
  return v.account_id === accountId && v.username === username && l.max_backups === 10 && l.max_archive_bytes === 8388608 &&
    l.max_uncompressed_bytes === 33554432 && l.max_entries === 1000 && c.files_only === true && c.restore_to_private === true &&
    c.overwrite_restore === false && c.download === false && v.data.every(b => validFileBackup(b, accountId, username)) &&
    new Set(v.data.map(b => b.id)).size === v.data.length && v.data.filter(b => b.status !== 'absent').length <= 10;
}
export interface FrozenFileBackupRequest {
  readonly action: 'create' | 'restore' | 'delete'; readonly accountId: string; readonly username: string;
  readonly key: string; readonly backupId?: string;
  readonly input: Readonly<{ confirmation: string; area?: FileBackupArea; label?: string }>;
}
export function freezeFileBackupRequest(action: FrozenFileBackupRequest['action'], accountId: string, username: string, key: string,
  confirmation: string, area: FileBackupArea = 'public_html', label = '', backupId?: string): FrozenFileBackupRequest {
  if (!accountId || !key || !fileBackupConfirmed(confirmation, username) ||
    (action === 'create' ? !fileBackupAreaValid(area) || !fileBackupLabelValid(label) : !backupId || !/^fbk_[a-f0-9]{24}$/.test(backupId) || backupId.length !== 28)) throw new Error('invalid_request');
  return Object.freeze({ action, accountId, username, key, ...(action === 'create' ? {} : { backupId }),
    input: Object.freeze(action === 'create' ? { area, label, confirmation } : { confirmation }) });
}
export function validFileBackupReceipt(v: unknown, r: FrozenFileBackupRequest): v is AdminFileBackupResult {
  if (!object(v) || typeof v.operation_id !== 'string' || !/^fbop_[a-f0-9]{24}$/.test(v.operation_id) || v.operation_id.length !== 29 ||
    v.action !== r.action || !validFileBackup(v.backup, r.accountId, r.username)) return false;
  const b = v.backup;
  return (r.action === 'create' ? b.area === r.input.area && b.label === r.input.label : b.id === r.backupId) &&
    v.status === ({ create: 'ready', restore: 'restored', delete: 'absent' }[r.action]) &&
    b.status === (r.action === 'delete' ? 'absent' : 'ready') && typeof v.restored_path === 'string' &&
    (r.action === 'restore' ? /^private\/recovered_[a-f0-9]{24}$/.test(v.restored_path) && v.restored_path.length === 42 : v.restored_path === '');
}
export function fileBackupObserved(r: FrozenFileBackupRequest, receipt: unknown, list: unknown): boolean {
  if (!validFileBackupReceipt(receipt, r) || !validAdminFileBackups(list, r.accountId, r.username)) return false;
  const b = list.data.find(item => item.id === receipt.backup.id);
  if (r.action === 'delete') return !b || b.status === 'absent';
  return !!b && b.status === 'ready' && (['id', 'account_id', 'username', 'area', 'label', 'size_bytes', 'sha256', 'entries', 'uncompressed_bytes', 'created_at'] as const)
    .every(k => b[k] === receipt.backup[k]);
}
