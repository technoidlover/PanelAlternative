import type { AdminJob, AdminJobsParams, AdminJobsResponse, AdminJobStatus } from '../api/adminJobsTypes';

export const ADMIN_JOB_STATUSES: readonly AdminJobStatus[] = ['queued', 'running', 'succeeded', 'failed'];
export const ADMIN_JOB_STATUS_LABELS: Record<AdminJobStatus, string> = {
  queued: 'Đang chờ', running: 'Đang chạy', succeeded: 'Thành công', failed: 'Thất bại',
};
const object = (v: unknown): v is Record<string, unknown> => v !== null && typeof v === 'object' && !Array.isArray(v);
const integer = (v: unknown): v is number => typeof v === 'number' && Number.isSafeInteger(v) && v >= 0;
const text = (v: unknown, max: number): v is string => typeof v === 'string' && [...v].length <= max &&
  !/[\p{Cc}\p{Cf}\p{Cs}]/u.test(v);
const identifier = (v: unknown): v is string => text(v, 256) && v.length > 0;
const operation = (v: unknown): v is string => typeof v === 'string' && /^[a-z_]{1,64}(?![\s\S])/.test(v);

function timestamp(v: unknown): v is string {
  if (typeof v !== 'string' || v.length > 64) return false;
  const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2}):(\d{2})(?:\.\d+)?(?:Z|([+-])(\d{2}):(\d{2}))$/.exec(v);
  if (!m || m[0] !== v) return false;
  const year = +m[1], month = +m[2], day = +m[3];
  const leap = year % 4 === 0 && (year % 100 !== 0 || year % 400 === 0);
  const days = [31, leap ? 29 : 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31];
  return month >= 1 && month <= 12 && day >= 1 && day <= days[month - 1] &&
    +m[4] <= 23 && +m[5] <= 59 && +m[6] <= 59 && +(m[8] ?? 0) <= 23 && +(m[9] ?? 0) <= 59 && Number.isFinite(Date.parse(v));
}

export function validAdminJob(value: unknown, expectedId?: string): value is AdminJob {
  return object(value) && identifier(value.id) && (expectedId === undefined || value.id === expectedId) &&
    identifier(value.account_id) && (value.username === null || identifier(value.username)) &&
    (value.hostname === null || identifier(value.hostname)) && operation(value.operation) &&
    ADMIN_JOB_STATUSES.includes(value.status as AdminJobStatus) && integer(value.attempts) &&
    integer(value.generation) && text(value.error, 4096) && timestamp(value.created_at) &&
    timestamp(value.updated_at) && timestamp(value.run_after) && (value.lease_until === null || timestamp(value.lease_until));
}

export function validAdminJobsResponse(value: unknown, params: AdminJobsParams = {}): value is AdminJobsResponse {
  const page = params.page ?? 1, perPage = params.per_page ?? 25, status = params.status ?? 'all';
  if (!integer(page) || page < 1 || page > 1_000_000 || !integer(perPage) || perPage < 1 || perPage > 100 ||
      (status !== 'all' && !ADMIN_JOB_STATUSES.includes(status)) ||
      (params.operation !== undefined && !operation(params.operation)) ||
      (params.q !== undefined && (typeof params.q !== 'string' || [...params.q].length > 128 || /[\x00\p{Cs}]/u.test(params.q))) ||
      !object(value) || !Array.isArray(value.data) || !object(value.pagination)) return false;
  const p = value.pagination;
  if (p.page !== page || p.per_page !== perPage || !integer(p.total) || !integer(p.total_pages) ||
      p.total_pages !== Math.ceil(p.total / perPage) ||
      value.data.length !== Math.min(perPage, Math.max(0, p.total - (page - 1) * perPage))) return false;
  const seen = new Set<string>();
  return Array.from(value.data).every((job: unknown) => {
    if (!validAdminJob(job) || seen.has(job.id) || (status !== 'all' && job.status !== status) ||
        (params.operation !== undefined && job.operation !== params.operation)) return false;
    seen.add(job.id);
    return true;
  });
}
