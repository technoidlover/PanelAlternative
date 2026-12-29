import { useEffect, useState, type FormEvent } from 'react';
import { api, ApiError } from '../api/client';
import type { AdminInventoryKind, AdminInventoryParams, AdminInventoryResponse, AdminInventoryStatus } from '../api/adminInventoryTypes';
import { ADMIN_INVENTORY_TITLES, ADMIN_INVENTORY_UNAVAILABLE, validAdminInventoryResponse } from '../utils/adminInventory';
import { formatDateTime } from '../utils/format';
import './AdminInventoryPage.css';

export interface AdminInventoryPageProps { kind: AdminInventoryKind; onOpenAccount?: (accountId: string) => void }
type Load = { key: string; result?: AdminInventoryResponse; error?: string };
const lifecycleLabels: Record<string, string> = { provisioning: 'Đang thiết lập', ready: 'Sẵn sàng', deleting: 'Đang xóa', deleted: 'Đã xóa', failed: 'Lỗi' };

function inventoryError(error: unknown): string {
  if (error instanceof ApiError && error.status === 403) return 'Phiên này không có quyền xem thông tin tài khoản toàn máy chủ.';
  if (error instanceof ApiError && error.status === 404) return 'Công cụ này chưa có trên máy chủ. Hãy làm mới hoặc chọn công cụ khác.';
  return 'Không thể tải danh sách. Hãy thử làm mới.';
}

// A keyed child resets filters and pending state immediately when the tool changes.
export function AdminInventoryPage(props: AdminInventoryPageProps) {
  return <InventoryContent key={props.kind} {...props} />;
}

function InventoryContent({ kind, onOpenAccount }: AdminInventoryPageProps) {
  const [q, setQ] = useState('');
  const [status, setStatus] = useState<AdminInventoryStatus>('all');
  const [params, setParams] = useState<AdminInventoryParams>({ page: 1, per_page: 25, status: 'all' });
  const [revision, setRevision] = useState(0);
  const [load, setLoad] = useState<Load>({ key: '' });
  const key = JSON.stringify([kind, params, revision]);
  const current = load.key === key ? load : undefined;
  const data = current?.result;
  const domains = data?.kind !== 'over-quota' ? data : undefined;
  const quota = data?.kind === 'over-quota' ? data : undefined;
  const loading = !current?.error && !data;
  const supported = kind === 'domains' || kind === 'aliases' || kind === 'over-quota';

  useEffect(() => {
    const controller = new AbortController();
    setLoad({ key });
    Promise.resolve().then(() => api.getAdminInventory(kind, params, controller.signal)).then((result: unknown) => {
      if (controller.signal.aborted) return;
      if (!validAdminInventoryResponse(result, kind, params)) throw new Error('invalid_response');
      setLoad({ key, result });
    }).catch((error: unknown) => {
      if (!controller.signal.aborted) setLoad({ key, error: inventoryError(error) });
    });
    return () => controller.abort();
  }, [key, kind, params]);

  function submit(event: FormEvent) {
    event.preventDefault();
    setParams({ q, status, page: 1, per_page: params.per_page });
    setRevision(v => v + 1);
  }

  return <div className="admin-inventory">
    <div className="page-header"><div><h1>{ADMIN_INVENTORY_TITLES[kind]}</h1>
      <p className="page-sub">Thông tin tài khoản trên toàn máy chủ.</p></div>
      <button type="button" className="btn" disabled={loading} onClick={() => setRevision(v => v + 1)}>Làm mới</button></div>
    {supported ? <form className="admin-inventory-filters" onSubmit={submit}>
      <label>{kind === 'over-quota' ? 'Tìm tài khoản' : 'Tìm tên miền hoặc tài khoản'}<input type="search" value={q} onChange={e => setQ(e.target.value)} aria-describedby="inventory-search-hint" /></label>
      <label>{kind === 'over-quota' ? 'Độ mới của mẫu đo' : 'Trạng thái tên miền'}<select value={status} onChange={e => setStatus(e.target.value as AdminInventoryStatus)}>
        <option value="all">Tất cả</option>{kind === 'over-quota' ? <><option value="fresh">Trong 2 phút gần đây</option><option value="stale">Mẫu cũ hơn 2 phút</option></> : <><option value="present">Đang được cấu hình</option><option value="absent">Đã gỡ cấu hình</option></>}
      </select></label>
      <button type="submit" className="btn" disabled={[...q].length > 128 || /[\p{Cc}\p{Cs}]/u.test(q)}>Áp dụng</button>
      <p id="inventory-search-hint" className="section-desc">Tìm theo tên miền, tên đăng nhập hoặc mã tài khoản; tối đa 128 ký tự.</p>
    </form> : null}
    {loading ? <p role="status">Đang tải thông tin…</p> : null}
    {current?.error ? <p role="alert">{current.error}</p> : null}
    {data && !data.available ? <section className="admin-inventory-unavailable" aria-label="Tình trạng dữ liệu">
      <h2>Chưa có dữ liệu hỗ trợ</h2><p>{ADMIN_INVENTORY_UNAVAILABLE[kind] ?? 'Nguồn dữ liệu hiện không khả dụng. Hãy thử làm mới.'}</p>
    </section> : null}
    {quota ? <section className="admin-inventory-coverage" aria-label="Phạm vi số liệu">
      <p>Trong {quota.coverage.total_accounts} tài khoản phù hợp: {quota.coverage.sampled_accounts} có mẫu đo, {quota.coverage.stale_accounts} mẫu cũ hơn 2 phút, {quota.coverage.missing_accounts} chưa có mẫu, {quota.coverage.failed_accounts} đọc lỗi.</p>
      <p className="section-desc">Đối chiếu lúc {formatDateTime(quota.coverage.evaluated_at)} (UTC+7). Chỉ so sánh dữ liệu ổ đĩa tài khoản với hạn mức hiện tại; chưa tính lưu trữ cơ sở dữ liệu và thư. Mẫu cũ không xác nhận mức sử dụng hiện tại.</p>
      {quota.coverage.missing_accounts + quota.coverage.failed_accounts > 0 ? <p role="status">Kết quả chưa đầy đủ: tài khoản thiếu mẫu hoặc đọc lỗi chưa thể xác định vượt hạn mức.</p> : null}
    </section> : null}
    {quota?.available ? <>
      <p role="status">{quota.pagination.total} tài khoản vượt hạn mức theo mẫu đo · Trang {quota.pagination.page}{quota.pagination.total_pages ? ` / ${quota.pagination.total_pages}` : ''}</p>
      {quota.data.length ? <div className="admin-inventory-table-wrap" tabIndex={0} role="region" aria-label="Bảng tài khoản vượt hạn mức, cuộn ngang để xem đầy đủ">
        <table className="admin-inventory-table"><caption className="sr-only">Mẫu sử dụng vượt hạn mức tài khoản</caption>
          <thead><tr><th scope="col">Tài khoản</th><th scope="col">Dung lượng đã dùng / Hạn mức</th><th scope="col">Inode đã dùng / Hạn mức</th><th scope="col">Thời điểm đo (UTC+7)</th></tr></thead>
          <tbody>{quota.data.map(row => <tr key={row.account_id}>
            <td>{onOpenAccount ? <button className="btn-link" type="button" onClick={() => onOpenAccount(row.account_id)}>{row.username}</button> : row.username}<small>{row.account_hostname}</small><small>{lifecycleLabels[row.lifecycle]}</small></td>
            <td>{row.disk_used_bytes.toLocaleString('vi-VN')} byte / {row.disk_limit_bytes === 0 ? 'Không giới hạn' : `${row.disk_limit_bytes.toLocaleString('vi-VN')} byte`}{row.over_disk ? <small>Vượt dung lượng</small> : null}</td>
            <td>{row.inodes_used.toLocaleString('vi-VN')} / {row.inodes_limit === 0 ? 'Không giới hạn' : row.inodes_limit.toLocaleString('vi-VN')}{row.over_inodes ? <small>Vượt inode</small> : null}</td>
            <td>{formatDateTime(row.sampled_at)}<small>{row.stale ? 'Mẫu cũ — cần đo lại' : 'Mẫu trong 2 phút gần đây'}</small></td>
          </tr>)}</tbody>
        </table></div> : <p>Chưa thấy mẫu đo vượt hạn mức phù hợp với bộ lọc. Các tài khoản chưa có số liệu vẫn được ghi nhận ở phạm vi số liệu.</p>}
    </> : null}
    {domains?.available ? <>
      <p className="section-desc">Tên miền chính và bí danh được lưu cùng tài khoản sở hữu. Chưa hỗ trợ website addon hoặc tên miền con riêng. Trạng thái cấu hình không xác nhận DNS hay website đang hoạt động.</p>
      <p role="status">{domains.pagination.total} tên miền · Trang {domains.pagination.page}{domains.pagination.total_pages ? ` / ${domains.pagination.total_pages}` : ''}</p>
      {domains.data.length ? <div className="admin-inventory-table-wrap" tabIndex={0} role="region" aria-label="Bảng tên miền, cuộn ngang để xem đầy đủ">
        <table className="admin-inventory-table"><caption className="sr-only">Tên miền và tài khoản sở hữu</caption>
          <thead><tr><th scope="col">Tên miền</th><th scope="col">Loại</th><th scope="col">Tài khoản sở hữu</th><th scope="col">Cấu hình</th><th scope="col">Tạo lúc (UTC+7)</th></tr></thead>
          <tbody>{domains.data.map(row => <tr key={row.id}>
            <td>{row.hostname}</td><td>{row.kind === 'primary' ? 'Tên miền chính' : 'Bí danh'}</td>
            <td>{onOpenAccount ? <button className="btn-link" type="button" onClick={() => onOpenAccount(row.account_id)}>{row.username}</button> : row.username}
              <small>{row.account_hostname}</small><small>{lifecycleLabels[row.lifecycle]}</small></td>
            <td>{row.state === 'present' ? 'Đang được cấu hình' : 'Đã gỡ cấu hình'}</td><td>{formatDateTime(row.created_at)}</td>
          </tr>)}</tbody>
        </table></div> : <p>Không có tên miền phù hợp với bộ lọc.</p>}
    </> : null}
    {data?.available ? <nav className="admin-inventory-pagination" aria-label="Phân trang danh sách">
        <button type="button" className="btn" disabled={data.pagination.page <= 1} onClick={() => setParams(p => ({ ...p, page: data.pagination.page - 1 }))}>Trang trước</button>
        <button type="button" className="btn" disabled={data.pagination.page >= data.pagination.total_pages} onClick={() => setParams(p => ({ ...p, page: data.pagination.page + 1 }))}>Trang sau</button>
      </nav> : null}
  </div>;
}
