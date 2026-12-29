# MariaDB password users — 05/12/2026

Mở rộng luồng database users hiện có sang MariaDB10.11. Email tiếp tục tạm gác; không mở listener DB, thay đổi UFW hoặc cấu hình dịch vụ mail.

## Hợp đồng

API vẫn dùng `/api/v1/hosting-accounts/{id}/database-users`, scope riêng `hosting.database_users`, global admin cho mutation và `hosting.read` cho tra cứu đúng tài khoản. Engine lấy từ database được gán, không nhận endpoint/host/engine tùy ý trong request. Create/rotate/delete, expected_revision, HMAC idempotency, account row lock và job lifecycle giữ nguyên.

GET trả engine `postgresql` hoặc `mariadb`. Các trường PostgreSQL cũ giữ nguyên; bổ sung `connection.mariadb_socket=/run/mysqld/mysqld.sock`, `mariadb_authentication=mysql_native_password`, `capabilities.mariadb=true`. Giới hạn10 user present/40 bản ghi lịch sử áp dụng tổng cả hai engine trong một hosting; nhãn không được tái sử dụng. User hosting chỉ xem, kể cả khi browser fixture cố cung cấp wildcard scope.

MariaDB dùng `hnu_<24hex>@localhost`, riêng một database, plugin mysql_native_password và không có fallback unix_socket. Peer identity `hp_<username>` giữ nguyên. Verifier native là double-SHA1/uppercase hex; plaintext chỉ xuất hiện tạm trong request/memory control và không đưa xuống node. Đây là cơ chế tương thích client của MariaDB10.11/PHP mysqlnd, không có mức bảo vệ verifier như SCRAM. Chưa cung cấp tùy chọn ed25519 hoặc DB public. Xem [MariaDB authentication documentation](https://mariadb.com/docs/server/reference/plugins/authentication-plugins/authentication-plugin-mysql_native_password).

## Quyền và vòng đời

MariaDB credential có SELECT, INSERT, UPDATE, DELETE, CREATE, DROP, REFERENCES, INDEX, ALTER, CREATE TEMPORARY TABLES, LOCK TABLES trên đúng schema, không có GRANT OPTION hoặc quyền global/role/proxy. Dấu `_` trong tên DB được escape khi cấp quyền và đối chiếu chính xác `mysql.db.Db`.

Credential mới chưa có CREATE VIEW/TRIGGER/ROUTINE/EVENT/EXECUTE. Khi xóa, hệ thống kiểm tra không có đối tượng DEFINER mang user đó trong mọi schema, rồi DROP USER để giữ nguyên bảng/dữ liệu. Nếu có drift hoặc DEFINER bất thường thì giữ khóa và báo lỗi, không để lại object mất definer một cách âm thầm. Các đối tượng nâng cao hiện vẫn tạo bằng peer identity; còn thuộc backlog cấp quyền/backup/import/export đầy đủ.

Suspend/rotation/delete chạy ACCOUNT LOCK trước, quét và KILL phiên có giới hạn, kiểm tra lại khi phiên đóng đồng thời. Unlock chỉ sau khi verifier/grants được áp dụng và kiểm tra thành công, hosting không bị khóa. Root manifest claim được fsync trước CREATE; reject tài nguyên đã tồn tại ngoài claim. MariaDB10.11 không có account COMMENT/ATTRIBUTE như một số hệ khác; không giả lập ownership marker bằng cú pháp không được hỗ trợ. Durable claim cùng kiểm tra native identity/grants là căn cứ quản lý. MariaDB DDL không rollback nguyên batch; retry phục hồi tài khoản đã tạo nhưng chưa cấp quyền, không dùng IF NOT EXISTS để nhận user ngoài quản lý.

Node manager chọn engine theo từng database, giữ nguyên generation/history fence và secret-free tombstone sau xóa hosting. Sai định dạng verifier hoặc dùng verifier PostgreSQL cho MariaDB và ngược lại bị từ chối trước side effect.

## SQL và bảo vệ secret

Native client dùng đường dẫn cố định, Unix socket, --no-defaults, môi trường allowlist, không đọc cấu hình home, không reconnect/TCP/local infile. SQL verifier qua stdin; không có trong argv/env hoặc lỗi trả về. Có timeout, hủy process group và giới hạn output.

Trước gửi SQL chứa verifier, client xác nhận tắt statement/binlog/slow logging trong cùng phiên và kiểm tra không có query capture không thể tắt theo phiên. Không thay đổi cấu hình logging toàn cục. VPS kiểm tra ban đầu: skip_networking1; performance_schema/general_log/slow_query_log/log_bin0 và không có audit plugin hoạt động.

Nếu audit/performance capture được bật sau provisioning, metadata và ACCOUNT LOCK/KILL/DROP không chứa verifier vẫn được phép chạy để thu hồi quyền; CREATE/ALTER có verifier bị chặn trước khi gửi. Thiết kế này không đánh đồng lỗi bảo vệ log với việc đã khóa được user. Reconcile giữ user khóa khi hash/grant thất bại; tầng API/job không báo thành công khi chưa hoàn tất.

AGY đã review thiết kế: nontransactional DDL/retry, global_priv.auth_or, wildcard grant, session kill race, client config/audit capture và ASCII bounds. Các điểm này được đưa vào review code và kịch bản kiểm chứng. Password vẫn giới hạn16–128 byte ASCII in được, không whitespace/control/Unicode; UI không lưu browser storage hoặc phản chiếu error body có secret.

## Kiểm chứng

- Go tests/vet: PASS. Linux control96 nhóm cấp cao PASS, không skip; bao gồm mixed-engine mutation/secret boundary, migration bảo toàn verifier PostgreSQL và idempotent upgrade.
- Linux node145 nhóm cấp cao PASS; bao gồm verifier affinity, mixed-engine lifecycle/fence, partial-create recovery, identity/grant drift, DEFINER refusal, session races, stdin capture gate và timeout/output redaction.
- `verify-mariadb-users-dev.py`:8 nhóm PASS trên VPS. PHP PDO thật, sai password, chặn hosting/system DB khác và quyền global; database sentinel kiểm chứng escape wildcard `_`; quyền bảng/DDL và peer cùng truy cập; chặn view/trigger/routine; rotation ngắt SLEEP đang mở và thu hồi mật khẩu cũ; stale revision; suspend/rotation/unsuspend; xóa user giữ dữ liệu; PG/MariaDB cùng hosting; xóa hosting dọn cả hai engine.
- PostgreSQL regression:7 nhóm native PASS với control/agent mới, bao gồm login/default grants, rotation ngắt session, suspend maintenance và cleanup. Fencing/drift verification PASS cho cả fixture PostgreSQL và MariaDB: manifest xóa không secret, stale apply/delete trả409 trước khi tái tạo home; installer vẫn từ chối HBA drift và chạy lại idempotent.
- Frontend102 tests PASS, TypeScript/Vite build PASS và browser fixture390/900/1440px. Báo cáo UI tại [database-users-review.md](../web/tests/browser/database-users-review.md); không dùng credential VPS trong browser.

Binary/control schema và frontend đã triển khai lên `150.95.105.71`; log root ở `/opt/hosting-native/maria-users-control-test.log`, `maria-users-node-test.log`, `maria-users-native-smoke.log`. Hosting, schema và credential của fixture đã xóa. Chỉ giữ secret-free identity/generation tombstone có chủ đích. UFW tiếp tục inactive theo yêu cầu trước đó, panel vẫn loopback2087/2083, MariaDB skip-networking.

Các script: `deploy/verify-mariadb-users-dev.py`, `deploy/verify-database-users-dev.py`, `deploy/verify-database-users-fencing-dev.py`. Deploy binary có backup/rollback riêng tại `deploy/deploy-mariadb-users-dev.sh`; schema upgrade giữ nguyên credential PostgreSQL trước đó.
