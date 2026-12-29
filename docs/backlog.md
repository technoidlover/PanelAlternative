# Backlog triển khai

- [x] Admin đợt03: CREATE có password panel atomic/HMAC + login thật; quota override finite theo account/schema4, reset theo package, Password/Contact riêng; backup/rollback rehearsal và native/public/negative PASS. Chỉ tick release CREATE. [Báo cáo](admin-batch-03-verification.md).
- [ ] Quota Unlimited/bulk, OS/SFTP/Digest password sync, domain/locale/advanced Modify, manual limits và full Create options; không tick từ phần finite/panel-only/contact đã làm.

- [x] Admin đợt02: công cụ riêng đổi gói/đình chỉ/terminate và Add/Edit/Delete Package, native quota tự phục hồi và public desktop/mobile/negative. Nghiệm thu CHANGE/UNSUSPEND/DELETE hosting/DELETE package. [Báo cáo](admin-batch-02-verification.md).
- [ ] Hoàn thiện Create/Modify Account, Password/Quota và full package/Feature Manager; chưa có reseller lock, Keep DNS/bulk terminate hoặc đủ WHM settings.

- [x] Admin đợt 01: API token manager, chẩn đoán services/swap/disks/processes, hàng đợi jobs và xuất CSV đã triển khai/kiểm native/public; nghiệm thu riêng CSV. [Báo cáo](admin-batch-01-verification.md).
- [ ] Tiếp tục admin trước: hoàn thiện Account Information/Functions + Packages; token form/ACL layout đầy đủ, monitored probes, CPU %/process tree/kill/trace, iostat rates và WHM queue semantics. [Tiến độ còn lại](admin-progress.md).

- [x] CREATE_DIRECTORY: toolbar/dialog tên-cha, bỏ form inline, mkdir native exclusive/mode theo vùng, conflict/path/pending/timeout, giữ draft và public hai theme/mobile; Create File regression PASS. [Bằng chứng](directory-create-verification.md).

- [x] CREATE_FILE: toolbar/dialog tên-thư mục, empty native exclusive, exact SHA/size, no overwrite, inputs/error/pending/timeout, giữ editor khác và public hai theme/mobile. [Bằng chứng](file-create-verification.md).

- [x] SHOW_HIDDEN: Settings draft/Save/Cancel, hiện/ẩn dotpaths list/tree, local preference, Select All visible-only, dirty guard/ancestor và native SHA unchanged, public hai theme PASS. [Bằng chứng](file-hidden-verification.md).

- [x] Track DNS Domain Lookup: miekg/dns BSD3, DNS thật A/AAAA/MX/CNAME/NS/TXT/SOA/CAA, quyền/account boundary, timeout/cancel/stale/error và public hai theme. Nghiệm thu CP.ADVANCED.TRACK_DNS.LOOKUP; Trace Route/Zone Editor vẫn mở. [Bằng chứng](dns-lookup-verification.md).

- [x] CodeMirror 6 MIT: syntax/số dòng/search-replace/undo-redo/wrap/Ctrl-S, byte gate và readonly, giữ CRLF/mixed newline, lazy fallback và CSP nonce; public/native hai theme PASS. [Bằng chứng](file-code-editor-verification.md). Edit Text/encoding/full UI vẫn partial.

- [x] Chọn nhiều mục/chọn tất cả/bỏ chọn, nén chung ZIP nhiều nguồn cùng thư mục, version từng nguồn và budget dùng chung; native/public hai theme PASS. [Bằng chứng](file-multi-zip-verification.md).

Theo dõi tính năng thực tế, không đồng nhất với phạm vi dự kiến ở `plan.md`.

- [x] ZIP đơn nguồn native: nén cây/tệp, preview chỉ đọc có kiểm CRC, giải nén vào thư mục mới, ownership/budget/path/unsafe archive/atomic publication, kiểm public hai theme. [Bằng chứng](file-zip-verification.md).
- [ ] Hoàn thiện archive parity: TAR/GZip/BZip2, nguồn khác thư mục, chính sách merge/overwrite/cross-area và UI đủ theo mẫu; chưa tick release COMPRESS/EXTRACT từ mốc ZIP.

- [x] Permissions rwx đơn mục 0000–0777: cột mode thật, ma trận/ba ô số/dialog theo mẫu, UID tenant/pinned descriptor, 0000 restore, version gồm mode, kiểm native/public hai theme. [Nghiệm thu](file-permissions-verification.md). Chưa có recursive/ACL/chown/special bits.

- [x] 07/12: toolbar chọn một mục, cây thư mục tải lười, dialog rename/copy/move có focus/Tab/Escape/pending; native move/rename preflight giới hạn đường dẫn con. [Kiểm chứng](file-workspace-verification.md). UI tổng thể và ba dòng release vẫn mở.

- [x] File Manager đổi tên, sao chép cây, di chuyển trong cùng vùng; UID tenant, exclusive destination, version/CSRF/ownership, kiểm public hai theme và native. [Bằng chứng và giới hạn](file-transfers-verification.md). Chưa tick release parity vì thiếu toolbar/cây/dialog theo cPanel.
- [ ] File Manager: toolbar/cây/dialog đúng mẫu, batch, cross-area, permissions, archive, trash/search; journal/reaper cho copy bị kill và lỗi sau filesystem effect.

- [x] WHM shell admin riêng: header server, nhóm công cụ theo thứ tự mẫu, Expand/Collapse, search và Favorites lưu qua reload; công cụ chưa có được ghi rõ. Chưa đủ toàn shell parity.
- [x] User tự tạo/xóa MariaDB/PostgreSQL, tạo/xóa DB user và đổi mật khẩu; scoped ownership, CSRF/replay/revision/job và kiểm native SQL. Chưa có custom grants, rename/check/repair, phpMyAdmin hoặc DB quota theo gói. [Kiểm chứng](whm-database-verification.md).

**Chuẩn nghiệm thu hiện hành:** [checklist cPanel/WHM — UI và đầy đủ chức năng](checklist-cpanel-whm.md). Mọi dấu `[x]` trong backlog này chỉ ghi mốc kỹ thuật đúng phạm vi mô tả, không có nghĩa đã đạt UI/UX hoặc toàn bộ chức năng cPanel. Checklist release tách backend, UI và native E2E; chỉ đóng công cụ khi đủ mọi phần.

- [x] Runtime self-service cho user trên hosting của mình, đủ static/PHP/Node.js/Java/.NET đã cài, không lọc theo gói; schema 3, job/idempotency/CSRF và kiểm chứng HTTP thật. Xem [báo cáo](tenant-runtime-verification.md).
- [x] Thu gọn login admin/user còn hai trường chính, phương thức tích hợp trong disclosure, kiểm desktop/mobile/public.
- [ ] Nhiều ứng dụng/runtime đồng thời trong một hosting; nhiều phiên bản, Python và Go/Rust adapters.

Yêu cầu06/12/2026: dùng cPanel/WHM làm chuẩn, đủ Meridian/Jupiter và bổ sung chức năng theo [parity plan](cpanel-parity-plan.md)/[ma trận](cpanel-feature-matrix.md).111 flags/693 API identifiers là reference inventory, không phải số tính năng đã hoàn thành.

- [ ] Hoàn thiện WHM shell riêng và Meridian/Jupiter parity theo [khảo sát chi tiết](khao-sat-cpanel-whm.md). Đã có hai theme, catalog theo account context và focused tools; chưa đủ độ phủ/cấu trúc như mẫu.
- [x] Server Information/Status API scope riêng, số liệu host/DB/agent thực; xem cpanel-parity-verification.md.
- [ ] P0 parity: MFA/recovery/key manager đầy đủ, DB grants/wizard/rename/check/repair/SQL client và website, account modification, feature lists/quota đầy đủ. Admin username/password và user DB CRUD cơ bản đã có.
- [ ] P1 parity: DNS zones/records, website ACME, cron/Git/file operations, account backup/restore và email đầy đủ.
- [ ] P2/P3 parity: reseller, service/process/log/metrics, IP/cluster, plugin/gateway/store và adapter API WHM/UAPI.

## Nền tảng static đã triển khai

- [x] Khảo sát Linux server qua SSH.
- [x] Go module, PostgreSQL schema và API admin/user riêng.
- [x] API key hash/scope/CIDR; audit và rate limit cơ bản.
- [x] Hosting static: create/change-plan/suspend/unsuspend/reconcile/delete.
- [x] Idempotency transaction, job lease/retry, khóa mutation theo hosting.
- [x] Token user một lần và API session exchange.
- [x] Agent Linux qua Unix socket, Linux user, Nginx và systemd slice.
- [x] Ownership marker, strict validation và test rollback config.
- [x] Xác nhận E2E và integration tests của mốc static trên server Linux; xem `docs/verification.md`.

## Mốc tiếp theo

- [x] Public panel2087/2083 theo domain, TLS SNI/Let's Encrypt và renewal hook, giữ IP policy/bootstrap loopback; xem docs/public-panel-verification.md.

- [x] Frontend React/TypeScript cho chức năng static: danh sách/chi tiết hosting, gói, job, user portal chỉ đọc; dữ liệu từ API.
- [x] Cookie HttpOnly/Secure, CSRF kiểm tra origin/port và logout thu hồi phiên.
- [x] User/admin auto-login một lần, scope admin.autologin riêng; snapshot quyền và kiểm tra key nguồn.
- [x] Mật khẩu panel user2083 theo username hosting, admin đặt/reset/tắt, user tự đổi, Argon2id/rate limit/lockout và thu hồi phiên; xem docs/panel-password-verification.md.
- [x] Mật khẩu quản trị2087, operator tạo/reset/tắt, admin tự đổi và thu hồi phiên; xem [kiểm chứng](admin-password-verification.md).
- [ ] MFA và phục hồi tài khoản tự phục vụ.
- [x] Gói phiên bản bất biến, API/UI tạo/publish/ngừng cung cấp, account snapshot và lịch sử phân trang; xem docs/plans-verification.md.
- [x] Tìm kiếm/lọc/phân trang danh sách accounts trên backend; xem [kiểm chứng](cpanel-ux-verification.md).
- [ ] Pagination chuẩn cho danh sách jobs.
- [x] Migration ledger có version/checksum/transaction, adoption legacy và startup schema gate/CLI chỉ đọc; xem docs/migrations-verification.md.
- [x] Bootstrap operator rotation, ID mới/thu hồi phiên cũ, stdin CLI và root-only journal phục hồi cấu hình; xem docs/bootstrap-rotation-verification.md.
- [ ] Audit đầy đủ constraint/index/function/permission drift và nâng cấp/restore rehearsal trên node sạch.
- [x] Runtime filesystem sandbox và file helper theo UID, rooted access chống đọc chéo/symlink escape.
- [x] File manager/upload/download/UTF-8 editor, optimistic hash và quyền user/admin; xem docs/files-verification.md.
- [x] Kernel quota disk/inode theo UID trên volume tài khoản, tmp runtime trong quota và API/UI usage; xem docs/quota-verification.md.
- [x] SFTP native SSH key/chroot/slice qua operator tunnel, revoke/suspend ngắt phiên và panel metadata-delete tệp lớn; xem docs/sftp-verification.md.
- [ ] Public SFTP/gateway, shell hạn chế; rename/giải nén/phân trang file manager.
- [x] Maildir được quản lý dùng chung quota disk/inode UID hosting.
- [ ] Accounting/quota DB và telemetry/quota riêng từng mailbox.
- [x] PHP 8.3/Node 24 native, service theo UID/slice, catalog và chọn runtime qua API/UI; kiểm thử Linux ở `docs/runtime-verification.md`.
- [x] Java21/.NET10 native, JAR/DLL upload, catalog và lifecycle chung; xem docs/managed-runtime-verification.md.
- [x] HTTP domain aliases cùng website/runtime, global primary/alias reservation, API/UI admin và user read-only; xem docs/domains-verification.md.
- [ ] Website riêng theo từng domain/docroot, đổi primary, redirect và domain ownership/reassignment.
- [ ] Runtime nhiều phiên bản/.NET cũ, build workflow và chính sách egress theo hosting.
- [x] PostgreSQL/MariaDB khách hàng native, UID/Unix socket, ownership manifest, API/UI và lifecycle; xem `docs/database-verification.md`.
- [x] PostgreSQL DB user/mật khẩu SCRAM/rotation, scope API riêng, admin UI/user read-only, ngắt session khi khóa/rotate và xóa user giữ dữ liệu; xem docs/database-users-verification.md.
- [x] MariaDB password users, native table read/write/DDL, shared credential API/UI, suspend/rotation ngắt phiên, xóa user giữ dữ liệu và mixed-engine hosting; xem docs/mariadb-users-verification.md.
- [x] Backup DB cục bộ và restore vào clone mới cho PostgreSQL public tables/sequences và MariaDB InnoDB tables, API/UI/job/fence; xem docs/database-backups-verification.md.
- [ ] Custom grants/readonly, schema backup nâng cao/import/export/restore đè/off-node/scheduler/retention, accounting/quota theo gói; MongoDB/SQL Server theo feasibility/licensing.
- [x] Downgrade vượt quota filesystem dừng web/app/DB; auto-resume riêng disk_over_limit, giữ admin/billing.
- [ ] Maintenance/auto-resume với accounting DB tổng hợp; backup và vùng phục hồi khi đầy volume.
- [ ] DNS, ACME website TLS và mail đầy đủ.
- [x] Kiểm tra TCP25 IPv4 giai đoạn đầu và rule UFW25; kiểm tra ngoài VPS mới nhất timeout, chưa xác nhận lại đường vào. Xem docs/smtp-network-verification.md.
- [x] SMTP transport Postfix native, Let's Encrypt STARTTLS, renewal drill và reject-all trước khi có mailbox; xem docs/mail-transport-verification.md.
- [x] API/UI DNS TXT ownership cho domain email, nonce/revision/expiry, scope và revoke/deletion fencing; xem docs/mail-domain-verification.md.
- [x] Mailbox Dovecot native theo hosting, IMAPS operator tunnel/LMTP root-only, Argon2id, API/admin UI và user read-only; reset/suspend/expiry ngắt phiên, fenced lifecycle; xem docs/mailboxes-verification.md.
- [ ] Public IMAP/SMTP routing, MX/SPF/DKIM/DMARC, submission/sender checks, spam controls, aliases/forwarding, webmail, quota mail riêng và backup/restore.
- [x] SMTP staging127.0.0.1:2525, socketmap Go/PostgreSQL → Postfix → LMTP đúng hosting; suspend/quota/proof, lỗi router/DB, cách ly hai inbox và chặn external relay; xem docs/smtp-routing-verification.md.
- [x] SMTP policy cuối DATA kiểm tra lại toàn bộ recipient, context/count/TTL, fail closed khi restart/outage; xem docs/smtp-eod-verification.md.
- [x] Queue lifetime/backoff/free-space staging và kiểm thử deferred → IMAP bằng retry đúng queue ID của fixture.
- [ ] Quota queue theo tenant, identity readonly riêng, full expiration/bounce drill và chính sách production.
- [ ] Mail native reboot/clock rollback/in-flight LMTP expiry, full certificate renewal drill và quota-full recovery theo mailbox.
- [x] Chuyển giao diện theo bố cục Jupiter: sidebar/search, grouped tools, account rail, workspace và mobile keyboard; xem docs/jupiter-ui.md.
- [ ] Backup ngoài node, restore website/database/mail trên node sạch và nâng cấp/rollback.
- [ ] Agent multi-node/mTLS, reconciliation định kỳ, metrics và alerting.
- [ ] OpenAPI hoàn chỉnh, webhook signing, OAuth và developer portal.
- [ ] Plugin capability/lifecycle, plugin nội bộ rồi registry/store/entitlement.
- [ ] Billing/store đối tác, thanh toán, refund và settlement.
- [ ] Acceptance checklist production trong `plan.md`.

Chưa có benchmark production, tuyên bố tương đương CloudLinux hoặc lịch phát hành được xác nhận.

Backup05/12/2026: mốc local database backup/restore-to-clone đã triển khai. Control99/node159/frontend109 và10 nhóm native smoke PASS;2 node tests chỉ cho non-Linux được skip. Phạm vi bảng cơ bản/sequence public của PostgreSQL và bảng InnoDB MariaDB; advanced schema/off-node/retention/scheduler/DB quota vẫn chưa có. Xem docs/database-backups-verification.md.

05/12/2026: email tạm gác theo yêu cầu. Phần phát triển mới tập trung DB users; các dịch vụ và policy mail hiện có được giữ nguyên. Control93/node129/frontend98 test qua cùng native credential smoke và fence/drift verification; xem docs/database-users-verification.md.

05/12/2026: đã mở rộng DB users sang MariaDB, triển khai VPS; control96/node145/frontend102 và8 nhóm native smoke PASS. MariaDB credential mới giới hạn bảng/DDL, chưa có view/routine/trigger/event hoặc custom grants. PostgreSQL vẫn SCRAM; MariaDB dùng native-password tương thích qua Unix socket. Xem docs/mariadb-users-verification.md.

Mốc control hiện tại trên server phát triển: `mailbox-foundation`, kèm giao diện Jupiter và SMTP routing staging127.0.0.1:2525. Xem docs/smtp-routing-verification.md, `docs/mailboxes-verification.md`, `docs/mail-domain-verification.md` và `docs/jupiter-ui.md`; các mốc trước tiếp tục được kiểm tra hồi quy. Các mục còn trống vẫn chưa hoàn thành.
