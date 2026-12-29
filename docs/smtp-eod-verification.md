# Kiểm tra quyền nhận thư ở cuối DATA

04/12/2026. Đã triển khai service Go `hosting-mail-policy` trên VPS phát triển, nối vào RCPT và END-OF-MESSAGE của SMTP staging127.0.0.1:2525. Public25 vẫn reject-all; không mở SMTP công khai, AUTH, submission hoặc gửi ra ngoài.

## Quyết định trước khi chấp nhận thư

Policy là bước cuối trong recipient restrictions, sau kiểm tra relay và mailbox của Postfix; cuối DATA dùng cùng Unix endpoint và policy_context. Mỗi policy connection lưu instance/sender, danh sách RCPT được chấp nhận, gồm cả lần lặp địa chỉ, tối đa50. END-OF-MESSAGE phải khớp số RCPT, sender/instance/context và trường recipient của giao dịch single/multi. Request mất trạng thái, sai cấu trúc, hết TTL hoặc lặp lại EOD đều không được chấp nhận.

Ngay trước DUNNO, một SQL statement xác minh lại tất cả địa chỉ duy nhất: mailbox present, đúng quan hệ hosting/domain, account ready, không restrictions/job active, có mail port, website domain present và proof verified còn hạn. Bất kỳ recipient nào không đủ điều kiện hoặc query lỗi đều trả451 cho toàn thư; không chấp nhận một phần ở EOD. Truy vấn join từ địa chỉ tham số vào hostname/local-part thay vì ghép cột để tìm kiếm, đếm DISTINCT địa chỉ; không đưa địa chỉ vào SQL text.

Đây là checkpoint xác minh mới sau upload, không phải transaction bao trùm PostgreSQL và SMTP250. Quyền vẫn có thể đổi sau checkpoint; thư đã được chấp nhận sau đó có thể phải defer ở transport/native. Không tuyên bố đã loại bỏ mọi race giữa hệ thống mail và control plane.

## Giới hạn và cách ly

Unix socket `/run/hosting-native-smtp/policy` root:postfix0660; server kiểm tra peer UID root/Postfix. Service chạy hostingpanel, không capability, private network, AF_UNIX, không đọc agent socket, config panel/mail, Maildir hoặc TLS private key. Vẫn dùng Linux/PG identity của control; identity chỉ đọc riêng còn trong backlog.

Frame tối đa16KiB/64 thuộc tính/2048 byte mỗi dòng; bỏ qua thuộc tính không dùng nhưng kiểm tra framing/UTF-8/control character, từ chối trùng tên. Tối đa32 connection,1000 request/connection, query2giây, write5giây. Transaction TTL120giây; mất connection hoặc daemon restart không dựng lại quyền từ trường single-recipient. Postfix max-idle/max-TTL có thể buộc kết nối lại; giao dịch bị mất context phải retry. Context cancellation đóng connection để service dừng mà không chờ read deadline.

Staging chỉ hỗ trợ đường DATA đã kiểm thử: tắt CHUNKING/BDAT, SMTPUTF8, AUTH và Milter; giới hạn message1MiB/50 người nhận. Null envelope sender được chấp nhận với recipient đủ điều kiện. Socketmap routing và LMTP riêng của mỗi hosting vẫn giữ nguyên.

## Queue

Đã cấu hình maximal_queue_lifetime/bounce_queue_lifetime1h, không gửi delay warning, retry60..300giây, queue scan60giây và queue_minfree256MiB. Đây là admission check dung lượng trống và thời gian retry được cấu hình; không đặt trước dung lượng hoặc cung cấp quota queue theo tenant. Queue bị giữ thủ công, daemon dừng, concurrent writers và lịch quét vẫn ảnh hưởng thời gian/dung lượng thực tế. DSN vẫn có thể sinh và lưu queue, outbound transport vẫn bị chặn. Chưa có full expiration/bounce drill1giờ.

## Kiểm chứng

- Go test/vet qua. PostgreSQL control89 test và mailroute10 nhóm test/seed qua trên Linux. Unit kiểm tra count/duplicate/replay, context/instance/sender mismatch, TTL/clock inject, DB error, frame bounds, multi-query connection và cancellation. Batch integration kiểm tra nhiều hosting, mailbox không có, active job, suspend/failed, proof expired và website bị gỡ.
- `verify-smtp-eod-dev.py`:6 nhóm qua — single/multi/duplicate RCPT và RSET; suspend giữa DATA chặn cả thư nhiều hosting, không giao một phần; rotate/expire proof sau RCPT; policy restart/mất socket/service; DB query timeout; mailbox bị xóa sau RCPT. Các thư bị từ chối không nằm trong inbox hoặc queue.
- `--protocol-only`: single/multi/duplicate/RSET, null sender và CHUNKING không được quảng bá/BDAT bị từ chối đã qua. Lần đầu verifier chỉ chấp nhận hai mã BDAT cụ thể nên báo sai; đã sửa kiểm tra permanent rejection phù hợp phiên bản Postfix, queue vẫn rỗng.
- `verify-smtp-eod-queue-dev.py`: dừng đúng native LMTP instance của fixture, nhận thư hợp lệ vào deferred queue, xác minh queue ID/header thuộc fixture, khôi phục bằng reconcile và chỉ `postqueue -i` đúng ID đó. Thư vào IMAP và queue rỗng; không flush/xóa toàn queue. Kiểm tra queue parameters và UID nobody không nối được policy socket. Đã sửa tên biến verifier làm che API key trong finally; fixture lần đầu được xóa bằng API với kiểm tra ownership, lần chạy lại cleanup qua.
- Installer nâng ledger5→7 file thành công; kiểm tra socket activation, public rejection, policy451 khi thiếu instance, framing và config trước khi commit. Native/frontend không đổi ở mốc này.
- `verify-smtp-eod-rollback-dev.py`: candidate policy dùng `/usr/bin/false` qua kiểm tra syntax nhưng không phục vụ được probe khi activation. Installer thất bại và khôi phục đủ7 file đã quản lý, committed ledger và cả4 unit; public25 vẫn reject-all. Source candidate đã trả về đúng byte ban đầu. Hồi quy routing6 nhóm cũ cũng qua dưới policy mới.

Fixture chỉ dùng `.smoke.test`, proof dương bằng SQL có kiểm soát cho tài khoản thử do verifier tạo, không phải bằng chứng DNS công khai. Password chỉ giữ trong memory; không gửi thư ra ngoài. Fixture data/UID/Maildir được xóa qua API; deletion fence không có secret vẫn giữ như thiết kế.

Log VPS: `control-eod-tests.log`, `mailroute-eod-tests.log`, `smtp-eod-install.log`, `smtp-eod-smoke.log`, `smtp-eod-protocol-tests.log`, `smtp-eod-queue-tests.log` trong `/opt/hosting-native`. Hồi quy routing cũ được ghi riêng ở `smtp-eod-routing-regression.log`.

Rollback runtime được ghi ở `smtp-eod-rollback-tests.log`; không phải chỉ mô phỏng local. Review độc lập của sub-agent trên policy/parser/cancellation/SQL không ghi nhận lỗi cụ thể trong phạm vi staging này.

AGY CLI đã được gọi theo yêu cầu trước đó. Lượt đọc file bị auto-deny quyền command ở headless; lượt cung cấp mã trực tiếp trả góp ý SQL một phần trước timeout. Đã áp dụng indexed joins và DISTINCT; schema hiện tại vốn đã có ràng buộc uniqueness. Đây không phải review/sign-off hoàn chỉnh của AGY. Sub-agent thường triển khai installer/unit độc lập; kiểm thử thực tế do parent thực hiện.

## Còn thiếu

Chống spam/virus, rate/abuse policy production, queue quota và retention/bounce drill đầy đủ, identity readonly riêng, public SMTP/IMAP, gửi xác thực/sender ownership, SPF/DKIM/DMARC/MX, webmail và backup/restore. Chưa kiểm thử reboot, clock rollback thật hoặc LMTP in-flight expiry. UI không thay đổi.

Chi tiết triển khai: [smtp-eod-contract.md](smtp-eod-contract.md). Tham chiếu Postfix [policy delegation](https://www.postfix.org/SMTPD_POLICY_README.html) và [tắt BDAT](https://www.postfix.org/BDAT_README.html).
