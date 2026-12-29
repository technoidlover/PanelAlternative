import { useEffect, useState } from 'react';
import { api, ApiError, hasScope } from '../api/client';
import type { AdminSystemKind, AdminSystemResponse, AdminSystemStatus } from '../api/adminSystemTypes';
import { ADMIN_SYSTEM_TITLES, adminSystemStatus, filterAdminSystemRows, validAdminSystemSnapshot } from '../utils/adminSystem';
import { formatDateTime } from '../utils/format';
import './AdminSystemPage.css';

export interface AdminSystemPageProps { kind: AdminSystemKind; scopes: string[]; onSelectKind?: (kind: AdminSystemKind) => void }
const statusLabels: Record<AdminSystemStatus, string> = { ok: 'Đã đọc', partial: 'Dữ liệu một phần', unavailable: 'Không khả dụng' };
const accessMessage = 'Cần quyền quản trị toàn cục server.read để xem thông tin hệ thống.';

function loadError(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.status === 403) return accessMessage;
    if (error.status === 401) return 'Phiên đăng nhập đã hết hạn. Hãy đăng nhập lại.';
    if (error.status === 404 || error.status === 501) return 'Mục kiểm tra này chưa được máy chủ hỗ trợ.';
  }
  return 'Không thể đọc dữ liệu hệ thống hoặc phản hồi không hợp lệ. Hãy thử làm mới.';
}

export function AdminSystemResult({ result, query = '' }: { result: AdminSystemResponse; query?: string }) {
  const status = adminSystemStatus(result.sections);
  const summary = status === 'empty' ? 'Máy chủ không trả về mục kiểm tra nào.'
    : status === 'unavailable' ? 'Không đọc được dữ liệu của các mục kiểm tra. Xem ghi chú bên dưới.'
    : status === 'partial' ? 'Kết quả chưa đầy đủ: có mục chỉ đọc được một phần hoặc không khả dụng.'
    : 'Đã đọc các mục được cung cấp. Trạng thái đọc không xác nhận hệ thống hoạt động bình thường.';
  return <div className="admin-system-results">
    <p className="section-desc">Thời điểm ghi nhận: <time dateTime={result.collected_at}>{formatDateTime(result.collected_at)}</time> (UTC+7)</p>
    <p role="status">{summary}</p>
    {result.sections.map(section => {
      const rows = filterAdminSystemRows(section, query);
      return <section className="admin-system-section" key={section.id} aria-label={section.title}>
        <h2>{section.title}</h2>
        <p className={`admin-system-status admin-system-status-${section.status}`}>{statusLabels[section.status]}</p>
        {section.note ? <p className="section-desc admin-system-note">{section.note}</p> : null}
        {rows.length ? <div className="table-wrap admin-system-table" role="region" aria-label={section.title} tabIndex={0}>
          <table className="data-table"><caption className="sr-only">{section.title}</caption>
            <thead><tr>{section.columns.map((column, index) => <th scope="col" key={index}>{column}</th>)}</tr></thead>
            <tbody>{rows.map((row, index) => <tr key={index}>{row.map((value, column) => <td key={column}>{value}</td>)}</tr>)}</tbody>
          </table>
        </div> : <p>{section.rows.length ? 'Không có dòng phù hợp với tìm kiếm.' : section.status === 'unavailable' ? 'Không có dữ liệu để hiển thị cho mục này.' : 'Không có dòng dữ liệu trong mục này.'}</p>}
      </section>;
    })}
  </div>;
}

export function AdminSystemPage(props: AdminSystemPageProps) {
  // Remount on navigation or access changes, so a previous snapshot is never shown for a new tool/session scope.
  const canRead = hasScope(props.scopes, 'server.read');
  return <>{canRead && props.onSelectKind ? <nav className="admin-system-navigation" aria-label="Kiểm tra hệ thống">{Object.entries(ADMIN_SYSTEM_TITLES).map(([kind,title]) => <button className="btn btn-sm" key={kind} type="button" aria-pressed={props.kind===kind} onClick={()=>props.onSelectKind?.(kind as AdminSystemKind)}>{title}</button>)}</nav> : null}<SystemContent key={`${props.kind}:${canRead}`} kind={props.kind} canRead={canRead} /></>;
}

type Load = { revision: number; result?: AdminSystemResponse; error?: string };
function SystemContent({ kind, canRead }: { kind: AdminSystemKind; canRead: boolean }) {
  const [revision, setRevision] = useState(0);
  const [load, setLoad] = useState<Load | null>(null);
  const [query, setQuery] = useState('');
  const current = load?.revision === revision ? load : null;
  const loading = canRead && !current;

  useEffect(() => {
    if (!canRead) return;
    const controller = new AbortController();
    Promise.resolve().then(() => {
      if (controller.signal.aborted) return;
      return api.getAdminSystem(kind, controller.signal);
    }).then((value: unknown) => {
      if (controller.signal.aborted) return;
      if (!validAdminSystemSnapshot(value, kind)) throw new Error('invalid_response');
      setLoad({ revision, result: value });
    }).catch((error: unknown) => {
      if (!controller.signal.aborted) setLoad({ revision, error: loadError(error) });
    });
    return () => controller.abort();
  }, [kind, canRead, revision]);

  return <div className="admin-system">
    <div className="page-header"><div><h1>{ADMIN_SYSTEM_TITLES[kind]}</h1>
      <p className="page-sub">Chỉ xem (view-only) thông tin hệ thống. Chưa hỗ trợ thao tác hệ thống hoặc chỉnh sửa cấu hình.</p></div>
      <div className="header-actions"><button type="button" className="btn" disabled={!canRead || loading} onClick={() => setRevision(value => value + 1)}>{loading ? 'Đang tải...' : 'Làm mới'}</button></div>
    </div>
    {!canRead ? <p className="banner error" role="alert">{accessMessage}</p> : null}
    {loading ? <p role="status">Đang đọc thông tin hệ thống...</p> : null}
    {canRead && current?.error ? <p className="banner error" role="alert">{current.error}</p> : null}
    {canRead && current?.result ? <>
      <label className="admin-system-search">Tìm trong các dòng đã đọc<input type="search" value={query} maxLength={256} onChange={event => setQuery(event.target.value)} aria-describedby="admin-system-search-hint" /></label>
      <p className="section-desc" id="admin-system-search-hint">Tìm kiếm cục bộ trong kết quả giới hạn: tối đa 12 mục, 64 dòng mỗi mục và 8 cột. Làm mới để lấy dữ liệu mới.</p>
      <AdminSystemResult result={current.result} query={query} />
    </> : null}
  </div>;
}
