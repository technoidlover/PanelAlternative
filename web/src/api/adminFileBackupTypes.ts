export type FileBackupArea = 'public_html' | 'app' | 'private';
export interface FileBackup {
  id: string; account_id: string; username: string; area: FileBackupArea; label: string;
  status: 'ready' | 'absent' | 'uncertain'; size_bytes: number; sha256: string;
  entries: number; uncompressed_bytes: number; created_at: string;
}
export interface AdminFileBackupsResponse {
  account_id: string; username: string; data: FileBackup[];
  limits: { max_backups: 10; max_archive_bytes: 8388608; max_uncompressed_bytes: 33554432; max_entries: 1000 };
  capabilities: { files_only: true; restore_to_private: true; overwrite_restore: false; download: false };
}
export interface CreateAdminFileBackupInput { area: FileBackupArea; label: string; confirmation: string }
export interface AdminFileBackupConfirmation { confirmation: string }
export interface AdminFileBackupResult {
  operation_id: string; action: 'create' | 'restore' | 'delete'; status: 'ready' | 'restored' | 'absent';
  backup: FileBackup; restored_path: string;
}
