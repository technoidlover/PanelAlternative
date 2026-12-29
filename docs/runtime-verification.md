# Kiểm chứng native-php-node-foundation

Đây là bằng chứng mốc PHP/Node trước đây. Server hiện có thêm Java21/.NET10 và quota; xem [managed-runtime-verification.md](managed-runtime-verification.md) và dùng deploy-managed-runtimes.sh khi cập nhật node hiện tại.

Ngày 02/12/2026, server phát triển 150.95.105.71, Ubuntu 24.04, systemd 255 và cgroup v2. Antigravity thực hiện phần node agent; control plane, tích hợp và kiểm thử server được review riêng.

## Chức năng

- PHP 8.3 qua FPM master riêng chạy bằng UID hosting; Node 24 qua service systemd riêng. Cả hai nằm trong slice của hosting, không chạy ứng dụng bằng root.
- Catalog lấy tình trạng binary thật qua Unix socket. Admin chọn runtime/version và Node entrypoint trong app/; không nhận shell command hoặc upstream URL tùy ý.
- Node port 20000–29999 cấp trong transaction PostgreSQL, giữ cả khi chuyển runtime để tránh tái cấp trước khi process cũ dừng; chỉ giải phóng sau xóa thành công.
- Suspend dừng và disable service; unsuspend bật lại; đổi gói cập nhật slice; xóa dọn service/config/process/user và port. Nội dung ứng dụng được giữ khi chuyển runtime.
- Mount namespace che hosting khác, cấu hình panel và socket agent. PHP session lưu trong private/; log FPM ở private/php-fpm.log. PHP và Node chỉ kết nối loopback trong mốc này.
- Nginx không phục vụ mã PHP khi chuyển sang static; PHP chỉ chạy file .php tồn tại. Header trạng thái từ ứng dụng bị loại bỏ để không giả mạo readiness.

## Kiểm thử

`scripts/smoke-runtimes-linux.py` tạo tên tài khoản ngẫu nhiên và dọn qua API. Kiểm tra catalog, HTTP thực tế, UID và cgroup từ /proc, đọc chéo filesystem, panel secret, egress, MemoryMax sau đổi gói, suspend/unsuspend, PHP session và xóa tài nguyên.

Chính sách IPAddressDeny được kiểm tra qua systemd; kết nối Internet của fixture không thành công. cgroup IP filtering có thể bỏ packet nên timeout là kết quả hợp lệ, không chỉ EPERM/EACCES. Fixture giới hạn phép thử mạng ở 200ms để không vượt probe HTTP 1 giây. Đây chưa phải kiểm thử toàn diện network isolation.

Các bộ Go chạy cục bộ và bằng test binary Linux, gồm integration PostgreSQL trong database test riêng; không dùng database production cho fixture SQL. Frontend: 7 tests, TypeScript và Vite build. Kết quả Linux lưu tại /opt/hosting-native/control-runtime-tests.log, node-runtime-tests.log và runtime-smoke.log.

Kết quả cuối: 30 Go tests control plane và 33 tests node pass trên Linux; 2 tests dành cho non-Linux được skip đúng nền tảng. Runtime E2E qua 10 nhóm kiểm tra, static regression qua 9 nhóm. Tài khoản thử, key UI tạm, browser và SSH tunnel thử nghiệm đã được dọn; các dịch vụ panel/agent/Nginx/PostgreSQL vẫn active.

Browser Edge qua tunnel SSH: tạo hosting, chọn Node 24, job thành công, chuyển PHP 8.3, job thành công; user auto-login hiển thị php 8.3 và xóa fragment token sau exchange. Kiểm tra ảnh desktop 1440px và mobile 390px; UI vẫn là bản nháp vận hành với antislop áp dụng trong lúc xây dựng. 401 lúc kiểm tra phiên trước đăng nhập là trạng thái dự kiến.

Lỗi thực tế đã sửa: FPM không mở được /proc/self/fd/2 khi stderr là socket journald; dùng file log trong private/. PHP session mặc định nằm ngoài sandbox; chuyển vào private/. Probe readiness chặn job khi backend còn 502.

## API bổ sung

- GET /api/v1/runtimes: admin, scope hosting.read; trả data gồm id/version/installed. Agent không truy cập được trả 503.
- POST /api/v1/hosting-accounts/{id}/runtime: scope hosting.runtime; JSON runtime, runtime_version tùy chọn, entrypoint cho Node. Có Idempotency-Key, kiểm tra CSRF/Origin với cookie và trả 202 kèm job.
- Runtime chỉ nhận static, php 8.3 hoặc node 24 ở mốc này. Static không nhận version/entrypoint; Node entrypoint tương đối, đuôi .js/.mjs/.cjs, không symlink, không .. hoặc ký tự shell.

## Giới hạn còn lại

Chưa có nhiều phiên bản runtime, Java/.NET, trình cài runtime trong UI, upload/build/npm workflow, shell/SFTP, quota disk/inode, DB/mail khách hàng, DNS/ACME hoặc marketplace. PHP session/log chưa có quota/rotation riêng; cần hoàn thiện trước mở cho khách hàng.

Loopback-only chưa thay thế chính sách network theo từng tenant: chưa cấp shell/SFTP và chưa mở dịch vụ khách hàng ra công khai. Nginx chung vẫn không tính CPU/RAM theo hosting cho static traffic. Không tuyên bố tương đương CloudLinux hay sẵn sàng production.

Cập nhật server bằng deploy/deploy-runtimes.sh với binary cùng mốc. Không dùng lại deploy-browser.sh cùng panel.browser cũ để triển khai runtime mới.
