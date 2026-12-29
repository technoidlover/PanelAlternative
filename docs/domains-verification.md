# Native domain foundation

Ghi nhận mốc domain trước đây. Server hiện ở native-sftp-foundation, dùng deploy-sftp.sh khi cập nhật. Xem [sftp-verification.md](sftp-verification.md); domain aliases và các giới hạn bên dưới vẫn áp dụng.

Triển khai ngày03/12/2026 trên server phát triển150.95.105.71. Mốc này thêm HTTP hostname alias phục vụ cùng website/runtime/document root với hostname chính; chưa có website riêng theo từng domain, DNS zone, redirect, xác minh quyền sở hữu, website TLS hoặc ACME. Hợp đồng: [domains-contract.md](domains-contract.md).

## Namespace và API

hosting_domains giữ tên chung cho primary và alias, UNIQUE(hostname). Migration backfill primary của cả hosting đã xóa; phát hiện tên đã thuộc account khác thì abort transaction, không chiếm tên. Tạo hosting ghi account, primary reservation và job trong cùng transaction. Hai request alias/primary chạy đồng thời chỉ một request thành công, bên còn lại409 và không để account/job mồ côi.

GET /api/v1/hosting-accounts/{id}/domains cần hosting.read trên cả hai port; user chỉ xem hosting của mình, tenant khác404. POST cùng path và DELETE /{domain_id} chỉ trên admin2087, cần hosting.domains; hosting-bound key vẫn chỉ được cấp hosting.read và file scopes như trước, không mở rộng quyền user. Body tạo {"hostname":"www.example.test"}, chuẩn hóa chữ thường ASCII; punycode có thể nhập, không tự chuyển Unicode. Từ chối wildcard/IP/port/URL/whitespace/trailingdot/TLD toàn số hoặc ký tự injection. Không nhận docroot/upstream tùy ý.

Mutation cần Idempotency-Key và dùng apply job/audit. Tạo alias chỉ khi ready, không hạn chế và không có job; xóa alias được khi ready/failed/suspended nếu rảnh. Primary không được xóa riêng. Giới hạn20 alias present,40 alias records gồm absent; primary không tính. Đây là giới hạn kỹ thuật, chưa cấu hình theo gói.

Xóa alias chỉ chuyển desired state absent; xóa hosting chuyển toàn bộ domain sang absent sau khi node delete/probe thành công. Tên vẫn giữ chỗ, không tái sử dụng hoặc chuyển nhượng trong mốc này. API409 generic không lộ account đang giữ tên. DNS/TLS/ownership capabilities trảfalse, không hiển thị đã xác minh.

## Agent và readiness

Worker gửi aliases sorted chỉ gồm present, bỏ field khi rỗng để tương thích payload cũ. Agent kiểm tra tối đa20, duplicate/primary collision và hostname trước tác động OS. Một vhost root-owned/account chứa server_name primary+aliases cho static/PHP/Node/Java/.NET và mọi đường suspend/quota lỗi. Không tạo file theo domain hoặc đổi ownership/deletion marker chính.

Thay đổi alias hiện dùng full reconcile. Với PHP/Node/Java/.NET đang chạy, service ứng dụng có thể khởi động lại; chưa có apply chỉ thay routing. Ứng dụng có cấu hình AllowedHosts/virtual-host riêng cần cho phép hostname mới. Alias không tự sửa cấu hình ứng dụng.

Nginx-t/reload lỗi giữ config trước; warning conflicting server name cũng là lỗi dù nginx exit0. Đây là cách tránh job thành công trong khi Nginx bỏ qua tên trùng cấu hình ngoài panel. Probe primary và từng alias present/absent/deleted kiểm tra header routing; tổng probe phase giới hạn10 giây, nằm trong lease2 phút. Alias chưa phục vụ đúng hoặc chưa gỡ routing thì job chưa thành công.

## Kiểm thử đã thực hiện

Go test ./... và go vet ./... pass. Linux control52 và node85 top-level tests pass. Bao gồm primary backfill/replay/collision abort, concurrent primary/alias namespace, scope/idempotency/capacity/tombstone, payload và all-domain probes; agent validation/all5-runtime render, suspend/quota failures, config/runtime rollback và warning exit0. Logs /opt/hosting-native/control-domains-tests.log, node-domains-tests.log.

Frontend40 tests và TypeScript/Vite build pass. Local browser fixture web/tests/browser/domains.cjs dùng API mock rõ ràng để kiểm tra retry/conflict/permissions/job blocking/keyboard và mobile. Không dùng fixture đó làm bằng chứng Nginx/kernel hoạt động.

Kiểm tra riêng bằng Edge với API/server thật: tạo uidom01, upload domains-proof.html, thêm www.uidom01.example.test qua form →202 và job thành công; primary/alias trả cùng DOMAINS_UI_WORKS qua HTTP loopback Host. Xóa alias bằng nhập chính xác tên →202, record absent và nút xóa biến mất; alias trả404, primary vẫn trả file. User one-time login xem domain/alias, không có textbox hay nút xóa, fragment token được dọn. Đã xem ảnh desktop, admin mobile và user mobile tại output/playwright/domains-live-*.png; mobile innerWidth=scrollWidth=390.

Hosting UI đã xóa, browser/tunnel đã đóng, test key đã revoke và file secret tạm local/server đã xóa.

## Native E2E và trạng thái cuối

scripts/smoke-domains-linux.py đã chạy thành công12 nhóm trên binary mới. Tạo hai hosting riêng, scope/tenant/read-only, invalid input/canonicalization/punycode, idempotency, alias/primary/new-account collisions và generic errors. Cùng file/header được phục vụ qua primary/aliases khi static→PHP→Node, Nginx-t pass và chỉ có một vhost root-owned/account.

Native UID ghi đến EDQUOT inode, aliases cùng web503; xóa dữ liệu phục hồi riêng disk_over_limit và giữ billing. Hạ gói inode từ8192 về128 khi có160 file cũng khóa đúng aliases, phục hồi giữ admin_suspended. Xóa alias khi suspend gỡ routing, primary/tenant khác không đổi. Xóa hosting gỡ tất cả aliases/vhost/service/user và giữ reservation absent. Thử qua API thật hai vòng20 aliases: chạm20 present bị chặn, xóa tạo lại để đạt40 records, xóa thêm vẫn không mở lại history capacity. Audit domain.create/domain.delete có ghi nhận. Log /opt/hosting-native/domains-smoke.log.

Đã điều chỉnh script kiểm thử theo contract hiện hữu: hosting-bound key chỉ có read/file scopes, bị revoke khi xóa account nên trả401; method405 của Go mux có thể là plain text; monitor quota có thể queue job giữa wait_idle và mutation. Chỉ retry409 busy với đúng thông báo lifecycle trong tối đa45 giây, giữ nguyên body/idempotency key, không retry namespace/capacity conflicts hoặc nới rate limit. Những lần fixture lỗi trước đều chạy cleanup; kết quả12 nhóm là lượt đầy đủ sau chỉnh helper.

Suite này bao gồm hồi quy PHP/Node và quota trên đường có aliases; các standalone smoke cũ được giữ trong wrapper dev nhưng không chạy lặp lại toàn bộ trong mốc này. Không thay đổi engine DB hoặc File API; E2E dùng File API thật để upload nội dung/ứng dụng.

Kiểm tra cuối xác nhận không còn hosting active, Linux users hp_, DB roles/databases/manifests, smoke keys chưa revoke, temporary quota plans hoặc thư mục hosting fixture. Mọi primary reservation khớp account và domain của hosting đã xóa đều absent. repquota chỉ còn UID0 cho metadata volume. Panel/agent/Nginx/MariaDB/tenant PostgreSQL active, nginx-t pass, agent báo5 runtimes và disk_quota_enforced=true. Binary panel/agent và frontend index.html có SHA-256 khớp bản local.

## Phân công và triển khai

Đã gọi AGY CLI để giao scripts/smoke-domains-linux.py, nhưng AGY trả RESOURCE_EXHAUSTED/Individual quota reached; agy usage xác nhận Gemini weekly remaining0%. Các model CLI hiện cung cấp đều thuộc nhóm Gemini. AGY không hoàn thành script trong mốc này. Đã giao lại cho subagent viết E2E; các subagent khác xử lý node/UI, parent xử lý control, tích hợp, review và chạy server.

deploy/deploy-domains.sh dùng panel.domains/hosting-agent.domains, dừng API cũ trước migration để không tạo primary thiếu reservation trong lúc backfill. Nếu migration lỗi, khởi động lại cặp binary cũ; không tự rollback dữ liệu sau khi nâng cấp thành công. Không downgrade sang binary trước domains sau khi đã dùng namespace mới. deploy/verify-domains-dev.sh là wrapper dev cho Linux tests và smoke tuần tự, giữ rate limit và nghỉ60 giây giữa suite. Chưa phải installer/upgrade production.
