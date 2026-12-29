# Browser API: browser-panel-foundation

Cập nhật 02/12/2026. Bổ sung cho `docs/api.md`; API Bearer cũ vẫn hỗ trợ.

## Phiên trình duyệt

| Method | Endpoint | Hành vi |
| --- | --- | --- |
| GET | `/api/v1/browser/session` | Cookie hợp lệ: role, scopes, csrf_token, hosting nếu là user; không hợp lệ: 401 |
| POST | `/api/v1/browser/login` | Admin, JSON `{api_key}`, cần global key có panel.login và IP được phép |
| POST | `/api/v1/browser/admin-password-login` | Admin2087, JSON `{username,password}`, cookie admin; trả thêm `admin.username` |
| GET | `/api/v1/browser/admin-password` | Phiên cookie danh tính admin mật khẩu: metadata username/enabled/revision/updated_at |
| POST | `/api/v1/browser/admin-password` | Cookie admin mật khẩu/CSRF, JSON `{current_password,new_password}`, thu hồi toàn bộ lineage admin và trả204 |
| POST | `/api/v1/browser/password-login` | User2083, JSON `{username,password}`, trả cookie user và BrowserSession200 |
| POST | `/api/v1/browser/password` | User cookie/CSRF, JSON `{current_password,new_password}`, thu hồi mọi phiên/link cũ và trả204 |
| POST | `/api/v1/browser/exchange` | Hai listener, JSON `{token}`, token phải đúng role, còn hạn, chưa dùng |
| DELETE | `/api/v1/session` | Thu hồi đúng phiên và xóa cookie đúng role |

Cookie `__Host-hn_admin`/`__Host-hn_user`: host-only, Path=/, Secure, HttpOnly, SameSite=Strict, hết hạn tuyệt đối sau 30 phút. Cookie không cách ly theo port, backend vẫn ràng buộc role và origin. Không lưu credential/CSRF vào localStorage/sessionStorage.

Login/exchange yêu cầu HTTPS, application/json và Origin khớp tuyệt đối scheme + host + port. Unsafe cookie requests cần cùng Origin và X-CSRF-Token. CSRF lấy lại qua browser/session khi reload và chỉ giữ trong memory. Không tin forwarded headers; chưa có reverse proxy origin override.

Bearer API không yêu cầu browser CSRF. Khi có Authorization header, backend không hạ xuống cookie nếu header sai. Cookie session không dùng như Bearer session.

## Quyền và thu hồi

- Phiên admin snapshot quyền lúc tạo; quyền hiệu lực là giao của snapshot và quyền hiện tại của key nguồn. Cấp thêm quyền cho key không mở rộng phiên cũ; cần đăng nhập lại.
- Token admin snapshot quyền khi phát hành. Issuer key bị revoke/hết hạn thì token và phiên không còn hợp lệ.
- Admin session tiếp tục kiểm tra CIDR key nguồn. User từ link không bắt buộc dùng IP của server billing đã phát hành link, nhưng issuer vẫn phải hợp lệ.
- User từ link có quyền theo snapshot link và trần issuer hiện tại; user mật khẩu có hosting.read, hosting.files.read, hosting.files.write, hosting.runtime, hosting.databases, hosting.database_users và bị giới hạn theo hosting. Phiên mật khẩu cũ còn hợp lệ nhận capability runtime/database; key-backed session không tự mở rộng snapshot. Backend kiểm tra scope/ownership cho mọi API.
- Mutation UI vẫn cần Idempotency-Key và theo dõi job; 202 chưa phải thành công cuối cùng.

## Auto-login

User: `POST /api/v1/hosting-accounts/{id}/login-links`, scope hosting.autologin.

Admin: `POST /api/v1/admin/login-links`, scope riêng admin.autologin, không chấp nhận key gắn hosting.

Response có login_url với fragment `#login_token=...`, thời hạn 60 giây, role và port. Frontend xóa fragment trước khi gọi API và exchange bằng POST. GET trang không tiêu thụ token. StrictMode dùng Promise boot chung để không exchange hai lần.

Mặc định URL localhost:2087/2083 qua HTTPS để dùng SSH tunnel. Có thể đặt --admin-url/--user-url thành HTTPS origin hợp lệ khi có domain/chứng chỉ. Không tạo login URL từ Host/forwarded headers của caller.

Helper root `/opt/hosting-native/deploy/admin-login-link.py` đọc key trên server, xác minh TLS bằng cert dev và chỉ in link một lần, không in key. Giữ URL bí mật; không ghi vào log dài hạn hoặc ticket công khai.

## Dữ liệu và assets

- GET /api/v1/jobs?account_id=... trên admin trả tối đa 50 job, scope hosting.read và ownership.
- Plans có phiên bản bất biến và account snapshot; xem plans-verification.md.
- Bộ lọc trạng thái loại trừ nhau: đã xóa, đang xử lý, lỗi, đang khóa, sẵn sàng. Ready có restriction hiển thị đang khóa.
- UI dùng Asia/Ho_Chi_Minh, ghi rõ UTC+7. API trả timestamp có timezone.
- Go phục vụ React assets từ --web-dir cùng origin với API; CSP không cho script ngoài/inline script. Chỉ root/index và assets được phục vụ, không public source directory.

## Giới hạn

Admin dùng username/mật khẩu, API key hoặc link một lần; user dùng username/mật khẩu hoặc link/token một lần. Chưa có MFA, recovery tự phục vụ, tự gia hạn phiên hay OAuth. UI có runtime, database, tệp và các chức năng staging được ghi trong README; chưa có marketplace. Mật khẩu panel độc lập với SSH/DB/mail; admin reset/tắt mật khẩu user cần scope hosting.panel_passwords. Thay đổi mật khẩu user thu hồi mọi phiên user và link chưa dùng của hosting; tắt mật khẩu không ngăn admin cấp link mới. Danh tính admin riêng được quản lý bằng operator CLI; reset/đổi/tắt thu hồi cả phiên và token admin cùng user autologin phát sinh từ danh tính đó, giữ key/phiên độc lập. Cookie API-key admin không dùng endpoint tự đổi mật khẩu admin. Xem [admin](admin-password-auth.md), [hợp đồng user](panel-password-contract.md) và [kiểm chứng user](panel-password-verification.md).
