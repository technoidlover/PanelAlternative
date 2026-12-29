import type { Account, FileContent, FileEntry, FileDeleteGuard } from '../api/types';

export const MAX_FILE_BYTES = 8 * 1024 * 1024;
export const MAX_EDIT_BYTES = 256 * 1024;

export function filePermissions(account: Pick<Account, 'lifecycle'>, scopes: readonly string[], busy: boolean) {
  const scope = (name: string) => scopes.includes('*') || scopes.includes(name);
  const read = scope('hosting.files.read') && !['deleting', 'deleted'].includes(account.lifecycle);
  return { read, write: scope('hosting.files.write') && !busy && ['ready', 'failed'].includes(account.lifecycle) };
}

export function filePathError(path: string, allowRoot = false): string | null {
  if (path === '' && allowRoot) return null;
  const parts = path.split('/');
  const bytes = (text: string) => new TextEncoder().encode(text).length;
  if (!path || bytes(path) > 1024 || parts.length > 32 || /[\\\x00-\x1f\x7f-\x9f]/u.test(path) || /^[A-Za-z]:/.test(path) || parts.some((part) => !part || part === '.' || part === '..' || bytes(part) > 255)) {
    return 'Dùng đường dẫn tương đối, tối đa 1024 byte, 32 phần và 255 byte mỗi tên; không dùng dấu gạch chéo ngược, phần rỗng, . hoặc ...';
  }
  return null;
}

export function childFilePath(parent: string, name: string): string {
  if (name.includes('/') || filePathError(name)) throw new Error('Tên phải là một phần đường dẫn hợp lệ.');
  const path = parent ? `${parent}/${name}` : name;
  const error = filePathError(path);
  if (error) throw new Error(error);
  return path;
}

export function bytesToBase64(bytes: Uint8Array): string {
  let binary = '';
  for (let offset = 0; offset < bytes.length; offset += 32768) binary += String.fromCharCode(...bytes.subarray(offset, offset + 32768));
  return btoa(binary);
}

export function contentBytes(content: FileContent): Uint8Array<ArrayBuffer> {
  if (!/^[a-f0-9]{64}$/.test(content.sha256) || !Number.isInteger(content.size) || content.size < 0 || content.size > MAX_FILE_BYTES) throw new Error('Phản hồi nội dung không hợp lệ.');
  if (typeof content.content_base64 !== 'string' || content.content_base64.length > 4 * Math.ceil(MAX_FILE_BYTES / 3)) throw new Error('Nội dung base64 vượt giới hạn.');
  const binary = atob(content.content_base64);
  if (binary.length !== content.size) throw new Error('Kích thước nội dung không khớp phản hồi API.');
  return Uint8Array.from(binary, (char) => char.charCodeAt(0));
}

export function editableText(bytes: Uint8Array, max = MAX_EDIT_BYTES): string | null {
  if (bytes.length > Math.min(max, MAX_EDIT_BYTES)) return null;
  try {
    // Preserve a UTF-8 BOM so an unchanged edit round-trips exactly.
    const text = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(bytes);
    return text.includes('\0') ? null : text;
  } catch { return null; }
}

export function sortFiles(entries: FileEntry[]): FileEntry[] {
  return [...entries].sort((a, b) => Number(b.type === 'directory') - Number(a.type === 'directory') || a.name.localeCompare(b.name));
}

export function fileDeleteConfirmed(typed: string, entry: FileEntry, hash: string, version?: string): boolean {
  return typed === entry.path && !filePathError(entry.path) && (entry.type === 'directory' || (entry.type === 'file' && (entry.size > MAX_FILE_BYTES ? /^[a-f0-9]{64}$/.test(version ?? '') && !hash : /^[a-f0-9]{64}$/.test(hash) && version === undefined)));
}

export async function prepareFileDelete(entry: FileEntry, read: (path: string) => Promise<{ sha256: string }>): Promise<FileDeleteGuard> {
  if (entry.type === 'directory') return { expected_sha256: '' };
  if (entry.type !== 'file') throw new Error('Không thể xóa mục bị chặn.');
  if (entry.size > MAX_FILE_BYTES) {
    if (!entry.version || !/^[a-f0-9]{64}$/.test(entry.version)) throw new Error('Tệp lớn chưa có version metadata hợp lệ. Làm mới danh sách để thử lại; không đọc nội dung tệp lớn.');
    return { expected_version: entry.version };
  }
  return { expected_sha256: (await read(entry.path)).sha256 };
}

export function fileSize(bytes: number): string {
  return bytes < 1024 ? `${bytes} B` : bytes < 1048576 ? `${(bytes / 1024).toFixed(1)} KiB` : `${(bytes / 1048576).toFixed(1)} MiB`;
}

export function canLeaveFiles(dirty: boolean, pending: boolean, confirm: () => boolean): boolean {
  return !pending && (!dirty || confirm());
}
