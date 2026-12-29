# Gói hosting có phiên bản bất biến

03/12/2026, control milestone `versioned-plans-foundation` trên VPS phát triển.

## Hợp đồng

Admin port2087 có scope `plans.read` để lấy danh mục và lịch sử, `plans.manage` để ghi; yêu cầu credential global. User2083 không có các route quản trị gói. API key bị ràng buộc hosting không được cấp quyền quản trị gói; handler vẫn kiểm tra boundary nếu credential trong DB bị cấu hình sai.

- `GET /api/v1/plans`: phiên bản mới nhất của tất cả gói, kể cả gói ngừng cung cấp; `active` là trạng thái danh mục. Giới hạn kỹ thuật200 tên gói.
- `POST /api/v1/plans`: name, cpu_percent, memory_bytes, tasks_max, disk_bytes, inodes. Tạo v1, active=true; trả201 `{plan}`.
- `POST /api/v1/plans/{name}/versions`: expected_version và toàn bộ hạn mức; xuất bản vN+1, giữ trạng thái active; trả201.
- `PATCH /api/v1/plans/{name}`: expected_version, active. Ngừng cung cấp/kích hoạt lại, không thay đổi snapshot; trả200.
- `GET /api/v1/plans/{name}/versions?limit=100&before_version=N`: mới nhất trước, limit1..100, next_cursor là phiên bản cuối để dùng làm before_version trang sau. Unknown/duplicate query bị từ chối. Lịch sử giữ hạn mức; active trong response là trạng thái danh mục hiện tại, không phải trạng thái lịch sử.

Mutation đồng bộ trong transaction, không tạo hosting job. Bắt buộc Idempotency-Key8..128 ký tự. Replay trả cùng status/body ban đầu sau canonical JSON từ PostgreSQL; đổi path/method/body hoặc dùng lại key của hosting job trả409. Advisory lock chống race cả hai namespace. expected_version cũ trả409; hai lần publish đồng thời từ cùng base chỉ một lần thành công. Availability chỉ so phiên bản cấu hình, không phải CAS riêng cho hai lần đổi active trên cùng phiên bản; khóa idempotency vẫn bảo vệ retry của từng request.

Tên mới1..64 ký tự `^[a-z][a-z0-9_-]{0,63}$`. CPU1..1600%, RAM64MiB..16GiB, tasks16..4096, đĩa8MiB..8GiB bội1024, inode32..1000000. Đây là phạm vi native hiện hỗ trợ, không phải giới hạn sản phẩm cuối cùng. Audit ghi tên/phiên bản/thao tác, không ghi credential.

## Snapshot và quota

`plan_versions` giữ hạn mức bất biến; PostgreSQL trigger chặn UPDATE/DELETE/TRUNCATE. Catalog muốn sửa cấu hình phải tăng đúng một phiên bản; không đổi tên. Không có API xóa gói hoặc xóa lịch sử.

Migration backfill account.plan_version từ catalog đang tồn tại, thêm foreign key(name,version), kiểm tra catalog khớp revision. Chạy lại migration không cập nhật snapshot đã gán. Account JSON có plan_version và plan gồm hạn mức của phiên bản đã gán; plan snapshot không mang trạng thái active của danh mục.

Create và change-plan khóa đọc catalog, chỉ chọn gói active và pin phiên bản hiện tại cùng transaction. Khách cũ vẫn reconcile được gói ngừng cung cấp. Áp dụng lại cùng tên sẽ chọn phiên bản mới nhất; không tự nâng hàng loạt và chưa có API chọn tùy ý phiên bản lịch sử. Worker, usage và quota monitor đều đọc snapshot của account, không dùng hạn mức catalog mới nhất. Trạng thái giới hạn gói vẫn là desired; mẫu kernel/hosting job mới cho biết enforcement đã áp dụng.

Downgrade vẫn dùng lifecycle quota hiện hữu: disk_over_limit dừng website/app/DB/SFTP, panel cho phục hồi tệp theo quyền; monitor chỉ tự gỡ cờ disk_over_limit khi giảm đủ dữ liệu, không gỡ billing/admin. DB/mail accounting chưa có.

## Kiểm chứng

Linux PostgreSQL integration và unit:67 top-level tests PASS, bao gồm10 integration +2 unit mới về gói. Mốc node không đổi;101 node tests đã pass trong SFTP. Go test/vet local được chạy cho bản control. Log `/opt/hosting-native/control-plans-tests.log`.

`scripts/smoke-plans-linux.py` chạy native thật: v1 quota128MiB và file12MiB; publish v2 quota8MiB không đổi worker/kernelquota/usage của v1. Hosting mới dùngv2. Apply cùng tên xuốngv2 dừng website503; xóa file lớn qua metadata guard, monitor hồi phục website200 và hardlimit8MiB. Ngừng cung cấp chặn tạo hosting mới, không chặn reconcile khách cũ; lịch sử phân trang đúng. Tất cả hosting/UID/file fixture được xóa. Log `plans-smoke.log`.

Hai lượt đầu phát hiện lỗi trong test fixture: helper mount trả tuple, sau đó fixture thiếu index.html. Đã sửa script và chạy trọn lượt sau thành công; không thay production để né lỗi test. Bốn gói verify* được giữ ở trạng thái inactive để giữ snapshot/audit, gồm ba lượt native và một fixture UI. Không còn hosting fixture active.

Live Edge: tạo verifyui_plans_20261203v1, publishv2, xem cả hai trong lịch sử, ngừng cung cấp; portal hiển thị trạng thái thật từ API. Desktop1440, tablet900 và mobile390 được chụp/kiểm tra; mobile innerWidth=scrollWidth390. `output/playwright/plans-live-*.png` là ảnh trước đợt Jupiter kế tiếp. Console401 lúc tải session trước đăng nhập là expected, không có lỗi runtime giao diện.

Frontend quản trị tạo/publish/availability/history, giữ request và idempotency key khi retry kết quả chưa rõ, lọc gói inactive khỏi create/change, cho apply cùng tên khi khác phiên bản. User xem đúng snapshot. Browser verification dùng key tạm có plans.manage, cần revoke và xóa file local khi xong đợt giao diện đang tiếp tục.

Cleanup đã hoàn tất sau mốc Jupiter/mail-domain ngày04/12: browser API key revoke, file secret tạm xóa và hosting fixture Jupiter đã xóa. Các bản ghi gói/revision inactive giữ cho audit như mô tả.

Deploy bằng `deploy/deploy-plans.sh` với bin/panel.plans; không thay node agent. Schema chưa có migration ledger phiên bản tổng quát. Không downgrade sang panel cũ vì worker cũ đọc catalog mới nhất và bỏ qua snapshot.
