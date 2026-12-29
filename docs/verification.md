# Kết quả kiểm chứng mốc static-hosting-foundation

Đây là kết quả lịch sử của mốc static đầu tiên. Giao diện/browser auth triển khai sau đó được ghi tại `docs/browser-verification.md`; các dòng "chưa có UI" bên dưới mô tả thời điểm mốc static, không phải trạng thái mới nhất.

Ngày: 02/12/2026. Mã nguồn: `D:\HostingPlatformNative`. Server phát triển: `150.95.105.71`.

## Kiểm tra local

- `go test -count=1 ./...`: PASS trên Windows, gồm regression test chờ Nginx dùng cấu hình mới.
- `go vet ./...`: PASS.
- Build Go Linux amd64, CGO disabled cho panel/agent và test binaries: PASS.
- PostgreSQL integration tests ở local được skip khi không có `TEST_DATABASE_URL`; đã chạy thực tế trên Linux, không tính skip local là bằng chứng integration thành công.
- Test symlink Windows bị giới hạn quyền OS; cùng test đã PASS trên Linux.

## PostgreSQL integration trên Linux

Database thử nghiệm riêng `hosting_panel_test`, role không có superuser `hostingpanel`. Mỗi test tạo schema ngẫu nhiên và dọn đúng schema do test tạo; không truncate database panel.

PASS cho:

- Idempotency create đồng thời, replay cùng job và conflict khi body khác.
- Một email có nhiều hosting.
- API key scope, IP allowlist và tenant isolation.
- Login token một lần, kể cả exchange đồng thời; session chỉ đọc đúng tenant.
- Admin/billing suspension độc lập.
- Worker apply/delete success và response không hợp lệ.
- Retry, backoff, hết số lần retry và phục hồi lease.
- Xóa thu hồi credential đúng tenant, không ảnh hưởng tenant khác.

Agent unit/HTTP/safety tests cũng chạy trên Linux, gồm config rollback, marker/ownership, từ chối tài nguyên không thuộc panel, symlink, provisioning dở dang và strict validation. Bài non-Linux được skip đúng điều kiện OS. Đợt verify sau sửa recovery có 42 top-level tests PASS và một test non-Linux SKIP, bao gồm kiểm thử lease bổ sung.

## E2E dịch vụ thật

Chạy `scripts/smoke-linux.py` qua `deploy/verify-dev.sh`, dùng TLS xác minh bằng chứng chỉ dev đã cài. Tạo hai hosting ngẫu nhiên; dọn cả hai sau kiểm thử. Đợt bổ sung recovery chạy trực tiếp cùng script sau unit/integration. Cả 9 nhóm kiểm tra PASS:

1. Listener TLS admin/user và yêu cầu xác thực.
2. API → PostgreSQL job → Unix socket → Linux user/home → Nginx → HTTP 200; cùng email và request lặp.
3. Nginx từ chối symlink trong document root trỏ ra file hệ thống.
4. Đổi gói cập nhật `MemoryMax` thực tế của slice thành 536870912 bytes.
5. Khóa bởi admin + billing, bỏ billing vẫn HTTP 503, bỏ admin mới HTTP 200.
6. Hai exchange đồng thời chỉ một thành công; từ chối đọc hosting khác và global admin key trên port user.
7. API key có scope/IP phù hợp, bị chặn nếu sai, bị vô hiệu sau revoke.
8. Xóa account/home/vhost/session của hosting thử nghiệm, hosting còn lại tiếp tục trả HTTP 200.
9. Mô phỏng xóa dở trên hosting thử nghiệm: vhost file và marker đã mất, Nginx vẫn giữ cấu hình cũ. Retry DELETE dùng journal bên ngoài thư mục, reload Nginx kể cả file vhost không còn, dọn account và journal.

Lần chạy đầu tìm thấy race: `systemctl reload nginx` hoàn tất trước khi worker mới phục vụ cấu hình. Đã bổ sung account/state header ở vhost và probe loopback dùng Host chính xác trước khi đánh dấu job thành công. Có regression tests từ chối cấu hình cũ/vhost khác. E2E chạy lại thành công sau sửa.

Review cuối tìm hai lỗi recovery: bỏ qua reload khi vhost đã mất và mất marker khi xóa thư mục dở dang. Đã sửa reload cả khi file vắng, thêm journal root-owned ngoài thư mục account, chặn apply khi có deletion claim và chỉ dọn claim sau khi xóa thành công. Agent chạy root:root để journal atomic ban đầu đã có ownership phù hợp. Có unit tests cho retry và journal không khớp; không tin journal do hosting UID sở hữu.

## Trạng thái triển khai

- `/opt/hosting-native/bin/panel`, `/opt/hosting-native/bin/hosting-agent` đã cài và chạy bằng systemd.
- `hosting-panel`, `hosting-agent`, `nginx`, `postgresql`: active sau kiểm thử.
- Panel chạy `hostingpanel:hosting-panel`, không chạy root.
- Agent socket `root:hosting-panel`, mode `0660`; config env `root:hosting-panel`, mode `0640`.
- Admin/user API bind `127.0.0.1:2087` và `127.0.0.1:2083`.
- Không mở thêm UFW rule; OpenSSH giữ nguyên. Không có hosting thử nghiệm còn lại trong managed root sau smoke test.
- Log unit/integration và E2E cơ bản ở server `/opt/hosting-native/verification.log`, E2E bổ sung recovery ở `/opt/hosting-native/smoke-verification.log`; bản local trong `.local/` được gitignore.
- Antigravity tham gia thực tế qua CLI `agy`, xây agent Linux và sửa các vấn đề marker/symlink theo review. Sub-agent bổ sung PostgreSQL integration tests; control plane và deployment được kiểm chứng chung.

## Giới hạn của bằng chứng

Đây là kiểm chứng mốc static trên một server phát triển. Chưa đo tải production, chưa chứng minh đầy đủ cách ly khi cung cấp shell/SFTP hoặc chạy mã khách hàng. Không có kết luận đã tương đương CloudLinux.

Chưa có React UI, runtime động, database cho khách hàng, email, backup production, quota disk/inode, downgrade over-limit, admin auto-login hoặc marketplace. PostgreSQL đang dùng ở đây là database nội bộ panel và test, không phải tính năng PostgreSQL hosting đã mở bán.
