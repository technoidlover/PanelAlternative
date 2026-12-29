import { api } from '../api/client';
import type { FileArea } from '../api/types';
import { childFilePath, filePathError } from './files';

export const EMPTY_FILE_SHA256 = 'e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855';

export function newFilePath(directory: string, name: string): string {
  const input = directory + name;
  if (new TextDecoder('utf-8', { fatal: true }).decode(new TextEncoder().encode(input)) !== input) throw new Error('Tên tệp và thư mục phải là Unicode hợp lệ.');
  if (filePathError(directory, true)) throw new Error('Thư mục phải là đường dẫn tương đối hợp lệ trong vùng dữ liệu.');
  return childFilePath(directory, name);
}

export async function createEmptyFile(csrfToken: string, accountId: string, area: FileArea, directory: string, name: string) {
  const path = newFilePath(directory, name);
  const signal = AbortSignal.timeout(30_000);
  const result = await api.writeFile(csrfToken, accountId, { area, path, content_base64: '', expected_sha256: '' }, signal).catch(error => {
    if (signal.aborted) throw new Error('Hết thời gian chờ tạo tệp. Tệp có thể đã được tạo; hủy hộp thoại và làm mới danh sách để kiểm tra trước khi thử lại.');
    throw error;
  });
  if (result.size !== 0 || result.sha256 !== EMPTY_FILE_SHA256) throw new Error('Phản hồi tạo tệp không khớp tệp rỗng. Tải lại danh sách để kiểm tra trước khi thử lại.');
  return path;
}

export async function createEmptyDirectory(csrfToken: string, accountId: string, area: FileArea, directory: string, name: string) {
  const path = newFilePath(directory, name);
  const signal = AbortSignal.timeout(30_000);
  await api.createDirectory(csrfToken, accountId, area, path, signal).catch(error => {
    if (signal.aborted) throw new Error('Hết thời gian chờ tạo thư mục. Thư mục có thể đã được tạo; hủy hộp thoại và làm mới danh sách để kiểm tra trước khi thử lại.');
    throw error;
  });
  return path;
}
