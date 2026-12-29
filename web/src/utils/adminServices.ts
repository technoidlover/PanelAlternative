import type { AdminService, AdminServiceAction, AdminServiceActionAccepted, AdminServiceActionsResponse, AdminServiceOperation, AdminServicesResponse } from '../api/adminServicesTypes';

export const SERVICE_ACTIONS: readonly AdminServiceAction[] = ['start', 'stop', 'restart', 'reload'];
export const SERVICE_ACTION_LABELS: Record<AdminServiceAction, string> = { start: 'Khởi động', stop: 'Dừng', restart: 'Khởi động lại', reload: 'Nạp lại cấu hình' };
export const SERVICE_OPERATION_LABELS = { queued: 'Đang chờ', running: 'Đang chạy', succeeded: 'Thành công', failed: 'Thất bại', uncertain: 'Cần kiểm tra thủ công' };
const object = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v);
const text = (v: unknown, max = 256): v is string => typeof v === 'string' && v.length <= max && !/[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f]/u.test(v);
const id = (v: unknown): v is string => text(v) && /^[a-zA-Z0-9][a-zA-Z0-9_.:@-]*$/.test(v);
const date = (v: unknown): v is string => typeof v === 'string' && /^\d{4}-\d\d-\d\dT/.test(v) && Number.isFinite(Date.parse(v));

export function validAdminService(v: unknown): v is AdminService {
  return object(v) && id(v.id) && text(v.label) && text(v.unit) && text(v.load) && text(v.active) && text(v.sub) && text(v.enabled) &&
    ['available', 'unavailable', 'not_found'].includes(v.status as string) &&
    (v.actions === undefined || (Array.isArray(v.actions) && v.actions.length <= 16 && v.actions.every(a => text(a, 64))));
}
export function validAdminServicesResponse(v: unknown): v is AdminServicesResponse {
  return object(v) && date(v.collected_at) && Array.isArray(v.data) && v.data.length <= 256 && v.data.every(validAdminService) && new Set(v.data.map(s => s.id)).size === v.data.length;
}
export function validAdminServiceAction(v: unknown, expectedId?: string): v is AdminServiceOperation {
  return object(v) && id(v.id) && (!expectedId || v.id === expectedId) && id(v.service) && SERVICE_ACTIONS.includes(v.action as AdminServiceAction) &&
    Object.hasOwn(SERVICE_OPERATION_LABELS, v.status as string) && text(v.error, 16384) && date(v.created_at) && date(v.updated_at);
}
export const validAdminServiceOperation = validAdminServiceAction;
export function validAdminServiceActionsResponse(v: unknown, limit = 25): v is AdminServiceActionsResponse {
  return object(v) && Array.isArray(v.data) && v.data.length <= limit && v.data.every(r => validAdminServiceAction(r)) && new Set(v.data.map(r => r.id)).size === v.data.length;
}
export function validAdminServiceActionAccepted(v: unknown): v is AdminServiceActionAccepted {
  return object(v) && id(v.operation_id) && v.status === 'queued';
}

export function allowedServiceActions(service: AdminService): AdminServiceAction[] {
  if (service.status !== 'available' || /(?:control|agent)/i.test(service.id + ' ' + service.unit)) return [];
  const actions = service.actions ?? [];
  return SERVICE_ACTIONS.filter(a => actions.includes(a));
}
export function canSubmitServiceAction(service: AdminService, action: AdminServiceAction, confirmation: string, scopes: readonly string[], csrfToken: string): boolean {
  const has = (s: string) => scopes.includes('*') || scopes.includes(s);
  return has('server.read') && has('server.manage') && !!csrfToken && confirmation === service.id && allowedServiceActions(service).includes(action);
}
export function filterAdminServices(data: AdminService[], query: string, state: string): AdminService[] {
  const q = query.trim().toLocaleLowerCase();
  return data.filter(s => `${s.id} ${s.label} ${s.unit}`.toLocaleLowerCase().includes(q) && (state === 'all' || s.status === state || s.active === state));
}

/** A read timeout never retries a mutation; abort propagates to the actual request. */
export async function serviceRead<T>(read: (signal: AbortSignal) => Promise<T>, signal: AbortSignal, timeout = 12000): Promise<T> {
  if (signal.aborted) throw new Error('read_aborted');
  const controller = new AbortController();
  let timer: ReturnType<typeof setTimeout> | undefined;
  let abort: () => void = () => {};
  const cancelled = new Promise<never>((_, reject) => {
    abort = () => { controller.abort(); reject(new Error('read_aborted')); };
    signal.addEventListener('abort', abort, { once: true });
    timer = setTimeout(() => { controller.abort(); reject(new Error('read_timeout')); }, timeout);
  });
  try { return await Promise.race([read(controller.signal), cancelled]); }
  finally { clearTimeout(timer); signal.removeEventListener('abort', abort); }
}
export function servicePollDelay(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    const done = () => { signal.removeEventListener('abort', abort); resolve(); };
    const timer = setTimeout(done, ms);
    const abort = () => { clearTimeout(timer); signal.removeEventListener('abort', abort); reject(new Error('poll_aborted')); };
    signal.addEventListener('abort', abort, { once: true });
    if (signal.aborted) abort();
  });
}
export async function pollServiceOperation(
  read: (signal: AbortSignal) => Promise<unknown>, expected: { id: string; service?: string; action?: AdminServiceAction },
  signal: AbortSignal, onUpdate: (op: AdminServiceOperation) => void,
  options: { maxReads?: number; interval?: number; delay?: typeof servicePollDelay } = {},
): Promise<AdminServiceOperation> {
  const max = Math.min(40, Math.max(1, options.maxReads ?? 40));
  for (let i = 0; i < max; i++) {
    if (signal.aborted) throw new Error('poll_aborted');
    const op = await serviceRead(read, signal);
    if (signal.aborted) throw new Error('poll_aborted');
    if (!validAdminServiceAction(op, expected.id) || (expected.service && op.service !== expected.service) || (expected.action && op.action !== expected.action)) throw new Error('invalid_response');
    onUpdate(op);
    if (!['queued', 'running'].includes(op.status)) return op;
    if (i + 1 < max) await (options.delay ?? servicePollDelay)(options.interval ?? 1500, signal);
  }
  throw new Error('poll_limit');
}
