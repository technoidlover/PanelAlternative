# WHM shell và database self-service

Ngày 06/12/2026, Asia/Saigon. Đã triển khai VPS phát triển `150.95.105.71`, domain `hostingmail.minhtech.com.vn:2087` và `:2083`. Schema vẫn **3**, không migration mới. Đây là mốc từng phần theo [checklist](checklist-cpanel-whm.md), chưa phải toàn bộ cPanel/WHM.

## WHM và nguồn tham chiếu

Admin 2087 đã dùng shell riêng, độc lập selector theme Meridian/Jupiter của user. Bố cục dựa trên ảnh mẫu đã khảo sát, hai capture đầy đủ người dùng gửi ngày 06/12/2026 và [WHM Interface](https://docs.cpanel.net/whm/the-whm-interface/the-whm-interface/).

- Sidebar navy 240px trên desktop, nhóm theo thứ tự WHM, Expand/Collapse và lọc công cụ. Catalog có 255 công cụ/ngữ cảnh từ survey; không đồng nghĩa 255 công cụ hoạt động.
- Header username, hostname, OS, version panel và load averages lấy từ API thật; thiếu dữ liệu hiển thị —. OS hiện trả tên nền tảng `linux`, chưa phải chuỗi distro chi tiết như mẫu.
- Search tên công cụ/tài khoản, ưu tiên tên khớp. Các công cụ đã làm mở workspace tương ứng, có account selector/list khi cần; breadcrumb giữ ngữ cảnh. Người dùng thiếu scope không thấy action đó.
- Favorites thêm/gỡ và lưu qua reload trong localStorage; chỉ lưu ID công cụ, không credential. Lỗi/corrupt storage không chặn giao diện.
- Home có Favorites, Statistics từ server status và Tools theo nhóm. Chưa có Important Next Steps đầy đủ, notification center, biểu đồ CPU/process lịch sử, alerts hoặc toàn bộ công cụ WHM.
- Mục chưa triển khai bị vô hiệu hóa và ghi rõ. Một số shortcut chỉ mở chức năng hẹp đã có: Modify Account mới sửa contact, Password Modification chỉ panel password, MultiPHP mới chọn runtime theo hosting. Không giả lập kết quả hoặc gắn mác hoàn thành cPanel.
- Các phần license/quảng cáo/upsell trong ảnh mẫu không được hiển thị như thông tin của sản phẩm mình. Branding và icon là implementation riêng.

Tái sử dụng **Lucide React 1.88.0**, import riêng từng icon để tree-shake; không sao chép asset cPanel. [Tài liệu Lucide](https://lucide.dev/guide/react). Native DB CRUD tiếp tục dùng API/worker và PostgreSQL/MariaDB đã có. Adminer được khảo sát nhưng chưa cài hoặc đưa vào panel; không tick phpMyAdmin/SQL editor khi chưa tích hợp SSO/ownership phù hợp.

## Database của user

User 2083 → Cơ sở dữ liệu có Create Database, Current Databases, Add User, Current Users; form và bảng quen thuộc theo [Manage My Databases](https://docs.cpanel.net/cpanel/databases/manage-my-databases/). Có MariaDB và PostgreSQL, tạo/xóa DB, tạo/xóa DB user, đổi mật khẩu, hiện/ẩn password và xác nhận đúng tên trước xóa.

Phân biệt rõ các giới hạn còn lại:

- Physical DB/user names do hệ thống cấp; nhãn không trùng tên vật lý và chưa tùy biến prefix như cPanel.
- User kết nối gắn cố định một DB; quyền đọc/ghi/DDL cố định theo engine. Chưa có user độc lập nhiều DB, checkbox custom grants, rename, check/repair, remote host allowlist, import/export, phpMyAdmin/phpPgAdmin hoặc database wizard đủ bước.
- State trong danh sách là trạng thái mục tiêu, cần job áp dụng; bản ghi xóa giữ lại, tên chưa được tái sử dụng. Chưa có số đo dung lượng DB để hiển thị như cPanel.
- Giới hạn kỹ thuật DB/user hiện cố định; chưa có quota database theo package hoặc accounting CPU/RAM theo tenant. Không lấy app cgroup quota làm bằng chứng DB quota.
- Backup/restore DB của user vẫn chỉ đọc, mutation backup thuộc admin.

## API, session và cách ly

`GET /api/v1/database-engines`, `POST/DELETE /api/v1/hosting-accounts/{id}/databases`, `POST/DELETE /.../database-users`, `POST /.../database-users/{user_id}/password` được mở trên cả hai role. Scope mutation lần lượt `hosting.databases` và `hosting.database_users`; catalog/read dùng `hosting.read`.

Mỗi route kiểm principal/account và quan hệ DB/user/hosting trong transaction. Giữ CSRF/Origin, idempotency, current revision cho DB user, khóa account và worker generation. Password mutations dùng HMAC fingerprint với credential; không lưu plaintext password trong ledger và UI không hiển thị lại lỗi backend có thể chứa secret.

Phiên mật khẩu mới và phiên cũ còn hợp lệ nhận hai capability database. SSO/key-backed session vẫn giữ issuance snapshot và live ceiling; key không tự tăng scope. Hosting-bound key có thể được cấp rõ hai scope này nhưng không được quyền admin/global/backup. Reset/disable mật khẩu và revoke issuer tiếp tục hiệu lực.

Tạo mới yêu cầu ready/unrestricted. Đổi mật khẩu hoặc xóa được giữ cho maintenance khi restricted theo policy hiện có; không tự mở lại hosting hay xóa suspension/quota. Một job hoạt động được serialize theo hosting.

## Kiểm chứng và bằng chứng

- **176 nhóm control PostgreSQL/Linux PASS**, một bài opt-in native manager được skip vì `TEST_NATIVE_DATABASES` chưa bật; không gọi là zero skip. Bài này yêu cầu node lab riêng. Native production effects được xác minh bằng smoke qua panel/agent bên dưới. Log `/opt/hosting-native/whm-db-control-test.log`.
- Bao phủ scope ceiling, mật khẩu cũ, CSRF, cross-account/foreign DB-user ID, replay/conflict, revision, lifecycle/quota/suspension, rollback transaction khi ledger/audit lỗi. Không thay checksum migration.
- **185 frontend tests PASS**, TypeScript/Vite và `go vet ./...` PASS. Log `.local/whm-db-frontend-test.log`, `.local/whm-db-build.log`. Bổ sung test user database workspace, ambiguous secret retry, confirmation và scope; test WHM catalog order/permissions/disabled action.
- Edge synthetic fixture: WHM 1440/900/390, tạo account navigation, Favorites persistence; user DB hai theme ở ba viewport không tràn ngang. Ảnh `output/playwright/whm-shell-*.png`, `output/playwright/user-db-*.png`. Screenshot synthetic không chứng minh native service.
- Browser public HTTPS thật: issuer riêng có scope giới hạn, một hosting fixture riêng. Tạo MariaDB/user từ form, đổi mật khẩu, xóa user bằng xác nhận tên, xóa DB; Favorites gỡ rồi reload vẫn giữ. Ảnh `output/playwright/tenant-db-public-{meridian,jupiter}-{1440,900,390}.png` và `output/playwright/whm-public-{1440,900,390}.png`. Ảnh admin public dùng scope giới hạn nên chỉ hiển thị nhóm được cấp, không phải view root đầy đủ.
- `deploy/verify-tenant-databases-dev.py` chạy qua cookie mật khẩu tenant thật: catalog, CSRF rejection, foreign account denial; cả hai engine tạo DB/user, CREATE/INSERT/SELECT, rotation với old password denied/new password accepted, revoke với dữ liệu còn, DB delete và same-key replay. Cuối cùng xóa fixture và kiểm metadata các hosting có sẵn không đổi. Log `/opt/hosting-native/tenant-databases-native-test.log` kết thúc PASS.
- Lần smoke đầu dùng nhiều SQL trong một PDO prepared query nên lỗi 42601; sửa harness tách statements. Một lần baseline metadata bị ảnh hưởng do browser fixture khác được xóa đồng thời; chạy lại tuần tự sau cleanup mới đạt. Không coi hai lỗi harness này là lỗi quyền database và không giữ kết quả thất bại thành PASS.
- Browser deletion probe ban đầu lấy sai physical name bằng regex chỉ a–f nên nút xác nhận đúng đã chặn; đọc lại toàn bộ tên từ table rồi gửi thành công. Không nới validation để chạy test.
- Browser fixture và issuer tạm đã xóa/thu hồi; không đổi account test hiện có. Credential và link chỉ trong file riêng ngoài Git. Public source/docs không chứa URL session/token/password.
- AGY review kiến trúc từ brief, không audit source: `.local/agy-whm-db-review.json`. Mechanical UI detector trả danh sách rỗng trên các target đã kiểm tra; ảnh vẫn được xem trực tiếp để đối chiếu.

## Tick checklist

Chỉ nghiệm thu các thao tác hẹp: Favorites; đổi mật khẩu MariaDB user; xóa MariaDB user giữ dữ liệu; xác nhận xóa MariaDB database. Không tick nhóm WHM Interface/Database, generic CREATE có yêu cầu quota/prefix đầy đủ, custom grants hoặc toàn shell parity.

[Ledger hoàn thành](reference/checklist-completions.json) là nguồn cho generator; mỗi ID có evidence và giới hạn, không hardcode tick trong Markdown. Backend progress mới được ghi riêng để các dòng đang mở không tiếp tục mô tả user chỉ đọc.

## Triển khai và rollback

Script `deploy/deploy-whm-db-dev.sh` kiểm control log PASS và schema 3, stage assets rồi atomic đổi binary/index, giữ backup tương thích và health-check HTTPS hai cổng. Backup `/opt/hosting-native/backups/whm-db-20261206T160209Z`. Không migration hoặc thay dữ liệu production khi deploy; thao tác DB viết chỉ dùng fixture được tạo riêng cho smoke.

Assets: `index-BDFdksve.js`, `index-BYzf-D0k.css`. Giữ asset cũ để phiên đang mở tiếp tục tải được. Vite cảnh báo bundle trên 500kB; chưa công bố benchmark tốc độ hay production-ready. Email không được thay đổi trong mốc này.
