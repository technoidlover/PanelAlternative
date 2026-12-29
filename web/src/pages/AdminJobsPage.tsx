import { useEffect, useState, type FormEvent } from 'react';
import { api, ApiError } from '../api/client';
import type { AdminJob, AdminJobsParams, AdminJobsResponse } from '../api/adminJobsTypes';
import { ADMIN_JOB_STATUSES, ADMIN_JOB_STATUS_LABELS, validAdminJob, validAdminJobsResponse } from '../utils/adminJobs';
import { formatDateTime } from '../utils/format';
import './AdminJobsPage.css';

interface AdminJobsPageProps { onOpenAccount?: (accountId: string) => void }
type Load<T> = { key: string; result?: T; error?: string };

function loadError(error: unknown): string {
  if (error instanceof ApiError && error.status === 403) return 'Phiên này không có quyền xem hàng đợi tác vụ toàn máy chủ.';
  if (error instanceof ApiError && error.status === 404) return 'Không tìm thấy tác vụ. Hãy làm mới danh sách.';
  return 'Không thể tải tác vụ. Hãy thử làm mới.';
}

export function AdminJobsPage({ onOpenAccount }: AdminJobsPageProps = {}) {
  const [q, setQ] = useState('');
  const [operation, setOperation] = useState('');
  const [status, setStatus] = useState<NonNullable<AdminJobsParams['status']>>('all');
  const [params, setParams] = useState<AdminJobsParams>({ status: 'all', page: 1, per_page: 25 });
  const [revision, setRevision] = useState(0);
  const [selected, setSelected] = useState<string | null>(null);
  const [list, setList] = useState<Load<AdminJobsResponse>>({ key: '' });
  const [detail, setDetail] = useState<Load<AdminJob>>({ key: '' });
  const key = JSON.stringify([params, revision]);
  const detailKey = JSON.stringify([selected, key]);
  const current = list.key === key ? list : undefined;
  const data = current?.result;
  const loading = !current?.result && !current?.error;
  const currentDetail = detail.key === detailKey ? detail : undefined;

  useEffect(() => {
    const controller = new AbortController();
    setList({ key });
    api.getAdminJobs(params, controller.signal).then((result: unknown) => {
      if (controller.signal.aborted) return;
      if (!validAdminJobsResponse(result, params)) throw new Error('invalid_response');
      setList({ key, result });
    }).catch((error: unknown) => {
      if (!controller.signal.aborted) setList({ key, error: loadError(error) });
    });
    return () => controller.abort();
  }, [key, params]);

  useEffect(() => {
    if (!selected) return;
    const controller = new AbortController();
    setDetail({ key: detailKey });
    api.getAdminJob(selected, controller.signal).then((result: unknown) => {
      if (controller.signal.aborted) return;
      if (!validAdminJob(result, selected)) throw new Error('invalid_response');
      setDetail({ key: detailKey, result });
    }).catch((error: unknown) => {
      if (!controller.signal.aborted) setDetail({ key: detailKey, error: loadError(error) });
    });
    return () => controller.abort();
  }, [selected, detailKey]);

  function submit(event: FormEvent) {
    event.preventDefault();
    setSelected(null);
    setParams({ q, status, ...(operation ? { operation } : {}), page: 1, per_page: 25 });
    setRevision(v => v + 1);
  }
  const job = currentDetail?.result;
  return <div className="admin-jobs">
    <div className="page-header"><div><h1>Task Queue Monitor</h1>
      <p className="page-sub">Theo dõi tác vụ toàn máy chủ. Thời gian hiển thị theo UTC+7.</p></div>
      <button className="btn" type="button" disabled={loading} onClick={() => setRevision(v => v + 1)}>Làm mới</button></div>
    <form className="admin-jobs-filters" onSubmit={submit}>
      <label>Tìm tác vụ<input type="search" value={q} onChange={e => setQ(e.target.value)} aria-describedby="admin-jobs-search-hint" /></label>
      <label>Trạng thái<select value={status} onChange={e => setStatus(e.target.value as typeof status)}>
        <option value="all">Tất cả</option>{ADMIN_JOB_STATUSES.map(s => <option key={s} value={s}>{ADMIN_JOB_STATUS_LABELS[s]} ({s})</option>)}</select></label>
      <label>Thao tác<input value={operation} onChange={e => setOperation(e.target.value)} pattern="[a-z_]{1,64}" maxLength={64} placeholder="Ví dụ: apply" /></label>
      <button className="btn" type="submit" disabled={[...q].length > 128}>Áp dụng</button>
      <p id="admin-jobs-search-hint" className="section-desc">Tìm theo tên đăng nhập, mã tác vụ hoặc mã tài khoản; tối đa 128 ký tự.</p>
    </form>
    {loading ? <p role="status">Đang tải hàng đợi tác vụ…</p> : null}
    {current?.error ? <p role="alert">{current.error}</p> : null}
    {data ? <>
      <p role="status">{data.pagination.total} tác vụ · Trang {data.pagination.page}{data.pagination.total_pages ? ` / ${data.pagination.total_pages}` : ''}</p>
      {data.data.length ? <div className="admin-jobs-table-wrap"><table className="admin-jobs-table"><caption className="sr-only">Tác vụ trong hàng đợi</caption>
        <thead><tr><th>Tác vụ / Tài khoản</th><th>Thao tác</th><th>Trạng thái</th><th>Số lần thử</th><th>Tạo lúc</th><th>Cập nhật lúc</th><th>Chạy sau</th><th>Lease đến</th></tr></thead>
        <tbody>{data.data.map(row => <tr key={row.id} aria-selected={selected === row.id}>
          <td><button type="button" className="btn-link" aria-expanded={selected === row.id} aria-controls="admin-job-detail" onClick={() => setSelected(row.id)}>{row.id}</button>
            <div>{row.username ?? 'Không có tên đăng nhập'}</div><small>{row.account_id} · {row.hostname ?? 'Không có hostname'}</small></td>
          <td>{row.operation}</td><td><span className={`admin-job-status admin-job-status-${row.status}`}>{ADMIN_JOB_STATUS_LABELS[row.status]}</span><small>{row.status}</small></td>
          <td>{row.attempts}</td><td>{formatDateTime(row.created_at)}</td><td>{formatDateTime(row.updated_at)}</td><td>{formatDateTime(row.run_after)}</td><td>{row.lease_until ? formatDateTime(row.lease_until) : '—'}</td>
        </tr>)}</tbody></table></div> : <p>Không có tác vụ phù hợp. Hãy đổi bộ lọc hoặc từ khóa.</p>}
      <nav className="admin-jobs-pagination" aria-label="Phân trang tác vụ">
        <button className="btn" type="button" disabled={data.pagination.page <= 1} onClick={() => { setSelected(null); setParams(p => ({ ...p, page: data.pagination.page - 1 })); }}>Trang trước</button>
        <button className="btn" type="button" disabled={data.pagination.page >= data.pagination.total_pages} onClick={() => { setSelected(null); setParams(p => ({ ...p, page: data.pagination.page + 1 })); }}>Trang sau</button>
      </nav>
    </> : null}
    {selected ? <section id="admin-job-detail" className="card admin-job-detail" aria-label="Chi tiết tác vụ" aria-busy={!currentDetail?.result && !currentDetail?.error}>
      <div className="card-head"><h2>Chi tiết tác vụ</h2><button className="btn" type="button" onClick={() => setSelected(null)}>Đóng chi tiết</button></div>
      {!currentDetail?.result && !currentDetail?.error ? <p role="status">Đang tải chi tiết…</p> : null}
      {currentDetail?.error ? <p role="alert">{currentDetail.error}</p> : null}
      {job ? <><dl className="kv-list">{[
        ['Mã tác vụ', job.id], ['Mã tài khoản', job.account_id], ['Tên đăng nhập', job.username ?? '—'], ['Hostname', job.hostname ?? '—'],
        ['Thao tác', job.operation], ['Trạng thái', `${ADMIN_JOB_STATUS_LABELS[job.status]} (${job.status})`], ['Số lần thử', job.attempts], ['Thế hệ', job.generation],
        ['Tạo lúc', formatDateTime(job.created_at)], ['Cập nhật lúc', formatDateTime(job.updated_at)], ['Chạy sau', formatDateTime(job.run_after)], ['Lease đến', job.lease_until ? formatDateTime(job.lease_until) : '—'],
      ].map(([label, value]) => <div className="kv-row" key={label}><dt className="kv-key">{label}</dt><dd className="kv-val">{value}</dd></div>)}</dl>
        {job.error ? <details><summary>Lỗi được lưu của tác vụ</summary><pre>{job.error}</pre><p className="section-desc">Nội dung giới hạn 4096 ký tự.</p></details> : <p>Không có lỗi được lưu.</p>}
        {onOpenAccount ? <button className="btn" type="button" onClick={() => onOpenAccount(job.account_id)}>Mở tài khoản</button> : null}
      </> : null}
    </section> : null}
  </div>;
}
