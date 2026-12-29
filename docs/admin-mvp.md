# Admin MVP — menu có lối vào cơ bản

**Đây là báo cáo mapping menu, không phải tỷ lệ hoàn tất hoặc nghiệm thu cPanel/WHM.**

- Basic-enabled MENU tools: **46/255**.
- `enabled_readonly`: **17**.
- `enabled_partial`: **29**.
- `not_available`: **209**.

Nguồn: `web/src/utils/whm.ts` đối chiếu toàn bộ `web/src/data/whm-tools.json`. Chuẩn hóa bỏ ®/™ và hậu tố ` for WHM`, giống frontend. Không dùng action union đơn thuần để bật placeholder.

## Cách đọc

- `enabled_readonly`: Có mapping tới màn hình đọc/list hệ thống, diagnostics, queue hoặc inventory/account list. Chỉ đếm lối vào đọc; màn hình có thể có thao tác riêng theo quyền, xem note.
- `enabled_partial`: Có mapping tới workflow khác với phạm vi giới hạn; không xác nhận toàn bộ chức năng WHM đã làm hoặc nghiệm thu.
- `not_available`: Không có action mapping khớp catalogue; placeholder vẫn chưa khả dụng, kể cả khi menu hiển thị cho admin.

- Đếm từng entry catalogue, không đếm action duy nhất; nhiều menu có thể mở cùng một trang.
- Enabled chỉ là có mapping UI; quyền scopes và global-admin còn được kiểm tra lúc chạy. Báo cáo không chạy native test, browser hoặc deploy.
- enabled_readonly mô tả lối vào đọc tối thiểu, không bảo đảm toàn màn hình không có mutation: Process Manager có TERM/KILL với quyền riêng theo note.
- Không sửa checklist parity, ledger nghiệm thu hoặc mẫu số 454 thao tác admin / 255 menu. Legacy và placeholder vẫn nằm trong mẫu số.

Đối chiếu riêng [tiến độ nghiêm ngặt](admin-progress.md) và [checklist parity](checklist-cpanel-whm.md). Kế hoạch ưu tiên: [ba phiên admin](admin-three-session-plan.md).

## Theo nhóm menu

| Nhóm | Tổng menu | enabled_readonly | enabled_partial | not_available |
|---|---:|---:|---:|---:|
| Account Functions | 20 | 0 | 7 | 13 |
| Account Information | 6 | 4 | 0 | 2 |
| Backup | 5 | 0 | 3 | 2 |
| Clusters | 3 | 0 | 0 | 3 |
| DNS Functions | 14 | 0 | 3 | 11 |
| Database Services | 13 | 0 | 3 | 10 |
| Development | 5 | 0 | 2 | 3 |
| Email | 13 | 0 | 0 | 13 |
| IP Functions | 9 | 2 | 0 | 7 |
| Locales | 6 | 0 | 0 | 6 |
| Market | 1 | 0 | 0 | 1 |
| Multi Account Functions | 2 | 0 | 1 | 1 |
| Networking Setup | 2 | 1 | 0 | 1 |
| Packages | 4 | 0 | 4 | 0 |
| Plugins | 4 | 0 | 0 | 4 |
| Resellers | 9 | 0 | 0 | 9 |
| Restart Services | 1 | 0 | 0 | 1 |
| SQL Services (legacy) | 12 | 0 | 2 | 10 |
| SSL/TLS | 7 | 2 | 1 | 4 |
| Security Center | 20 | 1 | 0 | 19 |
| Server Configuration | 33 | 0 | 0 | 33 |
| Server Contacts | 2 | 0 | 0 | 2 |
| Server Status | 5 | 3 | 0 | 2 |
| Service Configuration | 19 | 0 | 1 | 18 |
| Software | 15 | 1 | 1 | 13 |
| Support | 3 | 0 | 0 | 3 |
| System Health | 4 | 3 | 0 | 1 |
| System Reboot | 1 | 0 | 0 | 1 |
| The WHM Interface | 2 | 0 | 0 | 2 |
| Themes | 1 | 0 | 0 | 1 |
| Transfers | 6 | 0 | 0 | 6 |
| cPanel | 8 | 0 | 1 | 7 |

## Toàn bộ menu và giới hạn thực tế

| Nhóm | Menu | Action | Trạng thái MVP | Giới hạn / ghi chú mapping |
|---|---|---|---|---|
| Account Information | List Accounts | accounts | enabled_readonly | Danh sách, tìm kiếm và phân trang tài khoản hosting. |
| Account Information | List Parked Domains | inventory-aliases | enabled_readonly | Danh sách domain alias đã lưu, lọc và mở tài khoản sở hữu. |
| Account Information | List Subdomains | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Account Information | List Suspended Accounts | suspended | enabled_readonly | Lọc các tài khoản có lý do tạm khóa. |
| Account Information | Show Accounts Over Quota | inventory-over-quota | enabled_readonly | Đối chiếu mẫu sử dụng quota thực tế gần nhất; không thay thế phép đọc quota trực tiếp. |
| Account Information | View Bandwidth Usage | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Account Functions | Change Site's IP Address | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Account Functions | Create a New Account | create | enabled_partial | Tạo tài khoản, tên miền chính và gói hosting. |
| Account Functions | Email All Users | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Account Functions | Force Password Change | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Account Functions | Limit Bandwidth Usage | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Account Functions | Manage Account Suspension | suspension | enabled_partial | Công cụ riêng: chọn tài khoản, quản lý khóa thanh toán/quản trị và kiểm tra job; chưa có reseller. |
| Account Functions | Manage Demo Mode | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Account Functions | Manage Shell Access | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Account Functions | Modify an Account | settings-contact | enabled_partial | Workspace contact/quota/password panel với quyền riêng từng tab; mỗi tab chọn hosting lại. Chưa đổi username/hostname/mail node hoặc mật khẩu OS. |
| Account Functions | Password Modification | settings-password | enabled_partial | Công cụ riêng quản lý mật khẩu đăng nhập panel. Chưa đồng bộ mật khẩu OS/SFTP. |
| Account Functions | Quota Modification | settings-quota | enabled_partial | Quota đĩa riêng từng hosting, không sửa package. Kiểm job áp dụng và có thể đặt lại theo package; đổi gói xóa override. |
| Account Functions | Raw Apache Log Download | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Account Functions | Raw FTP Log Download | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Account Functions | Raw NGINX Log Download | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| Account Functions | Rearrange an Account | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Account Functions | Reset Account Bandwidth Limit | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Account Functions | Skeleton Directory | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| Account Functions | Terminate Accounts | terminate | enabled_partial | Công cụ riêng: xác nhận đúng username rồi kiểm tra xóa native; chưa có giữ DNS. |
| Account Functions | Unsuspend Bandwidth Exceeders | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Account Functions | Upgrade/Downgrade an Account | change-plan | enabled_partial | Công cụ riêng: chọn tài khoản/gói, so sánh hạn mức và kiểm tra job áp dụng; giữ các lý do khóa khác. |
| DNS Functions | Add a DNS Zone | dns | enabled_partial | Tạo zone BIND9 qua tác vụ native và đọc SOA thực tế. |
| DNS Functions | Add an A Entry for Your Hostname | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| DNS Functions | Delete a DNS Zone | dns | enabled_partial | Xóa zone được quản lý với version và xác nhận đúng tên; zone khác không bị sửa. |
| DNS Functions | DNS Zone Manager | dns | enabled_partial | Quản lý zone BIND9 native và bản ghi A, AAAA, CNAME, MX, NS, TXT, SRV, CAA; chưa có DNSSEC/cluster. |
| DNS Functions | Edit Zone Templates | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| DNS Functions | Email DNS Record Manager | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| DNS Functions | Email Routing Configuration | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| DNS Functions | Enable DKIM/SPF Globally | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| DNS Functions | Nameserver Record Report | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| DNS Functions | Park a Domain | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| DNS Functions | Perform a DNS Cleanup | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| DNS Functions | Set Zone Time to Live (TTL) | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| DNS Functions | Setup/Edit Domain Forwarding | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| DNS Functions | Synchronize DNS Records | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| System Health | Background Process Killer | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| System Health | Process Manager | processes | enabled_readonly | Xem cây tiến trình và gửi TERM/KILL cho hosting được quản lý với quyền riêng; chưa trace hoặc quản lý tiến trình hệ thống. |
| System Health | Show Current Disk Usage | disks | enabled_readonly | Phân vùng, dung lượng và bộ đếm I/O trên máy chủ; không thay thống kê quota từng tenant. |
| System Health | Show Current Running Processes | processes | enabled_readonly | Danh sách tiến trình, PID/PPID, user, bộ nhớ và thời gian CPU; không hiển thị môi trường hoặc bí mật dòng lệnh. |
| Server Configuration | Basic WebHost Manager Setup | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Configuration | Change Root Password | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Configuration | CloudLinux Manager | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| Server Configuration | Configure cPanel Analytics | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Configuration | Configure cPanel Cron Jobs | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Configuration | Enable Quotas on a Virtuozzo VPS | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| Server Configuration | Initial Quota Setup | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Configuration | Link Server Nodes | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| Server Configuration | Server Profile | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| Server Configuration | Statistics Software Configuration | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Configuration | Terminal in WHM | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Configuration | The WHM Marketplace | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| Server Configuration | Tweak Settings | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Configuration | Update Preferences | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Email | Email Deliverability in WHM | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Email | Filter Incoming Emails by Country | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Email | Filter Incoming Emails by Domain | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Email | Greylisting | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Email | Mail Delivery Reports | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Email | Mail Queue Manager | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Email | Mail Troubleshooter | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Email | Mailbox Conversion | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Email | Repair Mailbox Permissions | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Email | Spamd Startup Configuration | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Email | View Mail Statistics Summary | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Email | View Relayers | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Email | View Sent Summary | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| The WHM Interface | Getting Started in WHM | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| The WHM Interface | The WHM Interface | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Backup | Backup Configuration | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Backup | Backup Restoration | file-backups | enabled_partial | Backup tệp theo vùng và khôi phục vào private mới; chưa database/mail/full-account restore hoặc ghi đè. |
| Backup | Backup System Migration | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| Backup | Backup User Selection | backup-run | enabled_partial | Chọn một hosting rồi sao lưu tuần tự ba vùng tệp và database; có biên bản từng bước, chưa lịch hoặc full-account backup. |
| Backup | File and Directory Restoration for WHM | file-backups | enabled_partial | Chọn hosting và ZIP backup tệp native để khôi phục vào private/recovered; không ghi đè dữ liệu gốc. |
| Clusters | Configuration Cluster | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Clusters | DNS Cluster | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Clusters | Remote Access Key | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| cPanel | Change Log | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| cPanel | Customization | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| cPanel | Install cPAddons Site Software | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| cPanel | Manage cPAddons Site Software | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| cPanel | Manage Plugins | extensions | enabled_partial | Cài manifest provisioning, bật/tắt/xóa và giới hạn gateway operations; không chạy plugin code hoặc paid store. |
| cPanel | Modify cPanel &amp; WHM News | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| cPanel | Reset a Mailman Password | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| cPanel | Upgrade to Latest Version | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Database Services | Change Database Root Password | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Database Services | Change Database User Password | databases | enabled_partial | Chọn hosting và database user cần đổi mật khẩu. |
| Database Services | Configure PostgreSQL | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Database Services | Database Map Tool | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Database Services | Edit Database Configuration | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Database Services | Manage Database Access Hosts | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Database Services | Manage Database Profiles | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Database Services | Manage Database Users | databases | enabled_partial | Tài khoản database, đổi mật khẩu và thu hồi truy cập. |
| Database Services | Manage Databases | databases | enabled_partial | Chọn hosting để quản lý MariaDB và PostgreSQL. |
| Database Services | Repair Databases | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Database Services | Show Database Processes | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Database Services | Upgrade Database Version | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Development | API Shell for WHM | developer-api | enabled_partial | Danh mục provisioning API, gateway và OpenAPI MVP; không thực thi lệnh API tùy ý từ trình duyệt. |
| Development | Apps Managed by AppConfig | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Development | cPanel Plugin File Generator | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Development | Manage API Tokens in WHM | keys | enabled_partial | Tạo, sửa ACL/IP/hạn dùng và thu hồi API key; secret mới chỉ hiện một lần. |
| Development | Manage Hooks | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| IP Functions | Add a New IP Address | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| IP Functions | Assign IPv6 Address | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| IP Functions | Configure Remote Service IPs | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| IP Functions | IP Migration Wizard | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| IP Functions | IPv6 Address Ranges | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| IP Functions | Rebuild the IP Address Pool | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| IP Functions | Show IP Address Usage | system-network | enabled_readonly | Xem IP/interface và route thực trên node; chưa ánh xạ đầy đủ tài khoản hoặc cấp phát IP. |
| IP Functions | Show or Delete Current IP Addresses | system-network | enabled_readonly | Chỉ xem IP hiện tại. Chưa xóa/thêm IP; không thay đổi kết nối máy chủ. |
| IP Functions | Show/Edit Reserved IPs | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Locales | Copy a Locale | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Locales | Delete a Locale | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Locales | Edit a Locale | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Locales | Locale XML Download | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Locales | Locale XML Upload | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Locales | View Available Locales | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Market | Market Provider Manager | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| Multi Account Functions | Change Multiple Sites' IP Addresses | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Multi Account Functions | Modify/Upgrade Multiple Accounts | bulk-accounts | enabled_partial | Đổi gói tuần tự cho tối đa 25 tài khoản, CAS phía máy chủ, job riêng và đọc lại kết quả. Chưa sửa hàng loạt toàn bộ thuộc tính WHM. |
| Networking Setup | Change Hostname | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Networking Setup | Resolver Configuration | system-network | enabled_readonly | Xem resolver hiện tại và upstream systemd-resolved; chưa sửa cấu hình. |
| Packages | Add a Package | package-create | enabled_partial | Form tạo gói và hạn mức native. Runtime mở cho mọi gói; chưa có đủ WHM settings. |
| Packages | Delete a Package | package-delete | enabled_partial | Xóa gói không có tài khoản tham chiếu; kiểm tra phiên bản, tên xác nhận và gói cuối đang cung cấp. |
| Packages | Edit a Package | package-edit | enabled_partial | Chọn gói và xuất bản phiên bản mới; tài khoản cũ không tự chuyển phiên bản. |
| Packages | Feature Manager | feature-manager | enabled_partial | Quản lý danh sách chức năng và áp dụng quyền cho tài khoản theo gói. Runtime luôn mở cho mọi user. |
| Plugins | Comet Backup | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| Plugins | Configure ClamAV Scanner | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| Plugins | Server Monitoring (Powered by 360 Monitoring) | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| Plugins | WP Toolkit for WHM | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| Resellers | Change Ownership of Multiple Accounts | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Resellers | Edit Reseller Nameservers and Privileges | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Resellers | Email All Resellers | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Resellers | Manage Reseller's IP Delegation | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Resellers | Manage Reseller's Shared IP | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Resellers | Reseller Center | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Resellers | Reset Resellers | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Resellers | Show Reseller Accounts | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Resellers | View Reseller Usage and Manage Account Status | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Restart Services | Restart Services | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Security Center | Apache mod_userdir Tweak | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Security Center | Compiler Access | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Security Center | Configure Security Policies | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Security Center | cPHulk Brute Force Protection | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Security Center | Host Access Control | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Security Center | Manage External Authentications | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Security Center | Manage root's SSH Keys | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Security Center | Manage Sudo Group Users | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| Security Center | Manage Wheel Group Users | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| Security Center | ModSecurity Configuration | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Security Center | ModSecurity Tools | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Security Center | ModSecurity Vendors | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Security Center | Password Strength Configuration | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Security Center | Security Advisor | system-security | enabled_readonly | Xem SSH global policy, kernel settings và UFW; chưa audit toàn bộ hoặc tự hardening. |
| Security Center | Security Questions | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Security Center | Shell Fork Bomb Protection | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Security Center | SMTP Restrictions | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Security Center | SSH Password Authorization Tweak | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Security Center | Traceroute Enable/Disable | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Security Center | Two-Factor Authentication for WHM | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Contacts | Contact Manager | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Contacts | Edit System Mail Preferences | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Status | Apache Status | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Status | Daily Process Log | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Status | Server Information | server | enabled_readonly | Thông tin hệ điều hành, bộ nhớ, tải và dịch vụ panel. |
| Server Status | Service Status | services | enabled_readonly | Trạng thái các dịch vụ native, tải hệ thống và filesystem; chỉ đọc, không tự khởi động lại dịch vụ. |
| Server Status | Task Queue Monitor | queue | enabled_readonly | Tìm/lọc/phân trang các job và xem trạng thái, lịch chạy cùng chi tiết; không tự retry hoặc hủy job. |
| Service Configuration | Apache Configuration | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Service Configuration | cPanel Log Rotation Configuration | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Service Configuration | cPanel Web Disk Configuration | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Service Configuration | cPanel Web Services Configuration | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Service Configuration | DirectoryIndex Priority | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Service Configuration | Exim Configuration Manager | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Service Configuration | Exim Configuration Manager Basic Editor | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Service Configuration | FTP Server Configuration | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Service Configuration | FTP Server Selection | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Service Configuration | Global Configuration | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Service Configuration | Include Editor | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Service Configuration | Log Rotation | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Service Configuration | Mailserver Configuration | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Service Configuration | Manage Service SSL Certificates | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Service Configuration | Memory Usage Restrictions | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Service Configuration | Nameserver Selection | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Service Configuration | Piped Log Configuration | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Service Configuration | Reserved IP Address Editor | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Service Configuration | Service Manager | service-manager | enabled_partial | Xem dịch vụ native và thực hiện start/stop/restart/reload với quyền riêng; chưa cấu hình theo dõi hoặc tự khởi động. |
| Software | EasyApache 4 Interface | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Software | Install a Perl Module | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Software | Install Distro Packages | system-software | enabled_readonly | Xem phiên bản các package nền đã cài; chưa cài/gỡ/cập nhật package. |
| Software | Module Installers | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Software | MultiPHP INI Editor for WHM | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Software | MultiPHP Manager for WHM | runtime | enabled_partial | Hiện có chọn PHP 8.3 theo hosting; nhiều phiên bản/theo domain chưa hoàn thiện. |
| Software | MultiPHP Manager for WHM System Settings | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Software | MultiPHP Manager for WHM User Domain Settings | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Software | NGINX Manager | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| Software | PHP Extensions and Applications Package | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Software | PHP PECL | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Software | Rebuild RPM Database | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| Software | Ruby Gem Installer | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| Software | System Update | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Software | Update Server Software | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| SQL Services (legacy) | Additional MySQL Access Hosts | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| SQL Services (legacy) | Change MySQL User Password | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| SQL Services (legacy) | Configure PostgreSQL | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| SQL Services (legacy) | Database Map Tool | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| SQL Services (legacy) | Edit SQL Configuration | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| SQL Services (legacy) | Manage Database Users | databases | enabled_partial | Tài khoản database, đổi mật khẩu và thu hồi truy cập. |
| SQL Services (legacy) | Manage Databases | databases | enabled_partial | Chọn hosting để quản lý MariaDB và PostgreSQL. |
| SQL Services (legacy) | Manage MySQL Profiles | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| SQL Services (legacy) | MySQL Root Password | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| SQL Services (legacy) | MySQL/MariaDB Upgrade | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| SQL Services (legacy) | Repair a MySQL Database | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| SQL Services (legacy) | Show MySQL Processes | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| SSL/TLS | Generate an SSL Certificate and Signing Request | tls-csr | enabled_partial | Tạo CSR ECDSA-P256 và giữ private key tại root; chưa tạo/cài/gia hạn chứng chỉ CA. |
| SSL/TLS | Install an SSL Certificate on a Domain | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| SSL/TLS | Manage AutoSSL | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| SSL/TLS | Manage SSL Hosts | system-certificates | enabled_readonly | Xem chứng chỉ public/admin panel, SAN và hạn dùng; chưa đầy đủ SSL của mọi website hoặc thao tác cài/xóa. |
| SSL/TLS | Purchase and Install an SSL Certificate | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| SSL/TLS | SSL Storage Manager | system-certificates | enabled_readonly | Chỉ xem metadata chứng chỉ panel; không xuất private key, chưa quản lý kho SSL toàn hệ thống. |
| SSL/TLS | SSL/TLS Configuration | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Support | Create Support Ticket | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Support | Grant cPanel Support Access | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Support | Support Center | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| System Reboot | System Reboot | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Themes | Theme Manager | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Transfers | Transfer Tool | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Transfers | Account Restore | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Transfers | Account Transfer | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Transfers | Convert Addon Domain to Account | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Transfers | Review Transfers and Restores | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Transfers | Transfer or Restore a cPanel Account | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Configuration | Tweak Settings - compression | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Configuration | Tweak Settings - cpaddons-site-software | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |
| Server Configuration | Tweak Settings - development | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Configuration | Tweak Settings - display | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Configuration | Tweak Settings - domains | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Configuration | Tweak Settings - logging | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Configuration | Tweak Settings - mail | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Configuration | Tweak Settings - notifications | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Configuration | Tweak Settings - packages | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Configuration | Tweak Settings - php | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Configuration | Tweak Settings - redirection | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Configuration | Tweak Settings - security | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Configuration | Tweak Settings - software | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Configuration | Tweak Settings - sql | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Configuration | Tweak Settings - stats-and-logs | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Configuration | Tweak Settings - stats-programs | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Configuration | Tweak Settings - status | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Configuration | Tweak Settings - support | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Server Configuration | Tweak Settings - system | — | not_available | Chưa triển khai; chưa có thao tác trên máy chủ. |
| Database Services | phpMyAdmin | — | not_available | Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai. |

## Mapping chưa được catalogue dùng

- Manage API Tokens
- Server Time

**Điều hướng phase 1:** 7 menu hiện có mở trang inspection với năm mục trong trang: Networking Setup, Server Time, Installed Software, Security Overview và SSL/TLS Certificates. `Server Time` được truy cập bằng bộ chuyển mục trong trang, không phải entry catalogue thứ tám. Đây là metadata điều hướng cho phần UI do parent tích hợp; generator không kiểm chứng hành vi UI hoặc deploy. Không cộng năm mục trong trang vào số menu enabled hoặc mẫu số 255.

Mapping không khớp không được tính enabled. Alias dùng chung action vẫn đếm riêng theo từng menu catalogue.

Tái tạo: `python -X utf8 scripts/build-admin-mvp.py`. JSON: [admin-mvp.json](reference/admin-mvp.json). Generator chỉ ghi hai báo cáo MVP; không ghi file parity/acceptance.
