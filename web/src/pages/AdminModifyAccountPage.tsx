import { useId, useState } from 'react';
import { useFileNavigation } from '../components/FileNavigationGuard';
import { settingsAllowed, type AdminAccountSettingsTool } from '../utils/adminAccountSettings';
import { AdminAccountSettingsPage } from './AdminAccountSettingsPage';
import './AdminModifyAccountPage.css';

export interface AdminModifyAccountPageProps {
  csrfToken: string;
  scopes: string[];
  onChanged?: () => void;
}

const tabs: { tool: AdminAccountSettingsTool; label: string }[] = [
  { tool: 'contact', label: 'Thông tin liên hệ' },
  { tool: 'quota', label: 'Hạn mức đĩa' },
  { tool: 'password', label: 'Mật khẩu panel' },
];

export function AdminModifyAccountPage({ csrfToken, scopes, onChanged }: AdminModifyAccountPageProps) {
  const [selected, setSelected] = useState<AdminAccountSettingsTool>('contact');
  const { allowNavigation } = useFileNavigation();
  const id = useId();
  const available = (tool: AdminAccountSettingsTool) => !!csrfToken && settingsAllowed(tool, scopes);
  const active = available(selected) ? selected : tabs.find(tab => available(tab.tool))?.tool;

  function select(tool: AdminAccountSettingsTool) {
    if (tool !== active && available(tool) && allowNavigation()) setSelected(tool);
  }

  return <div className="admin-modify-account">
    <div className="page-header"><div>
      <h1>Modify an Account</h1>
      <p className="page-sub">Chỉ sửa email liên hệ, quota đĩa và mật khẩu panel. Chưa hỗ trợ đổi hostname, username, mail node hoặc mật khẩu hệ điều hành.</p>
    </div></div>
    <p className="admin-modify-account-hint">Mỗi tab có bộ chọn tài khoản riêng. Khi chuyển tab, biểu mẫu và tài khoản đã chọn được đặt lại; hãy chọn lại tài khoản trong tab mới.</p>
    <div className="admin-modify-account-tabs" role="tablist" aria-label="Thiết lập tài khoản">
      {tabs.map(({ tool, label }) => <button
        key={tool} type="button" role="tab" id={`${id}-${tool}-tab`}
        aria-controls={`${id}-${tool}-panel`} aria-selected={active === tool}
        disabled={!available(tool)} onClick={() => select(tool)}
      >{label}</button>)}
    </div>
    {active ? <div role="tabpanel" id={`${id}-${active}-panel`} aria-labelledby={`${id}-${active}-tab`}>
      <AdminAccountSettingsPage key={JSON.stringify([active, csrfToken, scopes])}
        tool={active} csrfToken={csrfToken} scopes={scopes} onChanged={onChanged} />
    </div> : <p role="alert">Cần phiên quản trị với CSRF token, quyền hosting.read và ít nhất một quyền hosting.modify, hosting.quota hoặc hosting.panel_passwords.</p>}
  </div>;
}

