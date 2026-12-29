import { api } from '../api/client';
import type { FileContent } from '../api/types';
import { bytesToBase64, editableText, MAX_EDIT_BYTES } from './files';

export interface FileEditor {
  content: FileContent;
  original: string;
  text: string;
}

export function editorTextStatus(text: string, maxEditBytes = MAX_EDIT_BYTES) {
  const bytes = new TextEncoder().encode(text);
  return { byteLength: bytes.length, valid: editableText(bytes, maxEditBytes) === text };
}

export async function saveTextFile(csrfToken: string, accountId: string, editor: FileEditor, maxEditBytes = MAX_EDIT_BYTES): Promise<FileEditor> {
  const bytes = new TextEncoder().encode(editor.text);
  if (editableText(bytes, maxEditBytes) !== editor.text) throw new Error('Nội dung sửa phải là UTF-8 không chứa NUL, tối đa 256 KiB theo byte.');
  const result = await api.writeFile(csrfToken, accountId, {
    area: editor.content.area,
    path: editor.content.path,
    content_base64: bytesToBase64(bytes),
    expected_sha256: editor.content.sha256,
  });
  return { content: { ...editor.content, sha256: result.sha256, size: result.size }, original: editor.text, text: editor.text };
}
