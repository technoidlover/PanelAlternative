# Database backup và restore vào clone mới

Ngày 05/12/2026, VPS phát triển `150.95.105.71`. Đã triển khai API, worker, native agent và giao diện Jupiter. Email vẫn tạm gác; không thay đổi UFW hoặc mở cổng DB/panel công khai.

## Phạm vi đã làm

Admin tạo, xem và xóa bản sao lưu database cục bộ; khôi phục vào một database mới trong cùng hosting và cùng engine. User hosting xem metadata, không có mutation/download. Bản sao lưu có thể được khôi phục sau khi DB nguồn đã xóa. Khôi phục không sao chép DB users, mật khẩu hoặc grants; ứng dụng cần chuyển sang DB mới sau khi operator kiểm tra dữ liệu.

- PostgreSQL16: bảng thường và sequence trong schema public, archive custom không nén, restore với no-owner/no-acl dưới UID hosting. Kiểm tra table data, serial/sequence, Unicode, PK/FK/index cơ bản.
- MariaDB10.11: InnoDB base tables, auto-increment và FK cùng DB, dump single-transaction. Import dưới UID hosting với binary-mode/local-infile0. Không cấp quyền root/SUPER cho importer.

Preflight từ chối các đối tượng chưa hỗ trợ: views, routines/functions/triggers/events, custom types/extensions, generated columns, RLS, partitions/inheritance, foreign objects, large objects, publication/event triggers, tên bảng không thuộc tập định danh đơn giản và một số default expressions MariaDB. Đây là mốc backup bảng cơ bản, không phải sao lưu mọi schema/hosting/server. Tạm dừng DDL/migration khi tạo backup; chưa bảo đảm snapshot với DDL đồng thời. Bảng/đối tượng nâng cao thuộc backlog, không bị bỏ qua âm thầm.

## API và trạng thái

Tiền tố `/api/v1/hosting-accounts/{id}/database-backups`:

| Method | Đường dẫn | Input/quyền |
| --- | --- | --- |
| GET | collection | hosting.read; user chỉ đọc đúng hosting |
| POST | collection | `{database_id,label}`; global admin + hosting.database_backups |
| POST | `/{backup_id}/restore` | `{name}` là nhãn DB mới chưa từng dùng trong engine |
| DELETE | `/{backup_id}` | body rỗng; xóa archive cục bộ |

Mutation có Idempotency-Key, audit, scope độc lập với database/users/file permissions và CSRF/Origin cho browser. Trả202/job_id; worker dùng ba operation `database_backup`, `database_restore`, `database_backup_delete`. Account lock/one-active-job ngăn thay đổi tài nguyên song song. Create/restore cần ready/unrestricted/idle; delete được phép ready/failed idle khi suspended hoặc vượt quota. Backup create/delete thất bại không đổi lifecycle của website đang chạy; restore thất bại giữ DB clone để operator xử lý.

GET trả metadata id/source DB/engine/label/status/bytes/SHA256/time, không trả đường dẫn native, SQL hoặc dữ liệu trong archive. Trạng thái queued/ready/failed/deleting/absent được phân biệt. Bản ghi absent và nhãn đã dùng giữ tombstone. Hosting delete xóa tất cả archive của hosting; giao diện xác nhận đã nêu rõ không giữ backup để khôi phục hosting sau xóa.

## Native ownership, storage và retry

Archive root-only ở `/var/lib/hosting-native-database-backups`, thư mục0700 và file0600 root:root. Kiểm tra ancestor ownership/mode, symlink/hardlink, inode identity, checksum và kích thước trước import. File tạm/ledger được publish atomic với fsync file/directory. Crash leftovers chỉ dọn trong không gian temp được quản lý; physical archives được tính cả trường hợp publication trước ledger commit.

Giới hạn kỹ thuật:10 bản chưa xóa/40 bản ghi theo hosting,64MiB/archive,512MiB/hosting và2GiB toàn node. Kiểm tra dự phòng dung lượng1GiB cộng64MiB trước tạo archive và trước import. Đây không phải DB quota theo gói; index/WAL/DB growth và cạnh tranh dung lượng trên node chưa có accounting/retention production. Archive PostgreSQL không nén để tránh khuếch đại từ file nén nhỏ.

Importer MariaDB còn giới hạn packet/dòng SQL16MiB và operation timeout25giây. Archive đã lưu/checksum không đồng nghĩa mọi dữ liệu/schema sẽ restore được trong ngân sách đó; operator cần kiểm thử clone trước khi chuyển ứng dụng. Cột lớn hoặc schema/index tốn nhiều tài nguyên có thể bị từ chối hoặc hết thời gian.

Dump/import chạy bằng hp_UID qua Unix socket, archive fd do parent root giữ. Process dùng env allowlist, HOME không có config, no-password cho PostgreSQL, no-defaults cho MariaDB, giới hạn statement/lock timeout, process group, parent-death SIGKILL và stderr không phản chiếu dữ liệu SQL. UID backup/import cùng miền tin cậy của hosting; không phải sandbox mới dành cho dữ liệu của hosting khác.

Native backup journal pin account_id, generation, operation, source/target, archive digest và trạng thái restore. Clone phải là ID mới được Apply đánh dấu fresh trong đúng generation, rỗng trước import và đã có manifest ownership. Retry sau thành công trả journal đã ghi, không import lại và không ghi đè app writes sau restore. Nếu crash/import gián đoạn khiến kết quả chưa rõ, journal giữ incomplete và từ chối chạy lại; operator Reconcile hosting bị lỗi, xóa/kiểm tra clone rồi restore vào nhãn mới. Không tự drop/reset DB có kết quả không rõ.

Apply/delete/backup dùng cùng reconciler lock và durable high-water generation. Hosting deletion giữ fence tối thiểu, xóa records/restore intents/archive metadata; job cũ không tái tạo artifact/home. Root lưu trữ local không mã hóa/off-node; chưa có lịch tự động, retention thương mại, download/upload/import ngoài hệ thống hoặc restore đè DB hiện tại.

## Kiểm chứng

- Local Go tests/vet: PASS.
- Linux control:99 nhóm PASS, không skip; bao gồm authorization, scope, request validation, replay, source-deleted restore, fresh target, backup failure giữ hosting ready và hosting-delete metadata cleanup.
- Linux node:159 nhóm PASS;2 nhóm non-Linux được skip đúng nền tảng. Có checksum corrupt/ownership/capacity/symlink/partial publication/process cancellation, generation/tombstone, uncertain restore và completed replay.
- Frontend:109 tests PASS, TypeScript/Vite production build PASS; browser mock390/900/1440px, readonly user, create/restore/delete, confirmation, retry stable key, loading/error/pending và keyboard focus. Báo cáo/screenshot: [UI review](../web/tests/browser/database-backups-review.md). Browser không dùng key VPS.
- Native VPS: `deploy/verify-database-backups-dev.py`10 nhóm PASS cho hai engine. Snapshot giữ dữ liệu trước UPDATE, restore PK/FK/Unicode/sequence hoặc auto-increment, source không bị ghi đè, native replay giữ app writes mới, restore sau source deletion, xóa backup/hosting dọn archive và giữ minimal fence.

Kiểm thử thật phát hiện header sandbox của mariadb-dump có khoảng trắng trước newline. Parser hiện chỉ bỏ đúng header đã biết sau trim whitespace; có regression LF/CRLF/trailing space, vẫn kiểm tra executable comments và chặn USE/DATABASE/client/file commands ngoài quoted data. Archive không được dùng như SQL importer tùy ý.

AGY đã review thiết kế qua mô tả không có credential; các điểm về nontransactional DDL, crash journal, compression, process/session lifetime, quota/reserve, UID trust domain và fsync được đối chiếu trong code/tests. Không coi mọi gợi ý là đã xác nhận, đặc biệt semantics client binary-mode; runtime thật là bước nghiệm thu.

Log trên VPS: `/opt/hosting-native/db-backups-control-test.log`, `db-backups-node-test.log`, `db-backups-native-smoke.log`. Script deploy có guard test PASS, backup và rollback binary. Fixtures/dữ liệu thử/diagnostic riêng được dọn; archive nào thuộc fixture đều bị xóa.

## Còn lại

Backup schema nâng cao, import/export có kiểm soát, restore đè/cutover tự động, scheduler, retention, mã hóa/off-node storage và clean-node disaster restore; DB quota/accounting/cgroup workload isolation; MongoDB/SQL Server, plugin/store và developer gateway.
