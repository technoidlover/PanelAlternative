# Xác minh tên miền email bằng DNS TXT

04/12/2026. Đã triển khai control milestone `mail-domain-foundation` và giao diện Jupiter trên VPS phát triển. Chức năng này chỉ chứng minh quyền điều khiển DNS có thời hạn; không tạo mailbox hoặc bật gửi/nhận thư.

Cập nhật cùng ngày: [mailbox-foundation](mailboxes-verification.md) đã bổ sung mailbox riêng. Mutation proof vẫn trả200/201 đồng bộ, nhưng khi domain có mailbox present sẽ tạo thêm apply job và trả optional `job_id`; UI theo dõi job trước khi xác nhận native đã áp dụng. Các đoạn bên dưới mô tả nền tảng ownership ban đầu; chi tiết native ở báo cáo mới.

## API và quyền

`GET /api/v1/hosting-accounts/{id}/mail-domains` dùng scope hosting.read, admin global hoặc user đúng hosting. Mutation chỉ ở admin2087, credential global và scope hosting.mail_domains; browser giữ Origin/CSRF hiện hữu.

- POST collection `{hostname}` tạo bản ghi và challenge, trả201 `{mail_domain}`. Hostname phải là primary/alias website đang được gán cho cùng hosting; ASCII/punycode, không wildcard/IP/URL/trailing dot. Tên TXT gồm prefix không được dài quá253 ký tự.
- POST `/{mail_domain_id}/challenge` với `{expected_revision}` xoay nonce, xóa bằng chứng cũ, chuyển pending; cũng dùng để tạo lại challenge trên bản ghi revoked.
- POST `/{mail_domain_id}/verify` với `{expected_revision}` truy vấn TXT, trả200 khi khớp hoặc409dns_not_verified/503dns_unavailable. Lookup được giới hạn3giây; challenge hết hạn trong lúc lookup không được cấp bằng chứng.
- DELETE `/{mail_domain_id}` với `{expected_revision}` thu hồi, xóa nonce và thời gian bằng chứng; trả200.

Mutation đồng bộ, không tạo hosting job. Bắt buộc Idempotency-Key8..128 ký tự; dùng chung ledger phản hồi đồng bộ với gói và chống trùng key với hosting jobs. Cùng request trả lại status/body gốc, không chạy lại DNS hoặc đổi nonce; request khác dùng cùng key trả409. Response replay là xác nhận lịch sử, không phải quyền sở hữu hiện tại: UI đọc lại GET sau thao tác và backend tương lai phải đánh giá lại trước khi sử dụng.

## Hiệu lực và lifecycle

TXT name `_hosting-native-mail.<hostname>`, value `hosting-native-mail=<64 hex ngẫu nhiên từ crypto/rand>`. Đây là dữ liệu công khai để khai báo DNS, không phải credential đăng nhập. Challenge24giờ, bằng chứng7ngày từ lần xác minh thành công. Chỉ chấp nhận TXT khớp nguyên vẹn; không substring, trim hoặc ignore-case.

Trạng thái lưu pending/verified/revoked tách `ownership_verified` và `challenge_valid` tính theo thời gian DB hiện tại. Bằng chứng chỉ hợp lệ khi chưa hết hạn, web-domain còn present và account không deleting/deleted. Recheck DNS thất bại không gia hạn hoặc tạo bằng chứng mới; bằng chứng trước đó nếu còn hạn vẫn được giữ. Rotate/revoke xóa hiệu lực cũ. Không tự động renew DNS.

Create/verify cần hosting ready, không restrictions và không có job queued/running. Rotate/revoke cho phép ready/failed hoặc suspended khi idle; không cho deleting/deleted. Tối đa20 bản ghi chưa thu hồi,40 bản ghi gồm lịch sử. Khôi phục bản ghi revoked cũng kiểm tra giới hạn active; không cần tạo row trùng. Foreign key ghép(domain_id,account_id) bảo vệ cùng chủ sở hữu.

Alias website bị chặn xóa nếu còn mail-domain chưa revoke. Khi xóa hosting được nhận, bằng chứng có hiệu lực lập tức false theo lifecycle; completion có lease/attempt fencing mới xóa nonce và revoke metadata. Callback worker cũ không được thay đổi dữ liệu của lần chạy mới. Metadata không được gửi cho native agent hoặc Postfix ở mốc này.

## Giao diện

Admin có mục Xác minh tên miền email trong chi tiết hosting, chọn domain từ danh sách website thật. TXT name/value và expiry được hiển thị rõ. Rotate/revoke yêu cầu gõ đúng hostname. Khi kết quả chưa rõ, giữ request/revision/idempotency key để retry; khi lỗi DNS hoặc stale revision đã xác định, đọc lại trạng thái.

User2083 có công cụ Email → Xác minh tên miền email, chỉ xem bản ghi của mình. Không có form mutation. Bản ghi revoked có thao tác Tạo lại challenge ở admin; không tạo trùng từ dropdown. Trạng thái pending/verified không được trình bày như khả năng gửi thư. Capabilities API luôn mailboxes=false, delivery=false, sending=false.

## Kiểm chứng

- Go test ./... và go vet ./... local PASS. Linux control81 top-level tests PASS, gồm14 integration tests mới về mail domain. Log `/opt/hosting-native/control-maildomains-tests.log`. Positive DNS dùng resolver kiểm soát trong integration; không tuyên bố đã xác minh một domain khách hàng thật trên DNS công cộng.
- Kiểm tra exact-match, nonce/expiry, timeout/cancel, DNS retry, proof hết hạn và domain/account đã gỡ, cross-account/scope/IP, expected_revision race, shared idempotency, alias dependency, stale worker và cả create/reactivation capacity.
- Frontend83 tests và TypeScript/Vite build PASS. Test mới kiểm tra quyền read-only, proof/challenge, restored tombstone, giới hạn active/history, request status/body/CSRF/idempotency và không chấp nhận capabilities mailbox giả.
- Native `scripts/smoke-mail-domains-linux.py` PASS5 nhóm: create/replay và DNS công cộng negative cho .example.test; rotate/CAS và alias barrier; suspend/recovery; user own read-only và capabilities; cleanup account/nonce/proof. Log `mail-domains-smoke.log`. Lượt đầu helper thử parse body405 dạng plain-text như JSON; đã sửa test fixture để kiểm tra raw HTTP status và chạy lại trọn lượt thành công.
- Live Edge: admin tạo challenge cho hosting thửjupiterui01, TXT chưa tồn tại trả409 và không cấp bằng chứng; typed rotate/revoke/rechallenge rồi revoke. User xem được TXT và trạng thái nhưng không có input/select/textarea để sửa. Mobile390 có innerWidth=scrollWidth390, kể cả TXT dài. Ảnh đã xem trong output/playwright/mail-domains-*.png.
- Sau lượt browser, nhãn trạng thái/lỗi DNS được Việt hóa và ẩn revision nội bộ khỏi phần thông tin hiển thị; không thay đổi API hoặc luồng xác minh. Frontend tests/build chạy lại thành công.
- Hosting/UID/file/domain fixture đã xóa, metadata mail revoked và nonce rỗng. API key browser đã revoke; file secret tạm đã xóa; browser đóng. Các gói verify* của mốc gói trước vẫn inactive và giữ revision để audit.

## Triển khai và còn thiếu

Build bin/panel.maildomains, frontend; dùng `deploy/deploy-mail-domains.sh`. Node agent giữ bản SFTP, không thay trong mốc này. Source archive và docs trên VPS cần khớp bản hiện tại; không downgrade về worker trước snapshot/mail metadata.

Postfix vẫn reject mọi recipient và queue trống.04/12 kiểm tra từ máy ngoài: TCP22/80 kết nối được, TCP25 timeout; chưa xác nhận public SMTP/TLS end-to-end. Dovecot/IMAP/LMTP, mailbox/password, submission/sender ownership, MX/SPF/DKIM/DMARC, spam controls, mail quota/backup và lifecycle dịch vụ còn thiếu. Proof không thay thế các lớp này.

Threat model trước triển khai: [mail-domain-threat-model.md](mail-domain-threat-model.md). Các phát hiện về DNS-name length, global principal, reactivation capacity, deletion fencing và historical replay đã được xử lý/kiểm tra như trên. DNSSEC, resolver concurrency/cooldown và namespace dành riêng cho hostname hạ tầng chưa có; operator phải giữ hostname ACME/mail khỏi namespace website hosting.
