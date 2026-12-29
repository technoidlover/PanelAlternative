import { ADMIN_EXTENSION_OPERATION_IDS } from '../api/adminExtensionTypes';
import type { AdminExtension, AdminExtensionManifest, AdminExtensionOperation, AdminExtensionsResponse, DeleteAdminExtensionInput, InstallAdminExtensionInput, UpdateAdminExtensionInput } from '../api/adminExtensionTypes';

const record = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v);
const exact = (v: Record<string, unknown>, keys: string[]) => Object.keys(v).length === keys.length && keys.every(k => Object.hasOwn(v, k));
const bytes = (s: string) => new TextEncoder().encode(s).length;
export const validExtensionID = (v: unknown): v is string => typeof v === 'string' && v.length<=32 && !/[\p{Cc}\p{Cf}]/u.test(v) && /^[a-z][a-z0-9-]{2,31}$/.test(v);
export const validExtensionVersion = (v: unknown): v is string => typeof v === 'string' && /^[a-f0-9]{64}$/.test(v);
export const validExtensionOperationID = (v: unknown): v is typeof ADMIN_EXTENSION_OPERATION_IDS[number] => typeof v === 'string' && ADMIN_EXTENSION_OPERATION_IDS.some(id => id === v);
function timestamp(v: unknown): v is string {
  if (typeof v !== 'string' || !/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/.test(v) || !Number.isFinite(Date.parse(v))) return false;
  const [year, month, day] = v.slice(0, 10).split('-').map(Number);
  return month >= 1 && month <= 12 && day >= 1 && day <= new Date(Date.UTC(year, month, 0)).getUTCDate() && Number(v.slice(11, 13)) < 24 && Number(v.slice(14, 16)) < 60 && Number(v.slice(17, 19)) < 60 && (v.endsWith('Z') || (Number(v.slice(-5, -3)) < 24 && Number(v.slice(-2)) < 60));
}
export function extensionManifestError(v: unknown): string | null {
  if (!record(v) || !exact(v, ['id', 'name', 'version', 'description', 'operations'])) return 'Manifest chỉ chứa id, name, version, description và operations.';
  if (!validExtensionID(v.id)) return 'ID phải khớp ^[a-z][a-z0-9-]{2,31}$.';
  if (typeof v.name !== 'string' || !v.name.trim() || bytes(v.name) > 100 || /[\p{Cc}\p{Cf}]/u.test(v.name)) return 'Tên phải gồm 1–100 byte và không có ký tự điều khiển hoặc định dạng ẩn.';
  if (typeof v.version !== 'string' || !/^(0|[1-9]\d{0,5})\.(0|[1-9]\d{0,5})\.(0|[1-9]\d{0,5})$/.test(v.version)) return 'Phiên bản manifest phải có dạng semver x.y.z, mỗi phần tối đa 6 chữ số (ví dụ 1.0.0).';
  if (typeof v.description !== 'string' || bytes(v.description) > 512 || /[\p{Cc}\p{Cf}]/u.test(v.description)) return 'Mô tả tối đa 512 byte và không có ký tự điều khiển hoặc định dạng ẩn.';
  if (!Array.isArray(v.operations) || v.operations.length < 1 || v.operations.length > 10 || !v.operations.every(validExtensionOperationID) || new Set(v.operations).size !== v.operations.length) return 'Chọn ít nhất một thao tác trong 10 thao tác được phép, không trùng lặp.';
  return null;
}
export function validAdminExtensionManifest(v: unknown): v is AdminExtensionManifest { return extensionManifestError(v) === null; }
export function extensionManifestForm(): AdminExtensionManifest { return { id: '', name: '', version: '1.0.0', description: '', operations: [] }; }
export function validAdminExtension(v: unknown): v is AdminExtension {
  return record(v) && validAdminExtensionManifest(v.manifest) && typeof v.enabled === 'boolean' && validExtensionVersion(v.version) && timestamp(v.created_at) && timestamp(v.updated_at);
}
export function validAdminExtensionOperation(v: unknown): v is AdminExtensionOperation {
  return record(v) && validExtensionOperationID(v.id) && typeof v.method === 'string' && /^(GET|POST|PUT|PATCH|DELETE)$/.test(v.method) && typeof v.path === 'string' && /^\/api\/v1\/[a-zA-Z0-9_/{}/:.-]+$/.test(v.path) && typeof v.scope === 'string' && /^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$/.test(v.scope) && typeof v.mutating === 'boolean' && v.mutating === (v.method !== 'GET');
}
export function validAdminExtensions(v: unknown): v is AdminExtensionsResponse {
  return record(v) && Array.isArray(v.data) && v.data.length <= 20 && v.data.every(validAdminExtension) && new Set(v.data.map(p => p.manifest.id)).size === v.data.length && Array.isArray(v.operations) && v.operations.length === 10 && v.operations.every(validAdminExtensionOperation) && new Set(v.operations.map(o => o.id)).size === 10;
}
export function extensionAccess(scopes: readonly string[], mutate = false): boolean {
  const has = (s: string) => scopes.includes('*') || scopes.includes(s);
  return has('plugins.read') && (!mutate || has('plugins.manage'));
}
export type ExtensionPending = { key: string } & (
  { kind: 'install'; input: InstallAdminExtensionInput } |
  { kind: 'update'; id: string; input: UpdateAdminExtensionInput; before: AdminExtension } |
  { kind: 'delete'; id: string; input: DeleteAdminExtensionInput }
);
export function freezeExtensionRequest(pending: ExtensionPending): ExtensionPending {
  const copy: ExtensionPending = structuredClone(pending);
  if (copy.kind === 'install') { Object.freeze(copy.input.manifest.operations); Object.freeze(copy.input.manifest); }
  if (copy.kind === 'update') { Object.freeze(copy.before.manifest.operations); Object.freeze(copy.before.manifest); Object.freeze(copy.before); }
  Object.freeze(copy.input);
  return Object.freeze(copy);
}
function sameManifest(a: AdminExtensionManifest, b: AdminExtensionManifest): boolean {
  return a.id === b.id && a.name === b.name && a.version === b.version && a.description === b.description && a.operations.length === b.operations.length && a.operations.every(id => b.operations.includes(id));
}
export function extensionMutationConfirmed(pending: ExtensionPending, response: AdminExtensionsResponse): boolean {
  if (!validAdminExtensions(response)) return false;
  const plugin = response.data.find(p => p.manifest.id === (pending.kind === 'install' ? pending.input.manifest.id : pending.id));
  if (pending.kind === 'delete') return !plugin;
  if (!plugin) return false;
  if (pending.kind === 'install') return !plugin.enabled && sameManifest(plugin.manifest, pending.input.manifest);
  return plugin.enabled === pending.input.enabled && plugin.version !== pending.input.expected_version && sameManifest(plugin.manifest, pending.before.manifest);
}
export function validExtensionMutationResponse(pending: ExtensionPending, value: unknown): boolean {
  if (!record(value)) return false;
  if (pending.kind === 'delete') return value.id === pending.id && value.status === 'absent';
  if (!validAdminExtension(value.plugin)) return false;
  const p = value.plugin;
  return pending.kind === 'install' ? !p.enabled && sameManifest(p.manifest, pending.input.manifest) : p.manifest.id === pending.id && p.enabled === pending.input.enabled && p.version !== pending.input.expected_version && sameManifest(p.manifest, pending.before.manifest);
}
export function extensionError(error: unknown): string {
  const status = record(error) ? error.status : undefined;
  if (status === 409 || status === 412) return 'Phiên bản CAS đã cũ hoặc ID đã tồn tại. Đóng bản nháp và tải lại trước khi xác nhận yêu cầu mới.';
  if (status === 401 || status === 403) return 'Phiên hoặc quyền truy cập đã thay đổi. Đăng nhập lại để tiếp tục.';
  return error instanceof Error ? error.message : 'Chưa xác nhận được thay đổi. Kiểm tra trạng thái hoặc thử lại cùng yêu cầu.';
}
