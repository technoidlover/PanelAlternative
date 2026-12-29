import catalog from '../data/whm-tools.json';
import { hasScope } from '../api/client';

export type WhmAction = 'accounts' | 'create' | 'suspended' | 'overview' | 'security' | 'databases' | 'runtime' | 'plans' | 'server' | 'services' | 'processes' | 'disks' | 'queue' | 'keys' | 'change-plan' | 'suspension' | 'terminate' | 'package-create' | 'package-edit' | 'package-delete' | 'settings-quota' | 'settings-password' | 'settings-contact' | 'feature-manager' | 'service-manager' | 'inventory-aliases' | 'inventory-domains' | 'inventory-over-quota' | 'bulk-accounts' | 'dns' | 'system-network' | 'system-time' | 'system-software' | 'system-security' | 'system-certificates' | 'backup-run' | 'file-backups' | 'tls-csr' | 'extensions' | 'developer-api';
export interface WhmTool { id: string; group: string; label: string; source: string; legacy: boolean; action?: WhmAction; note: string; }
const groupOrder=['Server Configuration','Support','Networking Setup','Security Center','Server Contacts','Resellers','Service Configuration','Locales','Backup','Clusters','System Reboot','Server Status','Account Information','Account Functions','Multi Account Functions','Transfers','Themes','Packages','DNS Functions','Database Services','IP Functions','Software','Email','System Health','cPanel','SSL/TLS','Market','Restart Services','Development','Plugins','The WHM Interface','SQL Services (legacy)'];

const actions: Record<string, { action: WhmAction; scopes: string[]; note: string }> = {
  'Backup User Selection': { action:'backup-run', scopes:['hosting.read','backups.manage','hosting.database_backups'], note:'Chọn một hosting rồi sao lưu tuần tự ba vùng tệp và database; có biên bản từng bước, chưa lịch hoặc full-account backup.' },
  'Manage Plugins': { action:'extensions', scopes:['plugins.read'], note:'Cài manifest provisioning, bật/tắt/xóa và giới hạn gateway operations; không chạy plugin code hoặc paid store.' },
  'API Shell': { action:'developer-api', scopes:['server.read'], note:'Danh mục provisioning API, gateway và OpenAPI MVP; không thực thi lệnh API tùy ý từ trình duyệt.' },
  'Generate an SSL Certificate and Signing Request': { action:'tls-csr', scopes:['ssl.manage'], note:'Tạo CSR ECDSA-P256 và giữ private key tại root; chưa tạo/cài/gia hạn chứng chỉ CA.' },
  'Backup Restoration': { action:'file-backups', scopes:['hosting.read'], note:'Backup tệp theo vùng và khôi phục vào private mới; chưa database/mail/full-account restore hoặc ghi đè.' },
  'File and Directory Restoration': { action:'file-backups', scopes:['hosting.read'], note:'Chọn hosting và ZIP backup tệp native để khôi phục vào private/recovered; không ghi đè dữ liệu gốc.' },
  'Resolver Configuration': { action:'system-network', scopes:['server.read'], note:'Xem resolver hiện tại và upstream systemd-resolved; chưa sửa cấu hình.' },
  'Show IP Address Usage': { action:'system-network', scopes:['server.read'], note:'Xem IP/interface và route thực trên node; chưa ánh xạ đầy đủ tài khoản hoặc cấp phát IP.' },
  'Show or Delete Current IP Addresses': { action:'system-network', scopes:['server.read'], note:'Chỉ xem IP hiện tại. Chưa xóa/thêm IP; không thay đổi kết nối máy chủ.' },
  'Server Time': { action:'system-time', scopes:['server.read'], note:'Xem đồng hồ, múi giờ và NTP native; chưa thay đổi thời gian.' },
  'Security Advisor': { action:'system-security', scopes:['server.read'], note:'Xem SSH global policy, kernel settings và UFW; chưa audit toàn bộ hoặc tự hardening.' },
  'Install Distro Packages': { action:'system-software', scopes:['server.read'], note:'Xem phiên bản các package nền đã cài; chưa cài/gỡ/cập nhật package.' },
  'Manage SSL Hosts': { action:'system-certificates', scopes:['server.read'], note:'Xem chứng chỉ public/admin panel, SAN và hạn dùng; chưa đầy đủ SSL của mọi website hoặc thao tác cài/xóa.' },
  'SSL Storage Manager': { action:'system-certificates', scopes:['server.read'], note:'Chỉ xem metadata chứng chỉ panel; không xuất private key, chưa quản lý kho SSL toàn hệ thống.' },

  'List Accounts': { action:'accounts', scopes:['hosting.read'], note:'Danh sách, tìm kiếm và phân trang tài khoản hosting.' },
  'List Suspended Accounts': { action:'suspended', scopes:['hosting.read'], note:'Lọc các tài khoản có lý do tạm khóa.' },
  'Create a New Account': { action:'create', scopes:['hosting.read','hosting.create'], note:'Tạo tài khoản, tên miền chính và gói hosting.' },
  'Modify an Account': { action:'settings-contact', scopes:['hosting.read','hosting.modify'], note:'Workspace contact/quota/password panel với quyền riêng từng tab; mỗi tab chọn hosting lại. Chưa đổi username/hostname/mail node hoặc mật khẩu OS.' },
  'Manage Account Suspension': { action:'suspension', scopes:['hosting.read','hosting.suspend'], note:'Công cụ riêng: chọn tài khoản, quản lý khóa thanh toán/quản trị và kiểm tra job; chưa có reseller.' },
  'Upgrade/Downgrade an Account': { action:'change-plan', scopes:['hosting.read','plans.read','hosting.change_plan'], note:'Công cụ riêng: chọn tài khoản/gói, so sánh hạn mức và kiểm tra job áp dụng; giữ các lý do khóa khác.' },
  'Terminate Accounts': { action:'terminate', scopes:['hosting.read','hosting.delete'], note:'Công cụ riêng: xác nhận đúng username rồi kiểm tra xóa native; chưa có giữ DNS.' },
  'Password Modification': { action:'settings-password', scopes:['hosting.read','hosting.panel_passwords'], note:'Công cụ riêng quản lý mật khẩu đăng nhập panel. Chưa đồng bộ mật khẩu OS/SFTP.' },
  'Quota Modification': { action:'settings-quota', scopes:['hosting.read','hosting.quota'], note:'Quota đĩa riêng từng hosting, không sửa package. Kiểm job áp dụng và có thể đặt lại theo package; đổi gói xóa override.' },
  'Modify/Upgrade Multiple Accounts': { action:'bulk-accounts', scopes:['hosting.read','plans.read','hosting.change_plan'], note:'Đổi gói tuần tự cho tối đa 25 tài khoản, CAS phía máy chủ, job riêng và đọc lại kết quả. Chưa sửa hàng loạt toàn bộ thuộc tính WHM.' },
  'DNS Zone Manager': { action:'dns', scopes:['dns.read'], note:'Quản lý zone BIND9 native và bản ghi A, AAAA, CNAME, MX, NS, TXT, SRV, CAA; chưa có DNSSEC/cluster.' },
  'Add a DNS Zone': { action:'dns', scopes:['dns.read','dns.manage'], note:'Tạo zone BIND9 qua tác vụ native và đọc SOA thực tế.' },
  'Delete a DNS Zone': { action:'dns', scopes:['dns.read','dns.manage'], note:'Xóa zone được quản lý với version và xác nhận đúng tên; zone khác không bị sửa.' },
  'Feature Manager': { action:'feature-manager', scopes:['features.manage'], note:'Quản lý danh sách chức năng và áp dụng quyền cho tài khoản theo gói. Runtime luôn mở cho mọi user.' },
  'Service Manager': { action:'service-manager', scopes:['server.read'], note:'Xem dịch vụ native và thực hiện start/stop/restart/reload với quyền riêng; chưa cấu hình theo dõi hoặc tự khởi động.' },
  'List Parked Domains': { action:'inventory-aliases', scopes:['hosting.read'], note:'Danh sách domain alias đã lưu, lọc và mở tài khoản sở hữu.' },
  'Show Accounts Over Quota': { action:'inventory-over-quota', scopes:['hosting.read'], note:'Đối chiếu mẫu sử dụng quota thực tế gần nhất; không thay thế phép đọc quota trực tiếp.' },
  'Add a Package': { action:'package-create', scopes:['plans.read','plans.manage'], note:'Form tạo gói và hạn mức native. Runtime mở cho mọi gói; chưa có đủ WHM settings.' },
  'Edit a Package': { action:'package-edit', scopes:['plans.read','plans.manage'], note:'Chọn gói và xuất bản phiên bản mới; tài khoản cũ không tự chuyển phiên bản.' },
  'Delete a Package': { action:'package-delete', scopes:['plans.read','plans.manage'], note:'Xóa gói không có tài khoản tham chiếu; kiểm tra phiên bản, tên xác nhận và gói cuối đang cung cấp.' },
  'Server Information': { action:'server', scopes:['server.read'], note:'Thông tin hệ điều hành, bộ nhớ, tải và dịch vụ panel.' },
  'Service Status': { action:'services', scopes:['server.read'], note:'Trạng thái các dịch vụ native, tải hệ thống và filesystem; chỉ đọc, không tự khởi động lại dịch vụ.' },
  'Show Current Disk Usage': { action:'disks', scopes:['server.read'], note:'Phân vùng, dung lượng và bộ đếm I/O trên máy chủ; không thay thống kê quota từng tenant.' },
  'Show Current Running Processes': { action:'processes', scopes:['server.read'], note:'Danh sách tiến trình, PID/PPID, user, bộ nhớ và thời gian CPU; không hiển thị môi trường hoặc bí mật dòng lệnh.' },
  'Process Manager': { action:'processes', scopes:['server.read'], note:'Xem cây tiến trình và gửi TERM/KILL cho hosting được quản lý với quyền riêng; chưa trace hoặc quản lý tiến trình hệ thống.' },
  'Task Queue Monitor': { action:'queue', scopes:['server.read'], note:'Tìm/lọc/phân trang các job và xem trạng thái, lịch chạy cùng chi tiết; không tự retry hoặc hủy job.' },
  'Manage API Tokens in WHM': { action:'keys', scopes:['keys.manage'], note:'Tạo, sửa ACL/IP/hạn dùng và thu hồi API key; secret mới chỉ hiện một lần.' },
  'Manage API Tokens': { action:'keys', scopes:['keys.manage'], note:'Tạo, sửa ACL/IP/hạn dùng và thu hồi API key; secret mới chỉ hiện một lần.' },
  'Manage Databases': { action:'databases', scopes:['hosting.read'], note:'Chọn hosting để quản lý MariaDB và PostgreSQL.' },
  'Manage Database Users': { action:'databases', scopes:['hosting.read'], note:'Tài khoản database, đổi mật khẩu và thu hồi truy cập.' },
  'Change Database User Password': { action:'databases', scopes:['hosting.read','hosting.database_users'], note:'Chọn hosting và database user cần đổi mật khẩu.' },
  'MultiPHP Manager': { action:'runtime', scopes:['hosting.read','hosting.runtime'], note:'Hiện có chọn PHP 8.3 theo hosting; nhiều phiên bản/theo domain chưa hoàn thiện.' },
};

export function whmTools(scopes: readonly string[]): WhmTool[] {
  return [...catalog].sort((a,b)=>groupOrder.indexOf(a.group)-groupOrder.indexOf(b.group)).flatMap(tool => {
    const normalizedLabel=tool.label.replace(/[®™]/g,'').replace(/ for WHM$/,'');
    const implementation=actions[normalizedLabel];
    if (implementation && !implementation.scopes.every(scope=>hasScope(scopes,scope))) return [];
    if (!implementation && !hasScope(scopes,'*')) return [];
    return [{...tool,action:implementation?.action,note:implementation?.note ?? (tool.legacy?'Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai.':'Chưa triển khai; chưa có thao tác trên máy chủ.')}];
  });
}

export function defaultWhmFavorites(tools: readonly WhmTool[]): string[] {
  return ['List Accounts','Create a New Account','Manage Databases','Add a Package','Server Information']
    .flatMap(label=>{const tool=tools.find(t=>t.label===label&&t.action);return tool?[tool.id]:[];});
}
