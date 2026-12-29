# cPanel/WHM parity — kế hoạch triển khai theo server mẫu

Yêu cầu chốt lại 06/12/2026: UI phải giống cPanel/WHM mẫu và chức năng đầy đủ. Dùng [checklist nghiệm thu hiện hành](checklist-cpanel-whm.md), gồm 749 thao tác/369 công cụ hoặc ngữ cảnh UI, để thực hiện. Các ghi nhận “đã triển khai” bên dưới là lịch sử nền tảng; không tự đạt parity. WHM 2087 có shell quản trị riêng; Meridian/Jupiter là hai giao diện user 2083. Chưa có công cụ nào được nghiệm thu trọn vẹn cả UI và toàn bộ hành vi.

Cập nhật06/12/2026. Chuẩn đối chiếu là cPanel/WHM11.138.0.36 trên server118.27.117.204 do chủ dự án cung cấp. Phạm vi sản phẩm chuyển sang tương đương luồng quản trị và chức năng cPanel/WHM; mở rộng riêng runtime native và engine database như yêu cầu ban đầu. Không đồng nhất giao diện hai theme với việc đã hoàn thành parity backend.

## Bằng chứng và phạm vi danh mục

- Đã vào WHM và cPanel bằng session operator qua SSH, xem Meridian dashboard/preferences/category navigation và Jupiter Tools. Có111 feature flags từ WHM get_feature_names, danh sách enabled của account mẫu từ UAPI Features/list_features,29 nhóm WHM nhìn thấy trong navigation và693 operation identifiers từ WHM applist. Một operation API không đồng nghĩa một chức năng UI; flags có cả legacy/extension và tùy chọn bị tắt.
- [Ma trận111 feature flags](cpanel-feature-matrix.md) ghi implemented/partial/pending cho từng mục; [JSON inventory](reference/cpanel-138-inventory.json) giữ đầy đủ identifiers. Chỉ metadata quan sát được đưa vào source; không có password/root token/cookie hoặc mã nguồn/asset độc quyền của cPanel.
- Theme account mẫu ban đầu Meridian; tạm chuyển Jupiter để quan sát rồi đã trả về Meridian. Không cài module, bật tính năng từ Feature Showcase, thay mật khẩu hoặc sửa dữ liệu website/mail/database trên server mẫu. Có bỏ qua onboarding UI để xem dashboard.
- Hai theme trong sản phẩm dùng chung API/role/quyền và trạng thái, giữ thương hiệu Hosting Native. Meridian bố cục sáng, sidebar rộng hơn, điều hướng nhóm và command search; Jupiter sidebar navy, công cụ dạng catalog và thông tin tài khoản. Đây là implementation riêng dựa trên luồng tham chiếu, không phân phối lại cPanel.

## Đã triển khai trong đợt này

- Meridian/Jupiter cho cả2087/admin và2083/user; lựa chọn Giao diện được nhớ trên trình duyệt, không lưu auth credential. Ctrl+K, Command+K và / tìm công cụ; keyboard/mobile drawer giữ quản lý focus.
- WHM home có danh mục công cụ thật và selector tài khoản. Các shortcut mở đúng workspace: tổng quan, tệp, SFTP, databases/users, backups, domains, runtime, security, email và jobs. Không mount mọi form cùng một trang; bảo vệ nội dung editor chưa lưu và tránh hỏi xác nhận hai lần khi Back.
- User có navigation trực tiếp đến các nhóm; các màn hình công cụ dùng trọn workspace, thông tin tài khoản/giới hạn chỉ giữ ở overview. Mô tả chính sách tệp/giới hạn được gom trong disclosure có thể mở.
- Server Information/Status thật: API GET /api/v1/server/status, scope server.read, admin/global only; hostname/OS/architecture/CPU logic, Linux uptime/load/RAM/disk, Go heap, DB pool/ping, số tài khoản/job và agent health. Chỉ đọc, không chạy lệnh shell, agent qua client cấu hình và timeout; unavailable không hiển thị thành0. Chưa phải quản lý restart daemon hoặc Apache Status Viewer.

## Các nhóm WHM còn phải hoàn thiện

| Nhóm chuẩn WHM | Hiện trạng native | Đợt cần triển khai |
| --- | --- | --- |
| Account Information / Functions | CRUD, suspend, change package, autologin, tìm kiếm/phân trang và sửa email liên hệ có; thiếu đổi username/tên miền chính và account modification đầy đủ | P0 |
| Security Center / Account Preferences | Admin/user username-password và tự đổi có; admin operator reset/disable có. Thiếu MFA, recovery và key-management UI | P0 |
| Packages / Feature Manager | Package bất biến và giới hạn CPU/RAM/tasks/disk/inode có; thiếu feature lists và hạn mức domain/mail/DB/FTP | P0 |
| Themes / Locales | Hai theme có; hiện VI, thiếu profile/locale đồng bộ và color modes như reference | P0/P2 |
| Database Services | PostgreSQL/MariaDB admin CRUD/users/backup có; user chưa tự quản DB, thiếu grants/import/export/admin tools | P0 |
| DNS Functions / Networking Setup | Domain reservation/HTTP alias có; chưa có authoritative zones, record CRUD, MX, DNSSEC hoặc nameserver management | P1 |
| SSL/TLS | Panel public TLS có; thiếu website AutoSSL/ACME, certificate manager, renewal và SNI per-domain | P1 |
| Files / FTP / Advanced | File manager cơ bản/SFTP có; thiếu rename/archive/chmod, directory privacy, cron, terminal và Git deployment | P1 |
| Backup / Transfers | DB local restore clone có; thiếu full-account backup, off-node, schedule/retention, restore node sạch và cPanel import | P1 |
| Email | Mailbox/domain proof/private transport staging có; thiếu public submission/delivery, forwarders, aliases, filters, autoreply, DKIM/SPF/DMARC, spam/queue tools và webmail | P1 |
| Server Status / System Health | Host/DB/agent status mới có; thiếu per-service/process/log manager, bandwidth/web analytics, alarms và service lifecycle UI | P2 |
| Service Configuration / Software | Native runtime catalog có; thiếu đa phiên bản PHP/.NET, ini/config editor, deploy/build workflow và per-domain apps | P1/P2 |
| Resellers / Account Enhancements | Chưa có reseller ownership, delegation, quotas hoặc enhancements | P2 |
| IP Functions / Clusters | Chưa có dedicated-IP pool, DNS cluster hoặc multi-node coordination | P2 |
| Plugins / Development / Market | API key/scopes/IP có; thiếu OpenAPI hoàn chỉnh, signed webhooks, developer gateway, plugin lifecycle/store/license/billing | P2/P3 |
| Server Configuration / Contacts / Support | Chưa có config manager, contacts/notifications/support workflows đầy đủ | P2 |
| System Reboot / Restart Services | Chưa có operator UI; cần allowlist cố định, scope riêng, audit và native verification | P2 |

## Tiêu chí hoàn tất từng tính năng

Mỗi mục cần hoàn thành cả backend/agent native, ownership và scope, quota/account lifecycle, validation/retry/idempotency, UI trong cả hai theme, empty/error/loading state, audit và kiểm thử Linux với cleanup. Chỉ đưa thao tác vào catalog/search khi có API và đường hoàn tất thực tế. Những chức năng cPanel gắn vendor/license như Sitejet, WP Toolkit và add-on cần plugin/adapter hoặc giải pháp tương đương được cấp phép; không mặc định sao chép chức năng trả phí chỉ vì flag được bật.

API hiện tại không wire-compatible WHM API1/UAPI. Adapter tương thích billing và OpenAPI cần có mapping lỗi/params/idempotency riêng, không đổi API đang dùng mà thiếu version/upgrade path. MongoDB/SQL Server, nhiều runtime và native resource limits tiếp tục thuộc phần mở rộng của sản phẩm.

Đợt này là nền tảng parity UI và server-status, chưa hoàn thành toàn bộ111 flags/693 operations hoặc các nhóm WHM. Chi tiết kiểm thử tại [verification](cpanel-parity-verification.md); backlog này là phần tiếp nối yêu cầu đầy đủ.
