import { useEffect, useState } from 'react';
import type { ReactNode } from 'react';
import { api, ApiError } from '../api/client';
import type { ServerMetric, ServerStatus } from '../api/types';
import { formatBytes, formatDateTime } from '../utils/format';
import '../styles/server-status.css';

function metric<T>(value: ServerMetric<T>, render: (v: T) => ReactNode): ReactNode {
  return value.status === 'available' ? render(value.value) : 'Không khả dụng';
}

function stateLabel(status: string): string {
  if (status === 'available') return 'Khả dụng';
  if (status === 'unconfigured') return 'Chưa cấu hình';
  return 'Không khả dụng';
}

function Details({ title, rows, note }: { title: string; rows: [string, ReactNode][]; note?: string }) {
  return <section className="card" aria-label={title}>
    <div className="card-head"><h2>{title}</h2></div>
    <dl className="kv-list">{rows.map(([label, value]) => <div className="kv-row" key={label}>
      <dt className="kv-key">{label}</dt><dd className="kv-val">{value}</dd>
    </div>)}</dl>
    {note ? <p className="section-desc">{note}</p> : null}
  </section>;
}

export function ServerStatusPage() {
  const [revision, setRevision] = useState(0);
  const [data, setData] = useState<ServerStatus | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    const controller = new AbortController();
    setLoading(true);
    setError(null);
    setData(null);
    api.getServerStatus(controller.signal).then(result => {
      if (!controller.signal.aborted) setData(result);
    }).catch((err: unknown) => {
      if (controller.signal.aborted) return;
      setError(err instanceof ApiError && err.status === 403
        ? 'Cần thông tin xác thực quản trị toàn cục với quyền server.read.'
        : 'Không thể tải trạng thái máy chủ. Hãy thử làm mới.');
    }).finally(() => {
      if (!controller.signal.aborted) setLoading(false);
    });
    return () => controller.abort();
  }, [revision]);

  const host = data?.host;
  return <>
    <div className="page-header">
      <div><h1>Trạng thái máy chủ</h1><p className="page-sub">Thông tin tại thời điểm đọc trên máy chạy control API. Làm mới để lấy số liệu mới.</p></div>
      <div className="header-actions"><button type="button" className="btn" disabled={loading} onClick={() => setRevision(v => v + 1)}>{loading ? 'Đang tải...' : 'Làm mới'}</button></div>
    </div>
    {loading ? <p role="status">Đang đọc trạng thái máy chủ...</p> : null}
    {error ? <div className="banner error" role="alert">{error}</div> : null}
    {data && host ? <>
      <p className="section-desc">Thời điểm ghi nhận: {formatDateTime(data.collected_at)}</p>
      <div className="server-status-grid">
      <Details title="Máy chủ" rows={[
        ['Hostname', metric(host.hostname, v => v)],
        ['Hệ điều hành / kiến trúc', `${host.os} / ${host.architecture}`],
        ['CPU logic', host.logical_cpus],
        ['Thời gian hoạt động', metric(host.uptime_seconds, v => `${Math.floor(v).toLocaleString('vi-VN')} giây`)],
        ['Tải trung bình 1 / 5 / 15 phút', metric(host.load_average, v => v.map(n => n.toFixed(2)).join(' / '))],
        ['RAM tổng / khả dụng (host)', metric(host.memory, v => `${formatBytes(v.total_bytes)} / ${formatBytes(v.available_bytes)}`)],
        ['Hệ thống tệp gốc', metric(host.root_filesystem, v => v.path)],
        ['Đĩa tổng / trống / khả dụng cho tiến trình', metric(host.root_filesystem, v => `${formatBytes(v.total_bytes)} / ${formatBytes(v.free_bytes)} / ${formatBytes(v.available_bytes)}`)],
      ]} />
      <Details title="Tiến trình Go" note="Heap Go chỉ phản ánh tiến trình control API, không phải RAM toàn máy hoặc RSS." rows={[
        ['Heap đang dùng / đã cấp từ hệ điều hành', `${formatBytes(data.process.go_heap_alloc_bytes)} / ${formatBytes(data.process.go_heap_sys_bytes)}`],
        ['Goroutine', data.process.goroutines],
      ]} />
      <Details title="Dịch vụ" rows={[
        ['Database ping', stateLabel(data.database.status)],
        ['Pool kết nối mở / đang dùng / rảnh', data.database.connections ? `${data.database.connections.open} / ${data.database.connections.in_use} / ${data.database.connections.idle}` : 'Không khả dụng'],
        ['Giới hạn kết nối mở', data.database.connections ? (data.database.connections.max_open === 0 ? 'Không giới hạn' : data.database.connections.max_open) : 'Không khả dụng'],
        ['Số lần chờ kết nối từ khi tiến trình khởi động', data.database.connections?.wait_count ?? 'Không khả dụng'],
        ['Agent health', stateLabel(data.agent.status)],
      ]} />
      <Details title="Tài khoản hosting" rows={[
        ['Hoạt động (sẵn sàng, không hạn chế)', metric(data.accounts, v => v.active)],
        ['Bị hạn chế (chưa xóa, không đang xóa)', metric(data.accounts, v => v.suspended)],
        ['Đã xóa', metric(data.accounts, v => v.deleted)],
      ]} />
      <Details title="Tác vụ" rows={[
        ['Đang chờ', metric(data.jobs, v => v.queued)],
        ['Đang chạy', metric(data.jobs, v => v.running)],
        ['Thất bại', metric(data.jobs, v => v.failed)],
      ]} />
      </div>
    </> : null}
  </>;
}
