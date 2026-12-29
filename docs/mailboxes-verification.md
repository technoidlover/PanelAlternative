# Mailbox native: phạm vi và kiểm chứng

Cập nhật04/12/2026: [SMTP staging](smtp-routing-verification.md) đã bổ sung socket `lmtp-postfix` riêng0600 postfix:postfix để Postfix delivery agent chuyển thư thử nghiệm; socket `lmtp` cũ vẫn root-only. Các số liệu dưới đây là mốc mailbox ban đầu.

Mốc `mailbox-foundation` bổ sung mailbox Dovecot riêng theo hosting. Đây là bước thử nghiệm trên VPS phát triển; chưa bật SMTP nhận/gửi thư công khai, submission hoặc webmail.

## API và quyền

GET `/api/v1/hosting-accounts/{id}/mailboxes` cần `hosting.read` trên cả hai role; credential gắn hosting chỉ đọc chính hosting đó. Mutation chỉ có trên admin2087, yêu cầu credential toàn cục với scope `hosting.mailboxes`:

- POST collection: `{mail_domain_id,local_part,password}`.
- POST `/{mailbox_id}/password`: `{password,expected_revision}`.
- DELETE `/{mailbox_id}`: `{expected_revision}`.

Mutation trả202 với job_id. Bản ghi mục tiêu đã thay đổi chưa chứng minh dịch vụ native đã áp dụng; đọc job và trạng thái `applied`. Password/hash không xuất hiện trong GET, job, audit hoặc response. Mật khẩu12..128 byte ASCII33..126, không dấu cách; tên local lowercase1..64 ký tự `[a-z0-9][a-z0-9._-]*`, không hai dấu chấm liên tiếp hoặc dấu chấm cuối; địa chỉ tối đa254 byte. Tối đa20 mailbox hiện hữu và40 bản ghi kể cả lịch sử; địa chỉ đã xóa chưa cho khôi phục/tạo lại.

Tạo mới cần hosting ready, không restrictions/job đang chạy, domain thuộc hosting và bằng chứng TXT còn hạn. Đổi mật khẩu/xóa cho phép hosting ready/failed kể cả suspend/quota blocked khi idle. Xóa là purge dữ liệu sau khi worker áp dụng thành công. Revision chống thao tác dựa trên bản ghi cũ.

## Mật khẩu và idempotency

Argon2id với salt ngẫu nhiên16 byte, digest32 byte, memory64MiB,3 vòng,1 lane; lưu PHC có prefix `{ARGON2ID}` tương thích Dovecot. Tối đa hai tác vụ hash đồng thời trong mỗi control process; vượt mức trả503, chưa tạo ledger/job. Không đưa plaintext vào argv/env hoặc log. Request body và state form chỉ tồn tại tạm thời trong bộ nhớ; Go/JavaScript không bảo đảm xóa mọi bản sao khỏi heap.

Fingerprint idempotency cho POST chứa mật khẩu dùng HMAC-SHA256 khóa bằng credential đang xác thực, thay vì SHA nhanh trên password body. Snapshot database không đủ làm oracle đoán plaintext qua ledger. Retry cần cùng nội dung, idempotency key và credential/phiên hiện tại. Dùng lại key sau khi thay cookie/session có thể trả409; đọc lại trạng thái trước khi phát hành yêu cầu mới. Không đổi cơ chế namespace/ledger của các mutation trước đó.

## Native boundary

Dovecot2.3 chạy instance riêng trong slice hosting, IMAPS chỉ127.0.0.1 port40000..49999; operator dùng SSH tunnel. Listener LMTP là Unix socket root-only0600, chưa kết nối Postfix. Không PAM/system-password, master password, Sieve, catch-all hoặc gửi thư. TLS dùng lineage `hostingmail.minhtech.com.vn`; dịch vụ Dovecot mặc định và socket mặc định vẫn masked.

Maildir nằm trong `/srv/hosting-native/accounts/<username>/mail/<mailbox_id>` với UID hosting, cùng volume quota ext4. Tổng quota disk/inode bao gồm Maildir; chưa có quota/meter riêng từng mailbox, database vẫn ngoài filesystem quota. Trường cũ `mail_accounting:false` biểu thị thiếu telemetry mail riêng, không khẳng định Maildir nằm ngoài quota. Khi quota làm dừng IMAP, admin cần xóa mailbox hoặc operator xử lý để giải phóng dung lượng; user chưa có luồng expunge recovery qua panel.

File API và SFTP không xuất thư mục mail; runtime systemd ẩn mail/config/runtime paths. Maildir dùng chung UID với ứng dụng trong cùng hosting: chưa phải cách ly process/UID giữa website và email của chính khách hàng đó. Không tuyên bố tương đương CageFS/LVE.

## Lifecycle và hạn quyền sở hữu

Mỗi job mới tăng `accounts.node_generation`, gửi cùng generation tới node. Root-owned manifest ràng buộc account incarnation, generation và digest cấu hình; từ chối replay cũ hoặc cùng generation nhưng khác cấu hình. Tombstone không chứa hash mật khẩu được giữ sau xóa để chặn job cũ hồi sinh dịch vụ. Job lease/attempt fence của control vẫn áp dụng cho completion.

Node cấu hình từ trạng thái proof lưu bền và deadline tuyệt đối; retry không thay fingerprint chỉ vì thời gian trôi. Rotate/revoke/renew proof có mailbox hiện hữu tạo apply job trong cùng transaction. Hết hạn được timer systemd tuyệt đối ngắt toàn bộ instance; startup guard chặn restart khi hết hạn/deny/tombstone hoặc quota/ownership không xác minh được. Worker theo dõi expiry để reconcile và chỉ mở mailbox còn đủ proof. Nếu nhiều domain có hạn khác nhau, instance dừng ở hạn sớm nhất; sau reconcile có thể mở lại các domain còn hạn. Đồng hồ hệ thống phải đúng; chưa có kiểm chứng toàn bộ trường hợp clock rollback/reboot/crash và LMTP đang giao dịch.

## Bằng chứng kiểm thử

- Local Go test/control và vet đã qua; integration PostgreSQL thật trong schema tách biệt đã qua tạo/đổi/xóa, RBAC/IP, cross-account, proof rotation/expiry queue, secret redaction và HMAC ledger.
- Bootstrap Ubuntu24.04 đã chạy thành công, xác nhận ARGON2ID, quota volume và lineage TLS; giữ global Dovecot masked, Postfix reject-all, không mở firewall mới.
- Linux root node suite:114 test qua; PostgreSQL control suite:87 test qua. Frontend91 test qua, TypeScript/Vite build qua; `go test ./...` và `go vet ./...` qua.
- Native E2E6 nhóm qua: provisioning/UID quota và namespace PHP không đọc được Maildir; sai password bị từ chối; một thư synthetic LMTP nội bộ đọc được qua IMAPS với TLS xác minh hostname; reset ngắt phiên cũ và từ chối password cũ; suspend/unsuspend; timer tuyệt đối ngắt phiên và guard từ chối khi control/worker đã tắt; purge sau hết proof. Fixture được xóa bằng API.
- Bổ sung kiểm tra thật: LMTP trả550 cho recipient không tồn tại; UID hosting không kết nối được socket root-only; hook certificate refresh không hồi sinh instance suspended. Hook cũng chạy được khi có instance active và tombstone của các fixture đã xóa. Đây là refresh cùng certificate hiện tại, chưa phải thử cấp certificate mới hoặc full renewal drill của Dovecot.
- UI trên backend thật: tạo `qa`, reset, typed-confirm delete lên revision3/absent, password field được xóa; user2083 không có form mutation; viewport390px không tràn ngang. Có kiểm thử browser mocked riêng cho retry/job gating. Ảnh `output/playwright/mailboxes-live-admin.png` và `mailboxes-live-user-mobile-viewport.png`; ảnh element chụp cả section có thể lặp sticky header, dùng ảnh viewport để xem mobile.

Trong lần kiểm thử đầu, phát hiện và sửa umask0027 biến mail root0711 thành0710, tùy chọn passdb `blocking` không hợp Dovecot2.3, guard chạy trong filesystem sandbox không nhìn được quota mount/device và metadata Dovecot `dovecot-uidvalidity.*` có mode0444 hợp lệ. Startup guard dùng prefix systemd `+` để kiểm tra host thật với quyền root trước khi dịch vụ Dovecot vào sandbox; chỉ guard được hưởng ngoại lệ này. Purge vẫn từ chối symlink, hardlink, owner khác và file group/other-writable hoặc executable; metadata readonly được chấp nhận dưới directory0700. Verifier dùng flock để ngăn chạy chồng khi có bước tắt worker.

Log trên VPS: `/opt/hosting-native/control-mailboxes-tests.log`, `node-mailboxes-tests.log`, `mailboxes-install-rerun.log`, `mailboxes-smoke.log`, `mailboxes-boundaries.log`. Public Postfix vẫn reject-all và queue rỗng; không gửi thư ra ngoài. Chưa có kiểm thử public SMTP thành công hoặc native reboot/clock rollback/in-flight LMTP expiry.

Verifier `deploy/verify-mailboxes-dev.py` chỉ tạo fixture `.smoke.test`, dùng SQL có kiểm tra account/hostname để thiết lập proof dương có kiểm soát; không giả nhận đã xác minh DNS công khai. Chỉ chuyển một thư synthetic qua LMTP Unix tới mailbox cục bộ, không gửi mail bên ngoài. Fixture được xóa bằng API trong finally.

## Phần tiếp theo

Public IMAP/gateway, SMTP recipient routing/sender ownership, submission/auth, chống spam, SPF/DKIM/DMARC/MX, aliases/forwarding, webmail, backup/restore và mail quota riêng còn thiếu. Chỉ bật transport công khai sau khi có kiểm thử các lớp này. Bootstrap chi tiết: [mailboxes-native-contract.md](mailboxes-native-contract.md). PHC/passwd-file tham chiếu tài liệu [password schemes](https://doc.dovecot.org/2.3/configuration_manual/authentication/password_schemes/) và [passwd-file](https://doc.dovecot.org/2.3/configuration_manual/authentication/passwd_file/) của Dovecot.
