import type { ArchivePreview, ArchiveSource } from '../api/types';
import { filePathError } from './files';

export function validArchivePreview(value: ArchivePreview, area: string, path: string, version: string): boolean {
  if (!value || value.area !== area || value.path !== path || value.version !== version || value.format !== 'zip' || !Array.isArray(value.entries) || value.entries.length > 1000 || !Number.isSafeInteger(value.total_bytes)) return false;
  let total = 0; const seen = new Map<string, string>();
  for (const entry of value.entries) {
    if (!entry || typeof entry.path !== 'string' || entry.path.includes(':') || filePathError(entry.path) || seen.has(entry.path) || !['file','directory'].includes(entry.type) || !Number.isSafeInteger(entry.size) || entry.size < 0 || entry.size > 8388608 || entry.type === 'directory' && entry.size !== 0) return false;
    seen.set(entry.path, entry.type); total += entry.size;
  }
  for (const name of seen.keys()) { const parts = name.split('/'); while (parts.length > 1) { parts.pop(); if (seen.get(parts.join('/')) === 'file') return false; } }
  return total === value.total_bytes && total <= 33554432;
}

export function archiveDestinationError(source: string, destination: string, operation: 'compress' | 'extract'): string | null {
  return filePathError(destination) || (destination.includes(':') ? 'Đường dẫn không chứa dấu hai chấm.' : destination === source || destination.startsWith(source + '/') ? 'Đích phải khác nguồn và không nằm trong nguồn.' : operation === 'compress' && !destination.toLowerCase().endsWith('.zip') ? 'Tên archive phải kết thúc bằng .zip.' : null);
}

export function archiveSourcesError(sources: readonly ArchiveSource[], destination: string): string | null {
  if (!Array.isArray(sources) || !sources.length || sources.length>1000 || sources.some(source=>!source || typeof source.path!=='string')) return 'Chọn từ 1 đến 1.000 nguồn hợp lệ.';
  const seen=new Set<string>();const parent=(value:string)=>value.includes('/')?value.slice(0,value.lastIndexOf('/')):'';
  const directory=parent(sources[0].path);
  for(const source of sources) {
    if (!source || typeof source.path!=='string' || source.path.includes(':') || filePathError(source.path) || !/^[a-f0-9]{64}$/.test(source.expected_version) || seen.has(source.path) || parent(source.path)!==directory) return 'Nguồn phải khác nhau, cùng thư mục và có phiên bản hiện tại.';
    const invalid=archiveDestinationError(source.path,destination,'compress');if(invalid)return invalid;
    seen.add(source.path);
  }
  return null;
}
