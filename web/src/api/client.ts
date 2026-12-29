import type {
  ServerStatus,
  Account,
  AccountContact,
  AccountUsage,
  AccountsResponse,
  BrowserSession,
  CreateAccountInput,
  ConfigureRuntimeInput,
  CreateDatabaseInput,
  CreateDomainInput,
  DomainsResponse,
  MailDomain,
  MailDomainsResponse,
  DatabaseEngineOption,
  DatabasesResponse,
  HealthResponse,
  Job,
  JobsResponse,
  LoginLinkResponse,
  MutationAccepted,
  PlansResponse,
  Plan,
  CreatePlanInput,
  PublishPlanInput,
  ProblemBody,
  SuspensionReason,
  RuntimeOption,
  FileArea,
  FileContent,
  FilesResponse,
  FileWriteInput,
  FileWritten,
  FileDeleteGuard,
  ArchivePreview,
  ArchiveSource,
  SFTPResponse,
  AddSFTPKeyInput,
} from './types';
import { validArchivePreview, archiveDestinationError, archiveSourcesError } from '../utils/archives';
import { validSFTPResponse } from '../utils/sftp';
import type { DNSLookupResult, DNSLookupType } from './dnsTypes';
import { normalizeDNSDomain, validDNSLookupResult } from '../utils/dnsLookup';
import { validPanelPasswordMetadata, validPasswordSession, validTenantFeatures } from '../utils/panelPassword';
import { validAdminPasswordMetadata, validAdminPasswordSession } from '../utils/adminPassword';
import type { AdminPasswordMetadata } from './types';
import type { PanelPasswordMetadata } from './types';
import { validPlan } from '../utils/plans';
import { validMailboxesResponse } from '../utils/mailboxes';
import type { MailboxesResponse } from './types';
import type { DatabaseUsersResponse } from './types';
import { validDatabaseUsersResponse } from '../utils/databaseUsers';
import type { DatabaseBackupsResponse } from './types';
import { validDatabaseBackupsResponse } from '../utils/databaseBackups';
import type { AdminDiagnosticKind, AdminDiagnosticsResponse } from './adminDiagnosticsTypes';
import { validAdminDiagnostics } from '../utils/adminDiagnostics';
import type { AdminJob, AdminJobsParams, AdminJobsResponse } from './adminJobsTypes';
import { validAdminJob, validAdminJobsResponse } from '../utils/adminJobs';
import type { AdminKey, AdminKeysParams, AdminKeysResponse, CreateAdminKeyInput, CreateAdminKeyResponse, UpdateAdminKeyInput } from './adminKeysTypes';
import { validAdminKey, validAdminKeysResponse } from '../utils/adminKeys';
import type { CreateAdminFeatureListInput, UpdateAdminFeatureListInput, DeleteAdminFeatureListInput, SetAdminFeatureBindingInput } from './adminFeatureTypes';
import { validAdminFeatureList, validAdminFeatureLists, validAdminFeatureBindings } from '../utils/adminFeatures';
import type { AdminServiceActionInput } from './adminServicesTypes';
import { validAdminServicesResponse, validAdminServiceActionsResponse, validAdminServiceAction, validAdminServiceActionAccepted } from '../utils/adminServices';
import type { AdminInventoryKind, AdminInventoryParams } from './adminInventoryTypes';
import { adminInventoryPath, validAdminInventoryResponse } from '../utils/adminInventory';
import type { GuardedChangePlanInput } from './adminBulkAccountsTypes';
import type { AdminProcessInput } from './adminProcessTypes';
import { validAdminProcessResult } from '../utils/adminProcess';
import type { AdminDNSZoneInput, AdminDNSZoneUpdateInput, AdminDNSZoneDeleteInput, AdminDNSRecoverInput } from './adminDNSTypes';
import { dnsZonePath, dnsOperationPath, dnsRequestError, validAdminDNSZonesResponse, validAdminDNSZone, validAdminDNSOperationsResponse, validAdminDNSOperation, validAdminDNSAccepted, validAdminDNSRecoveryAccepted } from '../utils/adminDNS';

export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  readonly requestId: string;

  constructor(status: number, code: string, message: string, requestId: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.requestId = requestId;
  }
}

export function hasScope(scopes: readonly string[], required: string): boolean {
  return scopes.includes('*') || scopes.includes(required);
}

interface RequestOptions {
  method?: string;
  body?: unknown;
  csrfToken?: string;
  idempotencyKey?: string;
  signal?: AbortSignal;
  successStatus?: number;
  sensitive?: boolean;
}

async function request<T>(path: string, opts: RequestOptions = {}): Promise<T> {
  const headers: Record<string, string> = {};
  if (opts.body !== undefined) {
    headers['Content-Type'] = 'application/json';
  }
  if (opts.csrfToken) {
    headers['X-CSRF-Token'] = opts.csrfToken;
  }
  if (opts.idempotencyKey) {
    headers['Idempotency-Key'] = opts.idempotencyKey;
  }

  const res = await fetch(path, {
    method: opts.method ?? 'GET',
    credentials: 'same-origin',
    headers,
    body: opts.body !== undefined ? JSON.stringify(opts.body) : undefined,
    signal: opts.signal,
  });

  const requestId = res.headers.get('X-Request-ID') ?? '';

  if (opts.sensitive && !res.ok) {
    throw new ApiError(res.status, `http_${res.status}`, 'Yêu cầu mật khẩu chưa được xác nhận.', '');
  }

  if (res.ok && opts.successStatus !== undefined && res.status !== opts.successStatus) {
    throw new ApiError(res.status, 'invalid_response', `Phản hồi API phải trả HTTP ${opts.successStatus} đồng bộ.`, opts.sensitive ? '' : requestId);
  }

  if (res.status === 204) {
    return undefined as T;
  }

  const text = await res.text();
  let parsed: unknown = undefined;
  if (text) {
    try {
      parsed = JSON.parse(text);
    } catch {
      parsed = undefined;
    }
  }

  if (!res.ok) {
    const problem = (parsed && typeof parsed === 'object' ? parsed : {}) as ProblemBody;
    const code = typeof problem.code === 'string' && problem.code ? problem.code : `http_${res.status}`;
    const message =
      typeof problem.error === 'string' && problem.error
        ? problem.error
        : `Yêu cầu thất bại với mã HTTP ${res.status}`;
    throw new ApiError(res.status, code, message, requestId);
  }

  return parsed as T;
}

export function newIdempotencyKey(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID();
  }
  const bytes = new Uint8Array(16);
  crypto.getRandomValues(bytes);
  return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
}

async function fileRequest<T>(path: string, opts: RequestOptions, valid: (result: T) => boolean): Promise<T> {
  const result = await request<T>(path, { ...opts, successStatus: 200 });
  try { if (result && valid(result)) return result; } catch { /* Malformed replies must not become empty lists or success. */ }
  throw new ApiError(200, 'invalid_response', 'Phản hồi API tệp không hợp lệ. Hãy làm mới để kiểm tra trạng thái.', '');
}

const validSize = (value: number) => Number.isInteger(value) && value >= 0;
const validHash = (value: string) => typeof value === 'string' && /^[a-f0-9]{64}$/.test(value);

async function planMutation(path: string, opts: RequestOptions): Promise<{ plan: Plan }> {
  const result = await request<{ plan: Plan }>(path, opts);
  if (validPlan(result?.plan)) return result;
  throw new ApiError(opts.successStatus ?? 200, 'invalid_response', 'Không thể xác nhận phiên bản gói từ phản hồi API. Thử lại cùng yêu cầu.', '');
}

export function validMailDomain(value: unknown): value is MailDomain {
  if (!value || typeof value !== 'object') return false;
  const domain = value as MailDomain;
  const date = (input: unknown) => typeof input === 'string' && Number.isFinite(Date.parse(input));
  const shape = ['id', 'hostname', 'domain_id'].every(key => typeof domain[key as keyof MailDomain] === 'string' && !!domain[key as keyof MailDomain]) &&
    ['pending', 'verified', 'revoked'].includes(domain.state) && Number.isSafeInteger(domain.revision) && domain.revision > 0 &&
    ['ownership_verified', 'domain_present', 'challenge_valid'].every(key => typeof domain[key as keyof MailDomain] === 'boolean') &&
    date(domain.created_at) && (domain.verified_at === null || date(domain.verified_at)) && (domain.verification_expires_at === null || date(domain.verification_expires_at)) &&
    (domain.challenge === null || (!!domain.challenge && domain.challenge.name === `_hosting-native-mail.${domain.hostname}` && /^hosting-native-mail=[a-f0-9]{64}$/.test(domain.challenge.value) && date(domain.challenge.expires_at)));
  if (!shape) return false;
  if (domain.state === 'verified') {
    if (!domain.verified_at || !domain.verification_expires_at || Date.parse(domain.verification_expires_at) <= Date.parse(domain.verified_at)) return false;
  } else if (domain.verified_at !== null || domain.verification_expires_at !== null) return false;
  if (domain.state === 'revoked') return domain.challenge === null && !domain.ownership_verified && !domain.challenge_valid;
  if (!domain.challenge) return false;
  if (domain.ownership_verified && (domain.state !== 'verified' || !domain.domain_present)) return false;
  return !domain.challenge_valid || domain.domain_present;
}

async function mailDomainMutation(path: string, opts: RequestOptions): Promise<{ mail_domain: MailDomain; job_id?: string }> {
  const result = await request<{ mail_domain: MailDomain; job_id?: string }>(path, opts);
  if (validMailDomain(result?.mail_domain) && (result.job_id === undefined || (typeof result.job_id === 'string' && !!result.job_id))) return result;
  throw new ApiError(opts.successStatus ?? 200, 'invalid_response', 'Không thể xác nhận kết quả tên miền email. Thử lại cùng yêu cầu.', '');
}

const mailDomainPath = (accountId: string, domainId?: string) => `/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/mail-domains${domainId ? `/${encodeURIComponent(domainId)}` : ''}`;
const mailboxPath = (accountId: string, mailboxId?: string) => `/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/mailboxes${mailboxId ? `/${encodeURIComponent(mailboxId)}` : ''}`;

async function mailboxMutation(path: string, accountId: string, opts: RequestOptions): Promise<MutationAccepted> {
  const result = await request<MutationAccepted>(path, { ...opts, successStatus: 202 });
  if (result && typeof result.job_id === 'string' && result.job_id && ['queued', 'running', 'succeeded', 'failed', 'accepted'].includes(result.status) &&
      (result.account_id === undefined || result.account_id === accountId)) return result;
  throw new ApiError(202, 'invalid_response', 'Chưa xác nhận được job hộp thư. Thử lại cùng yêu cầu.', '');
}

const databaseUserPath = (accountId: string, userId?: string) => `/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/database-users${userId ? `/${encodeURIComponent(userId)}` : ''}`;

async function databaseUserMutation(path: string, accountId: string, opts: RequestOptions): Promise<MutationAccepted> {
  const result = await request<MutationAccepted>(path, { ...opts, successStatus: 202 });
  if (result && typeof result.job_id === 'string' && result.job_id && ['queued', 'running', 'succeeded', 'failed', 'accepted'].includes(result.status) &&
      (result.account_id === undefined || result.account_id === accountId)) return result;
  throw new ApiError(202, 'invalid_response', 'Chưa xác nhận được job DB user. Thử lại cùng yêu cầu.', '');
}

const databaseBackupPath = (accountId: string, backupId?: string) => `/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/database-backups${backupId ? `/${encodeURIComponent(backupId)}` : ''}`;

async function databaseBackupMutation(path: string, accountId: string, opts: RequestOptions): Promise<MutationAccepted> {
  const result = await request<MutationAccepted>(path, { ...opts, successStatus: 202 });
  if (result && typeof result.job_id === 'string' && !!result.job_id && ['queued', 'running', 'succeeded', 'failed', 'accepted'].includes(result.status) &&
      (result.account_id === undefined || result.account_id === accountId)) return result;
  throw new ApiError(202, 'invalid_response', 'Chưa xác nhận được job sao lưu. Thử lại cùng yêu cầu.', '');
}

function validServerStatus(value: unknown): value is ServerStatus {
  const object = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v);
  const number = (v: unknown): v is number => typeof v === 'number' && Number.isFinite(v) && v >= 0;
  const integer = (v: unknown) => number(v) && Number.isSafeInteger(v);
  const text = (v: unknown) => typeof v === 'string' && v.length > 0;
  const fields = (v: unknown, keys: string[], check = integer) => object(v) && keys.every(key => check(v[key]));
  const metric = (v: unknown, check: (v: unknown) => boolean) => object(v) &&
    ((v.status === 'unavailable' && v.value === null) || (v.status === 'available' && check(v.value)));
  if (!object(value) || !object(value.host) || !object(value.database) || !object(value.agent)) return false;
  const host = value.host;
  const db = value.database;
  return typeof value.collected_at === 'string' && Number.isFinite(Date.parse(value.collected_at)) &&
    text(host.os) && text(host.architecture) && integer(host.logical_cpus) && (host.logical_cpus as number) > 0 &&
    metric(host.hostname, text) && metric(host.uptime_seconds, number) &&
    metric(host.load_average, v => Array.isArray(v) && v.length === 3 && v.every(number)) &&
    metric(host.memory, v => fields(v, ['total_bytes', 'available_bytes']) && object(v) && (v.total_bytes as number) > 0 && (v.available_bytes as number) <= (v.total_bytes as number)) &&
    metric(host.root_filesystem, v => fields(v, ['total_bytes', 'free_bytes', 'available_bytes']) && object(v) && v.path === '/' && (v.available_bytes as number) <= (v.free_bytes as number) && (v.free_bytes as number) <= (v.total_bytes as number)) &&
    fields(value.process, ['go_heap_alloc_bytes', 'go_heap_sys_bytes', 'goroutines']) &&
    (db.status === 'available' || db.status === 'unavailable') &&
    (db.connections === null ? db.status === 'unavailable' : fields(db.connections, ['open', 'in_use', 'idle', 'max_open', 'wait_count'])) &&
    metric(value.accounts, v => fields(v, ['active', 'deleted', 'suspended'])) &&
    metric(value.jobs, v => fields(v, ['queued', 'running', 'failed'])) &&
    ['available', 'unavailable', 'unconfigured'].includes(value.agent.status as string);
}

import type { AdminSystemKind } from './adminSystemTypes';
import { validAdminSystemSnapshot } from '../utils/adminSystem';
import { validAdminFileBackups, validFileBackupReceipt, freezeFileBackupRequest } from '../utils/adminFileBackups';
import type { FileBackupArea } from './adminFileBackupTypes';
import { validAdminCSR, validCSRHostname } from '../utils/adminCSR';
import { validAdminExtensions, validAdminExtension, validExtensionMutationResponse, freezeExtensionRequest, validExtensionID } from '../utils/adminExtensions';
import type { InstallAdminExtensionInput, UpdateAdminExtensionInput, DeleteAdminExtensionInput, AdminExtensionResponse, DeleteAdminExtensionResponse } from './adminExtensionTypes';

export const api = {
  async getAdminExtensions(signal?:AbortSignal){
    const value=await request<unknown>('/api/v1/admin/extensions',{signal});if(!validAdminExtensions(value))throw new ApiError(200,'invalid_response','Danh sách extension không hợp lệ.','');return value;
  },
  async installAdminExtension(csrfToken:string,input:InstallAdminExtensionInput,key:string,signal?:AbortSignal){
    const pending=freezeExtensionRequest({kind:'install',key,input});const value=await request<unknown>('/api/v1/admin/extensions',{method:'POST',csrfToken,body:input,idempotencyKey:key,signal,successStatus:200});if(!validExtensionMutationResponse(pending,value))throw new ApiError(200,'invalid_response','Chưa xác nhận cài extension; giữ nguyên yêu cầu.','');return value as AdminExtensionResponse;
  },
  async updateAdminExtension(csrfToken:string,id:string,input:UpdateAdminExtensionInput,key:string,signal?:AbortSignal){
    if(!validExtensionID(id))throw new ApiError(400,'invalid_request','Extension ID không hợp lệ.','');const value=await request<unknown>(`/api/v1/admin/extensions/${encodeURIComponent(id)}`,{method:'PATCH',csrfToken,body:input,idempotencyKey:key,signal,successStatus:200});if(!value||typeof value!=='object'||!('plugin' in value)||!validAdminExtension(value.plugin)||value.plugin.manifest.id!==id||value.plugin.enabled!==input.enabled||value.plugin.version===input.expected_version)throw new ApiError(200,'invalid_response','Chưa xác nhận cập nhật extension.','');return value as AdminExtensionResponse;
  },
  async deleteAdminExtension(csrfToken:string,id:string,input:DeleteAdminExtensionInput,key:string,signal?:AbortSignal){
    if(!validExtensionID(id))throw new ApiError(400,'invalid_request','Extension ID không hợp lệ.','');const pending=freezeExtensionRequest({kind:'delete',id,key,input});const value=await request<unknown>(`/api/v1/admin/extensions/${encodeURIComponent(id)}`,{method:'DELETE',csrfToken,body:input,idempotencyKey:key,signal,successStatus:200});if(!validExtensionMutationResponse(pending,value))throw new ApiError(200,'invalid_response','Chưa xác nhận xóa extension.','');return value as DeleteAdminExtensionResponse;
  },
  getAdminDeveloperCatalog(signal?:AbortSignal){return request<unknown>('/api/v1/admin/developer/catalog',{signal});},
  getAdminDeveloperOpenAPI(signal?:AbortSignal){return request<unknown>('/api/v1/admin/developer/openapi',{signal});},
  async createAdminCSR(csrfToken:string,input:{hostname:string;confirmation:string},key:string,signal?:AbortSignal){
    if(!validCSRHostname(input.hostname)||input.confirmation!==input.hostname)throw new ApiError(400,'invalid_request','Hostname hoặc xác nhận không hợp lệ.','');
    const value=await request<unknown>('/api/v1/admin/tls/csr',{method:'POST',csrfToken,body:input,idempotencyKey:key,successStatus:200,signal});if(!validAdminCSR(value,input.hostname))throw new ApiError(200,'invalid_response','Chưa xác nhận CSR; dùng lại yêu cầu cũ.','');return value;
  },
  async getAdminFileBackups(accountId:string,signal?:AbortSignal){
    const value=await request<unknown>(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/file-backups`,{signal});
    const username=value&&typeof value==='object'&&'username' in value&&typeof value.username==='string'?value.username:'';
    if(!username||!validAdminFileBackups(value,accountId,username))throw new ApiError(200,'invalid_response','Danh sách backup không hợp lệ.','');return value;
  },
  async createAdminFileBackup(csrfToken:string,accountId:string,input:{area:FileBackupArea;label:string;confirmation:string},key:string,signal?:AbortSignal){
    const frozen=freezeFileBackupRequest('create',accountId,input.confirmation,key,input.confirmation,input.area,input.label);
    const value=await request<unknown>(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/file-backups`,{method:'POST',csrfToken,body:input,idempotencyKey:key,signal,successStatus:200});
    if(!validFileBackupReceipt(value,frozen))throw new ApiError(200,'invalid_response','Chưa xác nhận backup; giữ nguyên yêu cầu để thử lại.','');return value;
  },
  async restoreAdminFileBackup(csrfToken:string,accountId:string,backupId:string,input:{confirmation:string},key:string,signal?:AbortSignal){
    const frozen=freezeFileBackupRequest('restore',accountId,input.confirmation,key,input.confirmation,'public_html','',backupId);
    const value=await request<unknown>(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/file-backups/${encodeURIComponent(backupId)}/restore`,{method:'POST',csrfToken,body:input,idempotencyKey:key,signal,successStatus:200});
    if(!validFileBackupReceipt(value,frozen))throw new ApiError(200,'invalid_response','Chưa xác nhận khôi phục; giữ nguyên yêu cầu để thử lại.','');return value;
  },
  async deleteAdminFileBackup(csrfToken:string,accountId:string,backupId:string,input:{confirmation:string},key:string,signal?:AbortSignal){
    const frozen=freezeFileBackupRequest('delete',accountId,input.confirmation,key,input.confirmation,'public_html','',backupId);
    const value=await request<unknown>(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/file-backups/${encodeURIComponent(backupId)}`,{method:'DELETE',csrfToken,body:input,idempotencyKey:key,signal,successStatus:200});
    if(!validFileBackupReceipt(value,frozen))throw new ApiError(200,'invalid_response','Chưa xác nhận xóa backup; giữ nguyên yêu cầu để thử lại.','');return value;
  },
  async getAdminSystem(kind:AdminSystemKind,signal?:AbortSignal){
    if(!['network','time','software','security','certificates'].includes(kind))throw new ApiError(400,'invalid_request','Loại kiểm tra máy chủ không hợp lệ.','');
    const value=await request<unknown>(`/api/v1/admin/system/${kind}`,{signal});
    if(!validAdminSystemSnapshot(value,kind))throw new ApiError(200,'invalid_response','Dữ liệu kiểm tra máy chủ không hợp lệ.','');return value;
  },
  async createAdminProcessAction(csrfToken:string,input:AdminProcessInput,key:string,signal?:AbortSignal){
    const v=await request<unknown>('/api/v1/admin/process-actions',{method:'POST',csrfToken,body:input,idempotencyKey:key,signal});if(!validAdminProcessResult(v,input))throw new ApiError(202,'invalid_response','Chưa xác nhận được kết quả tín hiệu; giữ nguyên yêu cầu để đọc lại.','');return v;
  },
  async getAdminDNSZones(signal?:AbortSignal){
    const v=await request<unknown>('/api/v1/admin/dns/zones',{signal});if(!validAdminDNSZonesResponse(v))throw new ApiError(200,'invalid_response','Danh sách DNS không hợp lệ.','');return v;
  },
  async getAdminDNSZone(name:string,signal?:AbortSignal){
    const v=await request<unknown>(dnsZonePath(name),{signal});if(!validAdminDNSZone(v,name))throw new ApiError(200,'invalid_response','Zone DNS không hợp lệ.','');return v;
  },
  async createAdminDNSZone(csrfToken:string,input:AdminDNSZoneInput,key:string,signal?:AbortSignal){
    const error=dnsRequestError(input);if(error)throw new ApiError(400,'invalid_request',error,'');
    const v=await request<unknown>('/api/v1/admin/dns/zones',{method:'POST',csrfToken,body:input,idempotencyKey:key,successStatus:202,signal});if(!validAdminDNSAccepted(v,input.name))throw new ApiError(202,'invalid_response','Chưa xác nhận được tác vụ DNS; giữ nguyên yêu cầu để đọc lại.','');return v;
  },
  async updateAdminDNSZone(csrfToken:string,name:string,input:AdminDNSZoneUpdateInput,key:string,signal?:AbortSignal){
    const error=dnsRequestError(input);if(error)throw new ApiError(400,'invalid_request',error,'');
    const v=await request<unknown>(dnsZonePath(name),{method:'PATCH',csrfToken,body:input,idempotencyKey:key,successStatus:202,signal});if(!validAdminDNSAccepted(v,name))throw new ApiError(202,'invalid_response','Chưa xác nhận được tác vụ DNS; giữ nguyên yêu cầu để đọc lại.','');return v;
  },
  async deleteAdminDNSZone(csrfToken:string,name:string,input:AdminDNSZoneDeleteInput,key:string,signal?:AbortSignal){
    const v=await request<unknown>(dnsZonePath(name),{method:'DELETE',csrfToken,body:input,idempotencyKey:key,successStatus:202,signal});if(!validAdminDNSAccepted(v,name))throw new ApiError(202,'invalid_response','Chưa xác nhận được tác vụ xóa DNS.','');return v;
  },
  async getAdminDNSOperations(limit=25,signal?:AbortSignal){
    if(!Number.isSafeInteger(limit)||limit<1||limit>100)throw new ApiError(400,'invalid_query','limit phải trong khoảng 1–100.','');
    const v=await request<unknown>(`/api/v1/admin/dns/operations?limit=${limit}`,{signal});if(!validAdminDNSOperationsResponse(v,limit))throw new ApiError(200,'invalid_response','Lịch sử DNS không hợp lệ.','');return v;
  },
  async getAdminDNSOperation(id:string,signal?:AbortSignal){
    const v=await request<unknown>(dnsOperationPath(id),{signal});if(!validAdminDNSOperation(v,{id}))throw new ApiError(200,'invalid_response','Tác vụ DNS không hợp lệ.','');return v;
  },
  async recoverAdminDNSOperation(csrfToken:string,id:string,input:AdminDNSRecoverInput,key:string,signal?:AbortSignal){
    const v=await request<unknown>(dnsOperationPath(id)+'/recover',{method:'POST',csrfToken,body:input,idempotencyKey:key,successStatus:202,signal});if(!validAdminDNSRecoveryAccepted(v,input.confirmation,id))throw new ApiError(202,'invalid_response','Chưa xác nhận được khôi phục DNS.','');return v;
  },
  changePlanGuarded(csrfToken:string, accountId:string, input:GuardedChangePlanInput, key:string, signal?:AbortSignal):Promise<MutationAccepted>{
    return request(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/change-plan`,{method:'POST',csrfToken,body:input,idempotencyKey:key,successStatus:202,signal});
  },
  async getAdminFeatureLists(signal?: AbortSignal) {
    const v = await request<unknown>('/api/v1/admin/feature-lists', { signal });
    if (!validAdminFeatureLists(v)) throw new ApiError(200, 'invalid_response', 'Danh sách chức năng không hợp lệ.', '');
    return v;
  },
  async getAdminFeatureBindings(signal?: AbortSignal) {
    const v = await request<unknown>('/api/v1/admin/feature-list-bindings', { signal });
    if (!validAdminFeatureBindings(v)) throw new ApiError(200, 'invalid_response', 'Liên kết gói không hợp lệ.', '');
    return v;
  },
  async createAdminFeatureList(csrfToken: string, input: CreateAdminFeatureListInput, key: string) {
    const v = await request<{ feature_list: unknown }>('/api/v1/admin/feature-lists', { method: 'POST', csrfToken, body: input, idempotencyKey: key, successStatus: 201 });
    if (!v || !validAdminFeatureList(v.feature_list)) throw new ApiError(201, 'invalid_response', 'Cần đọc lại danh sách để xác nhận thay đổi.', '');
    return v;
  },
  async updateAdminFeatureList(csrfToken: string, id: string, input: UpdateAdminFeatureListInput, key: string) {
    const v = await request<{ feature_list: unknown }>(`/api/v1/admin/feature-lists/${encodeURIComponent(id)}`, { method: 'PATCH', csrfToken, body: input, idempotencyKey: key });
    if (!v || !validAdminFeatureList(v.feature_list) || v.feature_list.id !== id) throw new ApiError(200, 'invalid_response', 'Cần đọc lại danh sách để xác nhận thay đổi.', '');
    return v;
  },
  async deleteAdminFeatureList(csrfToken: string, id: string, input: DeleteAdminFeatureListInput, key: string) {
    const v = await request<{id: string; deleted: boolean}>(`/api/v1/admin/feature-lists/${encodeURIComponent(id)}`, { method: 'DELETE', csrfToken, body: input, idempotencyKey: key });
    if (!v || v.id !== id || v.deleted !== true) throw new ApiError(200, 'invalid_response', 'Cần đọc lại danh sách để xác nhận xóa.', '');
    return v;
  },
  async setAdminFeatureBinding(csrfToken: string, input: SetAdminFeatureBindingInput, key: string) {
    return request<unknown>('/api/v1/admin/feature-list-bindings', { method: 'POST', csrfToken, body: input, idempotencyKey: key });
  },
  async getAdminServices(signal?: AbortSignal) {
    const v = await request<unknown>('/api/v1/admin/services', {signal});
    if (!validAdminServicesResponse(v)) throw new ApiError(200, 'invalid_response', 'Trạng thái dịch vụ không hợp lệ.', ''); return v;
  },
  async getAdminServiceActions(limit = 25, signal?: AbortSignal) {
    const v = await request<unknown>(`/api/v1/admin/service-actions?limit=${limit}`, {signal});
    if (!validAdminServiceActionsResponse(v, limit)) throw new ApiError(200, 'invalid_response', 'Lịch sử dịch vụ không hợp lệ.', ''); return v;
  },
  async getAdminServiceAction(id: string, signal?: AbortSignal) {
    const v = await request<unknown>(`/api/v1/admin/service-actions/${encodeURIComponent(id)}`, {signal});
    if (!validAdminServiceAction(v, id)) throw new ApiError(200, 'invalid_response', 'Tác vụ dịch vụ không hợp lệ.', ''); return v;
  },
  async createAdminServiceAction(csrfToken: string, input: AdminServiceActionInput, key: string) {
    const v = await request<unknown>('/api/v1/admin/service-actions', {method: 'POST', csrfToken, body: input, idempotencyKey: key, successStatus: 202});
    if (!validAdminServiceActionAccepted(v)) throw new ApiError(202, 'invalid_response', 'Cần đọc lại tác vụ trước khi gửi yêu cầu mới.', ''); return v;
  },
  async getAdminInventory(kind: AdminInventoryKind, params: AdminInventoryParams = {}, signal?: AbortSignal) {
    const v = await request<unknown>(adminInventoryPath(kind, params), {signal});
    if (!validAdminInventoryResponse(v, kind, params)) throw new ApiError(200, 'invalid_response', 'Danh sách tài nguyên không hợp lệ.', ''); return v;
  },
  async getAdminDiagnostics(kind: AdminDiagnosticKind, signal?: AbortSignal): Promise<AdminDiagnosticsResponse> {
    const value = await request<unknown>(`/api/v1/admin/diagnostics/${encodeURIComponent(kind)}`, { signal });
    if (!validAdminDiagnostics(value, kind)) throw new ApiError(200, 'invalid_response', 'Dữ liệu chẩn đoán máy chủ không hợp lệ.', '');
    return value;
  },
  async getAdminJobs(params: AdminJobsParams = {}, signal?: AbortSignal): Promise<AdminJobsResponse> {
    const query = new URLSearchParams();
    for (const [key, value] of Object.entries(params)) if (value !== undefined && value !== '') query.set(key, String(value));
    const value = await request<unknown>(`/api/v1/admin/jobs?${query}`, { signal });
    if (!validAdminJobsResponse(value, params)) throw new ApiError(200, 'invalid_response', 'Danh sách tác vụ không hợp lệ.', '');
    return value;
  },
  async getAdminJob(id: string, signal?: AbortSignal): Promise<AdminJob> {
    const value = await request<unknown>(`/api/v1/admin/jobs/${encodeURIComponent(id)}`, { signal });
    if (!validAdminJob(value, id)) throw new ApiError(200, 'invalid_response', 'Chi tiết tác vụ không hợp lệ.', '');
    return value;
  },
  async getAdminKeys(params: AdminKeysParams = {}, signal?: AbortSignal): Promise<AdminKeysResponse> {
    const query = new URLSearchParams();
    for (const [key, value] of Object.entries(params)) if (value !== undefined && value !== '') query.set(key, String(value));
    const value = await request<unknown>(`/api/v1/admin/api-keys?${query}`, { signal });
    if (!validAdminKeysResponse(value, params)) throw new ApiError(200, 'invalid_response', 'Danh sách API token không hợp lệ.', '');
    return value;
  },
  async createAdminKey(csrfToken: string, input: CreateAdminKeyInput): Promise<CreateAdminKeyResponse> {
    const value = await request<CreateAdminKeyResponse>('/api/v1/api-keys', { method: 'POST', csrfToken, body: input, successStatus: 201 });
    if (!value || typeof value.id !== 'string' || !value.id.startsWith('key_') || typeof value.secret !== 'string' || !/^[a-f0-9]{64}$/.test(value.secret)) throw new ApiError(201, 'invalid_response', 'Chưa xác nhận được API token. Làm mới danh sách để kiểm tra trước khi tạo lại.', '');
    return value;
  },
  async updateAdminKey(csrfToken: string, id: string, input: UpdateAdminKeyInput): Promise<AdminKey> {
    const value = await request<unknown>(`/api/v1/admin/api-keys/${encodeURIComponent(id)}`, { method: 'PATCH', csrfToken, body: input, successStatus: 200 });
    if (!validAdminKey(value) || value.id !== id || value.name !== input.name || JSON.stringify([...value.scopes].sort()) !== JSON.stringify([...input.scopes].sort()) || JSON.stringify([...value.cidrs].sort()) !== JSON.stringify([...input.cidrs].sort()) || (value.expires_at === null ? input.expires_at !== null : input.expires_at === null || Date.parse(value.expires_at) !== Date.parse(input.expires_at))) throw new ApiError(200, 'invalid_response', 'Chưa xác nhận được thay đổi token. Làm mới để kiểm tra.', '');
    return value;
  },
  async revokeAdminKey(csrfToken: string, id: string): Promise<void> {
    await request<void>(`/api/v1/api-keys/${encodeURIComponent(id)}`, { method: 'DELETE', csrfToken, successStatus: 204 });
  },
  async exportAccounts(filters: { q?: string; status?: string }, signal?: AbortSignal): Promise<Blob> {
    const query = new URLSearchParams();
    if (filters.q) query.set('q', filters.q);
    if (filters.status && filters.status !== 'all') query.set('status', filters.status);
    const response = await fetch(`/api/v1/admin/accounts/export?${query}`, { credentials: 'same-origin', signal });
    if (!response.ok) throw new ApiError(response.status, response.status === 413 ? 'export_too_large' : 'export_failed', response.status === 413 ? 'Danh sách quá lớn. Thu hẹp bộ lọc trước khi xuất CSV.' : 'Không thể xuất danh sách tài khoản.', response.headers.get('X-Request-ID') ?? '');
    if (response.status !== 200 || !response.headers.get('Content-Type')?.toLowerCase().startsWith('text/csv')) throw new ApiError(response.status, 'invalid_response', 'Phản hồi xuất CSV không hợp lệ.', '');
    const blob = await response.blob();
    if (blob.size > 8 * 1024 * 1024 || !(await blob.text()).replace(/^\uFEFF/, '').startsWith('id,username,domain,contact_email,')) throw new ApiError(response.status, 'invalid_response', 'Tệp CSV không hợp lệ hoặc vượt giới hạn.', '');
    return blob;
  },
  async lookupDNS(accountId: string, domainInput: string, queryType: DNSLookupType, signal?: AbortSignal): Promise<DNSLookupResult> {
    const domain = normalizeDNSDomain(domainInput);
    if (!domain || !['ALL', 'A', 'AAAA', 'MX', 'CNAME', 'NS', 'TXT', 'SOA', 'CAA'].includes(queryType)) throw new Error('Tên miền hoặc loại bản ghi DNS không hợp lệ.');
    const query = new URLSearchParams({ domain, type: queryType });
    const result = await request<unknown>(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/dns/lookup?${query}`, { signal });
    if (!validDNSLookupResult(result, domain, queryType)) throw new ApiError(200, 'invalid_response', 'Kết quả DNS không hợp lệ hoặc không khớp yêu cầu.', '');
    return result;
  },
  async updateAccountContact(csrfToken: string, accountId: string, input: { email: string; expected_email: string }, idempotencyKey: string): Promise<AccountContact> {
    const result = await request<AccountContact>(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/contact`, {
      method: 'PATCH', csrfToken, body: input, idempotencyKey, successStatus: 200,
    });
    if (result && !Array.isArray(result) && Object.keys(result).length === 2 &&
        Object.hasOwn(result, 'account_id') && Object.hasOwn(result, 'email') &&
        result.account_id === accountId && result.email === input.email) return result;
    throw new ApiError(200, 'invalid_response', 'Chưa xác nhận được email liên hệ đã lưu.', '');
  },
  async loginAdminPassword(username: string, password: string): Promise<BrowserSession> {
    const result = await request<BrowserSession>('/api/v1/browser/admin-password-login', {
      method: 'POST', body: { username, password }, successStatus: 200, sensitive: true,
    });
    if (validAdminPasswordSession(result)) return result;
    throw new ApiError(200, 'invalid_response', 'Chưa xác nhận được phiên đăng nhập quản trị.', '');
  },
  async getAdminPassword(signal?: AbortSignal): Promise<AdminPasswordMetadata> {
    const result = await request<AdminPasswordMetadata>('/api/v1/browser/admin-password', { signal, successStatus: 200, sensitive: true });
    if (validAdminPasswordMetadata(result)) return result;
    throw new ApiError(200, 'invalid_response', 'Không xác nhận được trạng thái mật khẩu quản trị.', '');
  },
  changeAdminPassword(csrfToken: string, current_password: string, new_password: string): Promise<void> {
    return request('/api/v1/browser/admin-password', {
      method: 'POST', csrfToken, body: { current_password, new_password }, successStatus: 204, sensitive: true,
    });
  },
  async getServerStatus(signal?: AbortSignal): Promise<ServerStatus> {
    const result = await request<ServerStatus>('/api/v1/server/status', { signal, successStatus: 200 });
    if (validServerStatus(result)) return result;
    throw new ApiError(200, 'invalid_response', 'Phản hồi trạng thái máy chủ không hợp lệ.', '');
  },
  async loginPassword(username: string, password: string): Promise<BrowserSession> {
    const result = await request<BrowserSession>('/api/v1/browser/password-login', { method: 'POST', body: { username, password }, successStatus: 200, sensitive: true });
    if (validPasswordSession(result)) return result;
    throw new ApiError(200, 'invalid_response', 'Chưa xác nhận được phiên đăng nhập.', '');
  },
  changePanelPassword(csrfToken: string, current_password: string, new_password: string): Promise<void> {
    return request('/api/v1/browser/password', { method: 'POST', csrfToken, body: { current_password, new_password }, successStatus: 204, sensitive: true });
  },
  async getPanelPassword(accountId: string, signal?: AbortSignal): Promise<PanelPasswordMetadata> {
    const result = await request<PanelPasswordMetadata>(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/panel-password`, { signal, successStatus: 200, sensitive: true });
    if (validPanelPasswordMetadata(result)) return result;
    throw new ApiError(200, 'invalid_response', 'Không xác nhận được trạng thái mật khẩu.', '');
  },
  async setPanelPassword(csrfToken: string, accountId: string, input: { expected_revision: number; password?: string }, key: string, method: 'POST' | 'DELETE'): Promise<PanelPasswordMetadata> {
    const result = await request<PanelPasswordMetadata>(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/panel-password`, { method, csrfToken, body: input, idempotencyKey: key, successStatus: 200, sensitive: true });
    if (validPanelPasswordMetadata(result) && result.revision === input.expected_revision + 1 && result.enabled === (method === 'POST')) return result;
    throw new ApiError(200, 'invalid_response', 'Chưa xác nhận được thay đổi mật khẩu.', '');
  },
  async listDatabaseBackups(accountId: string, signal?: AbortSignal): Promise<DatabaseBackupsResponse> {
    const result = await request<DatabaseBackupsResponse>(databaseBackupPath(accountId), { signal, successStatus: 200 });
    if (validDatabaseBackupsResponse(result)) return result;
    throw new ApiError(200, 'invalid_response', 'Phản hồi sao lưu không hợp lệ. Hãy làm mới để kiểm tra.', '');
  },
  createDatabaseBackup(csrfToken: string, accountId: string, input: { database_id: string; label: string }, idempotencyKey: string): Promise<MutationAccepted> {
    return databaseBackupMutation(databaseBackupPath(accountId), accountId, { method: 'POST', csrfToken, body: input, idempotencyKey });
  },
  restoreDatabaseBackup(csrfToken: string, accountId: string, backupId: string, input: { name: string }, idempotencyKey: string): Promise<MutationAccepted> {
    return databaseBackupMutation(`${databaseBackupPath(accountId, backupId)}/restore`, accountId, { method: 'POST', csrfToken, body: input, idempotencyKey });
  },
  deleteDatabaseBackup(csrfToken: string, accountId: string, backupId: string, idempotencyKey: string): Promise<MutationAccepted> {
    return databaseBackupMutation(databaseBackupPath(accountId, backupId), accountId, { method: 'DELETE', csrfToken, idempotencyKey });
  },
  async listDatabaseUsers(accountId: string, signal?: AbortSignal): Promise<DatabaseUsersResponse> {
    const result = await request<DatabaseUsersResponse>(databaseUserPath(accountId), { signal, successStatus: 200 });
    if (validDatabaseUsersResponse(result)) return result;
    throw new ApiError(200, 'invalid_response', 'Phản hồi DB user không hợp lệ. Hãy làm mới để kiểm tra.', '');
  },
  createDatabaseUser(csrfToken: string, accountId: string, input: { database_id: string; name: string; password: string }, idempotencyKey = newIdempotencyKey()): Promise<MutationAccepted> {
    return databaseUserMutation(databaseUserPath(accountId), accountId, { method: 'POST', csrfToken, body: input, idempotencyKey });
  },
  rotateDatabaseUserPassword(csrfToken: string, accountId: string, userId: string, input: { expected_revision: number; password: string }, idempotencyKey = newIdempotencyKey()): Promise<MutationAccepted> {
    return databaseUserMutation(`${databaseUserPath(accountId, userId)}/password`, accountId, { method: 'POST', csrfToken, body: input, idempotencyKey });
  },
  deleteDatabaseUser(csrfToken: string, accountId: string, userId: string, expectedRevision: number, idempotencyKey = newIdempotencyKey()): Promise<MutationAccepted> {
    return databaseUserMutation(databaseUserPath(accountId, userId), accountId, { method: 'DELETE', csrfToken, body: { expected_revision: expectedRevision }, idempotencyKey });
  },
  async listMailboxes(accountId: string, signal?: AbortSignal): Promise<MailboxesResponse> {
    const result = await request<MailboxesResponse>(mailboxPath(accountId), { signal, successStatus: 200 });
    if (validMailboxesResponse(result)) return result;
    throw new ApiError(200, 'invalid_response', 'Phản hồi hộp thư không hợp lệ. Hãy làm mới để kiểm tra.', '');
  },
  createMailbox(csrfToken: string, accountId: string, input: { mail_domain_id: string; local_part: string; password: string }, idempotencyKey = newIdempotencyKey()): Promise<MutationAccepted> {
    return mailboxMutation(mailboxPath(accountId), accountId, { method: 'POST', csrfToken, body: input, idempotencyKey });
  },
  resetMailboxPassword(csrfToken: string, accountId: string, mailboxId: string, password: string, expectedRevision: number, idempotencyKey = newIdempotencyKey()): Promise<MutationAccepted> {
    return mailboxMutation(`${mailboxPath(accountId, mailboxId)}/password`, accountId, { method: 'POST', csrfToken, body: { password, expected_revision: expectedRevision }, idempotencyKey });
  },
  deleteMailbox(csrfToken: string, accountId: string, mailboxId: string, expectedRevision: number, idempotencyKey = newIdempotencyKey()): Promise<MutationAccepted> {
    return mailboxMutation(mailboxPath(accountId, mailboxId), accountId, { method: 'DELETE', csrfToken, body: { expected_revision: expectedRevision }, idempotencyKey });
  },
  async listMailDomains(accountId: string, signal?: AbortSignal): Promise<MailDomainsResponse> {
    const result = await request<MailDomainsResponse>(mailDomainPath(accountId), { signal, successStatus: 200 });
    if (result && Array.isArray(result.data) && result.data.length <= 40 && result.data.every(validMailDomain) &&
        result.limits?.max_domains === 20 && result.limits.max_records === 40 && result.limits.challenge_hours === 24 && result.limits.proof_days === 7 &&
        result.capabilities?.domain_ownership_verification === true && result.capabilities.mailboxes === false && result.capabilities.delivery === false && result.capabilities.sending === false) return result;
    throw new ApiError(200, 'invalid_response', 'Phản hồi tên miền email không hợp lệ. Hãy làm mới để kiểm tra.', '');
  },
  createMailDomain(csrfToken: string, accountId: string, hostname: string, idempotencyKey = newIdempotencyKey()): Promise<{ mail_domain: MailDomain; job_id?: string }> {
    return mailDomainMutation(mailDomainPath(accountId), { method: 'POST', csrfToken, body: { hostname }, idempotencyKey, successStatus: 201 });
  },
  rotateMailDomainChallenge(csrfToken: string, accountId: string, domainId: string, expectedRevision: number, idempotencyKey = newIdempotencyKey()): Promise<{ mail_domain: MailDomain; job_id?: string }> {
    return mailDomainMutation(`${mailDomainPath(accountId, domainId)}/challenge`, { method: 'POST', csrfToken, body: { expected_revision: expectedRevision }, idempotencyKey, successStatus: 200 });
  },
  verifyMailDomain(csrfToken: string, accountId: string, domainId: string, expectedRevision: number, idempotencyKey = newIdempotencyKey()): Promise<{ mail_domain: MailDomain; job_id?: string }> {
    return mailDomainMutation(`${mailDomainPath(accountId, domainId)}/verify`, { method: 'POST', csrfToken, body: { expected_revision: expectedRevision }, idempotencyKey, successStatus: 200 });
  },
  revokeMailDomain(csrfToken: string, accountId: string, domainId: string, expectedRevision: number, idempotencyKey = newIdempotencyKey()): Promise<{ mail_domain: MailDomain; job_id?: string }> {
    return mailDomainMutation(mailDomainPath(accountId, domainId), { method: 'DELETE', csrfToken, body: { expected_revision: expectedRevision }, idempotencyKey, successStatus: 200 });
  },
  async getSFTP(accountId: string, signal?: AbortSignal): Promise<SFTPResponse> {
    const result = await request<SFTPResponse>(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/sftp`, { signal, successStatus: 200 });
    if (validSFTPResponse(result)) return result;
    throw new ApiError(200, 'invalid_response', 'Phản hồi SFTP không hợp lệ. Hãy làm mới để kiểm tra.', '');
  },
  setSFTP(csrfToken: string, accountId: string, enabled: boolean): Promise<MutationAccepted> {
    return request(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/sftp`, {
      method: 'POST', csrfToken, idempotencyKey: newIdempotencyKey(), body: { enabled }, successStatus: 202,
    });
  },
  addSFTPKey(csrfToken: string, accountId: string, input: AddSFTPKeyInput): Promise<MutationAccepted> {
    return request(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/sftp/keys`, {
      method: 'POST', csrfToken, idempotencyKey: newIdempotencyKey(), body: input, successStatus: 202,
    });
  },
  revokeSFTPKey(csrfToken: string, accountId: string, keyId: string): Promise<MutationAccepted> {
    return request(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/sftp/keys/${encodeURIComponent(keyId)}`, {
      method: 'DELETE', csrfToken, idempotencyKey: newIdempotencyKey(), successStatus: 202,
    });
  },
  async getUsage(accountId: string, signal?: AbortSignal): Promise<AccountUsage> {
    const result = await request<AccountUsage>(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/usage`, { signal, successStatus: 200 });
    const sizes = ['disk_used_bytes', 'disk_limit_bytes', 'inodes_used', 'inodes_limit', 'plan_disk_limit_bytes', 'plan_inodes_limit'] as const;
    if (result && sizes.every((key) => Number.isSafeInteger(result[key]) && result[key] >= (key === 'disk_used_bytes' || key === 'inodes_used' || key === 'disk_limit_bytes' ? 0 : 1)) &&
        result.quota_scope === 'account_volume' && result.filesystem_quota === true && result.db_accounting === false && result.mail_accounting === false &&
        typeof result.over_limit === 'boolean' && typeof result.sampled_at === 'string' && Number.isFinite(Date.parse(result.sampled_at))) return result;
    throw new ApiError(200, 'invalid_response', 'Phản hồi dung lượng không hợp lệ. Hãy thử lại.', '');
  },
  listFiles(accountId: string, area: FileArea, path: string, signal?: AbortSignal): Promise<FilesResponse> {
    return fileRequest<FilesResponse>(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/files?${new URLSearchParams({ area, path })}`, { signal }, (result) =>
      result.area === area && result.path === path && Array.isArray(result.data) && result.data.length <= 1000 && result.data.every((entry) =>
        typeof entry.name === 'string' && entry.name.length > 0 && !entry.name.includes('/') && !entry.name.includes('\\') && entry.name !== '.' && entry.name !== '..' && entry.path === (path ? `${path}/${entry.name}` : entry.name) && ['file', 'directory', 'blocked'].includes(entry.type) && validSize(entry.size) && typeof entry.modified_at === 'string' && (entry.mode === undefined || /^[0-7]{4}$/.test(entry.mode))) &&
      typeof result.limits?.filesystem_quota === 'boolean' && ['max_file_bytes', 'max_edit_bytes', 'max_account_bytes', 'max_entries'].every((key) => {
        const value = result.limits[key as keyof FilesResponse['limits']]; return typeof value === 'number' && Number.isInteger(value) && value > 0;
      }));
  },
  readFile(accountId: string, area: FileArea, path: string, signal?: AbortSignal): Promise<FileContent> {
    return fileRequest<FileContent>(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/files/content?${new URLSearchParams({ area, path })}`, { signal }, (result) => result.area === area && result.path === path && validHash(result.sha256) && validSize(result.size) && result.size <= 8388608 && typeof result.content_base64 === 'string');
  },
  writeFile(csrfToken: string, accountId: string, input: FileWriteInput, signal?: AbortSignal): Promise<FileWritten> {
    return fileRequest<FileWritten>(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/files/content`, { method: 'PUT', csrfToken, body: input, signal }, (result) => result.status === 'written' && validHash(result.sha256) && validSize(result.size) && result.size <= 8388608);
  },
  createDirectory(csrfToken: string, accountId: string, area: FileArea, path: string, signal?: AbortSignal): Promise<{ status: 'created' }> {
    return fileRequest<{ status: 'created' }>(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/files/directories`, { method: 'POST', csrfToken, body: { area, path }, signal }, (result) => result.status === 'created');
  },
  organizeFile(csrfToken: string, accountId: string, input: {area:FileArea;path:string;destination:string;operation:'rename'|'move'|'copy';expected_version:string}): Promise<{status:string;area:FileArea;path:string;destination:string}> {
    if (!validHash(input.expected_version)) throw new Error('Làm mới danh sách để lấy phiên bản nguồn.');
    return fileRequest(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/files/operations`,
      {method:'POST',csrfToken,body:input}, result=>result.status===({rename:'renamed',move:'moved',copy:'copied'}[input.operation]) && result.area===input.area && result.path===input.path && result.destination===input.destination);
  },
  changeFilePermissions(csrfToken: string, accountId: string, input: {area:FileArea;path:string;mode:string;expected_version:string}): Promise<{status:string;area:FileArea;path:string;mode:string}> {
    if (!validHash(input.expected_version) || !/^0[0-7]{3}$/.test(input.mode)) throw new Error('Cần quyền từ 0000 đến 0777 và phiên bản mục hiện tại.');
    return fileRequest(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/files/operations`, {method:'POST',csrfToken,body:{...input,operation:'chmod'}}, result => result.status === 'permissions_changed' && result.area === input.area && result.path === input.path && result.mode === input.mode);
  },
  previewArchive(accountId: string, area: FileArea, path: string, version: string, signal?: AbortSignal): Promise<ArchivePreview> {
    if (!validHash(version)) throw new Error('Cần tải lại danh sách để lấy phiên bản ZIP.');
    return fileRequest(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/files/archive?${new URLSearchParams({area,path,expected_version:version})}`, {signal}, result => validArchivePreview(result,area,path,version));
  },
  archiveFile(csrfToken: string, accountId: string, input: {area:FileArea;path:string;destination:string;operation:'compress'|'extract';expected_version:string}): Promise<{status:string;area:FileArea;path:string;destination:string}> {
    if (!validHash(input.expected_version) || archiveDestinationError(input.path,input.destination,input.operation)) throw new Error('Cần đích hợp lệ và phiên bản nguồn hiện tại.');
    return fileRequest(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/files/operations`, {method:'POST',csrfToken,body:input}, result => result.status === (input.operation==='compress'?'compressed':'extracted') && result.area===input.area && result.path===input.path && result.destination===input.destination);
  },
  compressFiles(csrfToken:string,accountId:string,input:{area:FileArea;destination:string;sources:ArchiveSource[]}):Promise<{status:string;area:FileArea;destination:string;sources:ArchiveSource[]}> {
    const invalid=archiveSourcesError(input.sources,input.destination);if(invalid)throw new Error(invalid);
    return fileRequest(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/files/operations`,{method:'POST',csrfToken,body:{...input,operation:'compress_many'}},result=>result.status==='compressed'&&result.area===input.area&&result.destination===input.destination&&Array.isArray(result.sources)&&result.sources.length===input.sources.length&&result.sources.every((source,index)=>source && source.path===input.sources[index].path&&source.expected_version===input.sources[index].expected_version));
  },
  deleteFile(csrfToken: string, accountId: string, area: FileArea, path: string, guard: string | FileDeleteGuard): Promise<{ status: 'deleted' }> {
    const input = typeof guard === 'string' ? { expected_sha256: guard } : guard;
    if (input.expected_version !== undefined && (input.expected_sha256 !== undefined || !validHash(input.expected_version))) throw new Error('Chỉ dùng một version metadata hợp lệ để xóa.');
    const params = new URLSearchParams({ area, path });
    if (input.expected_version !== undefined) params.set('expected_version', input.expected_version);
    else params.set('expected_sha256', input.expected_sha256 ?? '');
    return fileRequest<{ status: 'deleted' }>(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/files?${params}`, { method: 'DELETE', csrfToken }, (result) => result.status === 'deleted');
  },
  healthz(signal?: AbortSignal): Promise<HealthResponse> {
    return request<HealthResponse>('/healthz', { signal });
  },

  async getSession(signal?: AbortSignal): Promise<BrowserSession> {
    const value = await request<BrowserSession>('/api/v1/browser/session', { signal });
    if (value && Object.prototype.hasOwnProperty.call(value, 'features') && !validTenantFeatures(value.features)) throw new ApiError(200, 'invalid_response', 'Quyền chức năng trong phiên không hợp lệ.', '');
    return value;
  },

  loginAdmin(apiKey: string): Promise<BrowserSession> {
    return request<BrowserSession>('/api/v1/browser/login', {
      method: 'POST',
      body: { api_key: apiKey },
    });
  },

  async exchangeToken(token: string): Promise<BrowserSession> {
    const value = await request<BrowserSession>('/api/v1/browser/exchange', {
      method: 'POST',
      body: { token },
    });
    if (value && Object.prototype.hasOwnProperty.call(value, 'features') && !validTenantFeatures(value.features)) throw new ApiError(200, 'invalid_response', 'Quyền chức năng trong phiên không hợp lệ.', '');
    return value;
  },

  logout(csrfToken: string): Promise<void> {
    return request<void>('/api/v1/session', {
      method: 'DELETE',
      csrfToken,
    });
  },

  listPlans(signal?: AbortSignal): Promise<PlansResponse> {
    return request<PlansResponse>('/api/v1/plans', { signal });
  },

  listPlanVersions(name: string, signal?: AbortSignal, beforeVersion?: string): Promise<{ data: Plan[]; next_cursor: string | null; limit: number }> {
    const query = new URLSearchParams({ limit: '100' });
    if (beforeVersion) query.set('before_version', beforeVersion);
    return request(`/api/v1/plans/${encodeURIComponent(name)}/versions?${query}`, { signal, successStatus: 200 });
  },

  createPlan(csrfToken: string, input: CreatePlanInput, idempotencyKey = newIdempotencyKey()): Promise<{ plan: Plan }> {
    return planMutation('/api/v1/plans', { method: 'POST', csrfToken, body: input, idempotencyKey, successStatus: 201 });
  },

  publishPlanVersion(csrfToken: string, name: string, input: PublishPlanInput, idempotencyKey = newIdempotencyKey()): Promise<{ plan: Plan }> {
    return planMutation(`/api/v1/plans/${encodeURIComponent(name)}/versions`, { method: 'POST', csrfToken, body: input, idempotencyKey, successStatus: 201 });
  },

  setPlanActive(csrfToken: string, name: string, input: { expected_version: number; active: boolean }, idempotencyKey = newIdempotencyKey()): Promise<{ plan: Plan }> {
    return planMutation(`/api/v1/plans/${encodeURIComponent(name)}`, { method: 'PATCH', csrfToken, body: input, idempotencyKey, successStatus: 200 });
  },

  async deletePlan(csrfToken: string, name: string, input: { expected_version: number; confirm_name: string }, idempotencyKey: string): Promise<{ name: string; version: number; deleted: true }> {
    const value = await request<unknown>(`/api/v1/plans/${encodeURIComponent(name)}`, { method: 'DELETE', csrfToken, body: input, idempotencyKey, successStatus: 200 });
    if (!value || typeof value !== 'object' || Array.isArray(value)) throw new ApiError(200, 'invalid_response', 'Chưa xác nhận được kết quả xóa gói.', '');
    const result = value as Record<string, unknown>;
    if (Object.keys(result).length !== 3 || result.name !== name || result.version !== input.expected_version || result.deleted !== true) throw new ApiError(200, 'invalid_response', 'Chưa xác nhận được kết quả xóa gói.', '');
    return result as { name: string; version: number; deleted: true };
  },

  listRuntimes(signal?: AbortSignal): Promise<{ data: RuntimeOption[] }> {
    return request('/api/v1/runtimes', { signal });
  },

  listDatabaseEngines(signal?: AbortSignal): Promise<{ data: DatabaseEngineOption[] }> {
    return request('/api/v1/database-engines', { signal });
  },

  listDatabases(accountId: string, signal?: AbortSignal): Promise<DatabasesResponse> {
    return request(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/databases`, { signal });
  },

  listDomains(accountId: string, signal?: AbortSignal): Promise<DomainsResponse> {
    return request(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/domains`, { signal });
  },

  createDomain(csrfToken: string, accountId: string, input: CreateDomainInput): Promise<MutationAccepted> {
    return request(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/domains`, {
      method: 'POST', csrfToken, idempotencyKey: newIdempotencyKey(), body: input,
    });
  },

  deleteDomain(csrfToken: string, accountId: string, domainId: string): Promise<MutationAccepted> {
    return request(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/domains/${encodeURIComponent(domainId)}`, {
      method: 'DELETE', csrfToken, idempotencyKey: newIdempotencyKey(),
    });
  },

  createDatabase(csrfToken: string, accountId: string, input: CreateDatabaseInput): Promise<MutationAccepted> {
    return request(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/databases`, {
      method: 'POST', csrfToken, idempotencyKey: newIdempotencyKey(), body: input,
    });
  },

  deleteDatabase(csrfToken: string, accountId: string, databaseId: string): Promise<MutationAccepted> {
    return request(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/databases/${encodeURIComponent(databaseId)}`, {
      method: 'DELETE', csrfToken, idempotencyKey: newIdempotencyKey(),
    });
  },

  async configureRuntime(csrfToken: string, accountId: string, input: ConfigureRuntimeInput, idempotencyKey = newIdempotencyKey()): Promise<MutationAccepted> {
    const accepted = await request<MutationAccepted>(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/runtime`, {
      method: 'POST',
      csrfToken,
      idempotencyKey,
      body: input,
      successStatus: 202,
    });
    if (!accepted || typeof accepted.job_id !== 'string' || !accepted.job_id ||
        (accepted.account_id !== undefined && accepted.account_id !== accountId)) {
      throw new ApiError(202, 'invalid_response', 'Chưa xác nhận được mã tác vụ. Hãy gửi lại cùng yêu cầu.', '');
    }
    return accepted;
  },

  listAccounts(signal?: AbortSignal, query?: import('./types').AccountListQuery): Promise<AccountsResponse> {
    const params = new URLSearchParams();
    if (query?.q !== undefined) params.set('q', query.q);
    if (query?.status !== undefined && query.status !== 'all') params.set('status', query.status);
    if (query?.page !== undefined) params.set('page', String(query.page));
    if (query?.per_page !== undefined) params.set('per_page', String(query.per_page));
    return request<AccountsResponse>(`/api/v1/hosting-accounts${params.size ? `?${params}` : ''}`, { signal });
  },

  getAccount(accountId: string, signal?: AbortSignal): Promise<Account> {
    return request<Account>(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}`, { signal });
  },

  listJobs(accountId: string, signal?: AbortSignal): Promise<JobsResponse> {
    const qs = new URLSearchParams({ account_id: accountId });
    return request<JobsResponse>(`/api/v1/jobs?${qs.toString()}`, { signal });
  },

  getJob(jobId: string, signal?: AbortSignal): Promise<Job> {
    return request<Job>(`/api/v1/jobs/${encodeURIComponent(jobId)}`, { signal });
  },

  async createAccount(csrfToken: string, input: CreateAccountInput, idempotencyKey = newIdempotencyKey()): Promise<MutationAccepted> {
    const value = await request<MutationAccepted>('/api/v1/hosting-accounts', {
      method: 'POST',
      csrfToken,
      idempotencyKey,
      body: input,
      sensitive: input.password !== undefined,
      successStatus: 202,
    });
    if (!value || typeof value.job_id !== 'string' || !/^job_[a-zA-Z0-9_-]{1,128}$/.test(value.job_id) || typeof value.account_id !== 'string' || !value.account_id.startsWith('host_') || value.status !== 'accepted') throw new ApiError(202, 'invalid_response', 'Chưa xác nhận được yêu cầu tạo hosting.', '');
    return value;
  },

  changePlan(csrfToken: string, accountId: string, planName: string, idempotencyKey = newIdempotencyKey()): Promise<MutationAccepted> {
    return request<MutationAccepted>(
      `/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/change-plan`,
      {
        method: 'POST',
        csrfToken,
        body: { plan_name: planName },
        idempotencyKey,
      },
    );
  },

  async setAccountQuota(csrfToken: string, accountId: string, input: { expected_revision: number; disk_bytes: number | null }, idempotencyKey: string): Promise<MutationAccepted> {
    const result = await request<MutationAccepted>(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/quota`, { method: 'POST', csrfToken, idempotencyKey, body: input, successStatus: 202 });
    if (!result || typeof result.job_id !== 'string' || !/^job_[a-zA-Z0-9_-]{1,128}$/.test(result.job_id) || result.status !== 'accepted' || (result.account_id !== undefined && result.account_id !== accountId)) throw new ApiError(202, 'invalid_response', 'Chưa xác nhận được yêu cầu đổi quota.', '');
    return result;
  },

  suspendAccount(
    csrfToken: string,
    accountId: string,
    reason: SuspensionReason,
    idempotencyKey = newIdempotencyKey(),
  ): Promise<MutationAccepted> {
    return request<MutationAccepted>(
      `/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/suspend`,
      {
        method: 'POST',
        csrfToken,
        body: { reason },
        idempotencyKey,
      },
    );
  },

  unsuspendAccount(
    csrfToken: string,
    accountId: string,
    reason: SuspensionReason,
    idempotencyKey = newIdempotencyKey(),
  ): Promise<MutationAccepted> {
    return request<MutationAccepted>(
      `/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/unsuspend`,
      {
        method: 'POST',
        csrfToken,
        body: { reason },
        idempotencyKey,
      },
    );
  },

  reconcileAccount(csrfToken: string, accountId: string): Promise<MutationAccepted> {
    return request<MutationAccepted>(
      `/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/reconcile`,
      {
        method: 'POST',
        csrfToken,
        idempotencyKey: newIdempotencyKey(),
        body: {},
      },
    );
  },

  deleteAccount(csrfToken: string, accountId: string, idempotencyKey = newIdempotencyKey()): Promise<MutationAccepted> {
    return request<MutationAccepted>(`/api/v1/hosting-accounts/${encodeURIComponent(accountId)}`, {
      method: 'DELETE',
      csrfToken,
      idempotencyKey,
    });
  },

  createLoginLink(csrfToken: string, accountId: string): Promise<LoginLinkResponse> {
    return request<LoginLinkResponse>(
      `/api/v1/hosting-accounts/${encodeURIComponent(accountId)}/login-links`,
      {
        method: 'POST',
        csrfToken,
        body: {},
      },
    );
  },
};
