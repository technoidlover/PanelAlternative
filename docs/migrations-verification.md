# Versioned control-plane migrations — 05/12/2026

Cập nhật06/12/2026: production hiện ở schema2 `admin-password-auth`; baseline1 và checksum giữ nguyên. Dùng [quy trình nâng cấp admin-password](admin-password-auth.md) và `deploy/deploy-admin-password-dev.sh` cho mốc này. Script adoption v1 bên dưới là quy trình lịch sử; không dùng binary/rollback cũ với schema2. [Kiểm chứng mới](admin-password-verification.md) ghi kết quả nâng cấp và bảo toàn dữ liệu.

Mốc này bổ sung migration ledger và kiểm tra tương thích khi khởi động panel Go. Email tiếp tục tạm gác; không thay đổi frontend, firewall, public listeners hoặc agent native.

## Hành vi

- `schema_migrations` lưu version liên tiếp từ1, tên duy nhất, SHA-256 SQL và applied_at. Chuẩn hóa CRLF thành LF trước khi thực thi/băm; các thay đổi nội dung khác vẫn làm thay đổi checksum.
- `internal/control/schema.sql` là baseline v1 `native-panel-baseline`, được đóng băng tại thời điểm này. Database mới và database legacy chưa có ledger chạy baseline trong transaction, kiểm tra cấu trúc rồi mới ghi nhận phiên bản. Ledger rỗng được xem là baseline đang chờ, không tự coi là tương thích.
- Chạy migrate lần nữa không chạy lại baseline/seed/trigger DDL và không sửa applied_at. Không tự sửa ledger có sai tên/checksum, thiếu phiên bản ở giữa hoặc phiên bản mới hơn binary.
- Migrate dùng READ COMMITTED tường minh, advisory transaction lock20872083 trước khi đọc ledger, lock_timeout5giây và statement_timeout60giây. Cả đợt pending DDL và ledger commit hoặc rollback cùng nhau. Thất bại/cancel trả lỗi để người vận hành kiểm tra và thử lại.
- Kiểm tra thêm153 cột bắt buộc của các bảng baseline trong đúng current_schema, gồm tên/type/nullability. Database legacy thiếu cột hoặc sai kiểu/nullability không được đóng dấu v1. Cho phép đối tượng/cột bổ sung. Không lấy bảng app từ schema khác trong search_path để bù phần thiếu.
- `panel --schema-status` không thay đổi dữ liệu/schema, dùng REPEATABLE READ READ ONLY, trả JSON current_version/required_version/compatible/uninitialized/pending/migrations. Exit0 chỉ khi tương thích, exit1 khi còn pending, sai ledger/cấu trúc hoặc không kết nối được DB. Lỗi inspection/connect có mã error chung trong JSON và chi tiết ở stderr; DATABASE_URL vẫn là cấu hình bắt buộc.
- Khởi động panel bình thường gọi CheckSchema trước bootstrap key, worker hoặc HTTPS listener. Không tự migrate lúc khởi động; người vận hành phải chạy --migrate trước khi dùng binary mới.

## Kiểm chứng

- `go test ./...` và `go vet ./...` trên máy phát triển đạt;116 nhóm control PASS trên Linux test binary với UID hostingpanel trên hosting_panel_test, mỗi test có schema ngẫu nhiên riêng. Không có test skip trong lượt control này.
- Integration bao gồm adoption giữ nguyên plan/catalog/account snapshot/credential/API key,8 migrator đồng thời, version mới chỉ thực thi một lần, rollback toàn đợt v2/v3, retry sau rollback, checksum/identity/future/gap, status chỉ đọc, CRLF, baseline không chạy lại, column drift, context cancel và transaction isolation không phụ thuộc cấu hình session. Pending DDL làm mất cột bắt buộc cũng rollback cả DDL/ledger trước commit.
- CLI native kiểm tra missing ledger không bootstrap/tạo bảng, migrate/status/replay giữ applied_at, status chạy được với default_transaction_read_only=on, future version chặn cả startup/migrate và lỗi kết nối trả JSON không thành công. Schema test đã dọn.
- Test log VPS: `/opt/hosting-native/migrations-control-test.log` và `/opt/hosting-native/migrations-cli-test.log`. Các fixture upgrade cũ được điều chỉnh để mô phỏng database pre-ledger rõ ràng thay vì yêu cầu bản đã migrate tự chạy lại DDL.
- Đã triển khai VPS: schema version1 tương thích với binary; hai lần so sánh digest mọi bảng ứng dụng trước/sau adoption và replay đều giữ nguyên. Panel/agent active, health cả2083/2087 đạt. Log `/opt/hosting-native/migrations-deploy.log`; UFW tiếp tục inactive.
- Hồi quy HTTPS đăng nhập mật khẩu sau nâng cấp:7 nhóm PASS, gồm cách ly hosting/cookie, file/CSRF, reset/đổi/tắt/lockout và KDF load; fixture đã xóa. Log `/opt/hosting-native/migrations-password-regression.log`.

## Vận hành và giới hạn

Chạy `panel --schema-status` bằng UID/DSN của panel để xem trạng thái; `panel --migrate` để áp dụng. Database được xác định qua DATABASE_URL, không lấy từ request HTTP. Công cụ này không có endpoint public và không cần đưa API key vào dòng lệnh.

Script triển khai phát triển `deploy/deploy-migrations-dev.sh` yêu cầu log test đạt, lưu binary và pg_dump control DB trong thư mục root0700, tạm dừng panel, so sánh digest dữ liệu mọi bảng ứng dụng trước/sau adoption và replay, rồi đổi binary và kiểm tra cả hai listener TLS. Dump chứa thông tin nhạy cảm của control plane, chỉ giữ root trên VPS; không đưa vào source archive. Nếu lệnh lỗi, script phục hồi binary trước đó và khởi động lại panel. Việc này chỉ dành cho adoption v1 tương thích schema cũ, không phải cơ chế down migration tổng quát hoặc auto-restore DB.

Version/checksum và153 cột là kiểm tra tương thích tối thiểu, chưa phải audit đầy đủ constraint/index/function/trigger/permission drift. Ledger không phải chữ ký chống người có quyền sửa DB. Check lúc startup không bảo vệ binary cũ vẫn chạy trong một đợt nâng cấp không tương thích; các lần nâng cấp sau phải có kế hoạch bảo trì/expand-contract riêng. Baseline và manifest v1 phải giữ nguyên; thêm migration có version mới và cập nhật hợp đồng tương thích/test cho thay đổi cấu trúc về sau. Transaction runner chưa hỗ trợ CREATE INDEX CONCURRENTLY, down migration hay backfill lớn chia lô. Khi gặp lock timeout, xử lý transaction đang giữ khóa rồi thử lại; không xóa/sửa ledger để ép bỏ qua lỗi.

Bootstrap key rotation được bổ sung sau mốc này; xem [operator rotation](bootstrap-rotation-verification.md). Audit drift đầy đủ, rehearsal restore dump trên node sạch và zero-downtime upgrades vẫn trong backlog. AGY đã review thiết kế; subagent bổ sung nhóm integration tests, phiên chính tích hợp structural checks/CLI/deployment.
