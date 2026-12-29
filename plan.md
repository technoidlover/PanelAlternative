# Kế hoạch Hosting Platform Native

15/12/2026: checklist được chia thành **12 gói công việc lớn**, ánh xạ đủ **749 ID** không trùng/bỏ sót. Xem [bảng gói và thứ tự triển khai](docs/checklist-work-packages.md), [dữ liệu từng ID](docs/reference/work-packages.json), [phân công Codex/AGY](docs/agent-work-board.md). Giữ ưu tiên admin, runtime mở cho mọi user và email đang hoãn. Bảng chia gói không thay đổi trạng thái nghiệm thu gốc.

Admin đợt03: schema4/account disk override hữu hạn, CREATE có password panel tùy chọn atomic, trang Password/Contact riêng đã deploy và kiểm native/public. Backup DB/rollback chỉ khi không còn override; sau khi dùng quota tùy chỉnh ưu tiên roll-forward. Nghiệm thu riêng CREATE; Unlimited/OS password/domain/locale còn mở. [Báo cáo](docs/admin-batch-03-verification.md).

Admin đợt02: đã triển khai công cụ riêng Account Functions/Packages, kiểm native quota503→200 tự phục hồi và public workflows; nghiệm thu bốn thao tác riêng. [Báo cáo](docs/admin-batch-02-verification.md). Full package fields/Feature Manager, reseller locks, Keep DNS/bulk còn mở.

Ưu tiên mới: **hoàn thiện admin trước**. Đã triển khai đợt 01 token manager/diagnostics/jobs/CSV; nghiệm thu và giới hạn tại [báo cáo](docs/admin-batch-01-verification.md), tỷ lệ còn lại tự sinh tại [tiến độ admin](docs/admin-progress.md). Không dùng số test/menu làm tỷ lệ hoàn tất. Các runtime vẫn mở cho mọi hosting; user scope tiếp tục nằm trong kế hoạch nhưng xếp sau admin.

07/12: CREATE_DIRECTORY đã deploy/kiểm native bốn vùng và public hai theme, giữ mode theo vùng và nghiệm thu riêng. [Báo cáo](docs/directory-create-verification.md).

07/12: CREATE_FILE đã deploy/kiểm native bốn vùng và public hai theme, nghiệm thu đúng thao tác con. [Báo cáo](docs/file-create-verification.md). Không đóng toàn File Manager.

07/12: SHOW_HIDDEN đã deploy/kiểm public hai theme, native SHA unchanged và nghiệm thu thao tác riêng. [Báo cáo](docs/file-hidden-verification.md). Không đóng toàn Settings/File Manager.

07/12: Domain Lookup dùng miekg/dns v1.1.74 BSD3 đã deploy, kiểm native/public và nghiệm thu thao tác con; [báo cáo](docs/dns-lookup-verification.md). Chưa có Trace Route/authoritative Zone Editor/DNSSEC.

Mốc 07/12: CodeMirror 6 MIT đã deploy và kiểm chứng editor native/public; [bằng chứng](docs/file-code-editor-verification.md). [Kế hoạch tận dụng nguồn mở](docs/opensource-integrations.md) cho SSL/DNS/cron/backup; các ứng viên chưa được cài chỉ từ khảo sát.

Mốc 07/12 bổ sung: chọn nhiều nguồn cùng thư mục và nén chung ZIP đã deploy/kiểm chứng; [báo cáo](docs/file-multi-zip-verification.md). Nhiều nguồn khác thư mục và các format/quy trình khác vẫn mở.

ZIP 07/12: triển khai một nguồn mỗi lần, preview readonly/CRC, giải nén fresh directory, quyền UID/budget và stage publication; [báo cáo](docs/file-zip-verification.md). COMPRESS/EXTRACT còn partial cho nhiều nguồn khác thư mục/TAR/GZip/BZip2/merge/cross-area và UI đầy đủ.

Permissions 07/12: nghiệm thu rwx đơn mục, dialog/cột mode, UID tenant và 0000 restore. [Báo cáo](docs/file-permissions-verification.md). Version file v2 thêm mode; phiên có listing cũ cần tải lại nếu nhận 409. Các mục archive/trash/search/batch/ACL và UI toàn phần còn mở.

07/12: đã triển khai toolbar/selection/cây/dialog cho File Manager, kiểm bàn phím và hai theme public; preflight move/rename directory giữ đường dẫn con trong giới hạn API. [Bằng chứng](docs/file-workspace-verification.md). Chưa đóng release parity; tiếp tục layout độc lập/cột quyền, multi-select, archive/trash/search và recovery.

Mốc File Manager 06/12/2026: đã triển khai rename/copy/move trong cùng vùng dưới UID tenant, kiểm public hai theme và native. [Báo cáo](docs/file-transfers-verification.md); release parity của ba dòng vẫn mở do toolbar/cây/dialog chưa khớp mẫu. Ưu tiên tiếp theo là hoàn thiện giao diện và hardening đã ghi trong backlog, không suy ra toàn File Manager hoàn thành.

Cập nhật WHM/database 06/12/2026: triển khai shell admin riêng, grouped tools/search/Favorites/server statistics và user database self-service MariaDB/PostgreSQL. Nghiệm thu thao tác con trong checklist bằng [báo cáo](docs/whm-database-verification.md); không coi catalog hoặc theme là toàn bộ cPanel parity.

Chuẩn nghiệm thu bắt buộc cập nhật 06/12/2026: **UI giống cPanel/WHM mẫu và chức năng đầy đủ**, đối chiếu từng trang/thao tác bằng [checklist hiện hành](docs/checklist-cpanel-whm.md). WHM admin có shell riêng; user có Meridian/Jupiter. Chỉ đóng mục khi backend, UI/UX, native E2E, quyền và hạn mức cùng đạt; runtime mở cho mọi user, không giới hạn loại theo gói.

Cập nhật runtime self-service 06/12/2026: runtime mở cho mọi user, không giới hạn theo gói; API/user UI có danh mục, chọn runtime và theo dõi job. Login admin/user đã thu gọn. Đã triển khai schema 3 và kiểm chứng HTTP static/PHP/Node/Java/.NET trên fixture riêng; [báo cáo](docs/tenant-runtime-verification.md). Mỗi hosting hiện có một runtime hoạt động, nhiều ứng dụng/runtime đồng thời còn cần triển khai.

Khảo sát đầy đủ 06/12/2026: [cPanel/WHM — khảo sát, plan và checklist chi tiết](docs/khao-sat-cpanel-whm.md) là baseline mới để theo dõi parity: 707 thao tác, đối chiếu source native và thử máy mẫu. Các ghi nhận UI/theme bên dưới là lịch sử triển khai, chưa chứng minh đạt giao diện WHM/Meridian/Jupiter. Tài liệu mới nêu rõ giới hạn và phần chưa thử; chưa có thay đổi UI hay backend được triển khai trong đợt khảo sát này.

Cập nhật Modify Account06/12/2026: đã triển khai sửa email liên hệ admin bằng scope hosting.modify, CAS theo email, transaction/audit/idempotency và UI hai theme có phục hồi khi lỗi/xung đột. PostgreSQL163 nhóm/frontend169 PASS, public HTTPS dùng fixture riêng đã kiểm chứng; tài khoản test hiện có giữ nguyên. Xem [kiểm chứng](docs/account-contact-verification.md). Đổi username, tên miền chính và phần Modify an Account còn lại cần luồng di chuyển tài nguyên riêng.

Cập nhật UI/UX06/12/2026: đã triển khai Meridian dashboard/Jupiter catalog riêng, menu admin theo nhóm WHM, nội dung và thao tác nhất quán, mật khẩu/bảo mật có chi tiết phiên thu gọn. Tìm kiếm/lọc/phân trang tài khoản thực hiện trên backend với tenant boundary và snapshot nhất quán; UI25 dòng/trang và bỏ dữ liệu cũ khi lỗi. Linux152 nhóm/frontend156 PASS. Xem [kiểm chứng](docs/cpanel-ux-verification.md); account editing, feature lists, user DB self-service và các phần parity khác vẫn cần triển khai.

Cập nhật đăng nhập admin06/12/2026: đã triển khai danh tính admin username/password cho2087, tự đổi trên Meridian/Jupiter và operator CLI tạo/reset/tắt. Phiên/link phát sinh từ admin bị thu hồi khi đổi/reset/tắt; API key và mật khẩu user độc lập được giữ. Schema2 nâng cấp từ baseline1, PostgreSQL148 nhóm/frontend135 PASS; đăng nhập public thật đã xác minh. MFA, recovery, delegated admin và phần parity còn thiếu vẫn nằm trong backlog. Xem [vận hành](docs/admin-password-auth.md) và [kiểm chứng](docs/admin-password-verification.md).

Cập nhật06/12/2026: chuẩn UI/chức năng chuyển theo cPanel/WHM138.0.36 trên server mẫu do chủ dự án cung cấp. Đã triển khai Meridian/Jupiter và focused account tools, WHM shortcut có account context, Server Status với scope server.read;135 nhóm control/130 frontend và kiểm chứng public đạt. [Kế hoạch parity](docs/cpanel-parity-plan.md) bổ sung phân kỳ toàn bộ chức năng còn thiếu, [ma trận](docs/cpanel-feature-matrix.md) đánh dấu theo từng flag. Không coi thay theme là hoàn thành cPanel/WHM parity.

Cập nhật public05/12/2026: mở HTTPS hostingmail.minhtech.com.vn:2087/2083 với chứng chỉ Let's Encrypt, Go TLS trực tiếp giữ IP thật và đường localhost cho operator. Đã kiểm tra đăng nhập admin-test/usertest từ máy ngoài VPS, cookie/CSRF và public login link. Secret giữ file riêng ngoài source. Xem `docs/public-panel-verification.md`.

Cập nhật bootstrap05/12/2026: đã triển khai operator rotation với ID mới, thu hồi khóa/phiên/link nguồn cũ, replay an toàn và root-only journal khôi phục khi DB/env lệch do gián đoạn. PostgreSQL130 nhóm và native CLI/TLS recovery/live rotation đạt; không đổi baseline migration1. Xem `docs/bootstrap-rotation-verification.md`; email tiếp tục tạm gác.

Cập nhật migration05/12/2026: bổ sung ledger version/checksum, baseline legacy adoption, transaction/advisory lock và CLI --schema-status; panel kiểm tra schema trước bootstrap/worker/listener. Kiểm tra153 cột bắt buộc, từ chối ledger sai hoặc binary cũ hơn schema. Xem `docs/migrations-verification.md`. Bootstrap rotation đã được bổ sung ở mốc tiếp theo; audit drift đầy đủ và restore/upgrade rehearsal còn trong backlog; email tiếp tục tạm gác.

Cập nhật đăng nhập05/12/2026: đã triển khai mật khẩu panel user2083 theo username hosting, admin đặt/reset/tắt qua scope hosting.panel_passwords, user tự đổi và thu hồi phiên/link cũ. Argon2id có giới hạn đồng thời, lockout bền vững và session gắn revision; HTTPS native7 nhóm/control105/frontend112 PASS. Chưa có mật khẩu quản trị2087, MFA hoặc recovery tự phục vụ. Xem `docs/panel-password-verification.md`; email tiếp tục tạm gác.

Cập nhật backup05/12/2026: đã triển khai backup database cục bộ và khôi phục vào DB clone mới cùng hosting/engine. Phạm vi PostgreSQL public tables/sequences và MariaDB InnoDB tables; API scope riêng, job, checksum, root-only archives và durable restore/deletion fence. Native10 nhóm/control99/node159/frontend109 PASS; xem `docs/database-backups-verification.md`. Backup schema nâng cao, off-node/retention/scheduler/restore đè và DB accounting/quota vẫn chưa có; email tiếp tục tạm gác.

Cập nhật: 05/12/2026. Trạng thái: kế hoạch kiến trúc và triển khai, chưa phải danh sách chức năng đã hoàn thành.

Cập nhật 05/12/2026: tạm gác email theo yêu cầu. Đã bổ sung PostgreSQL database users/mật khẩu SCRAM, API scope riêng, revision/idempotency, suspend và thu hồi session, xóa user giữ dữ liệu, xóa hosting dọn credential và generation fence. Admin UI quản lý, user xem kết nối; PostgreSQL vẫn Unix-only. MariaDB password users, backup/restore, grants/quota DB và các engine mở rộng còn trong backlog. Kiểm chứng tại `docs/database-users-verification.md`.

Cập nhật tiếp 05/12/2026: MariaDB password users đã triển khai chung API/UI, giữ peer UID hiện có, chỉ Unix socket. Có table read/write/DDL, rotation/suspend ngắt phiên, xóa user giữ dữ liệu và cleanup mixed-engine hosting. Chưa cấp view/routine/trigger/event cho credential mới, custom grants, backup/restore hoặc accounting/quota DB. Native8 nhóm, control96/node145/frontend102 PASS; xem `docs/mariadb-users-verification.md`. Email vẫn tạm gác.

Trạng thái mạng04/12/2026: UFW đã được tắt và để inactive theo yêu cầu user. Test ngoài vào22/80/25443 thành công;25 timeout từ máy test, đồng thời máy đó không kết nối được TCP25 tới hai MX Google nhưng VPS kết nối được. Cần nguồn Internet khác để xác nhận inbound25. Panel2087/2083 và SMTP staging2525 vẫn bindloopback; public25 vẫn reject-all. Xem docs/ufw-open-network-verification.md.

Đã triển khai các mốc `static-hosting-foundation`, `browser-panel-foundation`, `native-php-node-foundation`, `native-database-foundation`, `native-filemanager-foundation`, `native-quota-foundation`, `native-managed-runtime-foundation`, `native-domain-foundation` và `native-sftp-foundation` trên server phát triển. Tiến độ xem `docs/backlog.md`, hướng dẫn chạy xem `README.md`, kiểm chứng xem các báo cáo trong docs, gồm `docs/domains-verification.md`. Domain hiện là HTTP alias dùng chung website, chưa có DNS/ACME/website riêng. Phạm vi bên dưới vẫn là kế hoạch đầy đủ; không đồng nghĩa đã triển khai tất cả hoặc toàn bộ phiên bản .NET6+.

## 1. Mục tiêu

Cập nhật cuối DATA04/12/2026: đã triển khai Go policy cho SMTP staging, kiểm tra lại toàn bộ recipient tại END-OF-MESSAGE, chặn fail closed khi quyền bị thu hồi trong DATA hoặc mất state/database/service. Queue có lifetime/backoff/free-space cấu hình và thử deferred → IMAP bằng đúng queue ID của fixture. Control89/mailroute10 nhóm test/seed, EOD6 nhóm và protocol/queue recovery qua. Chưa có quota queue theo tenant hoặc expiration/bounce drill đầy đủ; public25 vẫn reject-all. Xem docs/smtp-eod-verification.md.

Cập nhật SMTP04/12/2026: đã triển khai nhận thư staging127.0.0.1:2525 với Postfix socketmap Go, eligibility từ PostgreSQL và LMTP riêng theo hosting. Control88/node114/mailroute5 nhóm test/seed qua; SMTP6 nhóm, cách ly hai hosting và lỗi query DB được kiểm thử thật. Cổng25 công khai vẫn reject-all, không AUTH/submission/gửi ra ngoài. Queue nằm ngoài quota UID; chống spam, queue policy và cuối DATA chưa hoàn thiện. Xem docs/smtp-routing-verification.md.

Cập nhật04/12/2026: giao diện đã chuyển theo bố cục Jupiter. Mốc mailbox-foundation bổ sung mailbox Dovecot riêng, API/UI tạo/reset/xóa, IMAPS loopback qua operator tunnel, LMTP root-only, Argon2id, generation fence và timer hạn proof độc lập worker. Maildir cùng quota UID; chưa có quota/meter riêng từng hộp thư. Native E2E6 nhóm, control87/node114/frontend91 test qua. Chưa có email công khai, submission/webmail; Postfix vẫn reject-all. Kiểm chứng ở docs/mailboxes-verification.md, docs/jupiter-ui.md và docs/mail-domain-verification.md. Kiểm tra TCP25 ngoài VPS trước mốc này vẫn timeout; không đồng nhất với SMTP nội bộ.

Tiến độ bổ sung03/12/2026: native-sftp-foundation đã có SSH-key SFTP qua tunnel, cgroup/chroot, truyền tệp lớn và panel xóa phục hồi bằng metadata version. versioned-plans-foundation bổ sung API/UI gói bất biến, pin phiên bản theo hosting và quota/worker theo snapshot. Postfix SMTP transport staged có Let's Encrypt/renewal drill trên hostingmail.minhtech.com.vn, vẫn reject mọi recipient và chưa có mailbox. Kiểm tra25 nội bộ đạt; đường vào từ máy ngoài mới nhất timeout, không thấy SYN đến VPS. Chi tiết docs/plans-verification.md và docs/mail-transport-verification.md. Theo yêu cầu mới, giao diện tiếp theo chuyển theo bố cục Jupiter của cPanel.

Xây dựng hosting panel native trên Linux, tham khảo khả năng quản trị dịch vụ và runtime của aaPanel, kết hợp mô hình tài khoản, gói hosting và API thương mại của cPanel.

- Admin truy cập HTTPS port **2087**.
- Người dùng hosting truy cập HTTPS port **2083**.
- Chạy dịch vụ trực tiếp trên Linux; không dùng Docker làm nền tảng triển khai.
- Hỗ trợ hosting nhiều khách hàng, email, nhiều runtime và nhiều hệ quản trị database.
- Có giới hạn tài nguyên theo hosting, hướng tới trải nghiệm tương tự CloudLinux nhưng không mặc định tuyên bố tương đương LVE/CageFS.
- Có plugin, store thương mại và API/gateway cho developer, storefront và registry bên thứ ba.
- Ưu tiên tốc độ, cách ly khách hàng, khả năng khôi phục và tính đúng đắn của provisioning.

## 2. Các quyết định đã thống nhất

| Thành phần | Lựa chọn |
| --- | --- |
| Backend, worker, agent, gateway | Go |
| Frontend | React + TypeScript; Node.js cho công cụ phát triển/build |
| Database nội bộ panel | PostgreSQL, tách khỏi database khách hàng |
| Queue ban đầu | PostgreSQL với cơ chế claim/lease và retry |
| Web server ban đầu | Nginx |
| Linux mục tiêu ban đầu | Ubuntu Server 24.04 LTS, cần xác nhận ma trận phiên bản dịch vụ |
| Quản lý tiến trình | systemd |
| Giới hạn tài nguyên | cgroups v2, filesystem quota và chính sách từng dịch vụ |
| Runtime khách hàng | Static, PHP, Node.js, Java, .NET 6+, Go/Rust binary |
| Database khách hàng | MariaDB, PostgreSQL, MongoDB, SQL Server |
| Kiến trúc backend | Ứng dụng Go chia module; agent tách riêng |
| Mở rộng | Plugin ngoài tiến trình, API có phân quyền, registry và marketplace |

Go là lựa chọn backend duy nhất từ các phương án Go/PHP/Rust ban đầu. PHP và Rust không phải backend bắt buộc của panel; PHP vẫn là runtime hosting, plugin bên ngoài có thể dùng ngôn ngữ khác.

Frontend ưu tiên build thành file tĩnh để Nginx phục vụ; chỉ bổ sung Node.js server cho panel nếu có nhu cầu cụ thể. Không cài toàn bộ runtime/database mặc định trên mọi node.

## 3. Môi trường dự án và server phát triển

- Thư mục dự án: `D:\HostingPlatformNative`.
- Server Linux do chủ dự án cung cấp: `150.95.105.71`.
- Kết nối: `ssh root@150.95.105.71`.
- Chủ dự án xác nhận đã cài SSH key. Không lưu private key, mật khẩu hoặc token trong repository.
- Server được cung cấp làm môi trường phát triển và kiểm thử native Linux.
- Lúc lập kế hoạch chưa khảo sát server. Trong đợt triển khai đầu đã kết nối SSH thành công; inventory và trạng thái triển khai được ghi riêng tại `docs/server-inventory.md` và `docs/verification.md`.

Trước khi cài đặt, khảo sát OS/kernel/systemd, CPU/RAM/disk/filesystem, cgroups, quota, dịch vụ và port hiện có, firewall, DNS, khả năng SMTP và dữ liệu cần giữ. Chốt topology thử nghiệm theo kết quả khảo sát; không mặc định server trống hoặc được phép xóa dữ liệu.

Root dùng cho bootstrap và thao tác hệ thống cần thiết. API panel chạy không có quyền root; tách agent/helper đặc quyền và tài khoản dịch vụ. Không thay đổi SSH/firewall làm mất đường quản trị. Các bài kiểm thử phá hủy và gây cạn tài nguyên phải có phạm vi riêng, không chạy tùy tiện trên máy dùng chung.

## 4. Kiến trúc tổng thể

```text
Admin :2087       User :2083       Billing / ứng dụng bên thứ ba
     |                 |                       |
     +-----------------+-----------------------+
                       |
                Go API / Gateway
          Auth, RBAC, tenant, policy, audit
                       |
             PostgreSQL + Job queue
                       |
                   Go Worker
                       |
                Node Agent (Go)
                       |
           Helper đặc quyền giới hạn thao tác
                       |
     Linux user / systemd / quota / web / DB / mail
```

- Khởi đầu có thể chạy control plane và workload trên một máy để phát triển.
- Thiết kế sẵn định danh node và giao thức agent để mở rộng nhiều máy.
- Có thể tách web node, database node và mail node khi cần.
- Giao tiếp control plane/agent được xác thực, mã hóa và có định danh node; không công khai API đặc quyền trực tiếp.
- Lưu lượng website đi qua web server, không đi qua gateway API quản lý.
- Panel database và dịch vụ quản trị có tài nguyên dự phòng, tránh bị workload khách hàng làm cạn.

## 5. Danh tính, quyền và mô hình dữ liệu

### 5.1. Thực thể chính

- `Customer`: người mua, email liên hệ.
- `HostingAccount`: username, gói, node, tài nguyên và trạng thái riêng.
- `Membership`: quyền của người dùng trên từng hosting.
- `Plan`, `PlanVersion`: tên thương mại, phiên bản hạn mức và quyền sử dụng tính năng.
- `Node`, `ServiceInstance`: máy chủ và dịch vụ triển khai.
- `Website`, `RuntimeApp`, `Database`, `DatabasePrincipal`, `Mailbox`, `DNSZone`, `Backup`.
- `Job`, `AuditEvent`, `UsageSample`, `Restriction`.
- `Publisher`, `PluginProduct`, `PluginVersion`, `Artifact`, `Installation`, `Entitlement`.
- `DeveloperApplication`, `APIKey`, `OAuthGrant`, `WebhookSubscription`.

Một email có thể mua nhiều hosting. Không đặt unique email trên bảng hosting. Username ban đầu duy nhất toàn hệ thống; ID ổn định là định danh chuẩn trong nghiệp vụ.

API nhận tên gói theo yêu cầu và quy đổi sang ID/phiên bản bất biến. Đổi tên gói không làm mất lịch sử. Cập nhật gói phải có chính sách rõ về việc áp dụng cho hosting hiện có; không âm thầm đổi hợp đồng.

### 5.2. Phân quyền

- Hai role giao diện ban đầu: admin và user hosting.
- Quyền chi tiết được tổ chức thành scope/permission; hỗ trợ membership theo hosting.
- Mọi API kiểm tra quyền và ownership ở backend, kể cả khi đã phân tách port.
- Dùng hostname và session riêng cho admin/user; cookie không được cách ly bằng số port.
- Admin MFA, quản lý session, thu hồi phiên và audit thao tác nhạy cảm.
- Developer/publisher là danh tính phục vụ hệ sinh thái, không mặc nhiên có quyền quản trị hosting.

## 6. Hosting native và cách ly tài nguyên

Mỗi hosting có UID/GID, thư mục riêng và systemd slice chứa các tiến trình của tài khoản. Runtime, cron, shell, SFTP và build job cần được đưa vào đúng phạm vi giới hạn. Dùng service/scope theo từng đường khởi chạy; kiểm thử ngăn tiến trình thoát phạm vi đó.

| Tài nguyên | Cơ chế dự kiến |
| --- | --- |
| CPU | cgroup CPU quota và weight |
| RAM/swap | Memory limit, swap policy, OOM policy |
| Process/thread | pids controller / TasksMax |
| I/O và IOPS | cgroup I/O controller theo thiết bị, kiểm thử filesystem thực tế |
| Dung lượng/inode | Filesystem quota; bổ sung accounting cho dữ liệu dịch vụ |
| Request đồng thời | Admission control ở web/runtime |
| PHP worker | Số worker, hàng đợi, timeout |
| Database | Connection, query policy, storage accounting theo engine |
| Email | Mailbox quota, tổng hosting, giới hạn gửi |
| Băng thông | Accounting, hạn mức theo kỳ và shaping khi triển khai |

### 6.1. Giới hạn của dịch vụ dùng chung

- CPU/RAM của truy vấn trong database chung không tự được tính vào cgroup của hosting gọi truy vấn.
- Nginx, mail và dịch vụ chung cần cơ chế accounting/chính sách riêng.
- Dữ liệu database/mail có thể không thuộc UID hosting; phải thiết kế quota và số liệu tổng tương ứng, tránh tính thiếu hoặc tính trùng.
- Không quảng bá hard quota thống nhất nếu engine chỉ hỗ trợ đo và áp dụng chính sách.
- Entry processes cần định nghĩa và thực thi riêng; không đồng nhất với số PID hoặc connection.

### 6.2. Filesystem và bảo mật workload

UID và quota chưa đủ để cách ly khách hàng. Cần sandbox systemd/mount namespace và chính sách quyền cho home, `/proc`, socket, symlink, thư mục tạm, mount và dịch vụ nội bộ. Native không loại trừ namespace hoặc sandbox Linux.

Kiểm thử đọc/ghi chéo, path traversal, symlink race, truy cập metadata/nội bộ, nâng quyền và thoát sandbox trước khi cung cấp shell hoặc chạy mã không tin cậy. Không mở quyền mạng tùy ý tới control plane và database quản trị.

## 7. Runtime hosting

Quyết định sản phẩm 06/12/2026: **mọi user hosting được dùng toàn bộ runtime hệ thống hỗ trợ**, không chia runtime theo gói và không bán quyền mở riêng PHP/Node.js/Java/.NET. Gói chỉ giới hạn tài nguyên và số lượng đối tượng khi có mô hình nhiều ứng dụng. Runtime/phiên bản chưa cài trên node phải hiện trạng thái chưa sẵn sàng, không được báo là bị giới hạn bởi gói. API key tích hợp vẫn theo scope được cấp; tài khoản hosting thông thường có quyền quản lý runtime của chính mình. Mốc hiện tại dùng một runtime hoạt động cho mỗi hosting; nhiều ứng dụng/runtime chạy đồng thời trong một hosting là phần mở rộng cần triển khai riêng.

| Runtime | Phương án |
| --- | --- |
| Static | Nginx phục vụ file |
| PHP | PHP-FPM, nhiều phiên bản; master/service riêng theo hosting/phiên bản để giới hạn đúng |
| Node.js | systemd service, reverse proxy, nhiều phiên bản |
| Java | JAR hoặc Tomcat theo adapter; mở cho mọi user khi node hỗ trợ |
| .NET 6+ | ASP.NET Core/Kestrel và Worker Service |
| Go/Rust binary | Binary native trong service được giới hạn |
| Python | Mở rộng sau qua runtime adapter |

Hợp đồng runtime adapter: cài đặt, kiểm tra tương thích, cấu hình, start/stop/restart, health check, log, nâng cấp và gỡ bỏ.

Hỗ trợ biến môi trường, secret, startup command có kiểm soát, deploy bằng artifact/Git và rollback bản deploy. Build bằng npm, Composer, Maven hoặc dotnet SDK chịu quota riêng hoặc quota tổng hosting.

### 7.1. .NET

- Mốc tương thích yêu cầu: .NET 6 trở lên; .NET đã đa nền tảng trước phiên bản 6.
- Nhiều runtime song song, framework-dependent và self-contained publish.
- SDK cài tùy chọn; có thể build ngoài server và upload artifact.
- Ứng dụng phụ thuộc Windows API không mặc nhiên chạy được trên Linux.
- .NET 6 hết hỗ trợ Microsoft ngày 12/11/2024: cung cấp chế độ legacy do admin bật; mặc định tạo mới dùng phiên bản còn được hỗ trợ tại thời điểm cài.
- Catalog phân biệt khả năng tương thích, trạng thái hỗ trợ bảo mật và tổ hợp OS/CPU/runtime đã kiểm thử.

## 8. Database khách hàng

Thiết kế `DatabaseService` với adapter MariaDB, PostgreSQL, MongoDB và SQL Server. Mỗi adapter công bố capability thực tế thay vì giả định mọi engine có hành vi giống nhau.

Chức năng: tạo/xóa database và principal, cấp quyền, đổi secret, suspend kết nối, xử lý session đang mở, import/export, backup/restore, đo dung lượng, kiểm tra sức khỏe và nâng cấp có kiểm soát.

| Engine | Điểm cần thiết kế riêng |
| --- | --- |
| MariaDB | Database/user/grant, connection và query policy |
| PostgreSQL | Database/schema/role/ownership và active sessions |
| MongoDB | Database/user/role, topology, storage và backup nhất quán |
| SQL Server | Database/login/user, edition/license, OS/version và tài nguyên |

Hai chế độ:

1. **Shared instance:** tiết kiệm tài nguyên, giới hạn theo capability và công bố phạm vi cách ly.
2. **Dedicated native instance:** dịch vụ riêng trên node tương thích khi engine hỗ trợ; áp dụng giới hạn ở mức tiến trình/instance. Không giả định mọi engine có cùng cách chạy nhiều instance.

SQL Server hỗ trợ native Linux nhưng phải xác nhận OS/version/edition/license và phương án topology trước khi cài. Không dùng edition chỉ dành cho phát triển để bán production hosting.

MongoDB có điều kiện SSPL liên quan cung cấp dịch vụ. Trước khi bán phải xác định điều kiện cấp phép theo mô hình cung cấp thực tế; không mặc định miễn phí thương mại cho mọi trường hợp.

Database panel có credential, quyền và backup riêng; hosting/plugin không truy cập trực tiếp schema nội bộ panel.

## 9. Email

Stack dự kiến: Postfix, Dovecot, Rspamd, Roundcube; ClamAV tùy tài nguyên và gói.

Phạm vi:

- Domain mail, mailbox, alias, forwarder và autoresponder.
- SMTP, submission, IMAP, webmail, TLS và quản lý credential.
- MX, SPF, DKIM, DMARC; kiểm tra PTR/rDNS và khả năng SMTP.
- Quota mailbox và tổng hosting; giới hạn gửi theo account/domain/thời gian.
- Chống spam, phát hiện lạm dụng, queue, bounce, log và cảnh báo.
- Backup/restore mailbox và cấu hình liên quan.
- Chính sách khi full quota, downgrade, suspend, xóa account hoặc IP bị hạn chế.
- Tùy chọn SMTP relay ngoài.

Không cam kết inbox placement chỉ vì mail server hoạt động. Khảo sát SMTP và thử nghiệm mail từ giai đoạn đầu, dù triển khai đầy đủ sau hosting cơ bản.

## 10. Danh mục chức năng panel

| Nhóm | Chức năng |
| --- | --- |
| Hosting | Provisioning, đổi gói, suspend/unsuspend, xóa, trạng thái |
| Website | Domain/subdomain/alias, document root, redirect, reverse proxy |
| TLS | ACME, gia hạn tự động, chứng chỉ riêng |
| File | Upload/download, editor, archive, permission, file manager |
| Truy cập | SFTP trước; shell hạn chế theo gói và chính sách |
| Database | Bốn engine, tài khoản/quyền, backup/restore, import/export |
| Email | Mailbox, webmail, quota, DNS mail, chống spam |
| DNS | Zone, record, template và provider adapter; chốt dịch vụ DNS nội bộ ở thiết kế chi tiết |
| Tự động hóa | Cron, deploy, Git integration |
| Backup | Lịch, retention, lưu ngoài node, restore từng tài nguyên |
| Giám sát | Sử dụng tài nguyên, lịch sử, service health, cảnh báo |
| Bảo mật | MFA, session, API key, audit, firewall, chống brute force |
| Mở rộng | Plugin, store, license, developer API |
| Vận hành | Installer, upgrade, rollback, reconciliation, recovery |

Migration từ cPanel/aaPanel, reseller và các tính năng marketplace nâng cao triển khai sau lõi ổn định.

## 11. Quy tắc nghiệp vụ hosting

### 11.1. Trạng thái

Tách lifecycle `provisioning / ready / deleting / deleted / failed` khỏi danh sách restriction: `admin_suspended`, `billing_suspended`, `plan_over_limit`, `abuse_blocked`.

Một hosting có thể đồng thời có nhiều restriction. Tự khắc phục vượt gói không được gỡ khóa admin, billing hoặc abuse. Trạng thái tổng và trạng thái từng dịch vụ phải tra cứu được.

### 11.2. Đăng ký

Nhận username, email liên hệ và tên gói; liên kết customer và tạo hosting riêng. Provisioning bất đồng bộ, idempotent, có kiểm tra sức khỏe trước khi báo thành công. Thao tác đồng thời phải reserve quota để tránh vượt hạn mức do race.

### 11.3. Nâng/hạ gói

1. Khóa thay đổi đồng thời, lấy số liệu và quy đổi tên gói sang phiên bản.
2. Kiểm tra hạn mức, ghi kế hoạch chuyển đổi và áp dụng gói.
3. Nếu hạ gói vượt hạn mức: thêm restriction, dừng/chặn website và truy cập database từ ứng dụng.
4. Panel vẫn cho xem, sửa, xóa để giảm tài nguyên; chặn thao tác làm vượt quota.
5. Kiểm tra lại sau thao tác và định kỳ; tự mở khi đủ hạn mức và không còn restriction chặn khác.

Không dừng database server chung để khóa một hosting. Thu hồi/chặn kết nối của tenant và xử lý session đang mở. Cung cấp kênh bảo trì database giới hạn để sửa/xóa trong khi ứng dụng bị chặn; phải ngăn truy cập vòng qua kênh này.

Khi disk quota đầy, chỉnh sửa có thể cần file tạm; thiết kế vùng dự phòng nhỏ và luồng xóa an toàn. Chính sách mail khi downgrade riêng: giữ dữ liệu, xác định rõ chặn tạo/gửi/nhận; không âm thầm làm mất thư.

### 11.4. Suspend/unsuspend và xóa

- Suspend có lý do, actor, thời gian và chính sách theo dịch vụ. Unsuspend chỉ gỡ restriction mà caller có quyền gỡ.
- Xóa thu hồi session/token, dừng process, xóa runtime, cron, website, database, mailbox, DNS và secret theo ownership.
- Xử lý mail queue và backup retention theo chính sách công khai.
- Job xóa chạy lại an toàn; ghi rõ tài nguyên đã xóa và phần còn lỗi.

## 12. API bán hosting

| Nghiệp vụ | Endpoint đề xuất |
| --- | --- |
| Danh sách gói | `GET /api/v1/plans` |
| Tạo hosting | `POST /api/v1/hosting-accounts` |
| Danh sách hosting | `GET /api/v1/hosting-accounts` |
| Chi tiết/trạng thái | `GET /api/v1/hosting-accounts/{id}` |
| Đổi gói theo tên | `POST /api/v1/hosting-accounts/{id}/change-plan` |
| Suspend | `POST /api/v1/hosting-accounts/{id}/suspend` |
| Unsuspend | `POST /api/v1/hosting-accounts/{id}/unsuspend` |
| Xóa | `DELETE /api/v1/hosting-accounts/{id}` |
| Auto-login user | `POST /api/v1/hosting-accounts/{id}/login-links` |
| Auto-login admin | Endpoint và scope riêng, không suy ra từ quyền user |
| Job | `GET /api/v1/jobs/{id}` |

- API key lưu hash, chỉ hiển thị secret khi tạo; scope, phạm vi tenant, expiry, revoke và rotation.
- Allowlist IP/CIDR; chỉ tin forwarded IP từ proxy được cấu hình tin cậy.
- Rate limit, pagination/filter, mã lỗi chuẩn và OpenAPI.
- `Idempotency-Key` cho nghiệp vụ có thể bị gọi lặp; xử lý request trùng và payload khác nhau rõ ràng.
- Tác vụ dài trả `202 Accepted` với `job_id`; ghi nhận desired state và observed state.
- Webhook có chữ ký, timestamp, chống replay, retry và event ID để consumer deduplicate.
- Auto-login: token ngẫu nhiên, lưu hash, TTL ngắn, tiêu thụ một lần atomic; gắn đúng tenant, loại phiên và đích. Đổi token thành session rồi redirect URL sạch; không log token, không cho open redirect.

## 13. Gateway và developer platform

| Nhóm API | Đối tượng |
| --- | --- |
| Provisioning API | Billing và hệ thống bán hosting |
| Hosting API | User và ứng dụng được ủy quyền |
| Plugin Capability API | Plugin được cấp quyền |
| Marketplace API | Publisher, storefront, registry và đối tác |
| Internal Agent API | Control plane và node, không public trực tiếp |

Gateway quản lý xác thực, scope, tenant, IP policy, rate/quota, request ID, audit, version, payload, timeout và thống kê sử dụng. Giới hạn fan-out/call loop từ plugin và bảo vệ control plane trước lỗi dịch vụ bên ngoài.

Server-to-server tiếp tục dùng API key. Ứng dụng cần user ủy quyền dùng OAuth 2.0 Authorization Code + PKCE với consent và scope cụ thể. Plugin có identity/token ngắn hạn theo installation; không dùng API key toàn quyền của admin.

Developer portal có OpenAPI, SDK Go/TypeScript ban đầu, ví dụ plugin, tài liệu event/capability, sandbox, đăng ký ứng dụng, quản lý key, submit package và lịch sử duyệt. Public API không expose schema DB hoặc RPC nội bộ.

## 14. Plugin platform

### 14.1. Phân loại

- Plugin: chức năng quản lý, bảo mật, backup, DNS, billing, runtime/database adapter hoặc tích hợp SaaS.
- Application package: bộ cài CMS, ứng dụng Node/.NET và sản phẩm cho hosting.
- Remote integration: chạy ngoài hạ tầng panel, dùng API/webhook.
- Local plugin: tiến trình native riêng, tài khoản dịch vụ và quota riêng.
- Privileged extension: tác động hệ thống, duyệt và cấp quyền chặt hơn.

Plugin ngoài tiến trình, không nạp mã bên thứ ba trực tiếp vào tiến trình Go của panel. Runtime/database adapter có quyền hạ tầng cao nên thuộc nhóm được tin cậy và phê duyệt tương ứng.

### 14.2. Manifest và lifecycle

Manifest gồm ID/publisher, version, API compatibility, OS/CPU, quyền, dependency, entrypoint, UI extension, event subscription, migration và uninstall/data retention policy.

Lifecycle: verify → dependency/compatibility check → install → configure → health check → enable → upgrade/disable → uninstall. Có log, timeout, quota, crash recovery và rollback code. Migration dữ liệu cần chiến lược backup/compatibility riêng; không mặc định rollback binary sẽ hoàn tác dữ liệu.

Frontend mở rộng dùng vị trí định sẵn. Nội dung không tin cậy cách ly origin/iframe, CSP và SDK có kiểm tra message origin/schema; không cho JavaScript plugin truy cập tùy ý session admin.

Plugin không mặc định có root, credential tổng hoặc quyền đọc hosting khác. Thao tác đặc quyền đi qua capability API và helper với kiểm tra quyền. Cài trên node và cấp entitlement cho hosting là hai hoạt động riêng.

## 15. Store, registry và thương mại

### 15.1. Kiến trúc

```text
Store chính thức / Store đối tác / Store doanh nghiệp
                         |
                 Marketplace API
                         |
          Package registry + Entitlement service
                         |
               Installation manager
```

Developer có thể phát hành trên store chính thức, xây storefront riêng bằng API hoặc vận hành private registry. Admin chủ động thêm nguồn tin cậy. Không cho registry bên ngoài thay thế gói chính thức bằng cách trùng tên; dùng publisher namespace và ID ổn định.

Package có checksum, chữ ký, provenance, xác minh publisher, kiểm tra dependency và compatibility. Có release channel, thu hồi phiên bản, disable khẩn cấp, review quyền mới khi nâng cấp và chính sách khi registry/license server mất kết nối.

### 15.2. Mô hình bán

- Free, mua một lần, subscription và trial.
- Theo node hoặc hosting.
- Metered billing triển khai sau khi có accounting và đối soát đáng tin cậy.
- Entitlement có phạm vi, thời hạn, tính năng và quota; tách khỏi trạng thái cài package.
- Hết hạn license không tự xóa dữ liệu; hành vi giảm tính năng được công bố trước.
- Lõi marketplace gồm product/version/artifact, order/subscription/entitlement và installation/configuration.
- Nếu nền tảng thu tiền và trả publisher: có ledger giao dịch, webhook thanh toán idempotent, refund, revenue share, settlement và đối soát; chốt nhà cung cấp thanh toán và nghĩa vụ thương mại trước khi mở bán.

## 16. Vận hành, bảo mật và phục hồi

- API không chạy root; helper chỉ nhận thao tác định kiểu trong allowlist, không có endpoint arbitrary shell.
- Password hash phù hợp, MFA, session revoke, secret encryption với khóa tách biệt.
- File manager chống traversal, symlink escape và race; archive extraction kiểm soát đường dẫn và dung lượng.
- Cấu hình dịch vụ: tạo bản mới → syntax check → thay thế atomic → reload → health check; phục hồi khi lỗi.
- Job có lease/heartbeat, timeout, retry/backoff, deduplication và bước bù.
- Reconciliation đối chiếu desired/observed state, không ghi đè thay đổi ngoài panel mà chưa có chính sách ownership rõ ràng.
- Update có chữ ký, kiểm tra compatibility, backup metadata và rollback.
- Backup lưu ngoài node; thử restore định kỳ, bao gồm web, DB, mail, config và khóa cần thiết.
- Metrics/log có retention, che secret, giới hạn dung lượng và audit actor/tenant/request/job.
- Mục tiêu latency, provisioning time, RPO/RTO và sức chứa node được đặt sau benchmark; không công bố hiệu năng chưa đo.

## 17. Lộ trình và điều kiện bàn giao

| Giai đoạn | Kết quả | Điều kiện hoàn thành |
| --- | --- | --- |
| 0. Khảo sát và thử nghiệm | Inventory server, threat model, quota, sandbox, DB/mail/.NET feasibility | Có bằng chứng cách ly hai hosting và ma trận capability/compatibility ban đầu |
| 1. Lõi nền tảng | Auth/RBAC, tenant, plan version, jobs, agent, gateway, installer, audit | Provisioning retry an toàn; API và agent không lộ quyền tổng |
| 2. Hosting cơ bản | Static/PHP, MariaDB/PostgreSQL, domain, TLS, file, SFTP, backup, billing API | Tạo/xóa/backup/restore thực tế; không đọc chéo |
| 3. Chính sách tài nguyên | CPU/RAM/I/O/disk, downgrade, suspend, maintenance, auto-resume | Không gỡ nhầm restriction; workload và build/cron bị giới hạn |
| 4. Runtime và DB mở rộng | Node.js, Java, .NET, MongoDB, SQL Server | Ma trận phiên bản, licensing, restore và resource policy được xác nhận |
| 5. Email hoàn chỉnh | Mailbox, webmail, DNS mail, quota, chống spam, queue, backup | Kiểm thử gửi/nhận, quota/suspend và restore trên môi trường được kiểm soát |
| 6. Plugin nội bộ | SDK/capability API và plugin backup hoặc DNS thật | Lifecycle, crash isolation, permission và upgrade hoạt động |
| 7. Store chính thức | Catalog, registry, signing, entitlement, checkout/subscription | Cài/cập nhật/thu hồi và thanh toán retry không cấp trùng |
| 8. Developer ecosystem | Portal, SDK public, review, OAuth, store/private registry bên thứ ba | Developer ngoài team làm plugin mẫu theo tài liệu |
| 9. Beta vận hành | Load/security tests, restore drill, upgrade/rollback | Đạt acceptance checklist và các chỉ tiêu đã thống nhất |

Hợp đồng plugin, runtime, database và public API thiết kế từ giai đoạn đầu; marketplace thương mại xây sau khi plugin nội bộ được kiểm chứng. Mail và database mở rộng cần thử nghiệm sớm ở giai đoạn 0, không chờ đến lúc làm giao diện mới phát hiện trở ngại.

Ước lượng ban đầu 6–9 tháng cho beta hosting cốt lõi với nhóm 4–6 người có kinh nghiệm chỉ là mốc tham khảo. Store thương mại và hệ sinh thái bên thứ ba có milestone riêng; cập nhật dự toán sau giai đoạn 0 và chia nguồn lực thực tế.

## 18. Acceptance checklist trước khi mở bán

- [ ] Hosting A không đọc/ghi tài nguyên, secret hoặc session của B.
- [ ] A chạm quota không làm B ngừng phục vụ trong tải thử nghiệm được công bố.
- [ ] PHP/Node/Java/.NET, shell/SFTP, cron và build được gán đúng phạm vi giới hạn.
- [ ] Hành vi database shared/dedicated và quota từng engine có tài liệu, số đo và kiểm thử.
- [ ] Retry/concurrent API không tạo trùng tài khoản hoặc vượt quota do race.
- [ ] Downgrade khóa đúng, maintenance giảm tài nguyên được, auto-resume không gỡ khóa khác.
- [ ] Auto-login một lần, đúng tenant/role, không lộ token và không open redirect.
- [ ] Xóa hosting không xóa tài nguyên của tài khoản khác; phần lỗi có thể xử lý lại.
- [ ] Restore website/database/mail thành công trên môi trường sạch tương thích.
- [ ] Reboot, agent mất kết nối và job dở dang được phục hồi đúng.
- [ ] Upgrade panel/plugin thất bại không làm mất khả năng quản trị; migration có phương án phục hồi.
- [ ] Plugin không vượt capability, tenant hoặc quota; package bị sửa/thu hồi được phát hiện.
- [ ] Webhook/payment retry không cấp entitlement hoặc ghi nhận tiền trùng.
- [ ] API key/IP allowlist/OAuth scopes và đường gọi qua proxy được kiểm thử.
- [ ] Bộ chỉ tiêu hiệu năng, sức chứa, RPO/RTO đã đo và được chấp nhận.

## 19. Việc đầu tiên khi bắt đầu triển khai

1. Kết nối và khảo sát chỉ đọc server được cung cấp; xác nhận dữ liệu/dịch vụ cần bảo toàn.
2. Chốt OS, filesystem, phân vùng, domain thử nghiệm và khả năng gửi mail.
3. Tạo skeleton Go/TypeScript, mô hình dữ liệu và hợp đồng agent/job/API.
4. Xây hai hosting thử nghiệm với static/PHP/Node và thử .NET; kiểm tra CPU/RAM/disk/sandbox.
5. Thử PostgreSQL/MariaDB shared cùng luồng downgrade và database maintenance.
6. Thử tính khả thi MongoDB/SQL Server/email, ghi rõ điều kiện và giới hạn.
7. Dựa trên bằng chứng, chốt thiết kế chi tiết và chia backlog theo milestone.

## 20. Tài liệu tham khảo

- aaPanel: https://github.com/aaPanel/aaPanel
- Linux cgroups v2: https://docs.kernel.org/admin-guide/cgroup-v2.html
- systemd resource control: https://www.freedesktop.org/software/systemd/man/latest/systemd.resource-control.html
- CloudLinux limits: https://docs.cloudlinux.com/cloudlinuxos/limits/
- .NET support policy: https://dotnet.microsoft.com/en-us/platform/support/policy/dotnet-core
- SQL Server native Linux: https://learn.microsoft.com/en-us/sql/linux/install-upgrade/setup?view=sql-server-ver17
- MongoDB SSPL FAQ: https://www.mongodb.com/legal/licensing/server-side-public-license/faq

Ma trận hỗ trợ và điều kiện cấp phép cần được kiểm tra lại tại thời điểm triển khai hoặc phát hành.
