import { useEffect, useState } from 'react';
import { api, hasScope } from '../api/client';
import type { Account, AccountUsage, TenantFeatures } from '../api/types';
import { formatBytes, formatDateTime } from '../utils/format';
import { hostingTools, type HostingTool } from '../utils/tools';
import { HostingToolsHome } from './HostingToolsHome';
import { PanelIcon } from './PanelIcon';
import '../styles/hosting-overview.css';

interface Props { account: Account; scopes: readonly string[]; features?: TenantFeatures; refreshSignal?: number; onSelectTool?: (tool: HostingTool) => void }
function compactDiskBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes.toLocaleString('vi-VN')} B`;
  if (bytes < 1048576) return `${(bytes / 1024).toLocaleString('vi-VN', { maximumFractionDigits: 1 })} KiB`;
  return formatBytes(bytes);
}

type UsageState = { status: 'loading' | 'error' | 'unavailable' } | { status: 'loaded'; data: AccountUsage };
export function HostingUsageSummary({ state }: { state: UsageState }) {
  const data = state.status === 'loaded' ? state.data : undefined;
  return <><dl className="hosting-overview-usage">
    <div><dt>Dung lượng đã dùng</dt><dd>{data ? compactDiskBytes(data.disk_used_bytes) : '—'} <span>/ {data ? formatBytes(data.disk_limit_bytes) : '—'}</span></dd></div>
    <div><dt>Tệp và thư mục</dt><dd>{data ? data.inodes_used.toLocaleString('vi-VN') : '—'} <span>/ {data ? data.inodes_limit.toLocaleString('vi-VN') : '—'}</span></dd></div>
  </dl>{data ? <p className="hosting-overview-note">Hạn mức đang áp dụng · {formatDateTime(data.sampled_at)} (UTC+7). Không bao gồm cơ sở dữ liệu.</p> : <p className="hosting-overview-note" role={state.status === 'error' ? 'alert' : 'status'}>{state.status === 'loading' ? 'Đang tải dung lượng…' : state.status === 'error' ? 'Không thể tải dung lượng. Chưa có số liệu cho lần tải này.' : 'Không có quyền hoặc tài khoản không còn khả dụng để xem dung lượng.'}</p>}
    {data && (data.disk_limit_bytes !== data.plan_disk_limit_bytes || data.inodes_limit !== data.plan_inodes_limit) ? <p className="hosting-overview-note">Hạn mức đang áp dụng khác gói hiện tại. Liên hệ nhà cung cấp để kiểm tra việc đổi gói.</p> : null}</>;
}
export function UsageSummary({ account, canRead, onSelectTool }: { account: Account; canRead: boolean; onSelectTool?: Props['onSelectTool'] }) {
  const available = canRead && account.lifecycle !== 'deleted' && account.lifecycle !== 'deleting';
  const [state, setState] = useState<UsageState>({ status: available ? 'loading' : 'unavailable' });
  const [revision, setRevision] = useState(0);
  useEffect(() => {
    if (!available) return;
    const controller = new AbortController();
    setState({ status: 'loading' });
    void api.getUsage(account.id, controller.signal).then(data => {
      if (!controller.signal.aborted) setState({ status: 'loaded', data });
    }).catch(() => { if (!controller.signal.aborted) setState({ status: 'error' }); });
    return () => controller.abort();
  }, [account.id, available, revision]);
  return <section className="hosting-overview-panel" aria-label="Thống kê dung lượng"><div className="hosting-overview-heading"><h2>Thống kê</h2>{available ? <button type="button" className="btn btn-sm" disabled={state.status === 'loading'} onClick={() => { setState({ status: 'loading' }); setRevision(value => value + 1); }}>{state.status === 'error' ? 'Thử lại dung lượng' : 'Làm mới dung lượng'}</button> : null}</div><HostingUsageSummary state={state} />{canRead ? <button type="button" className="hosting-overview-link" disabled={!onSelectTool} onClick={() => onSelectTool?.('usage')}>Xem chi tiết dung lượng</button> : null}</section>;
}
export function accountRestriction(reason: string): { title: string; detail: string; tool?: HostingTool } {
  switch (reason) {
    case 'disk_over_limit': return { title: 'Đạt hoặc vượt hạn mức lưu trữ', detail: 'Xóa tệp không cần thiết để giảm dung lượng hoặc số tệp và thư mục. Hệ thống tự kiểm tra lại hạn mức.', tool: 'files' };
    case 'billing_suspended': return { title: 'Tạm khóa do thanh toán', detail: 'Liên hệ nhà cung cấp để kiểm tra thanh toán và mở lại tài khoản.' };
    case 'admin_suspended': return { title: 'Tài khoản bị quản trị viên tạm khóa', detail: 'Liên hệ nhà cung cấp để biết lý do và yêu cầu mở lại.' };
    case 'plan_over_limit': return { title: 'Vượt giới hạn gói', detail: 'Xem giới hạn hiện tại và liên hệ nhà cung cấp để điều chỉnh gói.', tool: 'limits' };
    default: return { title: 'Tài khoản đang bị hạn chế', detail: 'Liên hệ nhà cung cấp để kiểm tra và được hướng dẫn khôi phục truy cập.' };
  }
}
export function HostingOverview({ account, scopes, features, refreshSignal = 0, onSelectTool }: Props) {
  const tools = hostingTools(scopes, features);
  const canRead = hasScope(scopes, 'hosting.read');
  const descriptions: Partial<Record<HostingTool, string>> = { files: 'Xem, tải lên và sắp xếp tệp website.', databases: 'Xem cơ sở dữ liệu, tài khoản kết nối và bản sao lưu.', domains: 'Xem tên miền chính và tên miền bổ sung.' };
  const actions = tools.filter(tool => tool.id in descriptions);
  return <div className="hosting-overview">
    {account.restrictions?.length ? <section className="hosting-overview-restrictions" aria-label="Việc cần xử lý"><h2>Việc cần xử lý</h2><div className="hosting-overview-notices">{account.restrictions.map(reason => {
      const info = accountRestriction(reason); const action = tools.find(tool => tool.id === info.tool);
      return <article className="hosting-overview-notice" key={reason}><h3>{info.title}</h3><p>{info.detail}</p>{action ? <button type="button" className="hosting-overview-link" disabled={!onSelectTool} onClick={() => onSelectTool?.(action.id)}>{action.label} →</button> : null}</article>;
    })}</div></section> : null}
    <div className="hosting-overview-layout"><div className="hosting-overview-main">
      <section className="hosting-overview-next"><h2>Tác vụ tiếp theo</h2><div className="hosting-overview-actions">{actions.map(tool => <article className="hosting-overview-action" key={tool.id}><h3><PanelIcon name={tool.icon} />{tool.label}</h3><p>{descriptions[tool.id]}</p><button type="button" className="hosting-overview-link" disabled={!onSelectTool} onClick={() => onSelectTool?.(tool.id)}>Mở {tool.label.toLocaleLowerCase('vi-VN')} →</button></article>)}</div>{!actions.length ? <p>Chưa có tác vụ được cấp quyền cho phiên này.</p> : null}</section>
      <section className="hosting-overview-catalog" aria-label="Tất cả công cụ"><h2 className="hosting-overview-catalog-title">Tất cả công cụ</h2><HostingToolsHome scopes={scopes} features={features} onSelectTool={onSelectTool} /></section>
    </div><aside className="hosting-overview-rail" aria-label="Thông tin chung và thống kê">
      <section className="hosting-overview-panel"><h2><span className="hosting-overview-meridian-label">Tổng quan tài khoản</span><span className="hosting-overview-jupiter-label">Thông tin chung</span></h2><dl className="hosting-overview-identity">
        <div><dt>Người dùng hiện tại</dt><dd>{account.username}</dd></div><div><dt>Tên miền chính</dt><dd>{account.hostname}</dd></div><div><dt>Email liên hệ</dt><dd>{account.email || '—'}</dd></div><div><dt>Gói hiện tại</dt><dd>{account.plan_name}{account.plan_version == null ? '' : ` v${account.plan_version}`}</dd></div><div><dt>Phần mềm ứng dụng</dt><dd>{!account.runtime || account.runtime === 'static' ? 'Website tĩnh' : `${account.runtime}${account.runtime_version ? ` ${account.runtime_version}` : ''}`}</dd></div><div><dt>Ngày tạo (UTC+7)</dt><dd>{formatDateTime(account.created_at)}</dd></div>
      </dl></section>
      <UsageSummary key={`${account.id}:${account.plan_name}:${account.plan_version}:${account.lifecycle}:${canRead}:${refreshSignal}`} account={account} canRead={canRead} onSelectTool={onSelectTool} />
      <section className="hosting-overview-panel"><h2>Giới hạn gói</h2>{account.plan ? <dl className="hosting-overview-identity hosting-overview-limits"><div><dt>CPU</dt><dd>{account.plan.cpu_percent}%</dd></div><div><dt>Bộ nhớ</dt><dd>{formatBytes(account.plan.memory_bytes)}</dd></div><div><dt>Tiến trình tối đa</dt><dd>{account.plan.tasks_max.toLocaleString('vi-VN')}</dd></div><div><dt>Dung lượng theo gói</dt><dd>{formatBytes(account.plan.disk_bytes)}</dd></div><div><dt>Tệp và thư mục theo gói</dt><dd>{account.plan.inodes.toLocaleString('vi-VN')}</dd></div></dl> : <p>Không có dữ liệu phiên bản đã gán. Hãy làm mới tài khoản.</p>}<p className="hosting-overview-note">Giới hạn cấu hình, không phải mức sử dụng thực tế.</p></section>
    </aside></div>
  </div>;
}
