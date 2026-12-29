import type { ServerMetric, ServerStatus } from './types';

export type AdminDiagnosticKind = 'services' | 'processes' | 'disks';
export type DiagnosticStatus = 'available' | 'partial' | 'unavailable';
export interface DiagnosticService {
  unit: string; status: 'available' | 'not_found' | 'unavailable';
  active: string | null; sub: string | null; load: string | null;
  main_pid: number | null; memory_bytes: number | null;
}
export interface DiagnosticInfo { cpu_model: ServerMetric<string>; kernel_release: ServerMetric<string>; os_release: ServerMetric<string> }
export interface DiagnosticServices { info: DiagnosticInfo; status: DiagnosticStatus; host: ServerStatus['host']; swap: ServerMetric<{ total_bytes: number; free_bytes: number }>; services: DiagnosticService[] }
export interface DiagnosticProcess {
  pid: number; ppid: number; uid: number; username: string | null; comm: string; state: string;
  rss_bytes: number; cpu_ticks: number; cpu_percent: number | null;
  start_time_ticks?: number;
}
export interface DiagnosticProcesses {
  status: DiagnosticStatus; processes: DiagnosticProcess[]; scanned: number; skipped: number;
  truncated: boolean; cpu_measurement: 'sampled_percent_one_core';
  sample_duration_ms: number | null; cpu_logical_cpus: number | null;
  boot_id?: string | null;
}
export interface DiagnosticMount {
  path: string; source: string; filesystem: string; status: 'available' | 'unavailable';
  total_bytes: number | null; free_bytes: number | null; available_bytes: number | null;
}
export interface DiagnosticDisks {
  status: DiagnosticStatus; mounts: DiagnosticMount[];
  io: { device: string; read_bytes: number; write_bytes: number; read_bytes_per_second: number | null; write_bytes_per_second: number | null }[];
  io_status: DiagnosticStatus; truncated: boolean;
  io_measurement: 'sampled_bytes_per_second'; sample_duration_ms: number | null;
}
export type AdminDiagnosticsResponse =
  | {kind: 'services'; collected_at: string; data: DiagnosticServices}
  | {kind: 'processes'; collected_at: string; data: DiagnosticProcesses}
  | {kind: 'disks'; collected_at: string; data: DiagnosticDisks};
