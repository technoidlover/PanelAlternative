import { useState } from 'react';
import type { Account, Plan } from '../api/types';
import { hasScope } from '../api/client';
import { PanelIcon, type PanelIconName } from '../components/PanelIcon';
import type { AccountTool } from './AccountDetailPage';
import '../styles/admin-tools.css';

interface Props {
  scopes: string[]; accounts: Account[]; plans: Plan[];
  accountsAvailable: boolean; plansAvailable: boolean;
  onSelect: (id: 'accounts' | 'plans' | 'server' | 'session') => void;
  onOpenTool?: (accountId: string, tool: AccountTool) => void;
  onCreateAccount?: () => void;
}

const shortcuts: { id: AccountTool; label: string; detail: string; icon: PanelIconName; scope: string }[] = [
  { id: 'overview', label: 'Thông tin tài khoản', detail: 'Đổi gói, tạm khóa hoặc mở lại tài khoản', icon: 'accounts', scope: 'hosting.read' },
  { id: 'files', label: 'Trình quản lý tệp', detail: 'Tải lên, chỉnh sửa và xóa tệp', icon: 'files', scope: 'hosting.files.read' },
  { id: 'sftp', label: 'Truy cập SSH / SFTP', detail: 'Quản lý khóa SSH và kết nối truyền tệp', icon: 'sftp', scope: 'hosting.read' },
  { id: 'databases', label: 'Quản lý cơ sở dữ liệu', detail: 'Cơ sở dữ liệu và người dùng PostgreSQL, MariaDB', icon: 'database', scope: 'hosting.read' },
  { id: 'backups', label: 'Sao lưu cơ sở dữ liệu', detail: 'Tạo bản sao lưu và khôi phục vào cơ sở dữ liệu mới', icon: 'backup', scope: 'hosting.read' },
  { id: 'domains', label: 'Tên miền', detail: 'Tên miền chính và tên miền bổ sung', icon: 'domains', scope: 'hosting.read' },
  { id: 'runtime', label: 'Quản lý ứng dụng', detail: 'PHP, Node.js, Java, .NET và website tĩnh', icon: 'runtime', scope: 'hosting.read' },
  { id: 'security', label: 'Mật khẩu & bảo mật', detail: 'Mật khẩu hosting và đăng nhập thay người dùng', icon: 'security', scope: 'hosting.read' },
  { id: 'email', label: 'Tài khoản email', detail: 'Thử nghiệm nội bộ: hộp thư và tên miền email', icon: 'mail', scope: 'hosting.read' },
  { id: 'jobs', label: 'Lịch sử thao tác', detail: 'Tiến trình và kết quả thao tác', icon: 'session', scope: 'hosting.read' },
];

export function AdminToolsPage({ scopes, accounts, accountsAvailable, onSelect, onOpenTool, onCreateAccount }: Props) {
  const available = accounts.filter(account => !['deleted', 'deleting'].includes(account.lifecycle));
  const [selected, setSelected] = useState('');
  const accountId = available.some(account => account.id === selected) ? selected : available[0]?.id ?? '';
  return <>
    <div className="page-header"><div><h1>Trang chủ</h1><p className="page-sub">Quản lý tài khoản hosting và cấu hình máy chủ.</p></div></div>
    <section className="card whm-catalog" aria-label="Quản trị máy chủ">
      <div className="card-head"><h2>Quản trị máy chủ</h2></div>
      {!['server.read', 'hosting.read', 'plans.read'].some(scope => hasScope(scopes, scope)) ? <p className="section-desc">Phiên này chưa có quyền quản trị máy chủ hoặc hosting.</p> : null}
      <div className="whm-tool-grid">
        {hasScope(scopes, 'hosting.read') ? <button className="whm-tool" onClick={() => onSelect('accounts')}><PanelIcon name="accounts" /><span><strong>Danh sách tài khoản</strong><small>Tìm tài khoản theo tên miền, tên đăng nhập hoặc email</small></span></button> : null}
        {hasScope(scopes, 'hosting.read') && hasScope(scopes, 'hosting.create') && onCreateAccount ? <button className="whm-tool" onClick={onCreateAccount}><PanelIcon name="accounts" /><span><strong>Tạo tài khoản mới</strong><small>Thiết lập tên miền, tài khoản và gói dịch vụ</small></span></button> : null}
        {hasScope(scopes, 'plans.read') ? <button className="whm-tool" onClick={() => onSelect('plans')}><PanelIcon name="plans" /><span><strong>Quản lý gói</strong><small>Tạo gói dịch vụ và điều chỉnh hạn mức</small></span></button> : null}
        {hasScope(scopes, 'server.read') ? <button className="whm-tool" onClick={() => onSelect('server')}><PanelIcon name="usage" /><span><strong>Trạng thái máy chủ</strong><small>Kiểm tra tài nguyên và tình trạng dịch vụ</small></span></button> : null}
        <button className="whm-tool" onClick={() => onSelect('session')}><PanelIcon name="security" /><span><strong>Mật khẩu & bảo mật</strong><small>Đổi mật khẩu quản trị và kiểm tra phiên đăng nhập</small></span></button>
      </div>
    </section>
    {hasScope(scopes, 'hosting.read') ? <section className="card whm-catalog" aria-label="Công cụ theo tài khoản">
      <div className="card-head whm-context"><h2>Quản lý hosting</h2><div className="whm-account-choice"><label htmlFor="whm-working-account">Chọn tài khoản</label><select id="whm-working-account" className="input" value={accountId} disabled={!accountsAvailable || !available.length} onChange={event => setSelected(event.target.value)}>
        {!available.length ? <option value="">Chưa có tài khoản</option> : available.map(account => <option key={account.id} value={account.id}>{account.username} · {account.hostname}</option>)}
      </select></div></div>
      {!accountsAvailable ? <p role="status" className="section-desc">Chưa tải được tài khoản. Mở Danh sách tài khoản để tải lại.</p> : !available.length ? <p className="section-desc">Tạo tài khoản hosting trước khi sử dụng các công cụ.</p> : <p className="section-desc whm-selected-account">Đang quản lý <strong>{available.find(account => account.id === accountId)?.username}</strong>. Tìm tài khoản khác trong Danh sách tài khoản.</p>}
      <div className="whm-tool-grid">{shortcuts.filter(tool => hasScope(scopes, tool.scope)).map(tool => <button key={tool.id} className="whm-tool" disabled={!accountsAvailable || !accountId || !onOpenTool} onClick={() => onOpenTool?.(accountId, tool.id)}><PanelIcon name={tool.icon} /><span><strong>{tool.label}</strong><small>{tool.detail}</small></span></button>)}</div>
    </section> : null}
  </>;
}
