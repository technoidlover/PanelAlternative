# Nhận thư SMTP staging qua Postfix và Dovecot

Cập nhật04/12/2026: [mốc cuối DATA](smtp-eod-verification.md) đã bổ sung policy xác minh lại toàn bộ recipient, xử lý context loss và cấu hình queue staging. Các đoạn bên dưới mô tả mốc routing trước đó.

04/12/2026. Đã triển khai luồng nhận thư thử nghiệm ở **127.0.0.1:2525** trên VPS phát triển. SMTP DATA qua Postfix queue, chuyển qua LMTP riêng và đọc được từ mailbox bằng IMAPS. Chưa bật nhận thư SMTP công khai: TCP25 vẫn reject-all; AUTH, submission, gửi ra ngoài và webmail chưa có.

## Thành phần mới

`cmd/hosting-mail-router` là service Go dùng Unix socket activation của systemd. Socket `/run/hosting-native-smtp/socketmap` root:postfix0660, peer credentials chỉ cho root hoặc UID Postfix. Service chạy hostingpanel, private network, chỉ AF_UNIX, không capability; ẩn đường dẫn agent socket, config panel/mail, Maildir và TLS private key. Database qua Unix socket riêng của control plane; chưa tách Linux/PG identity chỉ đọc riêng cho router.

Ba bảng socketmap lấy trạng thái PostgreSQL hiện tại, không cache phản hồi:

- `domains`: chỉ domain website present có proof verified còn hạn, hosting chưa deleting/deleted. Suspend vẫn giữ domain thuộc hệ thống để không biến địa chỉ thành đích relay.
- `recipients`: mailbox present, account ready, không restriction/job queued/running, có mail port và proof hiện còn hạn. Known mailbox chưa đủ điều kiện hoặc lỗi truy vấn trả TEMP; mailbox không tồn tại/đã xóa trả NOTFOUND.
- `transport`: cùng điều kiện recipient, trả đúng `lmtp:unix:/run/hosting-native-mail/<username>/lmtp-postfix`; không có route theo domain, wildcard hoặc đường dẫn do caller cung cấp.

Input ASCII có giới hạn, exact lowercase local/domain và không plus-address; netstring tối đa512 byte, tối đa100 query/connection và32 connection đang xử lý, query context2giây, read10/write5giây. Lỗi không lộ SQL hoặc credential.

Socket Dovecot `lmtp-postfix` riêng,0600 postfix:postfix, cho delivery agent đáng tin cậy. Socket `lmtp` cũ vẫn root-only0600. Runtime website không thấy các đường dẫn mail/run tương ứng. Đây không phải endpoint LMTP cấp cho khách hàng.

## Giới hạn staging và queue

Chỉ listener127.0.0.1:2525 dùng relay policy `reject_unauth_destination` và kiểm tra đúng mailbox. Không tin localhost để relay ra ngoài; không AUTH/XCLIENT/XFORWARD/SMTPUTF8, không catch-all hoặc alias. Staged message tối đa1MiB. TLS giữ certificate `hostingmail.minhtech.com.vn` và kiểm tra hostname trong smoke test.

Không có route hợp lệ thì fallback virtual transport là `error:5.1.1 Unknown native mailbox`. Lookup outage vẫn TEMP nên không biến lỗi database thành kết luận mailbox không tồn tại. Default/relay transport dùng retry và đã bỏ SMTP/relay Unix network delivery daemon. Vì thế message/DSN có thể nằm lại queue, nhưng không có đường gửi SMTP ra Internet. Không được tự ý flush/xóa toàn bộ queue.

Trạng thái có thể thay đổi giữa RCPT, DATA và delivery. Thư đã được Postfix nhận có thể phải defer sau suspend/revoke/expiry; đây chưa phải kiểm tra proof ở cuối DATA. Không tuyên bố mọi giao dịch đang chạy bị hủy đúng lúc API mutation được nhận. Native timer/guard và LMTP kernel quota vẫn áp dụng ở phía mailbox. Postfix queue ở ngoài quota UID hosting; chưa có quota queue theo tenant, chống spam hoặc chính sách bounce/retention hoàn chỉnh. Vì các giới hạn đó, không mở listener staging ra public hoặc dùng mốc này làm mail production.

## Kết quả thực tế

- Go test/vet qua. Linux control88 test, node114 test và mailroute5 nhóm test/seed qua, gồm parsing bounds, nhiều query trên một connection, chống response injection và eligibility SQL.
- `verify-smtp-routing-dev.py`:6 nhóm qua — public25 từ chối kể cả recipient hợp lệ; staging từ chối unknown/plus/external relay và không AUTH; STARTTLS/DATA→queue→LMTP→IMAPS; suspend/unsuspend; router outage fail closed và socket activation phục hồi; UID kernel EDQUOT thực tế làm SMTP defer rồi tự mở lại sau xóa file thử; rotate proof chặn recipient. Một thư synthetic chỉ gửi tới `.smoke.test` của fixture.
- `verify-smtp-isolation-dev.py`: hai hosting cùng local-part info nhận riêng đúng inbox; đăng nhập chéo instance thất bại. Lock bảng ownership trong transaction thử làm router query timeout trả4xx, giải phóng lock rồi phục hồi; không tắt PostgreSQL chung hoặc sửa dữ liệu bằng thử nghiệm lock.
- `verify-smtp-routing-config-dev.py`: installer từ chối manual drift mà không ghi đè, khôi phục nguyên byte file fixture; UID nobody không nối được routing socket; SIZE vượt1MiB bị552 trước DATA, EHLO không AUTH/SMTPUTF8.
- Installer chạy lần đầu và rerun thành công. Đã sửa mkdir chịu umask077 bằng chmod trên directory mới; fallback retry ban đầu làm unknown recipient trả450, đổi sang error fallback để unknown trả550 trong kiểm thử thật. Public policy không thay đổi.

Log VPS: `/opt/hosting-native/smtp-routing-install.log`, `smtp-routing-install-final.log`, `smtp-routing-smoke.log`, `smtp-routing-isolation.log`, `smtp-routing-config-tests.log`, `control-smtp-tests.log`, `node-smtp-tests.log`, `mailroute-tests.log`. Fixture hosting/Maildir/UID và file fill quota được xóa bằng luồng kiểm thử. Queue kiểm tra rỗng, không gửi thư ra ngoài. Frontend không thay đổi ở mốc này.

## Vận hành và phần còn thiếu

Installer lưu ownership marker, backup và hash/mode/UID/GID các file quản lý; từ chối drift và rollback phần thay đổi của chính transaction. Không chạy lại bootstrap SMTP/mailbox cũ sau mốc này vì chúng yêu cầu routing maps rỗng. Quy trình và config chi tiết: [smtp-routing-contract.md](smtp-routing-contract.md).

Tiếp theo: chống spam/rate/queue policy, recipient/proof recheck ở cuối DATA, public SMTP/IMAP, gửi xác thực và sender ownership, SPF/DKIM/DMARC/MX, aliases/forwarding, webmail, quota queue/mailbox và backup/restore. Chưa có kiểm chứng internet SMTP thành công, full queue-retention/bounce drill, reboot, clock rollback hoặc in-flight LMTP expiry.

Tài liệu giao thức: Postfix [socketmap](https://www.postfix.org/socketmap_table.5.html), [transport](https://www.postfix.org/transport.5.html), [virtual domains](https://www.postfix.org/VIRTUAL_README.html).
