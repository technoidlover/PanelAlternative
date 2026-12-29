import type { Account, DatabaseBackup, DatabaseBackupsResponse, DatabasesResponse } from '../api/types';
import { databaseNameError } from './databases';

const validLabel = (label: string) => label.length >= 1 && label.length <= 24 && /^[a-z]/.test(label) && !/[^a-z0-9_]/.test(label);
export const databaseBackupJobLabel = (operation: string): string | undefined => ({
  database_backup: 'Sao lưu DB', database_restore: 'Khôi phục DB mới', database_backup_delete: 'Xóa sao lưu DB',
})[operation];
export const backupDeletable = (backup: DatabaseBackup) => backup.status === 'ready' || backup.status === 'failed';
export const backupDeleteConfirmed = (typed: string, backup: DatabaseBackup) => backupDeletable(backup) && typed === backup.label;

export function backupPolicy(account: Account, scopes: readonly string[], admin: boolean, busy: boolean) {
  const has = (scope: string) => scopes.includes('*') || scopes.includes(scope);
  const remove = admin && has('hosting.read') && has('hosting.database_backups') && !busy && ['ready', 'failed'].includes(account.lifecycle);
  return { write: remove && account.lifecycle === 'ready' && account.restrictions.length === 0, remove };
}

export function backupCreateError(label: string, databaseId: string, databases: DatabasesResponse, response: DatabaseBackupsResponse): string | null {
  if (!validLabel(label)) return 'Nhãn gồm 1–24 ký tự a–z, 0–9 hoặc _, bắt đầu bằng chữ thường.';
  if (response.data.some(backup => backup.label === label)) return 'Nhãn đã được dùng; không tái sử dụng nhãn đã xóa hoặc thất bại.';
  if (response.data.length >= response.limits.max_records || response.data.filter(backup => backup.status !== 'absent').length >= response.limits.max_present) return 'Đã đạt giới hạn bản sao lưu hoặc lịch sử của tài khoản.';
  if (!databases.data.some(database => database.id === databaseId && database.state === 'present' && response.capabilities[database.engine])) return 'Chọn cơ sở dữ liệu hiện có của tài khoản.';
  return null;
}

export function backupRestoreError(name: string, backup: DatabaseBackup, databases: DatabasesResponse): string | null {
  if (backup.status !== 'ready') return 'Chỉ khôi phục bản sao lưu sẵn sàng.';
  if (!validLabel(name)) return 'Tên gồm 1–24 ký tự a–z, 0–9 hoặc _, bắt đầu bằng chữ thường.';
  if (databases.data.length >= 40 || databases.data.filter(database => database.state === 'present').length >= 20) return 'Đã đạt giới hạn cơ sở dữ liệu hoặc lịch sử của tài khoản.';
  return databaseNameError(name, backup.engine, databases.data);
}

export function validBackupDatabaseHistory(value: unknown): value is DatabasesResponse {
  if (!value || typeof value !== 'object') return false;
  const result = value as DatabasesResponse;
  return ['ready', 'failed', 'provisioning', 'deleting', 'deleted'].includes(result.lifecycle) && Array.isArray(result.restrictions) && result.restrictions.every(item => typeof item === 'string') &&
    Array.isArray(result.data) && result.data.length <= 40 && result.data.every(database => database &&
    typeof database.id === 'string' && !!database.id && typeof database.name === 'string' && validLabel(database.name) &&
    typeof database.database_name === 'string' && !!database.database_name && ['postgresql', 'mariadb'].includes(database.engine) && ['present', 'absent'].includes(database.state));
}

export function validDatabaseBackupsResponse(value: unknown): value is DatabaseBackupsResponse {
  if (!value || typeof value !== 'object') return false;
  const result = value as DatabaseBackupsResponse;
  return result.limits?.max_present === 10 && result.limits.max_records === 40 && result.limits.max_archive_bytes === 67108864 &&
    result.capabilities?.postgresql === true && result.capabilities.mariadb === true && result.capabilities.local_only === true &&
    result.capabilities.restore_to_new_database === true && result.capabilities.overwrite_restore === false && result.capabilities.download === false &&
    Array.isArray(result.data) && result.data.length <= result.limits.max_records && result.data.every(backup => backup &&
      typeof backup.id === 'string' && /^bkp_[a-f0-9]{24}$/.test(backup.id) && backup.id.length === 28 &&
      typeof backup.source_database_id === 'string' && !!backup.source_database_id &&
      ['postgresql', 'mariadb'].includes(backup.engine) && typeof backup.source_database_name === 'string' && !!backup.source_database_name &&
      typeof backup.label === 'string' && validLabel(backup.label) && ['queued', 'ready', 'failed', 'deleting', 'absent'].includes(backup.status) &&
      Number.isSafeInteger(backup.size_bytes) && backup.size_bytes >= 0 && backup.size_bytes <= result.limits.max_archive_bytes &&
      typeof backup.sha256 === 'string' && (backup.sha256 === '' || (backup.sha256.length === 64 && /^[a-f0-9]{64}$/.test(backup.sha256))) &&
      (backup.status !== 'ready' || (backup.size_bytes > 0 && backup.sha256.length === 64)) &&
      typeof backup.created_at === 'string' && Number.isFinite(Date.parse(backup.created_at))) &&
    new Set(result.data.map(backup => backup.id)).size === result.data.length && new Set(result.data.map(backup => backup.label)).size === result.data.length &&
    result.data.filter(backup => backup.status !== 'absent').length <= result.limits.max_present;
}
