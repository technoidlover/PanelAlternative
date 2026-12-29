# File Manager Permissions — 07/12/2026

Đã triển khai Permissions native ở HTTPS 2083/2087 trên VPS 150.95.105.71, schema 3. Nghiệm thu **thao tác con `CP.FILES.FILE_MANAGER.SET_PERMISSIONS` cho rwx 0000–0777**, không phải toàn File Manager hoặc toàn bộ hình thức cPanel. Các nhóm và những thao tác khác giữ trạng thái riêng.

## UI và đối chiếu mẫu

Trên cPanel 11.138.0.37 tại 118.27.117.204, chọn public_html, mở Permissions: đường dẫn nguồn, bảng User/Group/World với Read/Write/Execute, ba ô quyền số theo cột, Change Permissions và Cancel. Thử bật World Read thấy số World từ 0 sang 4, sau đó **Cancel, không submit**. Ảnh `output/playwright/reference-permissions-138-37.png` đã xem. [Docs chính thức](https://docs.cpanel.net/cpanel/files/file-manager/) là nguồn bổ sung; thử preview không chứng minh backend cPanel đã đổi quyền.

Native có toolbar Quyền truy cập và cột Quyền bấm được. Dialog dùng cùng cấu trúc ma trận chín checkbox, ba ô số owner/group/world và thêm ô octal đầy đủ; số và checkbox đồng bộ. Hiển thị mục đích/current mode, cảnh báo khi thư mục mất owner execute hoặc khi bỏ special bits hiện có. Chỉ tác động mục được chọn, không đổi owner và không áp dụng đệ quy. Thiếu mode từ agent cũ hiển thị — và khóa thao tác; không dựng giá trị 0644 giả.

Modal giữ focus/Tab/Shift+Tab, pending khóa Escape/Cancel, error ở trong dialog; 409 giữ draft và chặn gửi lại, Cancel làm mới listing. Phiên chỉ đọc nhìn thấy mode nhưng không có nút ghi. Cột bảng được sắp Name/Size/Modified/Type/Permissions/Actions; sửa quyền số bị xuống dòng sau khi xem ảnh. Bảng nhỏ cuộn bên trong, mobile dùng cards. Dùng chung hook focus với transfer dialog và kiểm lại Copy sau refactor.

## API và native

```text
POST /api/v1/hosting-accounts/{id}/files/operations
{operation:"chmod",area:"public_html",path:"file",mode:"0640",expected_version:"<64 hex>"}
200 {status:"permissions_changed",area:"public_html",path:"file",mode:"0640"}
```

Control giữ ownership, `hosting.files.write`, Origin/CSRF, account row lock/lifecycle/idle, audit `files.chmod`; chỉ chấp nhận đúng mode `^0[0-7]{3}$`, source version và đường dẫn tương đối. Không nhận content/destination/hash cho chmod, không nhận mode cho operation khác. Kiểm exact status/area/path/mode của reply, không biến reply sai thành success. Client không tự retry mutation.

Agent chạy helper dưới UID hosting, mở từng thư mục cha bằng root/descriptor đã kiểm owner. Leaf dùng O_PATH/O_NOFOLLOW, kiểm pinned inode, owner, type, nlink và version rồi Fchmodat với AT_EMPTY_PATH (x/sys sử dụng fchmodat2). Không mở đọc byte tệp, đổi UID/GID, đi theo symlink hoặc chấp nhận hardlink của file thường. Kernel VPS 6.8.0-151-generic đã chạy được; không hỗ trợ syscall trả 501, không fallback chmod pathname hoặc `/proc/self/fd`.

Hỗ trợ khôi phục file/directory `0000` từ thư mục cha; ancestor vẫn phải có quyền traverse. Chmod metadata không bị ngân sách đọc 8 MiB hoặc budget copy chặn, dùng được trong suspended/over-quota maintenance và không tự gỡ restriction. Chỉ sửa leaf, không chmod area root. Listing trả mode thực có thể gồm special bits; khi lưu chỉ rwx và cảnh báo rõ việc gỡ SUID/SGID/sticky, không cấp các bit đó.

Version chuyển opaque hash v2, thêm raw mode bên cạnh inode/size/mtime/ctime/uid/gid/nlink. Test Linux đã bắt được stale chmod khi timestamp quá sát mà v1 bỏ mode; đã sửa, không nới test. Listing cũ có thể nhận 409 sau nâng cấp và cần tải lại; không migration DB. Không bảo đảm CAS/snapshot trước app cùng UID chủ động tranh chấp. Lỗi audit sau hiệu ứng filesystem vẫn không rollback inode; cần đọc lại, không auto retry.

## Kiểm chứng

- **178 top-level node tests PASS** trên VPS Linux, hai test non-Linux skip đúng nền tảng. Log `/opt/hosting-native/permissions-node-test.log` kết thúc PASS. Có subprocess UID 65534 kiểm file/directory 0000 restore, tệp lớn, inotify xác nhận không open/read byte, dữ liệu và child mode không đổi; unsafe targets, inode/path swaps, special-bit stripping, mode/version với timestamp giống nhau và maintenance quota unavailable.
- **180 top-level control tests PASS** với PostgreSQL thật; một test native DB opt-in skip. `/opt/hosting-native/permissions-control-test.log`. Test mới scope read-only 403, foreign account 404, thiếu version/traversal/mode đặc biệt/field thừa 400, exact payload/reply và audit. Agent trong integration control là mock, native được kiểm riêng.
- **192 frontend tests PASS**, TypeScript/Vite và `go vet ./...` PASS. `.local/permissions-frontend-test.log`, `.local/permissions-build.log`. Tests ma trận octal, cấm special bits, CSRF/path/version, reply sai, network không retry và toolbar read-only/blocked/thiếu lựa chọn.
- `deploy/verify-permissions-dev.py`: tenant cookie + helper UID thật, chmod file/directory, 0000 restore, listing mode khớp kernel, version cũ 409, special mode 400, links 403, owner/GID/bytes không đổi và chmod lúc suspend. Kèm regression transfer. `/opt/hosting-native/permissions-native-test.log` kết thúc `PASS native permissions completed`, fixture xóa và metadata account có sẵn không đổi.
- Browser Edge public `.local/permissions-public-check.log` trả `pass:true`: ba số/checkbox đồng bộ, 0000/restore từ cột mode, byte giữ nguyên, Tab/Shift+Tab, request chmod thật được trì hoãn để kiểm pending, mutation thứ hai xác thực thật tạo stale 409, Cancel tải mode mới; hai theme/ba viewport, Escape và mobile commit. Harness ban đầu dùng URL tương đối và sai trường session; sửa thành URL tuyệt đối + `session.hosting.id`, reset mode fixture rồi chạy lại full check PASS. Không nới API để chạy harness.
- Ảnh đã xem `output/playwright/permissions-{meridian,jupiter}-{1440,900,390}.png` và `permissions-dialog-{meridian,jupiter}-{1440,900,390}.png`. So trường/quy trình Permissions với mẫu; không công bố pixel parity của shell. Regression Copy sau dùng chung hook trả PASS ở `.local/permissions-transfer-regression.log`.
- Sub-agent thực hiện node, parent review/chạy Linux/triển khai. AGY `.local/agy-permissions-review.json` chỉ phản biện brief, không audit source; không lấy các nhận định chung về syscall thay cho kết quả wrapper và kernel thực tế.

## Triển khai, rollback và checklist

`deploy/deploy-permissions-dev.sh` kiểm log/schema rồi stage assets, backup và đổi bộ panel/agent/index, health HTTPS cả hai cổng. Backup đầu `/opt/hosting-native/backups/permissions-20261207T002932Z`; bản sửa cột mode `/opt/hosting-native/backups/permissions-20261207T003408Z` (UTC). Assets cuối `index-COaEbMJX.js`, `index-DbxuifbS.css`, giữ asset cũ. Không thay runtime, database hay email.

Tick chỉ một thao tác rwx đơn mục. Chưa có recursive chmod, ACL/chown, cấp special bits, multi-select/batch, archive/trash/search; toàn File Manager, shell và các dòng rename/copy/move chưa được nghiệm thu đầy đủ theo hồ sơ riêng. Ledger `checklist-completions.json` ghi phạm vi atomic, không tick nhóm cha.

Chốt: browser fixtures/journal đã xóa, native log PASS, account có sẵn giữ metadata và hai service active. Browser reference/native đã đóng; credential/session URL artifacts riêng được dọn ngoài Git. Hash binary local trùng VPS: panel `a6a764c02271db3111aae8e0222dc065b7adaca6e43e4761c46800a3e8cb1c81`, agent `4264406e6fb08aa2a5811d6e4f935cf8b9206cbdb925bceda1da0c72e98731ee`.
