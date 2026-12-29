import type { FileEntry } from '../api/types';

export const FILE_VISIBILITY_STORAGE_KEY = 'hosting-native.files.show-hidden.v1';

export function hasHiddenPath(path: string): boolean {
  return path.split('/').some(segment => segment.startsWith('.'));
}

export function visibleFileEntries(entries: readonly FileEntry[], showHidden: boolean): FileEntry[] {
  return entries.filter(entry => showHidden || !hasHiddenPath(entry.path));
}

export function visibleAncestor(path: string): string {
  const segments = path.split('/').filter(Boolean);
  const hiddenIndex = segments.findIndex(segment => segment.startsWith('.'));
  return segments.slice(0, hiddenIndex === -1 ? segments.length : hiddenIndex).join('/');
}

export function readShowHidden(): boolean {
  try {
    return typeof window !== 'undefined' && window.localStorage.getItem(FILE_VISIBILITY_STORAGE_KEY) === 'true';
  } catch {
    return false;
  }
}

export function saveShowHidden(value: boolean): boolean {
  try {
    if (typeof window === 'undefined') return false;
    window.localStorage.setItem(FILE_VISIBILITY_STORAGE_KEY, value ? 'true' : 'false');
    return true;
  } catch {
    return false;
  }
}
