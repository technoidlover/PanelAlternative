# Checklist theo 12 gói công việc lớn

Nguồn duy nhất về nghiệm thu vẫn là [checklist gốc](checklist-cpanel-whm.md). Mỗi thao tác được gán đúng một gói; không bỏ legacy, không thay mẫu số. Tỷ lệ bên dưới đếm dòng, không ước lượng thời gian.

Ưu tiên admin trước. Thứ tự bảng là thứ tự triển khai; gói UI và QA có thể chạy song song trong file riêng. Email giữ trạng thái hoãn. Runtime mở cho mọi user, không dùng feature/package để thu hẹp runtime.

| Gói | Phạm vi | Admin còn/tổng | User còn/tổng | Nghiệm thu/tổng |
|---|---|---:|---:|---:|
| 02 | Tài khoản, gói và hạn mức | 42/51 | 0/0 | 9/51 |
| 04 | Runtime, web stack và dịch vụ | 74/74 | 35/36 | 1/110 |
| 06 | Bảo mật và SSL/TLS | 52/52 | 29/29 | 0/81 |
| 05 | Domain, DNS, mạng và cluster | 49/50 | 25/25 | 1/75 |
| 08 | Database | 35/35 | 22/25 | 3/60 |
| 07 | Backup, file và di chuyển | 42/42 | 58/62 | 4/104 |
| 03 | Reseller và phân cấp quyền | 20/20 | 0/0 | 0/20 |
| 11 | API, plugin và store | 21/21 | 0/0 | 0/21 |
| 10 | Giám sát và vận hành | 13/13 | 12/12 | 0/25 |
| 12 | Cấu hình máy chủ và hỗ trợ | 46/46 | 0/0 | 0/46 |
| 01 | Giao diện, đăng nhập và tùy chọn | 27/28 | 42/42 | 1/70 |
| 09 | Email | 22/22 | 64/64 | 0/86 |

## Quy tắc hoàn thành một gói

- Làm theo lát cắt backend → API → UI → kiểm thử native/public → cập nhật từng ID. Chỉ tích `[x]` khi tất cả các dòng trong gói đã accepted; partial giữ nguyên.
- Mỗi task có danh sách file sở hữu và contract cố định. Không cho Codex/subagent/AGY sửa chồng file. Codex tích hợp, review và triển khai.
- Có kiểm quyền, input lỗi, retry/job, trạng thái unavailable, cleanup fixture và biên bản. Dùng thư viện/dịch vụ mã nguồn mở phù hợp nhưng adapter native, phạm vi quyền và trách nhiệm vận hành phải rõ.
- Task UI chỉ được xác nhận UI; unit test không thay native/public acceptance. Không gọi menu hoặc mock test là đã hoàn thành cả gói.

## Phạm vi và checklist từng gói

### 02 — Tài khoản, gói và hạn mức

- [ ] Hoàn tất gói (9/51 dòng accepted).
- Mục tiêu: Chốt account/package CRUD, quota/recovery, bulk và Feature Manager; runtime luôn mở.
- Nhóm gốc: Account Functions, Account Information, Multi Account Functions, Packages.
- IDs đầy đủ: `reference/work-packages.json`, gói `02`.

### 04 — Runtime, web stack và dịch vụ

- [ ] Hoàn tất gói (1/110 dòng accepted).
- Mục tiêu: Quản lý native runtime/version/process, web server, service config/restart và cron; ưu tiên hoàn thiện luồng có backend trước.
- Nhóm gốc: Software, Service Configuration, Restart Services, SOFTWARE, ADVANCED.
- IDs đầy đủ: `reference/work-packages.json`, gói `04`.

### 06 — Bảo mật và SSL/TLS

- [ ] Hoàn tất gói (0/81 dòng accepted).
- Mục tiêu: Tách SSL website khỏi CSR; triển khai cấp/cài/gia hạn, quyền, sessions, SSH/SFTP và WAF theo từng lát cắt kiểm được.
- Nhóm gốc: Security Center, SSL/TLS, SECURITY.
- IDs đầy đủ: `reference/work-packages.json`, gói `06`.

### 05 — Domain, DNS, mạng và cluster

- [ ] Hoàn tất gói (1/75 dòng accepted).
- Mục tiêu: Domain lifecycle, đầy đủ DNS record/TTL/template, IP mapping rồi mới cluster; mutation có readback và recovery.
- Nhóm gốc: DNS Functions, Networking Setup, IP Functions, Clusters, DOMAINS.
- IDs đầy đủ: `reference/work-packages.json`, gói `05`.

### 08 — Database

- [ ] Hoàn tất gói (3/60 dòng accepted).
- Mục tiêu: MariaDB/PostgreSQL admin hoàn chỉnh trước; grants/remote/import-export/repair, sau đó MongoDB và SQL Server với adapter native riêng.
- Nhóm gốc: Database Services, SQL Services (legacy), DATABASES.
- IDs đầy đủ: `reference/work-packages.json`, gói `08`.

### 07 — Backup, file và di chuyển

- [ ] Hoàn tất gói (4/104 dòng accepted).
- Mục tiêu: Mở rộng backup theo lượt thành restore có kiểm chứng, lịch/retention/off-site và full-account; migration có dry-run và báo cáo xung đột.
- Nhóm gốc: Backup, Transfers, FILES.
- IDs đầy đủ: `reference/work-packages.json`, gói `07`.

### 03 — Reseller và phân cấp quyền

- [ ] Hoàn tất gói (0/20 dòng accepted).
- Mục tiêu: Schema ownership, scoped keys, ACL và ngân sách tài nguyên; kiểm chống vượt tenant trước khi mở mutation.
- Nhóm gốc: Resellers.
- IDs đầy đủ: `reference/work-packages.json`, gói `03`.

### 11 — API, plugin và store

- [ ] Hoàn tất gói (0/21 dòng accepted).
- Mục tiêu: Hoàn chỉnh OpenAPI/SDK, webhook, plugin permissions/lifecycle; store/license/billing sau, không chạy mã ngoài bằng quyền root trực tiếp.
- Nhóm gốc: Development, Market, Plugins.
- IDs đầy đủ: `reference/work-packages.json`, gói `11`.

### 10 — Giám sát và vận hành

- [ ] Hoàn tất gói (0/25 dòng accepted).
- Mục tiêu: Metrics/logs/jobs/service health thật, retention/cảnh báo và thao tác vận hành có phạm vi, không lấy số 0 thay unavailable.
- Nhóm gốc: Server Status, System Health, System Reboot, METRICS.
- IDs đầy đủ: `reference/work-packages.json`, gói `10`.

### 12 — Cấu hình máy chủ và hỗ trợ

- [ ] Hoàn tất gói (0/46 dòng accepted).
- Mục tiêu: Cấu hình hệ thống, thông báo, support và update/recovery; thay đổi root/network có preflight và rollback phù hợp.
- Nhóm gốc: Server Configuration, Server Contacts, Support.
- IDs đầy đủ: `reference/work-packages.json`, gói `12`.

### 01 — Giao diện, đăng nhập và tùy chọn

- [ ] Hoàn tất gói (1/70 dòng accepted).
- Mục tiêu: Jupiter/Meridian và admin WHM: đối chiếu màn hình, text, UX, responsive, locale; quyền vẫn kiểm trên backend.
- Nhóm gốc: Themes, Locales, The WHM Interface, cPanel, LOGIN, MERIDIAN, PREFERENCES.
- IDs đầy đủ: `reference/work-packages.json`, gói `01`.

### 09 — Email

- [ ] Hoàn tất gói (0/86 dòng accepted).
- Mục tiêu: Mailbox/routing/filters/spam/queue/deliverability/webmail; đang hoãn theo yêu cầu, giữ nguyên toàn bộ phạm vi.
- Nhóm gốc: Email, EMAIL.
- IDs đầy đủ: `reference/work-packages.json`, gói `09`.

