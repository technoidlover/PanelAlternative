import type { AdminDNSAccepted, AdminDNSClient, AdminDNSManagedZone, AdminDNSMutation, AdminDNSOperation, AdminDNSOperationsResponse, AdminDNSRecord, AdminDNSRecordType, AdminDNSRecoveryAccepted, AdminDNSZoneInput, AdminDNSZonesResponse } from '../api/adminDNSTypes';

export const DNS_RECORD_TYPES: readonly AdminDNSRecordType[] = ['A', 'AAAA', 'CNAME', 'MX', 'NS', 'TXT', 'SRV', 'CAA'];
export const DNS_ZONE_LABELS = { pending: 'Đang chờ áp dụng', ready: 'Đã áp dụng', failed: 'Áp dụng lỗi', uncertain: 'Cần khôi phục' };
export const DNS_OPERATION_LABELS = { queued: 'Đang chờ', running: 'Đang thực hiện', succeeded: 'Thành công', failed: 'Thất bại', uncertain: 'Cần khôi phục' };
export const DNS_SOA = { ttl: 300, refresh: 3600, retry: 600, expire: 1209600, minimum: 300 } as const;
export const DNS_MAX_REQUEST_BYTES = 65536;
export const dnsPayloadBytes = (payload: unknown): number => new TextEncoder().encode(JSON.stringify(payload)).byteLength;
export function dnsRequestError(payload: unknown): string {
  return dnsPayloadBytes(payload) > DNS_MAX_REQUEST_BYTES ? 'Nội dung yêu cầu vượt 64 KiB (65536 byte). Hãy giảm số bản ghi hoặc độ dài giá trị trước khi gửi.' : '';
}
const object = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v);
const uint = (v: unknown, max = 4294967295): v is number => typeof v === 'number' && Number.isInteger(v) && v >= 0 && v <= max;
const plain = (v: unknown, max: number): v is string => typeof v === 'string' && new TextEncoder().encode(v).length <= max && !/[\p{Cc}\p{Cf}\p{Cs}]/u.test(v);
const version = (v: unknown): v is string => typeof v === 'string' && v.length === 64 && /^[a-f0-9]{64}$/.test(v);
const operationID = (v: unknown): v is string => typeof v === 'string' && v.length === 28 && /^dns_[a-f0-9]{24}$/.test(v);
const label = /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/;
const ownerLabel = /^[a-z0-9_](?:[a-z0-9_-]{0,61}[a-z0-9_])?$/;

export function validDNSZoneName(v: unknown): v is string {
  return plain(v, 253) && v.split('.').length >= 2 && v.split('.').every(p => label.test(p));
}
function ipv4(v: string): string | null {
  const parts = v.split('.');
  return parts.length === 4 && parts.every(p => /^(?:0|[1-9][0-9]{0,2})$/.test(p) && +p <= 255) ? parts.join('.') : null;
}
function ipv6(v: string): string | null {
  if (!v.includes(':') || /[^0-9a-fA-F:.]/.test(v)) return null;
  let source = v;
  if (source.includes('.')) {
    const last = source.lastIndexOf(':'), tail = ipv4(source.slice(last + 1));
    if (!tail) return null;
    const p = tail.split('.').map(Number);
    source = source.slice(0, last + 1) + ((p[0] << 8) | p[1]).toString(16) + ':' + ((p[2] << 8) | p[3]).toString(16);
  }
  const halves = source.split('::');
  if (halves.length > 2) return null;
  const left = halves[0] ? halves[0].split(':') : [], right = halves.length === 2 && halves[1] ? halves[1].split(':') : [];
  if (![...left, ...right].every(p => /^[a-fA-F0-9]{1,4}$/.test(p))) return null;
  if (halves.length === 1 && left.length !== 8 || halves.length === 2 && left.length + right.length >= 8) return null;
  return [...left, ...Array(8 - left.length - right.length).fill('0'), ...right].map(p => parseInt(p, 16).toString(16)).join(':');
}
export function dnsHostname(v: unknown): string | null {
  if (typeof v !== 'string') return null;
  const name = v.endsWith('.') ? v.slice(0, -1) : v;
  return validDNSZoneName(name) && !ipv4(name) ? name + '.' : null;
}
export function dnsOwner(name: string, zone: string): string | null {
  if (!plain(name, 254)) return null;
  const full = name === '@' ? zone + '.' : name.endsWith('.') ? name : name + '.' + zone + '.';
  if (full.length > 254 || (full !== zone + '.' && !full.endsWith('.' + zone + '.'))) return null;
  return full.slice(0, -1).split('.').every((p, i) => p === '*' && i === 0 || ownerLabel.test(p)) ? full : null;
}

/** Mirrors native NormalizeDNSZone, including byte limits, RRset TTL and CNAME rules. */
export function dnsZoneInputError(input: AdminDNSZoneInput): string {
  if (!validDNSZoneName(input.name)) return 'Tên zone cần là tên miền chữ thường, không có dấu chấm cuối; dùng punycode nếu cần.';
  const primary = dnsHostname(input.primary_ns), hostmaster = dnsHostname(input.hostmaster);
  if (!primary) return 'Primary NS cần là tên máy chủ DNS đầy đủ, không phải địa chỉ IP.';
  if (!hostmaster) return 'Hostmaster cần ở dạng tên DNS, ví dụ hostmaster.example.com; không dùng dấu @.';
  if (!Array.isArray(input.records) || input.records.length < 1 || input.records.length > 256) return 'Zone cần từ 1 đến 256 bản ghi, bao gồm NS tại gốc trỏ đến Primary NS.';
  const seen = new Set<string>(), ttls = new Map<string, number>(), types = new Map<string, Set<string>>(), cnames = new Map<string, string>();
  let primaryFound = false;
  for (let i = 0; i < input.records.length; i++) {
    const r = input.records[i], prefix = `Bản ghi ${i + 1}: `;
    if (!object(r) || typeof r.name !== 'string') return prefix + 'Tên bản ghi không hợp lệ.';
    const owner = dnsOwner(r.name, input.name);
    if (!owner) return prefix + 'Tên phải nằm trong zone; dùng @, tên tương đối hoặc tên đầy đủ có dấu chấm cuối.';
    if (!DNS_RECORD_TYPES.includes(r.type)) return prefix + 'Chỉ hỗ trợ A, AAAA, CNAME, MX, NS, TXT, SRV và CAA.';
    if (!uint(r.ttl, 604800)) return prefix + 'TTL cần là số nguyên từ 0 đến 604800 giây.';
    if (!plain(r.value, 1024)) return prefix + 'Giá trị tối đa 1024 byte UTF-8, không có ký tự điều khiển.';
    if (r.type !== 'MX' && r.type !== 'SRV' && r.priority !== undefined) return prefix + 'Chỉ MX và SRV có độ ưu tiên.';
    if (r.type !== 'SRV' && (r.weight !== undefined || r.port !== undefined)) return prefix + 'Chỉ SRV có trọng số và cổng.';
    if (r.type !== 'CAA' && (r.flags !== undefined || r.tag !== undefined && r.tag !== '')) return prefix + 'Chỉ CAA có flags và tag.';
    let value = r.value;
    if (r.type === 'A' || r.type === 'AAAA') {
      const ip = r.type === 'A' ? ipv4(value) : ipv6(value);
      if (!ip) return prefix + (r.type === 'A' ? 'Cần địa chỉ IPv4 hợp lệ.' : 'Cần địa chỉ IPv6 hợp lệ, không kèm zone ID.');
      value = ip;
    } else if (r.type === 'SRV') {
      if (![r.priority, r.weight, r.port].every(n => uint(n, 65535))) return prefix + 'Priority, weight và port SRV cần là số nguyên từ 0 đến 65535.';
      const target = value === '.' ? '.' : dnsHostname(value);
      if (!target) return prefix + 'Đích SRV cần là tên máy chủ đầy đủ hoặc dấu chấm (dịch vụ không khả dụng).';
      value = target;
    } else if (r.type === 'CAA') {
      if (!uint(r.flags, 255) || typeof r.tag !== 'string' || !/^[a-zA-Z0-9]{1,15}$/.test(r.tag) || !value) return prefix + 'CAA cần flags 0–255, tag gồm 1–15 chữ/số và giá trị không rỗng.';
    } else if (r.type !== 'TXT') {
      const target = dnsHostname(value);
      if (!target) return prefix + 'Đích cần là tên máy chủ đầy đủ, không phải địa chỉ IP.';
      value = target;
      if (r.type === 'MX' && !uint(r.priority, 65535)) return prefix + 'Độ ưu tiên MX cần là số nguyên từ 0 đến 65535.';
      if (r.type === 'CNAME') {
        if (owner === input.name + '.' || cnames.has(owner)) return prefix + 'Chỉ một CNAME trên mỗi tên và không đặt CNAME tại gốc zone.';
        cnames.set(owner, target);
      }
      if (r.type === 'NS' && owner === input.name + '.' && value === primary) primaryFound = true;
    } else if (!value) return prefix + 'TXT không được để trống.';
    const rrset = owner + '/' + r.type;
    if (ttls.has(rrset) && ttls.get(rrset) !== r.ttl) return prefix + 'Các bản ghi cùng tên và loại cần cùng TTL.';
    ttls.set(rrset, r.ttl);
    const key = JSON.stringify([owner, r.type, r.ttl, value, r.priority ?? null, r.weight ?? null, r.port ?? null, r.flags ?? null, r.tag ?? '']);
    if (seen.has(key)) return prefix + 'Bản ghi bị trùng.';
    seen.add(key);
    const group = types.get(owner) ?? new Set<string>(); group.add(r.type); types.set(owner, group);
  }
  if (!primaryFound) return 'Cần ít nhất một NS tại gốc (@) có đích trùng Primary NS.';
  for (const [owner, group] of types) {
    if (group.has('CNAME') && group.size > 1) return 'CNAME không được dùng chung tên với loại bản ghi khác.';
    const visited = new Set<string>();
    for (let target = owner; cnames.has(target); target = cnames.get(target)!) {
      if (visited.has(target)) return 'Chuỗi CNAME tạo thành vòng lặp.';
      visited.add(target);
    }
  }
  for (const r of input.records) {
    if (r.type === 'SRV' && cnames.has(dnsHostname(r.value) ?? '')) return 'Đích SRV không được là CNAME trong zone.';
  }
  return '';
}

function timestamp(v: unknown): boolean {
  if (typeof v !== 'string' || v.length > 64) return false;
  const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2}):(\d{2})(?:\.\d+)?(?:Z|[+-](\d{2}):(\d{2}))$/.exec(v);
  if (!m || m[0] !== v) return false;
  const year = +m[1], month = +m[2], day = +m[3], leap = year % 4 === 0 && (year % 100 !== 0 || year % 400 === 0);
  return month >= 1 && month <= 12 && day >= 1 && day <= [31, leap ? 29 : 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31][month - 1] &&
    +m[4] <= 23 && +m[5] <= 59 && +m[6] <= 59 && +(m[7] ?? 0) <= 23 && +(m[8] ?? 0) <= 59 && Number.isFinite(Date.parse(v));
}
export function validAdminDNSZone(v: unknown, expectedName?: string): v is AdminDNSManagedZone {
  if (!object(v) || !object(v.zone) || !validDNSZoneName(v.zone.name) || expectedName !== undefined && v.zone.name !== expectedName ||
      !uint(v.zone.serial) || v.zone.serial === 0 || !version(v.version) || v.applied_version !== '' && !version(v.applied_version) ||
      typeof v.status !== 'string' || !Object.hasOwn(DNS_ZONE_LABELS, v.status) || !timestamp(v.created_at) || !timestamp(v.updated_at) ||
      !Array.isArray(v.zone.records) || typeof v.zone.primary_ns !== 'string' || typeof v.zone.hostmaster !== 'string') return false;
  if (v.status === 'ready' && v.applied_version !== v.version) return false;
  return dnsZoneInputError(v.zone as unknown as AdminDNSZoneInput) === '';
}
export function validAdminDNSZonesResponse(v: unknown): v is AdminDNSZonesResponse {
  if (!object(v) || !Array.isArray(v.record_types)) return false;
  const recordTypes = v.record_types;
  return object(v) && v.max_zones === 100 && v.max_records === 256 && Array.isArray(v.record_types) &&
    recordTypes.length >= 6 && recordTypes.length <= DNS_RECORD_TYPES.length && DNS_RECORD_TYPES.slice(0, 6).every(t => recordTypes.includes(t)) && recordTypes.every(t => DNS_RECORD_TYPES.includes(t as AdminDNSRecordType)) && new Set(recordTypes).size === recordTypes.length &&
    Array.isArray(v.data) && v.data.length <= 100 && v.data.every(z => validAdminDNSZone(z)) && new Set(v.data.map(z => z.zone.name)).size === v.data.length;
}
export function validAdminDNSOperation(v: unknown, expected?: { id?: string; zone?: string; action?: 'upsert' | 'delete' }): v is AdminDNSOperation {
  return object(v) && operationID(v.id) && validDNSZoneName(v.zone_name) && ['upsert', 'delete'].includes(v.action as string) &&
    typeof v.status === 'string' && Object.hasOwn(DNS_OPERATION_LABELS, v.status) && plain(v.error, 4096) && timestamp(v.created_at) && timestamp(v.updated_at) &&
    (!expected?.id || expected.id === v.id) && (!expected?.zone || expected.zone === v.zone_name) && (!expected?.action || expected.action === v.action);
}
export function validAdminDNSOperationsResponse(v: unknown, limit = 25): v is AdminDNSOperationsResponse {
  return uint(limit, 100) && limit > 0 && object(v) && Array.isArray(v.data) && v.data.length <= limit && v.data.every(o => validAdminDNSOperation(o)) && new Set(v.data.map(o => o.id)).size === v.data.length;
}
export function validAdminDNSAccepted(v: unknown, name?: string): v is AdminDNSAccepted {
  return validAdminDNSRecoveryAccepted(v, name) && version((v as unknown as Record<string, unknown>).version);
}
export function validAdminDNSRecoveryAccepted(v: unknown, name?: string, id?: string): v is AdminDNSRecoveryAccepted {
  return object(v) && operationID(v.operation_id) && v.status === 'queued' && validDNSZoneName(v.zone_name) && (!name || v.zone_name === name) && (!id || v.operation_id === id);
}
export function canManageDNS(scopes: readonly string[], csrfToken: string): boolean {
  return !!csrfToken && (scopes.includes('*') || scopes.includes('dns.read')) && (scopes.includes('*') || scopes.includes('dns.manage'));
}
export function dnsCatalogBusy(zones: AdminDNSManagedZone[], operations: AdminDNSOperation[]): boolean {
  return zones.some(z => ['pending', 'uncertain'].includes(z.status)) || operations.some(o => ['queued', 'running', 'uncertain'].includes(o.status));
}
export function dnsZonePath(name: string): string {
  if (!validDNSZoneName(name)) throw new Error('invalid_zone');
  return `/api/v1/admin/dns/zones/${encodeURIComponent(name)}`;
}
export function dnsOperationPath(id: string): string {
  if (!operationID(id)) throw new Error('invalid_operation');
  return `/api/v1/admin/dns/operations/${encodeURIComponent(id)}`;
}

export async function dnsRead<T>(read: (signal: AbortSignal) => Promise<T>, signal: AbortSignal, timeout = 12000): Promise<T> {
  if (signal.aborted) throw new Error('read_aborted');
  const controller = new AbortController();
  let timer: ReturnType<typeof setTimeout> | undefined;
  let abort = () => {};
  const cancelled = new Promise<never>((_, reject) => {
    abort = () => { controller.abort(); reject(new Error('read_aborted')); };
    signal.addEventListener('abort', abort, { once: true });
    timer = setTimeout(() => { controller.abort(); reject(new Error('read_timeout')); }, timeout);
  });
  try { return await Promise.race([read(controller.signal), cancelled]); }
  finally { clearTimeout(timer); signal.removeEventListener('abort', abort); }
}
export function dnsPollDelay(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    const done = () => { signal.removeEventListener('abort', abort); resolve(); };
    const timer = setTimeout(done, ms);
    const abort = () => { clearTimeout(timer); signal.removeEventListener('abort', abort); reject(new Error('poll_aborted')); };
    signal.addEventListener('abort', abort, { once: true }); if (signal.aborted) abort();
  });
}
export async function pollDNSOperation(read: (signal: AbortSignal) => Promise<unknown>, expected: { id: string; zone: string; action: 'upsert' | 'delete' }, signal: AbortSignal,
  update: (op: AdminDNSOperation) => void, options: { maxReads?: number; interval?: number; delay?: typeof dnsPollDelay } = {}): Promise<AdminDNSOperation> {
  const max = Math.min(40, Math.max(1, options.maxReads ?? 40));
  for (let i = 0; i < max; i++) {
    const op = await dnsRead(read, signal);
    if (signal.aborted) throw new Error('poll_aborted');
    if (!validAdminDNSOperation(op, expected)) throw new Error('invalid_response');
    update(op);
    if (!['queued', 'running'].includes(op.status)) return op;
    if (i + 1 < max) await (options.delay ?? dnsPollDelay)(options.interval ?? 1500, signal);
  }
  throw new Error('poll_limit');
}

export function newDNSZoneInput(): AdminDNSZoneInput { return { name: '', primary_ns: '', hostmaster: '', records: [] }; }
export function newDNSRecord(): AdminDNSRecord { return { name: '@', type: 'A', ttl: 300, value: '' }; }

/** Freeze the complete payload and idempotency key before the first network write. */
export function freezeDNSMutation(request: AdminDNSMutation): AdminDNSMutation {
  if (!validDNSZoneName(request.name) || !plain(request.key, 128) || request.key.length < 8) throw new Error('invalid_mutation');
  if (request.kind === 'create' || request.kind === 'update') {
    if (request.name !== request.input.name || dnsZoneInputError(request.input) || request.kind === 'update' && !version(request.input.expected_version)) throw new Error('invalid_mutation');
  } else if (request.input.confirmation !== request.name || request.kind === 'delete' && !version(request.input.expected_version) ||
      request.kind === 'recover' && (!operationID(request.id) || !['upsert', 'delete'].includes(request.action) || request.action === 'upsert' && !version(request.version))) throw new Error('invalid_mutation');
  if (dnsRequestError(request.input)) throw new Error('dns_payload_too_large');
  const copy = JSON.parse(JSON.stringify(request)) as AdminDNSMutation;
  if (copy.kind === 'create' || copy.kind === 'update') { copy.input.records.forEach(Object.freeze); Object.freeze(copy.input.records); }
  Object.freeze(copy.input);
  return Object.freeze(copy);
}

/** Exactly one write. Caller retains the frozen request on an ambiguous response. */
export function executeDNSMutation(client: AdminDNSClient, csrfToken: string, frozen: AdminDNSMutation, signal: AbortSignal): Promise<AdminDNSAccepted | AdminDNSRecoveryAccepted> {
  if (dnsRequestError(frozen.input)) return Promise.reject(new Error('dns_payload_too_large'));
  return dnsRead(s => frozen.kind === 'create' ? client.createAdminDNSZone(csrfToken, frozen.input, frozen.key, s)
    : frozen.kind === 'update' ? client.updateAdminDNSZone(csrfToken, frozen.name, frozen.input, frozen.key, s)
    : frozen.kind === 'delete' ? client.deleteAdminDNSZone(csrfToken, frozen.name, frozen.input, frozen.key, s)
    : client.recoverAdminDNSOperation(csrfToken, frozen.id, frozen.input, frozen.key, s), signal);
}

/** Operation success is followed by explicit version/absence readback. */
export async function readDNSCompletion(readZone: (name: string, signal: AbortSignal) => Promise<unknown>, readZones: (signal: AbortSignal) => Promise<unknown>,
  expected: { name: string; action: 'upsert' | 'delete'; version?: string }, signal: AbortSignal): Promise<{ catalog: AdminDNSZonesResponse; zone?: AdminDNSManagedZone }> {
  let zone: AdminDNSManagedZone | undefined;
  if (expected.action === 'delete') {
    try { await dnsRead(s => readZone(expected.name, s), signal); throw new Error('zone_still_present'); }
    catch (error) { if (!object(error) || error.status !== 404) throw error; }
  } else {
    const value = await dnsRead(s => readZone(expected.name, s), signal);
    if (!version(expected.version) || !validAdminDNSZone(value, expected.name) || value.status !== 'ready' || value.version !== expected.version || value.applied_version !== expected.version) throw new Error('readback_mismatch');
    zone = value;
  }
  const catalog = await dnsRead(readZones, signal);
  if (!validAdminDNSZonesResponse(catalog) || (expected.action === 'delete' ? catalog.data.some(z => z.zone.name === expected.name) : !catalog.data.some(z => z.zone.name === expected.name && z.status === 'ready' && z.version === expected.version && z.applied_version === expected.version))) throw new Error('readback_mismatch');
  return { catalog, zone };
}
