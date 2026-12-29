# Native SFTP foundation

Ngày03/12/2026, triển khai trên server phát triển150.95.105.71. OpenSSH9.6 của Ubuntu24.04, không Docker. Hợp đồng: [sftp-contract.md](sftp-contract.md).

## Phạm vi và truy cập

Mỗi hosting bật SFTP có sshd riêng, port loopback30000..39999 được cấp transaction/unique index, tách port ứng dụng20000..29999. Khóa ssh-ed25519, không mật khẩu; account Linux vẫn password-locked và nologin. Root sshd privilege-separation/chroot, internal-sftp chạy HP UID. Cả root auth/crypto và child nằm trong hosting.slice nên chia CPU/RAM/tasks với ứng dụng; file qua bind mounts dùng kernel disk/inode quota hiện có.

SFTP dev chưa nghe public hoặc có gateway. Operator cung cấp SSH tunnel; hp_USER không có shell và không tự mở tunnel. Client pin host public key/fingerprint lấy từ API/panel; test không dùng StrictHostKeyChecking=no. Mỗi hosting có host key riêng, private key root0600, không trả qua API. Các lần tắt/bật/key rotation giữ hostkey và port; chỉ xóa khi hosting deletion hoàn tất.

Jail root-owned chỉ có4 vùng public_html/app/private/tmp bind dữ liệu thật; không chứa config panel hoặc account marker. Symlink/hardlink protocol bị chặn; shell, password, forwarding và PTY bị vô hiệu trong config. PAM vẫn dùng cấu hình hệ thống, nhưng unit che DBus/systemd private socket để optional pam_systemd không chuyển session ra ngoài slice. Prototype và E2E đã xem cgroup của child thật. Không sửa SSH port22 hoặc PAM; checksum hai file không đổi.

## API và lifecycle

GET /api/v1/hosting-accounts/{id}/sftp trên hai port, hosting.read và own-account boundary. Desired enabled/port/key state tách applied available/running/hostidentity. Agent unavailable hoặc host identity không hợp lệ thì không giả trạng thái thành công; status_error hiển thị riêng.

Admin2087 scope hosting.sftp: POST /sftp {enabled}, POST /sftp/keys {name,public_key}, DELETE /sftp/keys/{id}. Cần idempotency và apply job/audit. User portal chỉ đọc. Max10 present keys/20 records, revoked fingerprint giữ chỗ trong account; cùng public key có thể được cấp rõ ràng cho account khác. API loại bỏ comment public key hợp lệ, không nhận private key/key options/command. UI yêu cầu dạng hai trường chuẩn. Thu hồi key cuối tự đặt enabled=false; cổng giữ đến deletion.

Bật/thêm key chỉ khi ready, unrestricted và idle. Tắt/revoke cho phép failed hoặc suspended khi idle. Apply dừng service trước đổi cấu hình để ngắt phiên cũ; suspend/quota error/over-limit và delete cũng dừng cả control group trước thao tác rủi ro. Full reconcile hiện có thể ngắt SFTP và khởi động lại app, chưa có cập nhật chỉ riêng từng phần. Chỉ desired state thay đổi khi nhận202; kết quả job/native state mới xác nhận việc áp dụng.

Service có RequiresMountsFor account volume; runtime app units cũng được bổ sung yêu cầu mount để tránh khởi động trên filesystem gốc khi volume chưa sẵn sàng. Không reboot trong mốc này.

## Tệp lớn và phục hồi

SFTP không bị budget8MiB/tệp hoặc32MiB của File API; vẫn bị hard quota theo gói. Đã truyền roundtrip12MiB thật. Panel vẫn không đọc/editor/download tệp lớn hơn8MiB, và không tăng upload budget cũ.

File list thêm version64hex cho regular single-link owned files, tính từ dev/inode/size/mtime/ctime/UID/GID/nlink, không đọc nội dung. DELETE files hỗ trợ expected_version thay cho expected_sha256, không cho gửi cả hai. Helper kiểm tra ownership/symlink/hardlink và stat lại trước unlink. Đây là optimistic metadata guard, không phải content hash hoặc CAS tuyệt đối với mọi ghi ngoài API. Tệp nhỏ giữ luồng SHA-256; UI tệp lớn dùng version, yêu cầu gõ đúng path. Vì thế có thể xóa tệp lớn khi quota đã dừng SFTP. Các tên/path hoặc object bị File API chặn vẫn tuân thủ policy hiện hữu.

## Kiểm chứng

Go test ./... và go vet ./... pass; Linux control55/node101 top-level tests pass, gồm key wire/options/private-key rejection, scopes/idempotency/port reservation, revoke/delete, forged hostidentity, root ownership/symlink/hardlink/permission guards, suspend-before-DB-failure và deletion recovery. Large-file version tests kiểm tra stale token, file>8MiB, ownership/link rules. Logs /opt/hosting-native/control-sftp-tests.log và node-sftp-tests.log.

scripts/smoke-sftp-linux.py qua8 nhóm trên node thật: hai hosting độc lập/hostkeys khác nhau, pinned known_hosts;12MiB upload/download và UID/usage; chroot traversal/cross-key/shell/password/forward/symlink/hardlink bị chặn; child cgroup thật; revoke ngắt transfer đang chạy, key cũ mất quyền, hostkey/port giữ nguyên; disable ngắt phiên; quota16MiB làm dừng SFTP và panel xóa file12MiB để hồi phục, vẫn giữ billing lock; delete dọn sessions/unit/jail/config/hostkeys/UID; SSH/PAM checksum giữ nguyên. Log /opt/hosting-native/sftp-smoke.log. Không gửi thư trong các kiểm tra này.

Frontend47 tests và build pass. Edge trên server thật: tạo uisftp01, thêm public key/bật SFTP bằng UI và đọc fingerprint thật; client truyền file12MiB qua SFTP. UI xóa ui-large.bin bằng expected_version, không có expected_sha256 hoặc request đọc content. User one-time login chỉ xem SFTP, không textbox, fragment được xóa. Thu hồi key cuối bằng typed confirmation làm native state Đã dừng. Đã xem desktop/admin-mobile/user-mobile tại output/playwright/sftp-live-*.png; mobile innerWidth=scrollWidth=390. Sau kiểm tra copy thông báo job được rút gọn, không thay đổi hành vi.

UI hosting/client private key fixture đã dọn, browser và tunnel đóng, browser API key đã revoke và file secret tạm xóa. Binary panel/agent và frontend index.html khớp SHA-256 local. Đã dùng subagent phần node/UI, nhưng các agent báo hết hạn mức trước bàn giao đầy đủ; parent tiếp nhận review, sửa, test và tích hợp. AGY weekly0% nên không giao lại yêu cầu không thể thực thi.

Kiểm tra cuối: không còn hosting active, Linux users hp_, SFTP unit active, jail/config/hostkey/client private key fixture, port reserve trên account đã xóa hoặc temporary sfplan. Các keys trên hosting đã xóa đều absent. DB roles/databases/manifests fixture cũng sạch, repquota chỉ UID0 cho volume metadata. Panel/agent/Nginx/MariaDB/tenant PostgreSQL active. verify-sftp-dev.sh và smoke script đã kiểm tra syntax; các lệnh tests/native smoke chạy trực tiếp như mô tả, không chạy lại wrapper để lặp toàn bộ suite.

## Triển khai

Build/upload panel.sftp và hosting-agent.sftp, frontend; dùng deploy/deploy-sftp.sh. Không dùng binary/script trước SFTP để downgrade node hiện tại. OpenSSH đã có sẵn, không cài lại hoặc reload SSH quản trị. Wrapper verify-sftp-dev.sh chạy trên dev fixtures, không chạy trên dữ liệu khách hàng. Các gói/password/MFA, public SFTP gateway, shell, backup và email đầy đủ còn trong backlog.

Tham khảo: [sshd_config](https://man.openbsd.org/sshd_config), [sftp-server](https://man.openbsd.org/sftp-server); các kết luận thực thi ở trên dựa trên kiểm tra native của phiên bản trên node.
