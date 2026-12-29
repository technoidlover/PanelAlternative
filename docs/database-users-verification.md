# PostgreSQL database users — 05/12/2026

Cập nhật tiếp 05/12/2026: MariaDB password users đã được triển khai trong [mốc mở rộng MariaDB](mariadb-users-verification.md). Các giới hạn MariaDB trong báo cáo PostgreSQL ban đầu dưới đây là trạng thái lịch sử; custom grants/backup/quota vẫn chưa có.

Mốc đã triển khai trên VPS phát triển `150.95.105.71`. Email tạm gác theo yêu cầu; không thay đổi policy email, firewall hoặc listener công khai trong mốc này.

## Phạm vi

Admin tạo, đổi mật khẩu và xóa database user PostgreSQL; user hosting xem danh tính và thông tin kết nối. Mỗi credential gắn cố định với một database của đúng hosting. Nhãn do admin chọn; tên đăng nhập native là `hnu_<24 hex>` độc lập với tài khoản Unix `hp_<username>`.

Quyền cố định gồm CONNECT vào DB được gán, USAGE/CREATE trên schema public, quyền trên bảng/sequence hiện có và default privileges cho đối tượng mới. Tài khoản không có SUPERUSER, CREATEDB, CREATEROLE, REPLICATION, BYPASSRLS hoặc role membership. Peer UID hiện có vẫn hoạt động; MariaDB chưa có credential mật khẩu trong mốc này.

Các role cùng được cấp quyền vào một database thuộc cùng miền tin cậy; đây không phải cách ly giữa nhiều khách hàng trong cùng DB. Hiện chưa có bộ chọn grants, quyền chỉ đọc, user cấp schema riêng hoặc quản lý object ownership qua UI.

## API

| Method | Đường dẫn dưới `/api/v1/hosting-accounts/{id}` | Quyền |
| --- | --- | --- |
| GET | `/database-users` | `hosting.read`; user chỉ xem hosting của mình |
| POST | `/database-users` | Global admin, `hosting.database_users` |
| POST | `/database-users/{user_id}/password` | Global admin, `hosting.database_users` |
| DELETE | `/database-users/{user_id}` | Global admin, `hosting.database_users` |

Create nhận `{database_id,name,password}`; rotate nhận `{expected_revision,password}`; delete nhận `{expected_revision}`. Mutation trả 202/job_id và yêu cầu Idempotency-Key. Tạo yêu cầu ready, không restriction và không job đang chạy; rotate/delete được phép khi ready/failed và rảnh, kể cả đang suspend hoặc vượt quota. Admin có scope quản lý database chưa tự có quyền quản lý credential.

Password 16–128 byte ASCII in được, không dấu cách. Server sinh salt ngẫu nhiên 16 byte và verifier SCRAM-SHA-256/32768; không lưu mật khẩu rõ trong DB, job hoặc manifest. GET không trả password/verifier. Fingerprint idempotency của request chứa mật khẩu dùng HMAC theo credential gọi. Revision chống ghi đè; mỗi hosting tối đa 10 credential hiện diện/40 bản ghi lịch sử, không tái sử dụng nhãn đã xóa.

Xóa DB bị chặn khi còn credential present. Xóa credential chạy NOLOGIN/terminate, REASSIGN OWNED sang peer owner trong đúng DB, DROP OWNED rồi DROP ROLE, giữ dữ liệu. Xóa hosting dọn role native và xóa verifier khỏi bảng control. Manifest xóa chỉ giữ identity/generation để chặn replay; không chứa secret hoặc danh sách tài nguyên.

## Native và cấu hình

Tenant PostgreSQL16 vẫn Unix-only ở `/var/run/postgresql:5433`; control cluster5432 giữ nguyên. HBA managed block đứng trước peer:

```text
local /^hn_[a-z0-9_]+$ /^hnu_[a-f0-9]{24}$ scram-sha-256
local all /^hnu_[a-f0-9]{24}$ reject
```

PostgreSQL dùng slash đầu để nhận diện regex, không dùng slash đóng. Đã đối chiếu [tài liệu PostgreSQL16](https://www.postgresql.org/docs/16/auth-pg-hba-conf.html) và parser `pg_hba_file_rules` thực tế.

`deploy/install-database-users-dev.sh` kiểm tra node, cluster marker, ownership/mode, backup và hash ledger; từ chối drift thủ công. Reload riêng tenant cluster, không restart main hoặc mở TCP. Ledger/backup root-only ở `/var/lib/hosting-native-database-users-bootstrap`.

Root agent kiểm tra account_id/generation và toàn bộ lịch sử DB/user trước khi sửa runtime. Lưu claim bền vững trước CREATE ROLE, kiểm tra marker/dependencies/grants trước khi dùng role hiện có. Verifier gửi qua stdin cho psql, không có trong argv/env; allowlist môi trường, giới hạn output, timeout, hủy cả process group và vô hiệu statement/duration/error-statement logging cho phiên provisioning. VPS hiện không có shared_preload_libraries chứa pgaudit/pg_stat_statements; triển khai extension ghi statement sau này cần kiểm tra lại việc che secret.

Reconcile credential hiện khóa/ngắt các phiên credential của hosting trước khi áp dụng, gồm cả reconcile do thay đổi tài nguyên khác. Khi lỗi vẫn giữ NOLOGIN; retry cùng generation phải có cùng DB intent. Sau xóa hosting, stale apply/delete bị từ chối trước khi tái tạo home hoặc runtime.

## Kiểm chứng

- Go tests và vet trên workspace: PASS.
- Linux control: 93 nhóm test cấp cao PASS, không skip; gồm scope/CIDR hiện có, secret boundary, replay, stale revision, suspend maintenance, cleanup và giới hạn tổng.
- Linux node: 129 nhóm test cấp cao PASS, gồm parser/verifier, ownership collision, crash/retry, generation/history fence, deletion và stdin runner.
- `deploy/verify-database-users-dev.py`: 7 nhóm PASS. Đăng nhập PDO/SCRAM thật, sai mật khẩu, chống truy cập chéo/control DB, quyền trên bảng có trước/default ACL, password rotation ngắt pg_sleep đang chạy, suspend/unsuspend, xóa user giữ dữ liệu, xóa hosting dọn role/DB.
- `deploy/verify-database-users-fencing-dev.py`: PASS. Manifest xóa không secret; stale apply/delete bị 409, home không được tái tạo; installer từ chối HBA drift và chạy lại idempotent sau khôi phục.
- Frontend: 98 tests PASS, TypeScript/Vite build PASS. Browser dùng fixture cục bộ; tạo/rotate/delete, nhập đúng db_user, dọn password khỏi input, readonly user, focus/320px/zoom được kiểm tra. Không dùng credential VPS trong browser.

AGY tham gia review thiết kế (source excerpt, không có credential): các điểm về quyền provisioning, che statement log, HBA, quyền DB chéo và thứ tự REASSIGN/DROP đã đối chiếu với code, tài liệu PostgreSQL và smoke thực tế. Không áp dụng gợi ý slash đóng regex vì không đúng cú pháp PostgreSQL16. Browser qua SSH/live credential bị chính sách thực thi tự động chặn; thay bằng browser fixture cộng kiểm thử API/native trên VPS. Console fixture có 404 favicon và lỗi Vite khi dọn file preview tạm; không dùng làm bằng chứng cho một phiên browser production.

Log riêng VPS: `/opt/hosting-native/dbusers-control-test.log`, `dbusers-node-test.log`, `dbusers-native-smoke.log`. Fixture hosting/role/DB đã xóa; secret-free deletion manifests được giữ có chủ đích.

## Còn lại

MariaDB password users, PostgreSQL custom grants/readonly, backup/restore/import/export, quota/accounting DB, bảo trì DB qua panel khi vượt quota, MongoDB/SQL Server và gateway DB cho khách hàng vẫn thuộc backlog. Shared PostgreSQL không tính CPU/RAM truy vấn vào cgroup riêng từng hosting. Chưa mở public database listener.
