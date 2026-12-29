import type { AdminDiagnosticKind, AdminDiagnosticsResponse, DiagnosticProcess } from '../api/adminDiagnosticsTypes';

type Obj = Record<string, unknown>;
const obj = (v: unknown): v is Obj => !!v && typeof v === 'object' && !Array.isArray(v);
const str = (v: unknown, max = 256): v is string => typeof v === 'string' && v.length > 0 && v.length <= max && !/[\p{Cc}\p{Cf}]/u.test(v);
const num = (v: unknown): v is number => typeof v === 'number' && Number.isFinite(v) && v >= 0;
const int = (v: unknown): v is number => num(v) && Number.isSafeInteger(v);
const nullableInt = (v: unknown) => v === null || int(v);
const nullableString = (v: unknown) => v === null || str(v);
const datetime = (v: unknown): v is string => {
  if (!str(v, 64) || !/^\d{4}-\d{2}-\d{2}T(?:[01]\d|2[0-3]):[0-5]\d:[0-5]\d(?:\.\d{1,9})?(?:Z|[+-](?:[01]\d|2[0-3]):[0-5]\d)$/.test(v) || !Number.isFinite(Date.parse(v))) return false;
  const day = new Date(v.slice(0, 10) + 'T00:00:00Z');
  return Number.isFinite(day.getTime()) && day.toISOString().slice(0, 10) === v.slice(0, 10);
};
const status = (v: unknown) => v === 'available' || v === 'partial' || v === 'unavailable';
const list = (v: unknown, max: number, valid: (v: unknown) => boolean): v is unknown[] => Array.isArray(v) && v.length <= max && v.every(valid);
function metric(v: unknown, valid: (v: unknown) => boolean): boolean {
  return obj(v) && ((v.status === 'unavailable' && v.value === null) || (v.status === 'available' && valid(v.value)));
}
function filesystem(v: unknown): boolean {
  return obj(v) && str(v.path, 4096) && int(v.total_bytes) && int(v.free_bytes) && int(v.available_bytes)
    && v.available_bytes <= v.free_bytes && v.free_bytes <= v.total_bytes;
}
function host(v: unknown): boolean {
  return obj(v) && metric(v.hostname, x => str(x)) && str(v.os, 32) && str(v.architecture, 32) && int(v.logical_cpus) && v.logical_cpus > 0
    && metric(v.uptime_seconds, num) && metric(v.load_average, x => Array.isArray(x) && x.length === 3 && x.every(num))
    && metric(v.memory, x => obj(x) && int(x.total_bytes) && x.total_bytes > 0 && int(x.available_bytes) && x.available_bytes <= x.total_bytes)
    && metric(v.root_filesystem, filesystem);
}
const keys = (v: Obj, fields: string[]) => Object.keys(v).every(k => fields.includes(k));
const sample = (v: unknown) => num(v) && v >= 100 && v <= 4000;
const units = ['hosting-panel.service','hosting-agent.service','nginx.service','mariadb.service','postgresql.service','php8.3-fpm.service','postfix.service','dovecot.service','ssh.service'];
export function validAdminDiagnostics(value: unknown, kind: AdminDiagnosticKind): value is AdminDiagnosticsResponse {
  if (!obj(value) || value.kind !== kind || !datetime(value.collected_at) || !obj(value.data) || !status(value.data.status)) return false;
  const d = value.data;
  if (kind === 'services') {
    if (!obj(d.info) || !keys(d.info,['cpu_model','kernel_release','os_release']) || !['cpu_model','kernel_release','os_release'].every(k => metric((d.info as Obj)[k], x => str(x))) || !host(d.host) || !metric(d.swap, x => obj(x) && int(x.total_bytes) && int(x.free_bytes) && x.free_bytes <= x.total_bytes) || !list(d.services, 9, x => obj(x) && typeof x.unit === 'string' && units.includes(x.unit)
      && typeof x.status === 'string' && ['available','not_found','unavailable'].includes(x.status) && nullableString(x.active) && nullableString(x.sub) && nullableString(x.load)
      && nullableInt(x.main_pid) && nullableInt(x.memory_bytes)
      && (x.status !== 'available' || (str(x.active, 128) && str(x.sub, 128) && str(x.load, 128) && x.load !== 'not-found'))
      && (x.status !== 'not_found' || (x.load === 'not-found' && x.main_pid === null && x.memory_bytes === null)))) return false;
    return d.services.length === 9 && new Set(d.services.map(x => (x as Obj).unit)).size === 9;
  }
  if (kind === 'processes') {
    const sampled = sample(d.sample_duration_ms) && int(d.cpu_logical_cpus) && d.cpu_logical_cpus > 0 && d.cpu_logical_cpus <= 65536;
    if ((!sampled && (d.sample_duration_ms !== null || d.cpu_logical_cpus !== null))
      || (d.boot_id!==undefined && d.boot_id!==null && (typeof d.boot_id!=='string'||!/^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/.test(d.boot_id)))
      || !int(d.scanned) || d.scanned > 8192 || !int(d.skipped) || d.skipped > d.scanned || typeof d.truncated !== 'boolean' || d.cpu_measurement !== 'sampled_percent_one_core'
      || !list(d.processes, 500, x => obj(x) && keys(x,['pid','ppid','uid','username','comm','state','rss_bytes','cpu_ticks','cpu_percent','start_time_ticks']) && (x.start_time_ticks===undefined || int(x.start_time_ticks)&&x.start_time_ticks>0) && int(x.pid) && x.pid > 0 && int(x.ppid) && int(x.uid) && nullableString(x.username)
      && str(x.comm) && typeof x.state === 'string' && /^[RSDZTtXxKWIPN]$/.test(x.state) && int(x.rss_bytes) && int(x.cpu_ticks)
      && (x.cpu_percent === null || (sampled && num(x.cpu_percent) && x.cpu_percent <= (d.cpu_logical_cpus as number)*100)))) return false;
    if (d.status === 'available' && (!sampled || d.truncated || d.skipped !== 0 || d.processes.some(x => (x as Obj).cpu_percent === null))) return false;
    return d.processes.length + d.skipped <= d.scanned && d.processes.every((x, i, a) => i === 0 || ((a[i - 1] as Obj).pid as number) < ((x as Obj).pid as number));
  }
  if (d.io_measurement !== 'sampled_bytes_per_second' || (d.sample_duration_ms !== null && !sample(d.sample_duration_ms))) return false;
  if (!list(d.mounts, 128, x => obj(x) && str(x.path, 4096) && x.path.startsWith('/') && str(x.source, 4096) && str(x.filesystem, 128)
    && (x.status === 'available' ? filesystem(x) : x.status === 'unavailable' && x.total_bytes === null && x.free_bytes === null && x.available_bytes === null))
    || new Set(d.mounts.map(x => (x as Obj).path)).size !== d.mounts.length
    || !list(d.io, 128, x => obj(x) && keys(x,['device','read_bytes','write_bytes','read_bytes_per_second','write_bytes_per_second']) && str(x.device,128) && int(x.read_bytes) && int(x.write_bytes)
      && ((x.read_bytes_per_second === null && x.write_bytes_per_second === null) || (sample(d.sample_duration_ms) && num(x.read_bytes_per_second) && num(x.write_bytes_per_second) && x.read_bytes_per_second <= 2**50 && x.write_bytes_per_second <= 2**50)))
    || !status(d.io_status) || typeof d.truncated !== 'boolean' || new Set(d.io.map(x => (x as Obj).device)).size !== d.io.length) return false;
  const rates = d.io.filter(x => (x as Obj).read_bytes_per_second !== null).length;
  if (d.io_status === 'available' && (!sample(d.sample_duration_ms) || rates === 0 || rates !== d.io.length)) return false;
  if (d.io_status === 'partial' && (rates === 0 || !sample(d.sample_duration_ms))) return false;
  if (d.io_status === 'unavailable' && rates !== 0) return false;
  return d.status !== 'available' || (d.io_status === 'available' && !d.truncated && d.mounts.every(x => (x as Obj).status === 'available'));
}

export interface DiagnosticProcessTreeRow { process: DiagnosticProcess; depth: number; parentMissing: boolean; cycle: boolean }
/** Build all supplied PID/PPID links; filters keep ancestor context. Cycles and
 * parents outside the bounded sample become explicit roots, never hidden rows. */
export function diagnosticProcessTree(processes: DiagnosticProcess[], query = ''): DiagnosticProcessTreeRow[] {
  const rows = processes.slice(0,500).sort((a,b) => a.pid-b.pid);
  const byPID = new Map(rows.map(p => [p.pid,p]));
  const children = new Map<number,DiagnosticProcess[]>();
  for (const p of rows) { const siblings = children.get(p.ppid) ?? []; siblings.push(p); children.set(p.ppid,siblings); }
  const term = query.trim().toLocaleLowerCase('vi-VN');
  const included = new Set<number>();
  for (const p of rows) if (!term || [p.pid,p.ppid,p.uid,p.username,p.comm,p.state].join(' ').toLocaleLowerCase('vi-VN').includes(term)) {
    let current: DiagnosticProcess | undefined = p; const chain = new Set<number>();
    while(current && !chain.has(current.pid)) { chain.add(current.pid); included.add(current.pid); current = byPID.get(current.ppid); }
  }
  const out: DiagnosticProcessTreeRow[] = [], seen = new Set<number>();
  function walk(p: DiagnosticProcess, depth: number, cycle = false) {
    if (seen.has(p.pid) || !included.has(p.pid)) return;
    seen.add(p.pid);
    out.push({process:p,depth,parentMissing:p.ppid !== 0 && !byPID.has(p.ppid),cycle});
    for(const child of children.get(p.pid) ?? []) walk(child,depth+1);
  }
  for(const p of rows) if(p.ppid === 0 || !byPID.has(p.ppid)) walk(p,0);
  for(const p of rows) if(!seen.has(p.pid)) walk(p,0,true);
  return out;
}
