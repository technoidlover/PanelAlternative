# Hosting Platform Native

File Manager thống nhất Tệp/Thư mục qua hộp thoại tên và vị trí; đã hoàn thiện tạo thư mục native không ghi đè và bỏ biểu mẫu thư mục inline cũ. [Kiểm chứng](docs/directory-create-verification.md).

File Manager đã có Tệp > Tạo tệp mới: tên/thư mục, tạo rỗng không ghi đè, conflict/pending/timeout và giữ editor khác. [Kiểm chứng](docs/file-create-verification.md).

File Manager có Thiết lập hiện/ẩn dotfiles cho danh sách/cây thư mục, ghi nhớ trên trình duyệt và bảo vệ bản sửa chưa lưu. [Kiểm chứng](docs/file-hidden-verification.md).

Đã triển khai Track DNS / Domain Lookup bằng miekg/dns BSD-3-Clause: tra cứu DNS thật, lỗi/cancel/account boundary và hai theme đã kiểm. [Báo cáo](docs/dns-lookup-verification.md). Traceroute và Zone Editor vẫn mở.

Đã tích hợp CodeMirror 6 MIT vào editor File Manager: syntax, số dòng, tìm/thay thế, undo/redo, ngắt dòng và Ctrl/Cmd+S; [kiểm chứng](docs/file-code-editor-verification.md). [Nguồn mở đang dùng và ứng viên](docs/opensource-integrations.md).

File Manager bổ sung chọn nhiều mục và nén chung ZIP trong cùng thư mục; [phạm vi, kiểm thử và deploy](docs/file-multi-zip-verification.md).

File Manager đã có ZIP native: nén, xem trước và giải nén vào thư mục mới. [Phạm vi và kiểm chứng](docs/file-zip-verification.md). Archive parity còn mở cho các định dạng/quy trình khác.

Đã triển khai Permissions trong File Manager: xem/đổi rwx bằng ma trận hoặc octal, khôi phục 0000, giữ owner và nội dung. [Bằng chứng](docs/file-permissions-verification.md); checklist nghiệm thu riêng thao tác này.

07/12: File Manager đã có toolbar, chọn mục, cây tải lười và hộp thoại transfer dùng API thật; [báo cáo](docs/file-workspace-verification.md). Tiếp tục theo dõi parity còn thiếu trong checklist.

File Manager đã có đổi tên, sao chép cây và di chuyển native trong cùng vùng; kiểm user thật và hai theme. [Bằng chứng](docs/file-transfers-verification.md). UI toolbar/cây/dialog theo cPanel còn mở trong checklist.

Mốc WHM/database: admin có shell riêng theo mẫu WHM; user tự quản database và user kết nối MariaDB/PostgreSQL. Đã triển khai và kiểm public/native; [báo cáo](docs/whm-database-verification.md). [Checklist](docs/checklist-cpanel-whm.md) tick từng thao tác đạt, chưa tick toàn nhóm khi còn thiếu.

Theo dõi nghiệm thu tại [checklist UI và chức năng cPanel/WHM](docs/checklist-cpanel-whm.md): 749 thao tác/369 công cụ hoặc ngữ cảnh UI. Đây là yêu cầu giống bản mẫu và đủ hành vi, tách khỏi các mốc kỹ thuật đã triển khai bên dưới.

Đã mở runtime self-service cho mọi tài khoản hosting, không lọc theo gói; user tự chọn static/PHP/Node.js/Java/.NET trên 2083. Login admin/user được thu gọn theo luồng cPanel/WHM. Đã triển khai schema 3, kiểm thử PostgreSQL thật và HTTP từng runtime bằng fixture riêng. Xem [phạm vi và kiểm chứng](docs/tenant-runtime-verification.md); nhiều runtime chạy đồng thời trong một hosting vẫn là phần mở rộng.

Baseline khảo sát 06/12/2026: [cPanel/WHM — khảo sát, plan và checklist](docs/khao-sat-cpanel-whm.md), gồm 707 thao tác, bằng chứng thử máy mẫu, đối chiếu native và thứ tự triển khai. Các cập nhật UI/theme trước đây chưa đồng nghĩa đạt parity; xem giới hạn và trạng thái chi tiết trong khảo sát mới.

Đã bổ sung sửa email liên hệ trong tổng quan tài khoản, scope riêng `hosting.modify`, chống ghi đè theo giá trị đã tải và gửi lại cùng mã yêu cầu. Giao diện kiểm tra lại dữ liệu sau khi lưu, giữ nội dung khi lỗi/xung đột và hỗ trợ cả Meridian/Jupiter. Đây là phần email liên hệ của Modify an Account; đổi username/tên miền chính chưa có. Xem [kiểm chứng](docs/account-contact-verification.md).

Đã triển khai đợt UI/UX tiếp theo theo cPanel/WHM: Meridian có tổng quan hosting/dung lượng thật, Jupiter có danh mục công cụ và thông tin tài khoản; menu admin chia nhóm và lối tạo tài khoản trực tiếp. Nội dung hướng vào thao tác, chi tiết kỹ thuật thu gọn. Danh sách tài khoản tìm kiếm/phân trang trên backend, không chỉ lọc200 dòng đã tải. Kiểm thử Linux152 nhóm/frontend156 PASS; xem [kiểm chứng UI/UX](docs/cpanel-ux-verification.md). Tài khoản test hiện có giữ nguyên.

Đã đối chiếu server cPanel/WHM138.0.36 và triển khai hai theme Meridian/Jupiter, workspace theo công cụ và trạng thái máy chủ thật. Đổi theme bằng mục Giao diện trên thanh đầu trang, dùng lại URL/tài khoản test hiện có. Phần còn thiếu so với cPanel được theo dõi tại [parity plan](docs/cpanel-parity-plan.md) và [ma trận111 feature flags](docs/cpanel-feature-matrix.md); chưa hoàn thành toàn bộ parity backend.

Đã mở panel HTTPS public: [admin2087](https://hostingmail.minhtech.com.vn:2087) và [user2083](https://hostingmail.minhtech.com.vn:2083), không cần tunnel. Có chứng chỉ Let's Encrypt và hook cập nhật; đường localhost cho operator giữ nguyên. Admin/user đăng nhập username/password; API key quản trị vẫn dùng được cho tích hợp và đăng nhập tùy chọn. Xem [kiểm chứng public panel](docs/public-panel-verification.md).

Đã có xoay khóa bootstrap bằng operator CLI/helper phục hồi khi gián đoạn; mỗi lần xoay thu hồi khóa và phiên/link nguồn cũ, giữ API key độc lập. Đã kiểm chứng xoay thật trên VPS; các script đọc panel.env dùng khóa mới. Xem [vận hành rotation](docs/bootstrap-rotation-verification.md).

Control plane đã có migration ledger version/checksum và `panel --schema-status`. Panel kiểm tra tương thích trước khi khởi động; chạy `--migrate` khi nâng cấp, không tự migrate trong service startup. Xem [migration và vận hành](docs/migrations-verification.md).

Đã bổ sung mật khẩu quản trị2087 với danh tính riêng, đăng nhập và tự đổi trong cả Meridian/Jupiter; operator CLI tạo/reset/tắt. Reset/đổi/tắt thu hồi phiên và link phát sinh từ admin đó, giữ API key độc lập và phiên mật khẩu user khác. Schema2 đã triển khai; binary schema1 không thể chạy sau nâng cấp. Xem [vận hành admin](docs/admin-password-auth.md) và [kiểm chứng](docs/admin-password-verification.md). User2083 đăng nhập theo username hosting, admin đặt/reset/tắt và user tự đổi; xem [kiểm chứng user](docs/panel-password-verification.md). MFA và recovery tự phục vụ còn trong backlog.

Đã bổ sung backup database cục bộ và restore vào DB mới cho PostgreSQL public tables/sequences và MariaDB InnoDB tables. Admin dùng API/UI; user xem metadata. Giới hạn64MiB/archive, chưa có off-node/scheduler hoặc restore đè; tạm dừng thay đổi schema khi tạo backup. Xem [phạm vi và kiểm chứng](docs/database-backups-verification.md).

Panel hosting native Linux, backend Go. Phạm vi sản phẩm đầy đủ ở [plan.md](plan.md).

## Trạng thái triển khai

Mốc control hiện tại: **mailbox-foundation**: Dovecot mailbox riêng theo hosting, API/UI tạo/đổi mật khẩu/xóa, IMAPS qua operator tunnel, LMTP root-only và Maildir dùng chung quota UID. Đã có DNS TXT ownership, gói bất biến, hosting static/PHP/Node/Java21/.NET10, HTTP aliases, PostgreSQL/MariaDB, file manager và SFTP. Postfix/TLS trên cổng25 công khai vẫn staged và reject-all; chưa có email nhận/gửi công khai, submission/webmail hoặc sản phẩm production đầy đủ. Kiểm chứng: [mailboxes-verification.md](docs/mailboxes-verification.md).

Đã có mã nguồn cho:

- SMTP routing staging127.0.0.1:2525: socketmap Go/PostgreSQL → Postfix → LMTP riêng theo hosting, kiểm thử SMTP→IMAPS, suspend/quota/proof và cách ly inbox. Public25 tiếp tục reject-all, không gửi ra Internet; xem [smtp-routing-verification.md](docs/smtp-routing-verification.md).
- Policy cuối DATA xác minh lại toàn bộ recipient, chặn thư khi quyền đổi trong lúc upload hoặc mất context/dịch vụ; queue có lifetime/backoff/free-space staging và recovery test. Xem [smtp-eod-verification.md](docs/smtp-eod-verification.md).

- API admin/user tách listener TLS, mặc định loopback port 2087/2083.
- PostgreSQL lưu hosting, gói, API key, job, idempotency, audit, token và session.
- API key hash, scope và IP/CIDR allowlist; giới hạn request theo IP/credential.
- Tạo hosting static, đổi giữa gói seed `basic`/`business`, suspend/unsuspend theo lý do, reconcile và xóa.
- API/UI tạo gói, xuất bản phiên bản bất biến, ngừng cung cấp/kích hoạt lại và lịch sử phân trang. Account pin(name,version); worker/quota dùng snapshot đã mua. Publish gói không tự đổi tài nguyên khách cũ; áp dụng lại theo tên chọn phiên bản mới nhất đang active. Scope plans.manage cho admin global, idempotency/audit và expected_version. Xem [gói hosting](docs/plans-verification.md).
- Transaction chống request trùng; một job đang hoạt động cho mỗi hosting; retry và lease cho worker.
- Agent Linux native qua Unix socket, Linux user `hp_<username>`, Nginx vhost và systemd slice.
- PHP 8.3 qua FPM riêng và Node 24 qua systemd service riêng, chạy bằng UID hosting trong slice; chọn runtime bằng API/UI theo catalog cài đặt thực tế.
- Java21 runnable JAR và .NET10 published ASP.NET Core DLL qua per-user service; upload artifact trước, không tự build. Catalog probe phiên bản binary/runtime thật; dùng chung port nội bộ được cấp cho Node/Java/.NET.
- HTTP domain alias dùng chung website/runtime với hostname chính; admin thêm/xóa bằng API/UI scope hosting.domains, user xem danh sách. Namespace chung primary/alias chống trùng tên; tombstone giữ chỗ sau xóa. Chưa có DNS/ownership verification/website TLS. Xem [domain aliases](docs/domains-verification.md).
- Sandbox filesystem cho ứng dụng, PHP session riêng, port Node cấp trong transaction và giữ đến khi xóa hosting thành công; dừng runtime khi suspend.
- PostgreSQL khách hàng ở cluster riêng port Unix socket 5433, MariaDB qua Unix socket; user DB riêng theo UID hosting, không dùng mật khẩu ở mốc này. API/UI tạo/list/xóa, user xem danh sách chỉ đọc, suspend ngắt phiên DB.
- React/TypeScript: danh sách/chi tiết hosting, tạo/đổi gói/khóa/mở/xóa, lịch sử job, gói; user xem thông tin và quản lý tệp theo quyền được cấp.
- Giao diện theo bố cục Jupiter: sidebar navy, search có phím `/`/không dấu, công cụ phân nhóm và cột thông tin theo account snapshot; mỗi công cụ có workspace riêng.76 frontend tests, live create/login/file CRUD và mobile keyboard đã kiểm tra. Xem [giao diện](docs/jupiter-ui.md).
- File manager cho public_html/app/private/tmp: list, upload/download, sửa UTF-8, tạo thư mục và xóa file/thư mục rỗng. Helper chạy bằng UID hosting, rooted filesystem, SHA-256 chống ghi đè bản sửa cũ; quyền file đọc/ghi tách riêng.
- OpenSSH SFTP riêng theo hosting, SSH key Ed25519, chroot bốn vùng dữ liệu, CPU/RAM/tasks trong hosting.slice; scope hosting.sftp cho admin quản lý keys/bật/tắt, user chỉ xem. Thu hồi/suspend ngắt phiên đang truyền. Port/key fingerprint thật, hostkey giữ qua tắt/bật; chưa có public SFTP/gateway. Xem [SFTP](docs/sftp-verification.md).
- Panel xóa tệp lớn qua expected_version từ metadata; không đọc toàn bộ nội dung để tính hash. Tệp nhỏ vẫn dùng SHA-256; guard là optimistic, không phải CAS với mọi ghi của ứng dụng/SFTP.
- Kernel user quota bytes/inodes trên volume tài khoản; runtime /tmp và /var/tmp nằm trong quota. Vượt hạn mức khóa web/app/DB; monitor tự gỡ disk_over_limit khi giảm dữ liệu, giữ khóa admin/billing độc lập.
- Cookie HttpOnly/Secure/SameSite Strict; kiểm tra Origin gồm port và CSRF; logout thu hồi phiên.
- Link user/admin dùng một lần; scope admin.autologin riêng; scope phiên không tự mở rộng khi key nguồn được cấp thêm quyền.
- Không lưu credential trong localStorage/sessionStorage; key nguồn bị revoke thì phiên không còn hợp lệ.
- systemd services, bootstrap môi trường phát triển và kiểm thử.
- Postfix SMTP transport native trên hostingmail.minhtech.com.vn:25, chứng chỉ Let's Encrypt và renewal drill. Policy hiện reject mọi recipient; không AUTH/submission hoặc nhận thư công khai và không cho tenant relay qua localhost. Kiểm tra trên VPS đạt, kết nối25 từ máy ngoài mới nhất timeout trước khi gói tin tới VPS; xem [SMTP staged](docs/mail-transport-verification.md).
- Domain email gắn với primary/alias của đúng hosting, challenge DNS TXT24giờ và bằng chứng7ngày; tạo/verify/rotate/revoke có scope hosting.mail_domains, revision và idempotency. User chỉ xem; xóa alias yêu cầu revoke trước, deletion hosting vô hiệu proof và dọn nonce có worker fencing. Chưa bật mailbox/delivery.81 control tests,83 frontend tests và5 nhóm native smoke PASS. Xem [xác minh domain email](docs/mail-domain-verification.md).

Đã bổ sung database users cho PostgreSQL (SCRAM) và MariaDB (native-password tương thích): admin tạo/rotate/xóa qua API/UI, user xem kết nối; xóa user giữ dữ liệu và suspend thu hồi session. Hai engine vẫn Unix-only, peer UID hiện có giữ nguyên. MariaDB credential mới có quyền bảng/DDL, chưa có view/routine/trigger/event. Xem [PostgreSQL users](docs/database-users-verification.md) và [MariaDB users](docs/mariadb-users-verification.md). Email tạm gác từ 05/12/2026 theo yêu cầu.

Chưa triển khai: mật khẩu quản trị/MFA/recovery tự phục vụ, I/O/bandwidth limits, quota/accounting DB, telemetry/quota mail riêng và phục hồi khi volume đầy, runtime nhiều phiên bản/.NET cũ/build workflow, MongoDB/SQL Server, custom grants/backup schema nâng cao, website riêng theo từng domain/docroot/redirect, email công khai/webmail, DNS/TLS website, backup đầy đủ/off-node, OAuth, webhooks và marketplace. Xem [docs/backlog.md](docs/backlog.md).

PHP/Node/Java/.NET hiện chỉ kết nối loopback, chưa gọi được API Internet. Chưa có build workflow. Xem [PHP/Node](docs/runtime-verification.md) và [Java/.NET](docs/managed-runtime-verification.md). Java dùng HOST/PORT; .NET dùng ASPNETCORE_URLS. Working directory là app/; ứng dụng đặt trong subdirectory cần cấu hình content/config paths phù hợp.

File API giữ giới hạn upload8MiB/tệp, editor256KiB và32MiB tổng tệp qua bốn vùng, độc lập với kernel quota theo gói. Panel không đọc/editor/download tệp>8MiB nhưng xóa được bằng metadata version. SFTP truyền tệp lớn theo hard quota gói; ghi ngoài API vẫn bị kernel giới hạn. File manager chưa có rename, recursive delete, giải nén hoặc pagination. Xem [file API](docs/files-verification.md), [quota](docs/quota-verification.md) và [SFTP](docs/sftp-verification.md).

PostgreSQL/MariaDB là dịch vụ DB dùng chung: CPU/RAM DB chưa tính vào cgroup từng hosting. Chưa có quota DB theo gói, chỉ có giới hạn kỹ thuật 20 DB hiện diện/40 bản ghi kể cả mục tiêu xóa. Chi tiết [database API và kiểm thử](docs/database-verification.md).

CPU/RAM/process limits được ghi vào slice. Static traffic vẫn chạy trong Nginx chung và **không** được tính/giới hạn CPU/RAM theo từng hosting. Quota chỉ tính volume tài khoản, bao gồm Maildir được quản lý cùng UID; không tính database hoặc /run trong RAM. Khi đầy quota, có thể cần xóa bớt dữ liệu trước khi lưu file nguyên tử. Chưa cấp shell hoặc public SFTP cho khách hàng; SFTP dev qua tunnel do operator cung cấp.

Seed dev: basic128MiB/8192 inode, business512MiB/32768 inode. Volume ext48GiB riêng được backing bằng file root-owned ở /var/lib/hosting-native/accounts.ext4, mount vào /srv/hosting-native/accounts; không remount filesystem gốc. Đây là topology phát triển, chưa phải khuyến nghị storage production.

Cập nhật control hiện tại bằng `deploy/deploy-mail-domains.sh` sau khi build/upload panel.maildomains và frontend. Node vẫn dùng binary SFTP; không downgrade panel cũ vì worker cũ bỏ qua snapshot gói/mail metadata. Native smoke scripts chỉ dành cho dev fixtures, không chạy trên dữ liệu khách hàng. Các gói fixture inactive vẫn giữ revision cho audit. `deploy/verify-quota-mount-dev.py` kiểm tra remount riêng và chỉ chạy khi không có hosting hoạt động.

Kiểm tra mạng SMTP ban đầu03/12/2026 ở [báo cáo cũ](docs/smtp-network-verification.md). Trạng thái mới: Postfix staged đang listen25, TLS đạt nội bộ; lần thử TCP25 từ bên ngoài hiện timeout. Xem [kiểm chứng hiện tại](docs/mail-transport-verification.md). Panel/SFTP dev vẫn bindloopback; không mở toàn bộ UFW.

## Chạy và kiểm thử

Yêu cầu Go theo `go.mod`, PostgreSQL cho integration tests. Dependency được khóa bằng `go.sum`.

```powershell
go test ./...
go vet ./...
npm --prefix web ci
npm --prefix web test
npm --prefix web run build
# TEST_DATABASE_URL phải trỏ tới database dành cho thử nghiệm.
# Integration tests tạo schema riêng và chỉ xóa schema đó.
$env:TEST_DATABASE_URL='postgresql://...'
go test -count=1 ./internal/control
```

Migrate bằng `DATABASE_URL` rồi chạy panel với TLS:

```sh
panel --migrate
panel --tls-cert /path/cert.pem --tls-key /path/key.pem --web-dir /path/web/dist
```

`DATABASE_URL` phải có trước cả hai lệnh. `BOOTSTRAP_API_KEY` dùng lúc bootstrap và được đối chiếu khi startup; không commit credential. Bootstrap key chỉ cho phép nguồn loopback. Thay env key không tự xoay key trong DB: dùng [helper operator phục hồi được](docs/bootstrap-rotation-verification.md), sinh khóa mới64hex và cập nhật cả DB/env.

## Server phát triển

- SSH: `root@150.95.105.71`, dùng SSH key đã có.
- Binary: `/opt/hosting-native/bin/`.
- Config/secret: `/etc/hosting-native/`, file `panel.env` chỉ root/group panel đọc được.
- Agent socket: `/run/hosting-native/agent.sock`, group `hosting-panel`, mode `0660`.
- Hosting: `/srv/hosting-native/accounts/<username>/public_html`.
- Agent root chỉ thực hiện API được định kiểu; panel chạy user `hostingpanel`.
- Chứng chỉ dev tự ký 30 ngày; thay bằng chứng chỉ đáng tin cậy và cơ chế gia hạn trước production.

Tunnel trên máy cá nhân:

```sh
ssh -N -L 2087:127.0.0.1:2087 -L 2083:127.0.0.1:2083 root@150.95.105.71
```

Trên VPS đã triển khai, dùng [admin](https://hostingmail.minhtech.com.vn:2087) và [user](https://hostingmail.minhtech.com.vn:2083) với chứng chỉ hợp lệ. Cấu hình dev mặc định trong source vẫn là localhost2087/2083; tunnel bên dưới là đường operator tùy chọn, không bắt buộc cho truy cập public.

Giữ tunnel rồi tạo link admin trong terminal khác, không cần sao chép bootstrap key:

```sh
ssh root@150.95.105.71 python3 /opt/hosting-native/deploy/admin-login-link.py
```

Mở URL nhận được trong 60 giây; chỉ dùng một lần. URL cấp phiên admin theo quyền bootstrap, cần giữ bí mật. User login link được tạo từ màn hình chi tiết hosting. Admin cũng có thể dùng API key có quyền `panel.login`. Mật khẩu quản trị/MFA chưa có; user2083 đã có [đăng nhập mật khẩu](docs/panel-password-verification.md).

Chi tiết: [browser API](docs/browser-api.md), [kiểm thử giao diện và đăng nhập](docs/browser-verification.md).

Không mở firewall cho các port panel trong bootstrap. Agent không listen TCP. PostgreSQL dùng Unix socket/peer authentication cho panel.

## Cấu trúc

```text
cmd/panel             API + worker
cmd/hosting-agent     Local privileged agent
internal/control      Domain, auth, SQL store, HTTP, jobs
internal/node         Reconciliation, validation, ownership, nginx/systemd
web                   React/TypeScript/Vite, không cần Node.js server khi chạy panel
deploy                systemd units và bootstrap dev
scripts               Kiểm thử môi trường Linux
docs                  API, backlog, inventory và kết quả kiểm thử
```

Antigravity được điều phối qua CLI `agy` để xây agent Linux, React UI và kiểm thử. Các thay đổi được review, tích hợp và kiểm chứng với control plane/server thật.
