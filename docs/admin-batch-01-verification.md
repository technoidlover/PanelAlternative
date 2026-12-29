# Admin WHM — đợt triển khai 01

Ưu tiên toàn bộ admin trước theo yêu cầu mới. Đợt này triển khai API token manager, diagnostics máy chủ, Task Queue Monitor và xuất danh sách tài khoản. **Chưa hoàn tất toàn bộ admin hoặc toàn bộ giao diện WHM.**

## Đã triển khai và kiểm tra

- [x] Manage API Tokens: danh sách, tìm tên, trạng thái, phân trang; cột Name, Created, Expires, Whitelisted IPs, quyền/phạm vi và Actions. Giờ hiển thị UTC+7; form expiry dùng giờ địa phương của trình duyệt có nhãn riêng.
- [x] Tạo token bằng phiên admin với `keys.manage`, CSRF/Origin hợp lệ; chọn scope, CIDR và hạn dùng. Secret chỉ hiển thị một lần trong bộ nhớ component; không lưu vào local/session storage. Trạng thái tạo không xác định chặn gửi lại cho đến khi kiểm tra danh sách.
- [x] Sửa tên/quyền/IP/hạn dùng, đọc lại metadata, chống ghi đè bản sửa hiện tại bằng version hash và khóa hàng DB. Scope/CIDR có hiệu lực với yêu cầu tiếp theo, kể cả cookie session đã được tạo từ token.
- [x] Thu hồi với xác nhận đúng tên; credential và cookie session dẫn xuất đều bị từ chối sau thu hồi. Key bootstrap, `admkey_` nội bộ và password-login keys không xuất hiện trong danh sách token thường.
- [x] Service Status native: 9 systemd units cố định; Active/Sub/Load/MainPID/MemoryCurrent, host/load/RAM/root filesystem và swap. Dịch vụ thiếu hoặc không đọc được hiển thị riêng; không suy từ Active thành ứng dụng khỏe.
- [x] Disk Usage: mount, nguồn/thiết bị, filesystem, tổng/đã dùng/%/trống/khả dụng và bộ đếm I/O tích lũy. Network/FUSE không gọi statfs để tránh chặn request.
- [x] Process view: PID, PPID, UID/user nếu đọc được, comm, RSS và CPU ticks. Không lấy argv hoặc environment.
- [x] Task Queue Monitor native: tìm job/account, lọc status/operation, phân trang và chi tiết; Created/Updated/Run after/Lease until đúng cột dữ liệu lưu. Lỗi chỉ là text, giới hạn độ dài; không trả payload job.
- [x] List Accounts CSV: dùng **bộ lọc đã submit**, xuất mọi trang trong giới hạn 10.000 tài khoản/8 MiB; UTF-8 BOM, CRLF, escape CSV và chặn công thức spreadsheet. Từ chối query lạ/lặp, HTML, phản hồi thiếu hoặc quá lớn. Download không tự lặp khi lỗi.

Các dấu tick trên là mốc chức năng hẹp; không thay thế checklist nghiệm thu parity.

## Bằng chứng

- Frontend: **269/269 PASS**; TypeScript/Vite build PASS. Vite còn cảnh báo chunk lớn; chưa tối ưu toàn bộ bundle.
- Backend trên Linux/PostgreSQL: **227 test PASS**, 1 test cũ opt-in `TestIntegrationTenantDatabaseNativeBothEngines` không chạy trong đợt này. `go vet ./...` PASS. Không tuyên bố đã chạy lại toàn bộ agent suite vì không đổi agent.
- CSV integration kiểm tra 27 tài khoản khớp bộ lọc, vượt kích thước trang mặc định 25; tài khoản ngoài bộ lọc không xuất hiện. Quyền thiếu 403, key bound 403, cổng user 404; query sai 400.
- Native token: metadata không chứa secret, stale version 409, giảm scope 403, CIDR 403, expiry 401, gia hạn và thu hồi; cleanup fixture thành công.
- Native derived session: cookie Secure/HttpOnly, cùng cookie mất quyền theo scope/CIDR, được phép lại sau khôi phục ACL và **401 sau thu hồi nguồn**. Không thay tài khoản/config/dịch vụ có sẵn.
- So OS thật: swap khớp `/proc/meminfo`, PID panel khớp `systemctl show MainPID`, tổng root filesystem khớp `statvfs`.
- Public HTTPS/Edge: đăng nhập admin bằng mật khẩu, mở các công cụ qua menu WHM; lọc/làm mới diagnostics, job detail, tải CSV, vòng đời token, kiểm tra 1440/900/390 px. CSV lọc `usertest` tải về đúng một hàng; token fixture đã thu hồi.
- Public negative: lọc rỗng xóa hàng cũ; job 403 xóa dữ liệu cũ và retry hồi phục; diagnostics response sai bị từ chối; token tìm tên không khớp có empty state.
- Antigravity (`agy`) review kiến trúc và ba sub-agent được dùng song song. Rà soát chéo phát hiện lỗi clock skew trong validator token; đã sửa để tin lifecycle snapshot của server, không so expiry với đồng hồ browser.

Kết quả không chứa secret: [acceptance record](reference/admin-batch-01-acceptance-record.json). Script tái kiểm có fixture cleanup: `deploy/verify-admin-batch-01-dev.py`, `deploy/verify-admin-batch-01-session-dev.py`, `deploy/verify-admin-batch-01-metrics-dev.py`.

Ảnh cuối: [token desktop](../output/playwright/batch01-admin-final-Manage-API-Tokens-in-WHM-1440.png), [token mobile](../output/playwright/batch01-admin-final-Manage-API-Tokens-in-WHM-390.png), [actions sau cuộn ngang](../output/playwright/batch01-admin-final-token-actions-390.png), [Service Status](../output/playwright/batch01-admin-final-Service-Status-1440.png), [Disk Usage](../output/playwright/batch01-admin-final-Show-Current-Disk-Usage-1440.png), [Task Queue](../output/playwright/batch01-admin-final-Task-Queue-Monitor-1440.png), [form token WHM mẫu chỉ đọc](../output/playwright/batch01-reference-token-create-form.png).

## Giới hạn còn mở

| Đầu mục | Chưa hoàn tất |
|---|---|
| Token manager | Chức năng native đã kiểm, nhưng toàn bộ bố cục/form/ACL grouping, wording và các trạng thái chưa đạt full visual parity với WHM. Scope là API của sản phẩm, không phải WHM wire compatibility. Version là content hash, chưa chống ABA khi metadata bị đổi rồi khôi phục y nguyên. |
| Service Status | Allowlist cố định 9 units; chưa có monitored-service selection/probe semantics như WHM hoặc điều khiển restart. |
| Disk Usage | Chưa đo iostat rate/latency theo thời gian. Counter tích lũy không được gọi là tốc độ. |
| Processes | Chưa CPU %, cây tiến trình đầy đủ, kill hoặc trace. Danh sách giới hạn 500 kết quả/quét 8192 mục; comm không phải đầy đủ command line. |
| Task Queue Monitor | Theo mô hình jobs native queued/running/succeeded/failed; chưa tương đương Processing/Pending/Scheduled/Deferred, command, child timeout và remaining retries của WHM. Chưa retry/cancel/reorder. |
| List Accounts | Chỉ đóng thao tác EXPORT; SEARCH/LOGIN và toàn bộ List Accounts parity vẫn có gate riêng. |
| Toàn admin | Security Center, service configuration/restart, DNS/SSL, backup/restore, reseller, transfers, IP/clusters, locale, plugins/store/gateway và nhiều thao tác account/package còn mở. Email tiếp tục giữ ưu tiên sau theo yêu cầu tạm bỏ qua trước đây. |

Không ghi N/A cho legacy/vendor hoặc loại khỏi mẫu số khi chưa có quyết định sản phẩm. Mọi runtime tiếp tục mở cho mọi hosting; đợt này không thêm feature gate runtime.

## Đối chiếu cPanel/WHM

Server mẫu `118.27.117.204`, phiên bản **11.138.0.37**. Đã mở Service Status, Disk Usage, Task Queue Monitor, Manage API Tokens và form Generate API Token. Token form chỉ điền rồi xóa trường để quan sát; **không Save**, không tạo/thu hồi token hoặc đổi dịch vụ trên mẫu. Lần capture đầu Tokens/Queue mới có shell/loading; không dùng ảnh đó làm bằng chứng đủ parity. Token listing/form được đọc lại sau khi hydrate. List Accounts được khảo sát riêng.

Nguồn chính thức: [API Tokens](https://docs.cpanel.net/whm/development/manage-api-tokens-in-whm/), [Service Status](https://docs.cpanel.net/whm/server-status/service-status/), [Task Queue Monitor](https://docs.cpanel.net/whm/server-status/task-queue-monitor/), [Disk Usage](https://docs.cpanel.net/whm/system-health/show-current-disk-usage/), [List Accounts](https://docs.cpanel.net/whm/account-information/list-accounts/). Không sao chép branding cPanel.

## Triển khai và khôi phục

Public admin: [cổng 2087](https://hostingmail.minhtech.com.vn:2087). User [2083](https://hostingmail.minhtech.com.vn:2083) vẫn health OK. Schema **3**, agent giữ nguyên; không migration dữ liệu.

Panel SHA-256: `75b2a884c36aa4a1cdf1ae543354d00763a63e72577db8077ec4e8c076f990bc`. Agent: `dd28aa073ab33de0276a99d06e5c8f67c5cd18ffb2112fcfc81bae9c86d58910`. Frontend: `index-BcK-l2W0.js`, `index-DRGsF8U3.css`. Token page mặc định 10 dòng, chọn 10/20/50/100 theo mẫu.

Backup trước đợt: `/opt/hosting-native/backups/admin-batch-01-20261207T170925Z`; backup trước bổ sung metrics/table: `/opt/hosting-native/backups/admin-batch-01-20261207T172055Z`; trước UI phân trang cuối: `/opt/hosting-native/backups/admin-batch-01-clockfix-20261207T172601Z`. Mỗi backup giữ panel/index tương ứng; assets có hash giữ lại. Deployment kiểm baseline hash, test PASS, schema và health hai cổng, có rollback panel/index khi cập nhật backend lỗi.

## Bước tiếp theo

1. Account Information/Functions + Packages: ưu tiên đóng các workflow đã có backend bằng UI đầy đủ và fixture lifecycle; không dùng màn hình chọn account làm thay cho toàn bộ từng công cụ.
2. Hoàn thiện monitored services/process/queue và Security Center; dùng adapter native có allowlist và audit, tách hành động phá hủy khỏi chẩn đoán chỉ đọc.
3. DNS/AutoSSL, backup/restore, quản trị database; sau đó reseller/migration/IP/clusters và store/plugin/developer gateway. Tái sử dụng thư viện và dịch vụ nguồn mở phù hợp, kiểm license và hậu điều kiện trước đánh dấu triển khai.

Tiến độ đếm tự động: [admin-progress.md](admin-progress.md). Tỷ lệ checklist đo nghiệm thu từng dòng, không đo công sức hoặc thời gian còn lại.
