# Native database foundation

Cập nhật 05/12/2026: đã bổ sung PostgreSQL và MariaDB credential mật khẩu riêng qua API/UI; xem [PostgreSQL users](database-users-verification.md) và [MariaDB users](mariadb-users-verification.md). Báo cáo dưới đây ghi lại mốc peer/socket ban đầu ngày 02/12, không phải toàn bộ capability hiện tại.

Ngày 02/12/2026, server phát triển 150.95.105.71, Ubuntu 24.04. Mã và triển khai hiện tại là một mốc phát triển, chưa phải panel hoàn chỉnh.

## Dịch vụ và quyền sở hữu

- PostgreSQL 16/hosting tách cluster nội bộ 16/main của panel. Tenant cluster dùng /var/run/postgresql port 5433, peer authentication và không listen TCP. MariaDB dùng /run/mysqld/mysqld.sock với skip-networking.
- Mỗi hosting dùng DB user hp_username tương ứng UID Linux. Chưa có password hoặc remote connection; ứng dụng phải chạy dưới UID đó. PHP PDO pgsql/mysql đã cài trên node.
- Tên DB vật lý hn_username_label do hệ thống cấp; label chỉ nhận chữ thường, số và dấu gạch dưới. Một label được dùng trên hai engine khác nhau.
- PostgreSQL DB giữ owner postgres; user tenant không có SUPERUSER/CREATEDB/CREATEROLE/REPLICATION/BYPASSRLS hoặc role membership, không đổi tên/xóa DB ngoài control plane. PUBLIC CONNECT bị thu hồi trên DB tenant.
- MariaDB chỉ user@localhost, plugin unix_socket, không password fallback, global privileges hoặc GRANT OPTION. Grant escape dấu gạch dưới để không mở quyền theo wildcard sang DB khác.
- Hồ sơ sở hữu root:root ở /srv/hosting-native/.database-state/username.json, thư mục0700/file0600. Lưu intent trước tạo/xóa, từ chối nhận tài nguyên tồn tại ngoài hồ sơ, không suy luận quyền sở hữu từ tiền tố tên. Hồ sơ tồn tại ngoài home để phục hồi xóa bị gián đoạn.
- Suspend chặn danh tính DB và ngắt phiên đang mở; unsuspend mở lại mà giữ dữ liệu. Xóa một DB giữ các DB khác; xóa hosting dọn DB/user theo hồ sơ trước khi xóa Linux user và durable deletion claim.
- Website chuyển sang503 và app dừng/disable trước khi reconcile DB. Thiếu binary/entrypoint không ngăn suspend. Nếu một engine DB lỗi, engine còn lại vẫn được thử khóa; job giữ lỗi để retry, không báo đã khóa đầy đủ khi chưa xong.

## API

Admin HTTPS 2087:

- GET /api/v1/database-engines, scope hosting.read: data gồm postgresql/mariadb và installed, kiểm tra engine kết nối thực tế.
- GET /api/v1/hosting-accounts/{id}/databases, scope hosting.read: data, lifecycle, restrictions, connection và limits. Cổng user2083 chỉ được đọc tài khoản của mình.
- POST /api/v1/hosting-accounts/{id}/databases, scope hosting.databases: JSON engine/name, trả202 và job. Chỉ tạo khi hosting ready, không bị khóa và không có job đang chạy.
- DELETE /api/v1/hosting-accounts/{id}/databases/{database_id}, scope hosting.databases: trả202 và job. Cho phép xóa khi khóa/lỗi nếu không có job; không cho sửa khi hosting đang xóa/đã xóa.

Mutation có Idempotency-Key, audit, scope và kiểm tra Origin/CSRF với browser cookie. Không cấp mutation cho cổng user. Mục tiêu present/absent được lưu bền; absent giữ tombstone, chưa tái dùng tên. Trạng thái mục tiêu không tự chứng minh engine đã áp dụng; UI hiển thị lifecycle/job.

Giới hạn kỹ thuật: 20 mục tiêu present và 40 bản ghi kể cả absent cho mỗi hosting. Đây chưa phải quota theo gói. Cùng nhãn/email liên hệ không đồng nghĩa cùng quyền tài khoản.

## Kiểm chứng

- Control integration PostgreSQL riêng: scope, unsafe input, engine unavailable không thay đổi tài khoản, duplicate/busy, idempotency, cross-tenant404, desired payload/tombstone, xóa khi suspend và cleanup khi xóa hosting.
- Node fake-engine tests: durable intent/retry, unmanaged collision, immutable identity, tombstone, missing-home deletion claim, manifest tamper, fixed CLI endpoint/SQL, MariaDB escaping, statement timeout và session termination race.
- scripts/smoke-databases-linux.py do Antigravity viết, được tích hợp và bổ sung kiểm thử phục hồi. Chạy qua API thật, native clients và PHP PDO sandbox. Qua 11 nhóm: catalog, provisioning/shared email, validation/scope, ownership/idempotency, portal isolation, CRUD/cross-tenant/panel-cluster denial, PHP PDO, suspend existing/new sessions, unsuspend/tombstone, account cleanup/other tenant preservation, deletion sau missing marker.
- Frontend có14 tests; TypeScript và Vite build qua. Browser Edge qua SSH tunnel kiểm tra admin create/list/delete và user read-only; ảnh desktop/mobile trong output/playwright (không chứa credential).
- scripts/smoke-database-outage-linux.py dừng đúng tenant cluster trong môi trường dev, chỉ khi không có hosting hoạt động nào ngoài fixture. Kiểm chứng website503, Node dừng, MariaDB bị khóa khi PostgreSQL ngừng, panel/control cluster vẫn khỏe; khởi động lại cluster, retry job và unsuspend phục hồi. Script luôn khôi phục cluster và xóa fixture.

Bộ Go Linux cuối:34 tests control plane và47 tests node pass;2 tests non-Linux được skip đúng nền tảng. Tests riêng cho suspend còn bao gồm thiếu binary/entrypoint, DB lỗi và runtime-stop lỗi. Lỗi native statement có timeout phía engine, subprocess có process-group cancellation để không để psql chạy mồ côi sau runuser.

Sau thay đổi suspend, runtime regression qua10 nhóm và static regression qua9 nhóm. Tài khoản fixture, DB user/database/manifest thử nghiệm, API key UI, browser và SSH tunnel đã được dọn; sáu dịch vụ panel/agent/Nginx/MariaDB/hai cluster PostgreSQL active, firewall vẫn chỉ cho phép OpenSSH.

Log server: /opt/hosting-native/database-smoke.log, database-outage.log, control-database-tests.log và node-database-tests.log. Không in bootstrap key, session hoặc DB password trong báo cáo. Native SQL được định kiểu từ identifier đã kiểm tra; không nhận SQL do request cung cấp, không chạy qua shell.

Lỗi tích hợp đã sửa: Ubuntu đặt runuser ở /usr/sbin/runuser; kiểm thử user port cần chấp nhận405 khi route không hỗ trợ mutation. Các bộ test giữ rate-limit thật, smoke DB tự điều tiết request thay vì tắt giới hạn.

## Phạm vi còn thiếu

Database dùng dịch vụ chung; CPU/RAM/I/O của engine chưa tính vào cgroup tenant. Chưa có quota dung lượng DB, accounting theo gói, over-limit maintenance/auto-resume, password rotation, nhiều DB user, remote TLS, web SQL console, backup/restore, MongoDB hoặc SQL Server. Chưa cấp upload/shell/SFTP cho khách hàng.

Cài môi trường dev bằng deploy/install-databases-dev.sh; script từ chối sửa cluster/MariaDB có sẵn không được đánh dấu sở hữu. Deploy bằng deploy/deploy-databases.sh với cặp binary panel.database và hosting-agent.database; không triển khai lại binary của mốc cũ. Các port panel và DB khách hàng vẫn chưa mở public qua firewall.
