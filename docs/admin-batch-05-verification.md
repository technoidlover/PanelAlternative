# Admin đợt 05 — DNS, bulk, tiến trình và đăng nhập

Triển khai schema 6 ngày 10/12/2026; bổ sung kiểm tra public và tổng hợp bằng chứng ngày 13/12/2026. **Chưa hoàn tất toàn bộ admin/cPanel/WHM.** Các mục chưa đủ chuẩn vẫn mở.

## Chức năng đã chạy thật

- **DNS Zone Manager:** BIND9 authoritative native, A/AAAA/CNAME/MX/NS/TXT, tạo/sửa/gỡ bản ghi và xóa zone. Tên/TTL/giá trị được kiểm tra bằng thư viện DNS và `named-checkzone`/`named-checkconf` trước khi publish. Zone có version, serial, tác vụ durable, lease fencing, audit, replay và recovery theo nhật ký. Chỉ báo hoàn tất sau SOA readback; giữ riêng kết quả failed/uncertain. Thư mục/tệp đọc bởi BIND được đặt mode rõ ràng để không bị umask của agent chặn; journal vẫn root-only.
- **Bulk package changes:** chọn tối đa 25 hosting, xác nhận đúng đợt, xử lý tuần tự với key/job riêng, pause/resume và kết quả riêng từng tài khoản. Server kiểm tra cùng giao dịch bốn điều kiện: tên/phiên bản gói hiện tại, quota revision và phiên bản gói đích. Legacy API không truyền guard vẫn hoạt động. Hai hosting fixture qua UI đã chuyển gói, mỗi account được kiểm quota kernel sau job succeeded. Không giả định rollback toàn đợt.
- **Process Manager:** TERM/KILL cho tiến trình thuộc hosting được quản lý. Native kiểm tra boot ID, start ticks, UID/capabilities, cgroup và registry; pidfd tránh gửi nhầm PID tái sử dụng. Acceptance/audit commit trước signal; journal root và replay trả đúng kết quả cũ. UI chỉ thông báo tín hiệu đã gửi, không khẳng định cả ứng dụng đã dừng. Tiến trình root/hệ thống bị từ chối. Native tests kiểm cả TERM/KILL; public UI kiểm TERM trên app Node fixture.
- **Login:** giữ form mật khẩu là chính, API key và one-time code thu gọn; có Việt/English cho trang đăng nhập và lưu lựa chọn ngôn ngữ qua reload. Phân biệt admin/user, user không có form admin API key. Mật khẩu được xóa ngay khi gửi. Ngôn ngữ này chỉ áp dụng trang login, không phải tuyên bố đã dịch toàn bộ panel.
- Runtime vẫn mở cho mọi user/gói; thay đổi gói và Feature Manager không thêm danh sách runtime hạn chế.

## Kiểm chứng

- **294 control tests PASS** trên Linux/PostgreSQL; một bài native database opt-in cũ không chạy.
- **218 node tests PASS** bằng root. Hai bài cho nền tảng khác và một bài systemd opt-in bỏ qua trong lượt mặc định; systemd fixture chạy riêng PASS. Process tests chỉ gửi tín hiệu cho child fixture riêng.
- **358 frontend tests PASS**, một bài browser opt-in bỏ qua ở lượt mặc định; typecheck, build và go vet PASS.
- Native acceptance có 15 kiểm tra: sáu kiểu RR, cổng DNS 53/5353, serial/version, stale update, không recursion, guarded plan change, signal/replay/journal, chặn root và cleanup tài nguyên riêng.
- Public Edge desktop/mobile: DNS create/edit name+TTL+value/remove record/delete zone; exact-name destructive guard; bulk hai hosting và quota thực; signal hosting; login locale/reload/error/secret clearing. Fixture hosting/zone đã xóa sau kiểm tra.
- **Kiểm tra DNS từ máy Windows ngoài VPS:** `www.b05ui-f9035353.example.test` trả `192.0.2.51`; sau sửa tên/giá trị bằng UI, `site.b05ui-f9035353.example.test` trả `192.0.2.52` khi truy vấn trực tiếp IP VPS cổng 53. Zone này đã được xóa, không phải domain dùng vận hành.
- Kiểm tra lại Feature Manager/Service Manager đợt04 trên bản mới: CRUD/binding/reset/delete, reload NGINX có readback; mobile chờ drawer đóng hoàn toàn trước capture.
- Sau bản UI bổ sung ngày13/12, kiểm tra lại Process Manager public PASS: gửi TERM tới app Node fixture, xác nhận native delivery và form desktop/mobile; hosting fixture đã được xóa. Hai health endpoints, ba services và SHA256 panel/agent được đối chiếu lại sau lượt kiểm tra.

## Native/deploy

- BIND: `9.18.39-0ubuntu0.24.04.9`, authoritative-only; recursion/cache query bị từ chối. Public IPv4 và localhost ở 53, probe SOA chỉ localhost 5353. Không sửa resolver của máy hoặc delegation của domain đang sử dụng.
- Schema 6; migration 1–5 không bị chỉnh. Diễn tập 5 → 6 trên DB mới, giữ account/Unlimited và checksum cũ; binary cũ từ chối schema 6; migrate lặp không đổi ledger.
- Panel SHA256: `724590d95bdafc478195e902bb33938af9534bbba175ffdc0086506ca88b8430`.
- Agent SHA256: `db4244adbde710f576a15bab46ed5430f2f5417f0bf76e8ae0eef28d2f02e958`.
- UI mới nhất: `index-BFeOc73Z.js` và các asset có hash, giữ asset cũ cho trang đang mở. Bản UI bổ sung ngày13/12 giới hạn request signal15giây và cho phép rời/đọc lại sau khi cảnh báo trạng thái chưa xác định, tránh khóa người dùng trong màn hình.
- Backup root-only: `/opt/hosting-native/backups/admin-batch-05-20261210T011650Z` (binary/index/control DB trước schema 6). BIND config backup: `/opt/hosting-native/backups/admin-dns-provision-20261210T010908Z`.
- UI index backup bổ sung: `/opt/hosting-native/backups/admin-batch-05-ui-20261213T081810Z`.
- Hai cổng 2087/2083 và `hosting-panel`, `hosting-agent`, `named` đã kiểm hoạt động. Phục hồi bằng roll-forward khi đã có trạng thái mới; không xóa lịch sử để ép downgrade.

## Mã nguồn mở và giới hạn

BIND dùng mô hình [authoritative server của ISC](https://bind9.readthedocs.io/en/latest/chapter3.html), cùng công cụ [named-checkzone](https://github.com/isc-projects/bind9/blob/main/bin/check/named-checkzone.rst), [named-checkconf](https://github.com/isc-projects/bind9/blob/main/bin/check/named-checkconf.rst), [rndc](https://github.com/isc-projects/bind9/blob/main/bin/rndc/rndc.rst). Go dùng `github.com/miekg/dns v1.1.74`; BSD 3-Clause license được giữ trong `licenses/miekg-dns-LICENSE.txt` và thư mục LICENSES trên VPS.

DNS chưa có DNSSEC, đầy đủ RR của cPanel (ví dụ SRV/CAA), raw zone editor, templates/reset, zone owner/reseller, import/transfer/cluster hoặc tự tạo DNS khi cấp hosting. Bulk mới đổi package, chưa đủ owner/locale/theme và các thuộc tính WHM khác. Process Manager chưa trace, kill theo user hoặc quản lý tùy ý tiến trình hệ thống. Login chưa có MFA, reset password/email hay SSO ngoài; authenticated panel chưa được dịch toàn bộ. Các phần này **không được tick hoàn tất**.

Email vẫn theo yêu cầu tạm hoãn. Backup/restore toàn hosting, DNS/SSL nâng cao, security/service monitoring, reseller/transfers/IP/cluster, marketplace và developer gateway còn cần triển khai/hoàn thiện; xem checklist từng dòng thay vì suy hoàn tất từ menu đã có.
