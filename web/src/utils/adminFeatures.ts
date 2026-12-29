import { ADMIN_FEATURE_KEYS } from '../api/adminFeatureTypes';
import type { AdminFeatureFlags, AdminFeatureList, AdminFeatureListsResponse, AdminFeatureBindingsResponse, CreateAdminFeatureListInput } from '../api/adminFeatureTypes';

export const FEATURE_LABELS = { file_manager: 'Trình quản lý tệp', databases: 'Cơ sở dữ liệu', database_backups: 'Sao lưu cơ sở dữ liệu', domains: 'Tên miền', mail: 'Email', sftp: 'SFTP' };
const record = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v);
const text = (v: unknown): v is string => typeof v === 'string' && !!v.trim() && !/\p{Cc}/u.test(v);
export const validFeatureVersion = (v: unknown): v is string => typeof v === 'string' && /^[a-f0-9]{64}$/.test(v);
export function validFeatureFlags(value: unknown): value is AdminFeatureFlags {
  return record(value) && Object.keys(value).length === ADMIN_FEATURE_KEYS.length && ADMIN_FEATURE_KEYS.every(key => typeof value[key] === 'boolean');
}
export function featureNameError(name: string): string | null {
  return !name.trim() || name !== name.trim() || new TextEncoder().encode(name).length > 100 || /\p{Cc}/u.test(name) ? 'Tên phải gồm 1–100 byte, không có khoảng trắng đầu/cuối hoặc ký tự điều khiển.' : null;
}
export function featureListForm(list?: AdminFeatureList): CreateAdminFeatureListInput {
  return { name: list?.name ?? '', features: Object.fromEntries(ADMIN_FEATURE_KEYS.map(key => [key, list?.features[key] ?? true])) as AdminFeatureFlags };
}
export function validAdminFeatureList(value: unknown): value is AdminFeatureList {
  return record(value) && text(value.id) && typeof value.name === 'string' && !featureNameError(value.name) && validFeatureVersion(value.version) && validFeatureFlags(value.features);
}
export function validAdminFeatureLists(value: unknown): value is AdminFeatureListsResponse {
  if (!record(value) || !Array.isArray(value.data) || !value.data.every(validAdminFeatureList) || new Set(value.data.map(v => v.id)).size !== value.data.length || !Array.isArray(value.definitions)) return false;
  return value.definitions.length === ADMIN_FEATURE_KEYS.length && value.definitions.every(d => record(d) && ADMIN_FEATURE_KEYS.includes(d.key as typeof ADMIN_FEATURE_KEYS[number]) && text(d.label)) && new Set(value.definitions.map(d => d.key)).size === ADMIN_FEATURE_KEYS.length;
}
export function validAdminFeatureBindings(value: unknown): value is AdminFeatureBindingsResponse {
  if (!record(value) || !validFeatureVersion(value.revision) || !Array.isArray(value.data)) return false;
  return value.data.every(b => record(b) && text(b.plan_id) && text(b.plan_name) && Number.isSafeInteger(b.plan_version) && (b.plan_version as number) > 0 && (b.feature_list_id === null || text(b.feature_list_id))) && new Set(value.data.map(b => `${b.plan_id}:${b.plan_version}`)).size === value.data.length;
}
export function featureError(error: unknown): string {
  const status = record(error) ? error.status : undefined;
  if (status === 409) return 'Dữ liệu đã thay đổi hoặc danh sách đang được gán cho gói. Bản nháp được giữ lại; đóng biểu mẫu và làm mới trước khi thử lại.';
  if (status === 401 || status === 403) return 'Phiên hoặc quyền truy cập đã thay đổi. Đăng nhập lại để tiếp tục.';
  return error instanceof Error ? error.message : 'Không thể xác nhận thay đổi. Thử lại cùng yêu cầu hoặc làm mới để kiểm tra.';
}
