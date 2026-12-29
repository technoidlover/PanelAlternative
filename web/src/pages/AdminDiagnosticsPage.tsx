import { useEffect, useState } from 'react';
import type { ReactNode } from 'react';
import { api, ApiError } from '../api/client';
import type { AdminDiagnosticKind, AdminDiagnosticsResponse } from '../api/adminDiagnosticsTypes';
import { diagnosticProcessTree, validAdminDiagnostics } from '../utils/adminDiagnostics';
import { formatBytes, formatDateTime } from '../utils/format';
import './AdminDiagnosticsPage.css';
import {AdminProcessControl} from '../components/AdminProcessControl';

const unavailable = 'Không khả dụng';
const titles = { services: 'Trạng thái dịch vụ', processes: 'Tiến trình đang chạy', disks: 'Dung lượng đĩa hiện tại' };
function Table({ headings, rows, label }: {headings: string[]; rows: ReactNode[][]; label: string}) {
  return rows.length ? <div className="table-wrap admin-diagnostics-table" role="region" aria-label={label} tabIndex={0}><table className="data-table">
    <caption className="sr-only">{label}</caption><thead><tr>{headings.map(h => <th scope="col" key={h}>{h}</th>)}</tr></thead>
    <tbody>{rows.map((row, i) => <tr key={i}>{row.map((cell, j) => <td key={j}>{cell}</td>)}</tr>)}</tbody>
  </table></div> : <p role="status">Không có kết quả trong dữ liệu đã đọc.</p>;
}
export function AdminDiagnosticsResult({ result, query = '' }: {result: AdminDiagnosticsResponse; query?: string}) {
  const match = (values: unknown[]) => values.join(' ').toLocaleLowerCase('vi-VN').includes(query.trim().toLocaleLowerCase('vi-VN'));
  const percent = (n: number | null) => n === null ? unavailable : `${n.toLocaleString('vi-VN', {minimumFractionDigits:1,maximumFractionDigits:1})} %`;
  const sample = (n: number | null) => n === null ? 'Không đo được khoảng lấy mẫu.' : `Khoảng đo ${Math.round(n).toLocaleString('vi-VN')} ms.`;
  const bytes = (n: number | null) => n === null ? unavailable : n < 1048576 ? `${n.toLocaleString('vi-VN')} B` : formatBytes(n);
  return <div className="admin-diagnostics">
    <p className="section-desc">Thời điểm ghi nhận: {formatDateTime(result.collected_at)}</p>
    {result.data.status !== 'available' ? <p role="status">{result.data.status === 'unavailable' ? 'Không đọc được dữ liệu. Hãy thử làm mới.' : 'Dữ liệu một phần. Xem các mục không khả dụng và giới hạn bên dưới.'}</p> : null}
    {result.kind === 'services' ? <>
      <h2>Thông tin máy chủ</h2>
      <dl className="kv-list">
        <div className="kv-row"><dt className="kv-key">Tên máy / kiến trúc / CPU logic</dt><dd className="kv-val">{result.data.host.hostname.status === 'available' ? result.data.host.hostname.value : unavailable} / {result.data.host.architecture} / {result.data.host.logical_cpus}</dd></div>
        {([['CPU',result.data.info.cpu_model],['Kernel',result.data.info.kernel_release],['Hệ điều hành',result.data.info.os_release]] as const).map(([label,value]) => <div className="kv-row" key={label}><dt className="kv-key">{label}</dt><dd className="kv-val">{value.status === 'available' ? value.value : unavailable}</dd></div>)}
        <div className="kv-row"><dt className="kv-key">Tải trung bình 1 / 5 / 15 phút</dt><dd className="kv-val">{result.data.host.load_average.status === 'available' ? result.data.host.load_average.value.map(n => n.toFixed(2)).join(' / ') : unavailable}</dd></div>
        <div className="kv-row"><dt className="kv-key">RAM tổng / khả dụng</dt><dd className="kv-val">{result.data.host.memory.status === 'available' ? `${bytes(result.data.host.memory.value.total_bytes)} / ${bytes(result.data.host.memory.value.available_bytes)}` : unavailable}</dd></div>
        <div className="kv-row"><dt className="kv-key">Đĩa gốc tổng / trống / khả dụng</dt><dd className="kv-val">{result.data.host.root_filesystem.status === 'available' ? `${bytes(result.data.host.root_filesystem.value.total_bytes)} / ${bytes(result.data.host.root_filesystem.value.free_bytes)} / ${bytes(result.data.host.root_filesystem.value.available_bytes)}` : unavailable}</dd></div>
        <div className="kv-row"><dt className="kv-key">Swap tổng / đã dùng / trống</dt><dd className="kv-val">{result.data.swap.status === 'available' ? `${bytes(result.data.swap.value.total_bytes)} / ${bytes(result.data.swap.value.total_bytes - result.data.swap.value.free_bytes)} / ${bytes(result.data.swap.value.free_bytes)}${result.data.swap.value.total_bytes === 0 ? ' (Chưa cấu hình swap)' : ''}` : unavailable}</dd></div>
      </dl>
      <Table label="Dịch vụ systemd" headings={['Đơn vị dịch vụ', 'Trạng thái đọc', 'Load', 'Active', 'Sub', 'PID chính', 'RAM']} rows={result.data.services.filter(p => match([p.unit, p.active, p.sub, p.load])).map(p => [p.unit, p.status === 'not_found' ? 'Không tìm thấy' : p.status === 'unavailable' ? unavailable : 'Đã đọc', p.load ?? unavailable, p.active ?? unavailable, p.sub ?? unavailable, p.main_pid ?? unavailable, bytes(p.memory_bytes)])} />
      <p className="section-desc">Chỉ đọc 9 dịch vụ được cho phép trên máy chạy control API. Trạng thái Active/Sub là dữ liệu systemd, không phải kiểm tra sức khỏe ứng dụng.</p>
    </> : null}
    {result.kind === 'processes' ? <>
      <p className="section-desc">Đã đọc {result.data.scanned} PID; bỏ qua {result.data.skipped} tiến trình không đọc được hoặc đã kết thúc. Tìm kiếm cục bộ trong tối đa 500 kết quả; quét tối đa 8192 mục /proc.</p>
      {result.data.truncated ? <p role="status">Danh sách đã bị cắt theo giới hạn đọc.</p> : null}
      <p className="section-desc">{sample(result.data.sample_duration_ms)} CPU % dùng một lõi làm mốc 100%; tiến trình nhiều luồng có thể vượt 100%. Tiến trình mới, đổi PID hoặc mẫu lỗi hiển thị không khả dụng.</p>
      <Table label="Cây tiến trình PID / PPID" headings={['PID', 'PPID (cha)', 'UID', 'Người dùng', 'Cây tiến trình (comm)', 'Trạng thái', 'RAM (RSS)', 'CPU %']} rows={diagnosticProcessTree(result.data.processes,query).map(({process:p,depth,parentMissing,cycle}) => [p.pid, p.ppid, p.uid, p.username ?? unavailable, <span className="diagnostic-process-name" style={{paddingInlineStart:Math.min(depth,16)*12}} aria-label={`Cấp ${depth}; ${p.comm}`}>{depth ? '↳ ' : ''}{p.comm}{parentMissing ? <small> · Cha ngoài mẫu</small> : null}{cycle ? <small> · Liên kết cha có vòng</small> : null}</span>, p.state, bytes(p.rss_bytes), percent(p.cpu_percent)])} />
      <p className="section-desc">Cây liên kết toàn bộ PID/PPID trong mẫu; tìm kiếm giữ các tiến trình cha để có ngữ cảnh. Cha có thể đã kết thúc hoặc nằm ngoài danh sách bị giới hạn. Process Manager hiện chỉ xem: chưa có đối số, thao tác kill hoặc trace. Lệnh là tên comm; không đọc argv hoặc biến môi trường.</p>
    </> : null}
    {result.kind === 'disks' ? <>
      {result.data.truncated ? <p role="status">Danh sách đã bị cắt ở tối đa 128 điểm gắn hoặc 128 thiết bị I/O.</p> : null}
      <Table label="Hệ thống tệp" headings={['Điểm gắn', 'Thiết bị / nguồn', 'Hệ thống tệp', 'Tổng', 'Đã dùng', '% đã dùng / tổng', 'Trống', 'Khả dụng', 'Trạng thái đọc']} rows={result.data.mounts.filter(m => match([m.path, m.source, m.filesystem])).map(m => { const used = m.total_bytes !== null && m.free_bytes !== null ? m.total_bytes - m.free_bytes : null; return [m.path, m.source, m.filesystem, bytes(m.total_bytes), bytes(used), used !== null && m.total_bytes !== null && m.total_bytes > 0 ? `${(used / m.total_bytes * 100).toLocaleString('vi-VN', { maximumFractionDigits: 1 })} %` : unavailable, bytes(m.free_bytes), bytes(m.available_bytes), m.status === 'available' ? 'Đã đọc' : unavailable]; })} />
      <p className="section-desc">Đã dùng = tổng − trống; tỷ lệ = đã dùng / tổng. Khả dụng loại trừ phần dành riêng cho hệ thống. Tổng bằng 0 không có tỷ lệ sử dụng.</p>
      <h2>Tốc độ I/O thiết bị</h2>
      <p className="section-desc">{sample(result.data.sample_duration_ms)} Tốc độ được tính từ chênh lệch byte giữa hai lần đọc /proc/diskstats; không suy diễn từ bộ đếm tích lũy.</p>
      {result.data.io_status !== 'available' ? <p role="status">{result.data.io_status === 'unavailable' ? 'Không đo được tốc độ I/O.' : 'Chỉ đo được tốc độ của một phần thiết bị; thiết bị mới hoặc bộ đếm đặt lại hiển thị không khả dụng.'}</p> : null}
      <Table label="Tốc độ I/O" headings={['Thiết bị', 'Đọc / giây', 'Ghi / giây', 'Byte đã đọc (tích lũy)', 'Byte đã ghi (tích lũy)']} rows={result.data.io.filter(d => match([d.device])).map(d => [d.device, d.read_bytes_per_second === null ? unavailable : `${bytes(Math.round(d.read_bytes_per_second))}/s`, d.write_bytes_per_second === null ? unavailable : `${bytes(Math.round(d.write_bytes_per_second))}/s`, bytes(d.read_bytes), bytes(d.write_bytes)])} />
      <p className="section-desc">Bộ đếm tích lũy không phải tốc độ. Thiết bị/partition có thể chồng lặp; không cộng tổng. Bỏ qua filesystem ảo; chỉ đo dung lượng filesystem cục bộ. Điểm gắn mạng/FUSE được ghi không khả dụng.</p>
    </> : null}
  </div>;
}
export function AdminDiagnosticsPage({ kind,csrfToken='',scopes=[] }: {kind: AdminDiagnosticKind;csrfToken?:string;scopes?:string[]}) {
  const [revision, setRevision] = useState(0);
  const [result, setResult] = useState<AdminDiagnosticsResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [query, setQuery] = useState('');
  useEffect(() => {
    const controller = new AbortController(); setResult(null); setError(null); setLoading(true); setQuery('');
    api.getAdminDiagnostics(kind, controller.signal).then(value => {
      if (controller.signal.aborted) return;
      if (!validAdminDiagnostics(value, kind)) throw new Error('invalid_response');
      setResult(value);
    }).catch((err: unknown) => {
      if (!controller.signal.aborted) setError(err instanceof ApiError && err.status === 403 ? 'Cần quyền quản trị toàn cục server.read.' : err instanceof ApiError && err.status === 501 ? 'Chẩn đoán này chỉ hỗ trợ Linux.' : 'Không thể đọc dữ liệu chẩn đoán. Hãy thử làm mới.');
    }).finally(() => { if (!controller.signal.aborted) setLoading(false); });
    return () => controller.abort();
  }, [kind, revision]);
  const current = result?.kind === kind && !loading ? result : null;
  return <>
    <div className="page-header"><div><h1>{titles[kind]}</h1><p className="page-sub">{kind==='processes'?'Xem cây tiến trình và quản lý tiến trình hosting với quyền riêng.':'Chẩn đoán chỉ đọc trên máy chạy control API.'} Làm mới để lấy số liệu mới.</p></div>
      <div className="header-actions"><button type="button" className="btn" disabled={loading} onClick={() => { setResult(null); setError(null); setLoading(true); setRevision(v => v + 1); }}>{loading ? 'Đang tải...' : 'Làm mới'}</button></div></div>
    {loading ? <p role="status">Đang đọc dữ liệu chẩn đoán...</p> : null}
    {error ? <div className="banner error" role="alert">{error}</div> : null}
    {current ? <><label className="admin-diagnostics-search">Tìm trong kết quả đã đọc<input type="search" value={query} maxLength={256} onChange={e => setQuery(e.target.value)} /></label><AdminDiagnosticsResult result={current} query={query} />{current.kind==='processes'?<AdminProcessControl data={current.data} csrfToken={csrfToken} scopes={scopes} onRefresh={()=>setRevision(v=>v+1)}/>:null}</> : null}
  </>;
}
