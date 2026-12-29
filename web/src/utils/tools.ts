import type { ComponentProps } from 'react';
import { hasScope } from '../api/client';
import type { PanelIcon } from '../components/PanelIcon';
import type { TenantFeatures } from '../api/types';

export type HostingTool = 'overview' | 'files' | 'sftp' | 'databases' | 'domains' | 'dns' | 'mail-domains' | 'mailboxes' | 'usage' | 'runtime' | 'limits' | 'security';

export interface HostingToolEntry {
  id: HostingTool;
  label: string;
  category: string;
  keywords: readonly string[];
  icon: ComponentProps<typeof PanelIcon>['name'];
}

const catalog: readonly HostingToolEntry[] = [
  { id: 'files', label: 'Trình quản lý tệp', category: 'Tệp', keywords: ['file manager', 'upload', 'thư mục'], icon: 'files' },
  { id: 'sftp', label: 'Truy cập SSH (SFTP)', category: 'Tệp', keywords: ['ssh access', 'sftp', 'public key', 'truyền tệp'], icon: 'sftp' },
  { id: 'databases', label: 'Cơ sở dữ liệu', category: 'Dữ liệu', keywords: ['database', 'postgresql', 'mariadb', 'sao lưu', 'backup', 'restore', 'khôi phục'], icon: 'database' },
  { id: 'domains', label: 'Tên miền', category: 'Tên miền', keywords: ['domain', 'alias', 'hostname'], icon: 'domains' },
  { id: 'dns', label: 'Theo dõi DNS (Track DNS)', category: 'Nâng cao', keywords: ['track dns', 'domain lookup', 'dns', 'tra cứu', 'nameserver', 'mx', 'txt'], icon: 'domains' },
  { id: 'runtime', label: 'Quản lý ứng dụng', category: 'Phần mềm', keywords: ['application manager', 'runtime', 'php', 'node', 'java', '.NET', 'dotnet', 'static'], icon: 'runtime' },
  { id: 'usage', label: 'Mức sử dụng đĩa', category: 'Thống kê', keywords: ['disk usage', 'usage', 'inode', 'dung lượng', 'tệp và thư mục'], icon: 'usage' },
  { id: 'limits', label: 'Gói và giới hạn', category: 'Thống kê', keywords: ['limits', 'cpu', 'ram', 'quota', 'plan'], icon: 'limits' },
  { id: 'security', label: 'Bảo mật và phiên truy cập', category: 'An ninh', keywords: ['password & security', 'mật khẩu & bảo mật', 'security', 'session', 'hạn chế', 'quyền'], icon: 'security' },
  { id: 'mailboxes', label: 'Tài khoản email', category: 'Email', keywords: ['email accounts', 'mailbox', 'imap', 'imaps', 'ssh tunnel', 'mật khẩu'], icon: 'mail' },
  { id: 'mail-domains', label: 'Xác minh tên miền email', category: 'Email', keywords: ['email domain', 'dns txt', 'ownership', 'quyền sở hữu', 'challenge'], icon: 'mail' },
];

const featureForTool: Partial<Record<HostingTool, keyof TenantFeatures>> = {
  files: 'file_manager', sftp: 'sftp', databases: 'databases', domains: 'domains', dns: 'domains', 'mail-domains': 'mail', mailboxes: 'mail',
};

export function hostingTools(scopes: readonly string[], features?: TenantFeatures): HostingToolEntry[] {
  return catalog.filter((tool) => {
    const feature = featureForTool[tool.id];
    return hasScope(scopes, tool.id === 'files' ? 'hosting.files.read' : 'hosting.read') &&
      (!feature || features === undefined || features[feature] === true);
  });
}
