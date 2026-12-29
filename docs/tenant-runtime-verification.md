# Tenant runtime self-service và login

Chốt 06/12/2026 (Asia/Saigon). Đã triển khai trên VPS phát triển `150.95.105.71`, public `hostingmail.minhtech.com.vn:2087` và `:2083`.

## Quy tắc sản phẩm

Mọi tài khoản hosting được dùng toàn bộ runtime hệ thống hỗ trợ. Không có allowlist runtime theo gói hoặc yêu cầu nâng gói để mở Node.js/Java/.NET. Gói tiếp tục giới hạn CPU, RAM, tasks, disk và inode. Runtime chưa cài trên node được ghi rõ là chưa cài, không coi là thiếu quyền của gói.

Danh mục hiện tại: website tĩnh, PHP 8.3, Node.js 24, Java 21 và .NET 10.0. Các phiên bản khác, Python, Go/Rust binary vẫn cần adapter; chưa hỗ trợ mọi phiên bản .NET 6+.

**Một hosting hiện chạy một runtime hoạt động.** Chuyển runtime thay cách phục vụ website, giữ tệp và database, dùng vùng `public_html/` hoặc `app/`. Nhiều ứng dụng/runtime cùng hoạt động trong một hosting chưa được thực hiện. Kết nối ứng dụng vẫn giới hạn loopback theo hardening hiện có.

## API và quyền

- `GET /api/v1/runtimes`: cả 2087/2083, scope `hosting.read`, catalog từ agent, không lọc package.
- `POST /api/v1/hosting-accounts/{id}/runtime`: cả hai cổng, scope `hosting.runtime`; body `{runtime,runtime_version?,entrypoint?}`, trả 202 kèm job. Tenant chỉ thao tác ID của principal; tài khoản khác trả 404.
- Phiên mật khẩu hosting mới và cũ còn hợp lệ nhận `hosting.runtime` sau kiểm tra revision/enabled. Frontend chấp nhận bộ ba scope cũ và scope runtime bổ sung, từ chối scope lạ/duplicate. Reset/tắt/đổi mật khẩu vẫn thu hồi phiên.
- SSO/key-backed sessions giữ snapshot phát hành và trần quyền issuer đang sống. Phiên/token cũ không tự tăng quyền khi issuer được cấp thêm scope; cần link/đăng nhập mới. Revoke/narrow issuer có hiệu lực.
- API key không tự tăng scope. Operator được cấp rõ `hosting.runtime` cho key gắn hosting; tenant không được wildcard hoặc quyền quản trị khác.
- CSRF/Origin, ownership, transaction/idempotency, khóa account và worker giữ nguyên. Entrypoint/phiên bản được validate; không nhận shell command hoặc binary path tùy ý.
- Backend nhận cấu hình khi suspend/quota nhưng giữ restriction và hạn mức trong thực thi; thay runtime không mở khóa. UI bảo thủ hơn: khóa nút áp dụng khi chưa ready, có restriction hoặc có job đang chạy; vẫn xem và quản lý tệp để phục hồi quota.

## Giao diện

User → Quản lý ứng dụng có runtime hiện tại, danh mục đầy đủ, tệp khởi chạy, hướng dẫn artifact và xác nhận thay đổi website. Option chưa cài bị vô hiệu hóa; runtime đã cài không bị khóa vì package.

UI theo dõi job, giữ busy qua điều hướng trong panel và đọc lại account sau khi job kết thúc. Nếu đọc lại lỗi, có thông báo yêu cầu Làm mới. 202 chưa được coi là đã áp dụng. Khi mất kết nối/5xx, giữ payload và idempotency key, chỉ retry theo thao tác người dùng. Thiếu job/sai account/status khác 202 được coi là chưa xác nhận. Không tự gửi request mới khi kết quả mơ hồ.

Login được thu gọn theo luồng cPanel/WHM: username/password, nút đăng nhập, form 320px, admin nền tối và user nền sáng. API key/mã một lần nằm trong disclosure đóng mặc định. Giữ boot SSO, loading/lỗi và xóa mật khẩu khỏi state khi gửi. Không thêm recovery/locale giả. **Chưa hoàn thành shell WHM và toàn bộ Meridian/Jupiter parity.**

## Kiểm chứng

- **171 nhóm control test Linux/PostgreSQL thật PASS, 0 skip**. Log `/opt/hosting-native/tenant-runtime-control-test.log`. Lần đầu phát hiện scope key, fixture plan và FK actor; đã sửa và chạy lại toàn bộ.
- Bao phủ năm runtime trên basic/business, ownership/scope, SSO snapshot/live narrowing/revocation, phiên mật khẩu cũ, CSRF, idempotency/conflict, lifecycle, giữ suspension/quota và migration 2→3 bảo toàn ledger.
- **176 frontend tests PASS**; TypeScript/Vite build và `go vet ./...` PASS. Log `.local/tenant-runtime-frontend-test.log`, `.local/tenant-runtime-build.log`.
- Edge browser với dữ liệu synthetic: đăng nhập user, đủ năm option, chặn entrypoint traversal, giả lập 503 sau tiếp nhận rồi retry cùng key/body, chỉ một job, CSRF và cập nhật account sau job. Meridian/Jupiter ở 1440/900/390px không tràn ngang. Ảnh `output/playwright/tenant-runtime-{meridian,jupiter}-{1440,900,390}.png`.
- Login public HTTPS thật cả hai cổng chỉ có hai input hiển thị mặc định, đã kiểm desktop/mobile. Ảnh `output/playwright/tenant-runtime-public-login-{2087,2083}-{1440,390}.png`. Browser synthetic không thay thế kiểm chứng quyền backend thật.
- Native smoke `deploy/verify-tenant-runtime-dev.py`: tạo hosting basic riêng, đặt mật khẩu và đăng nhập cookie; lấy đủ năm runtime, từ chối CSRF và tài khoản khác. Upload PHP/Node, biên dịch JAR và publish ASP.NET Core để upload artifact; user đổi static/PHP/Node/Java/.NET, đợi worker, kiểm HTTP/runtime header/nội dung. Replay trả cùng job, package limits giữ nguyên. Xóa fixture và đối chiếu metadata tài khoản có sẵn. Log `/opt/hosting-native/tenant-runtime-native-test.log`.
- AGY review kiến trúc từ brief về isolation, scope ceiling, stale sessions, idempotency và single-runtime. Không phải source audit. Kết quả `.local/agy-tenant-runtime-review.json`.
- Mechanical UI detector không có finding trên target kiểm tra. Đã xem ảnh; ảnh chụp giữa transition khi resize được chụp lại với animation tắt.

## Migration và triển khai

Schema **3**, migration `tenant-runtime-idempotency`: bỏ duy nhất FK `idempotency.key_id → api_keys.id` vì actor nay có thể là phiên mật khẩu user. Giữ unique actor/request và FK job. Không tạo API key giả cho session, không sửa checksum migration 1/2, không xóa dữ liệu.

Binary schema 2 không chạy trên schema 3. `deploy/deploy-tenant-runtime-dev.sh` sao lưu database root-only, giữ binary fallback cùng migration 3 nhưng đóng lại user runtime routes, giữ admin routes. Rollback ứng dụng không tự hạ schema hoặc restore đè dữ liệu mới.

Backup: `/opt/hosting-native/backups/tenant-runtime-20261206T142354Z`. Fallback build từ snapshot cùng migration, chỉ giới hạn hai runtime routes về admin; chưa cần kích hoạt. Database restore rehearsal chưa thực hiện trong mốc này.

Assets: JS `index-DVVy-rAQ.js`, CSS `index-_q1pjI3m.css`. Panel/agent và HTTPS health hai cổng hoạt động. Không thay cấu hình email.
