# Tenant panel password — 05/12/2026

Đã triển khai backend và frontend cho mật khẩu user2083 trên VPS phát triển150.95.105.71. Email vẫn tạm gác; không thay đổi firewall hoặc public listeners. Admin2087 vẫn đăng nhập bằng API key/link một lần. Các listener panel tiếp tục loopback TLS.

## Phạm vi

- Đăng nhập bằng username hosting, không dùng email liên hệ; hai hosting có thể chung email và có credential riêng.
- Admin có scope hosting.panel_passwords đặt/reset/tắt bằng API hoặc giao diện Jupiter. Các thao tác trả200 đồng bộ, dùng revision và Idempotency-Key; không phụ thuộc hàng đợi node.
- User tự đổi tại Phiên làm việc, bắt buộc mật khẩu hiện tại và CSRF. Thành công204 xóa cookie/phiên local và yêu cầu đăng nhập lại.
- Argon2id64MiB/t3/p1, salt16/hash32;16–128 ký tự ASCII33–126, không trim/normalize. Không dùng password này cho SSH, Linux user, DB hoặc mailbox.
- Giới hạn IP10 lần/phút;5 lần sai khóa credential60giây. Session luôn kiểm tra revision/enabled/lifecycle; reset/đổi/tắt thu hồi mọi phiên user và link chưa dùng của hosting. API keys độc lập không bị thu hồi. Tắt password không ngăn admin cấp link mới.
- Lỗi đăng nhập chung, dummy KDF cho tài khoản không hợp lệ. Chỉ cookie user Secure/HttpOnly/Strict30phút; không dùng token cookie qua Bearer hoặc cổng admin. Quyền phiên mật khẩu cố định hosting.read/files.read/files.write.

## Kiểm chứng

- Go toàn bộ package và go vet đạt trên máy phát triển; binary test control chạy bằng UID hostingpanel trên PostgreSQL test riêng:105 nhóm PASS. Log VPS `/opt/hosting-native/panel-password-control-test.log`.
- Frontend112 tests PASS, TypeScript/Vite build đạt; bundle index-CpdpXvzw.js.
- Script `deploy/verify-panel-password-dev.py`:7 nhóm HTTPS native PASS. Bao gồm shared-email/cách ly hai hosting, file write/CSRF, chặn cross-port/Bearer, reset thu hồi mật khẩu/cookie/link cũ, tự đổi/tắt, lockout và reset phục hồi, sai Origin, KDF đồng thời và cleanup. Log VPS `/opt/hosting-native/panel-password-native-smoke.log`.
- Sáu lượt đăng nhập tài khoản không tồn tại đồng thời xác nhận cả401 và503 theo ngân sách KDF. Không tăng oom_kill; memory.peak142897152bytes, khoảng136.3MiB, dưới MemoryMax256MiB. Chia sẻ semaphore2slot với mailbox; systemd đặt GOMEMLIMIT160MiB. Đây là kiểm tra tải giới hạn, chưa phải benchmark production.
- Playwright Chrome chạy app thật với API fixture cục bộ, không đưa key/token VPS vào browser: đăng nhập sai/đúng, không echo lỗi nhạy cảm, xóa ô password sau submit, user đổi và về login không gọi logout bổ sung, admin reset lỗi503/thử lại giữ nguyên body+Idempotency-Key, disable, admin login chỉ API key/token. Không ghi localStorage/sessionStorage, không có pageerror. Các503 của chức năng ngoài fixture được chủ động mô phỏng.
- Kiểm tra viewport390/900/1440px không tràn ngang; xem ảnh trong output/playwright/panel-password-user-*.png và panel-password-admin.png. Fixture/setup và actions tại web/tests/browser/panel-password*.cjs, chạy lần lượt với playwright-cli run-code --filename trên Vite127.0.0.1:5244.
- Full Go integration có kiểm tra retry HMAC không lưu password plaintext trong ledger, scope riêng, phiên cố định quyền, race reset/self-change và lifecycle deletion. Hai hosting smoke đã xóa; verifier bị xóa khi worker hoàn tất deletion.

## Giới hạn còn lại

Chưa có mật khẩu admin2087, MFA, tự khôi phục qua email, thay đổi chính sách password hoặc giao diện quản lý lockout riêng. Lockout chống đoán mật khẩu nhưng người biết username có thể gây khóa tạm thời; vận hành reset được để mở lại. Chưa benchmark tải hỗn hợp mailbox/password production. Schema hiện dùng migration lặp an toàn của dự án, chưa có migration ledger tổng quát. Các bước HTTPS thật được kiểm tra qua script; kiểm tra UI dùng fixture, không phải browser E2E trên VPS.

AGY đã review thiết kế phạm vi mật khẩu; các điểm về bộ nhớ KDF, dummy hashing, lockout, ràng buộc cookie/revision và deletion race đã được đưa vào implementation/test. Hai subagent thực hiện backend/frontend đến giới hạn phiên; phần tích hợp và kiểm chứng hoàn tất trong phiên chính. Hợp đồng chi tiết tại [panel-password-contract.md](panel-password-contract.md).
