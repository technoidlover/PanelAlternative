# Admin WHM — đợt triển khai 02

Đã triển khai tiếp Account Functions và Packages lên [admin 2087](https://hostingmail.minhtech.com.vn:2087). Đợt này có các công cụ riêng thay vì đưa mọi menu về account overview hoặc danh mục gói chung. Không tuyên bố đã hoàn tất toàn bộ admin hay toàn bộ UI WHM.

## Đã kiểm chứng

- [x] Upgrade/Downgrade an Account: chọn hosting qua danh sách tìm kiếm/phân trang phía server, đọc lại account và job trước khi gửi; chọn gói đang cung cấp, đối chiếu CPU/RAM/tasks/disk/inode. Chỉ báo hoàn tất sau job đúng account thành công và đọc lại đúng phiên bản/hạn mức.
- [x] Manage Account Suspension: khóa thanh toán và khóa quản trị độc lập; khóa quản trị yêu cầu thêm `hosting.admin_suspend`. Mở một lý do không gỡ lý do còn lại. Có chọn account, tiến trình và xác nhận trạng thái riêng.
- [x] Terminate Accounts: xác nhận chính xác username, chờ native delete job và lifecycle `deleted`; dọn đúng tài khoản được chọn. UI ghi rõ không có Keep DNS/giữ backup trong quy trình hiện tại.
- [x] Add/Edit a Package: trang riêng theo menu; tạo gói với hạn mức native, chọn gói và xuất bản phiên bản mới. Bản sửa giữ nguyên tài khoản đã gán phiên bản cũ; không gọi đây là đồng bộ hàng loạt WHM.
- [x] Delete a Package: API `DELETE /api/v1/plans/{name}`, global admin + `plans.manage`, JSON chính xác `expected_version`/`confirm_name`, CSRF/Origin, kiểm version và replay cùng idempotency key. Xóa catalog thật, không thay bằng `active=false`.
- [x] Chặn xóa khi bất kỳ account nào còn tham chiếu, **kể cả account đã deleted**; chặn xóa gói active cuối. Immutable revision/audit/idempotency history giữ nguyên. Tên đã xóa không được tạo lại vì revision đầu đã được giữ; trả 409.
- [x] Giao diện gọn theo hai bước: chọn account rồi chỉ hiện phần thao tác cùng nút đổi account; không giữ cả bảng dài phía trên form. Hỗ trợ desktop/mobile, bảng có vùng cuộn ngang khi cần.
- [x] Khi phản hồi mutation không xác định, giữ nguyên payload và idempotency key cho lần retry chủ động. Đã biết commit nhưng đọc lại lỗi thì chỉ retry GET. Credential thay đổi hủy pending UI cũ; callback muộn không ghi đè form mới. Add Package không có nút refresh làm mất draft đang gửi.

Các dấu tick này là mốc chức năng hẹp. Chỉ bốn thao tác riêng đạt release gate trong đợt: CHANGE package, UNSUSPEND, DELETE hosting và DELETE package. Các phần còn thiếu được giữ mở ở checklist.

## Kiểm thử

**284 frontend PASS**, TypeScript/Vite build PASS; **236 control tests PASS trên Linux/PostgreSQL**, 1 test cũ opt-in native database engines không chạy trong đợt này. `go vet ./...` PASS. Agent binary và schema không thay đổi; không tuyên bố chạy lại toàn agent suite.

Backend Delete Package có kiểm: input lặp/unknown/null/sai case/quá lớn/query lạ, scope thiếu, hosting-bound key, user listener404, CSRF/Origin, version sai, replay, tên đã xóa, account active/deleted tham chiếu, FK backstop, gói active cuối và assignment fencing. Dùng schema test riêng, không chỉnh data thật.

Native fixture riêng trên VPS:

1. Tạo ba gói, kiểm replay và một gói chưa gán được xóa thật; kiểm 400 tên xác nhận sai, 409 stale, replay đúng phản hồi.
2. Provision static hosting với UID riêng, gói lớn; cấp 12 MiB dữ liệu thật dưới kernel quota.
3. Hạ xuống **9 MiB**, kiểm kernel UID quota/inode và systemd CPU/memory/tasks. Hosting có `disk_over_limit`, website thật trả **503**.
4. Trong lúc vượt quota vẫn đọc tệp, sửa thu nhỏ và xóa qua API; trim dữ liệu dưới hạn mức, background reconcile tự gỡ hạn chế, website thật trở về **200**.
5. Khóa billing và admin; mở billing vẫn giữ admin và website503; mở admin mới trở lại200.
6. Xóa hosting, xác nhận home, UID, vhost và slice fixture được gỡ. Account tombstone giữ lại nên gói được tham chiếu vẫn bị từ chối xóa với `plan_in_use`409. Hai gói đã dùng được archive, không xóa lịch sử hoặc account có sẵn.

Public Edge/HTTPS trên tài khoản fixture riêng: tạo/sửa/xóa package, tạo hosting, đổi `basic → business`, khóa hai lý do/mở từng lý do và terminate. Giao diện chờ job và đọc hậu điều kiện; xác nhận sai tên bị chặn. Kiểm 1440px/390px không gây tràn ngang trang. Fixture account được native delete; package chưa gán được true delete.

Public negative: giả lập 503 trước delete rồi retry đúng key/body; sau commit giả lập GET catalog lỗi và chỉ đọc lại, không DELETE lần nữa. Phiên trả về role user/hosting-bound bị công cụ account từ chối trước khi hiện chooser.

Kết quả không chứa credentials: [acceptance record](reference/admin-batch-02-acceptance-record.json). Script native có cleanup: `deploy/verify-admin-batch-02-dev.py`. Hai gói test đã gán chỉ archive; đó là giới hạn bảo toàn lịch sử, không phải fixture native còn chạy.

Ảnh cuối: [đổi gói desktop](../output/playwright/batch02-change-plan-1440.png), [đổi gói mobile](../output/playwright/batch02-change-plan-390.png), [đình chỉ](../output/playwright/batch02-suspension-1440.png), [terminate](../output/playwright/batch02-terminate-1440.png), [delete package](../output/playwright/batch02-delete-package-1440.png). Các ảnh `batch02-reference-*` cùng thư mục ghi UI mẫu chỉ đọc. Native OS cleanup kiểm cả ba hosting browser đã tạo qua các lần thử: home/UID/vhost/slice đều không còn; package chưa gán không còn trong catalog.

## Đối chiếu WHM và nguồn

Server mẫu `118.27.117.204`, WHM **11.138.0.37**: đã mở Delete/Edit a Package, Upgrade/Downgrade an Account, Manage Account Suspension và Terminate Accounts; đọc selector/form/table. Không bấm Delete/Remove/Suspend/Upgrade trên tài khoản mẫu.

Đã đối chiếu [Delete a Package](https://docs.cpanel.net/whm/packages/delete-a-package/) và [Upgrade/Downgrade an Account](https://docs.cpanel.net/whm/account-functions/upgrade-downgrade-an-account/). Giữ cấu trúc chọn đối tượng → thao tác → kết quả và thương hiệu riêng. Các cột owner/Keep DNS/bulk action, ACL reseller và package settings chưa có không được ngụy trang bằng lựa chọn vô hiệu nhưng báo đã hoàn tất.

Ba sub-agent triển khai/review song song. Antigravity nhận **nội dung source đã cung cấp**, không có quyền đọc repo trong lần headless đầu; review sau không chạy tools. Các điểm về TOCTOU/lock/FK/replay/name reuse được kiểm qua backend tests; không ghi AGY đã tự đọc schema hoặc chạy native. Rà soát chéo UI phát hiện refresh làm mất draft và callback sau đổi credential; đã sửa và thêm regression tests.

## Giới hạn còn mở

| Công cụ | Phần chưa hoàn tất |
|---|---|
| Add/Edit Package | Bandwidth, số mail/database/domain/FTP, shell/CGI/locale/IP, feature lists và extension values; chỉnh gói chưa tự áp dụng cho mọi account như WHM. |
| Suspension | Chưa nhập lý do văn bản hoặc khóa reseller unsuspend; native `admin_suspended` là lý do khóa riêng, không được gọi là ACL reseller. Vì vậy SUSPEND full row vẫn partial. |
| Terminate | Chưa bulk/multi-select, Keep DNS và tùy chọn giữ dữ liệu. Chỉ nghiệm thu xóa một account đúng phạm vi. |
| Quota | Đã kiểm static account CPU/RAM/tasks/disk/inode; không suy ra đủ mọi quota mail/database/bandwidth hoặc CloudLinux parity. |
| UI | Chưa toàn bộ visual/wording parity WHM; các atomic action được nghiệm thu không đóng toàn sản phẩm. |
| Job monitor | Poll không có deadline tổng; lỗi đọc chuyển sang read retry thủ công. Không tự gửi lại mutation. |
| Delete package | Tên đã xóa được giữ trong lịch sử và không dùng lại; gói còn bất kỳ account tham chiếu phải archive thay vì xóa. |

Mọi runtime vẫn mở cho mọi user/gói; không thêm gate theo runtime. User UI ngoài các regression dùng chung được xếp sau admin, email giữ ưu tiên sau như yêu cầu trước.

## Triển khai

Schema **3**, agent không đổi. Panel SHA-256: `55c4a62228894bff1708ac92fdd67b7c462f1408deab3a12365a0778382644fd`; agent: `dd28aa073ab33de0276a99d06e5c8f67c5cd18ffb2112fcfc81bae9c86d58910`.

Frontend `index-BYVtp_dB.js`, `index-bKXox-AX.css`. Backup panel/index trước backend đợt02: `/opt/hosting-native/backups/admin-batch-02-20261208T005346Z`; trước UI cuối: `/opt/hosting-native/backups/admin-batch-02-final-20261208T010336Z`. Assets có hash giữ lại; health 2087/2083 và hai dịch vụ được kiểm. Script deploy có guard baseline/schema/test PASS và rollback panel/index khi đổi backend lỗi.

Tiếp theo: hoàn thiện Create/Modify Account, Password/Quota, các trường package/Feature Manager; sau đó Security/service management, DNS/SSL và backup/restore. [Tiến độ admin](admin-progress.md) được tái tạo từ ledger, không lấy số test làm tỷ lệ hoàn thành.
