# File Manager — Create New File, 07/12/2026

Đã triển khai và nghiệm thu `CP.FILES.FILE_MANAGER.CREATE_FILE`: tên hợp lệ tạo tệp rỗng đúng thư mục, trùng tên/đường dẫn sai có thông báo. Chỉ đóng thao tác Create File, không toàn File Manager hoặc Create Directory.

## Phạm vi

Toolbar có Tệp cho phiên có quyền ghi; mở dialog Tạo tệp mới, tên và thư mục tạo trong vùng hiện tại. Thư mục mặc định là cwd, để trống là gốc vùng. Người dùng chọn thư mục tương đối khác trong cùng vùng; cha phải tồn tại. Tên là một segment, không slash/backslash/traversal/control, nhãn tối đa 255 byte, tổng path 1.024 byte/32 phần; kiểm roundtrip Unicode để không biến lone surrogate thành ký tự thay thế. Không tự tạo thư mục cha.

Tái sử dụng PUT `/api/v1/hosting-accounts/{id}/files/content` với content_base64 rỗng và expected_sha256 rỗng. Backend đã có exclusive publication/UID/quota/ownership/CSRF và không ghi đè tên có sẵn; không thêm API/daemon/dependency. Frontend chỉ xác nhận thành công khi size=0 và SHA256 đúng empty digest `e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855`. Sau thành công tải lại listing và xóa selection.

Cancel/Escape không tạo tệp. Pending khóa name/directory/Cancel/close/Escape và submit lặp. 409 hoặc cha không có giữ inputs, sửa input xóa lỗi cũ. Timeout client 30 giây, không tự retry; abort không đảm bảo rollback filesystem, thông báo phải hủy/làm mới để kiểm tra trước khi thử lại. Request/reply chưa xác nhận không được coi thành công hoặc xóa file tự động.

Tạo tệp mới không điều hướng hoặc đóng editor khác, vì vậy draft đang sửa giữ nguyên cả khi Cancel lẫn thành công. Không tự mở editor tệp mới; dùng Đọc/sửa để mở và lưu sau đó. Dotfile được phép tạo, khi preference ẩn sẽ có hướng dẫn bật Show Hidden; không tự đổi preference hoặc làm tệp ẩn lóe lên. Quyền ghi/lifecycle/busy/CSRF dùng guard hiện có; read-only không có nút Tệp.

## Đối chiếu và kiểm thử

Đã đọc [File Manager docs](https://docs.cpanel.net/cpanel/files/file-manager/): New File Name, New file will be created in, Create New File. Đã mở cPanel mẫu 138.0.37, nhấn + File, xem hai trường/tác vụ và Cancel, không submit tạo file trên mẫu. `.local/create-reference-snapshot-private.log` ghi đúng controls hiển thị; ảnh `output/playwright/reference-create-file.png` được chụp lúc dialog đang chuyển trạng thái, chủ yếu thể hiện toolbar, không dùng làm bằng chứng pixel parity modal.

- **233 frontend tests PASS**, không skip; TypeScript/Vite PASS. `.local/file-create-frontend-test.log`, `file-create-build.log`. Test root/nested/Unicode/UTF-8 boundaries/depth/traversal, no-overwrite payload/CSRF, exact empty reply, malformed/error/no retry, timeout ambiguous-state và SSR dialog/readonly/busy toolbar. Fixture đầu tính nhầm 1.022 thành 1.024 byte; đã sửa dữ liệu boundary, giữ nguyên giới hạn sản phẩm và chạy lại toàn bộ.
- `.local/file-create-public-check.log` pass:true: invalid name/parent traversal không gửi network; real collision 409 giữ inputs và original SHA; missing parent lỗi; empty file ở nested directory đúng SHA; mở/sửa/lưu CodeMirror; cwd prefill; hidden creation notice; giữ editor khác có draft; delayed real PUT khóa controls và không duplicate; cả Meridian/Jupiter 1440/900/390 focus/Tab/Escape/no overflow; mobile Unicode filename.
- Nhánh đóng editor khác sau test dùng confirm stub chấp nhận bỏ draft; sản phẩm không bỏ qua guard. Pending test dùng request native thật, không fake response thành công. Browser ghi HTTP 409/404 đúng negative fixture; một lượt burst listing trả 429, nút Thử lại phục hồi, `.local/file-create-list-recovery.log` pass:true. Chưa benchmark tải/concurrency hoặc sửa toàn cơ chế tree/list throttling từ mốc này.
- `deploy/verify-file-create-dev.py`: account riêng, empty create/read đúng empty SHA trong public_html/app/private/tmp, existing collision không đổi bytes, traversal bị chặn. Sau public tests, đọc lại SHA của existing.txt xác nhận giữ nguyên rồi xóa account/root journal. `/opt/hosting-native/file-create-native-test.log` ba dòng PASS. Các tệp mới test có thể được sửa như user bình thường; kiểm bảo toàn áp dụng tệp existing.txt có sẵn trước thao tác create.
- Ảnh `output/playwright/file-create-{meridian,jupiter}-{1440,900,390}.png`, đã xem mobile. Mechanical detector trả danh sách rỗng; không suy ra đầy đủ cPanel shell/pixel parity hoặc audit accessibility từ đây.
- Sub-agent viết tests, parent làm source/integration/deploy/public. AGY `.local/agy-file-create-review.json` review brief, nêu pending/ambiguous-response risks; không source audit. Timeout và hướng dẫn kiểm hậu điều kiện được bổ sung, không dùng lời review thay test.

## Deploy, cleanup và phần còn mở

Frontend-only, `deploy/deploy-file-create-dev.sh`: baseline binary hashes, stage assets/backup index, atomic index switch và rollback khi health lỗi. Backup cuối `/opt/hosting-native/backups/file-create-20261207T105943Z` UTC. Assets `index-C9qLb1Uw.js`, `index-DqLpR1sr.css`, lazy `CodeEditor-DnRC9QaG.js`. Bản trung gian trước bổ sung timeout không phải bản nghiệm thu cuối.

Panel SHA256 giữ `d422d07793c4a62c3b2db7c42440ccf124ee5f54086b0bc979c9709b8e093686`, agent giữ `dd28aa073ab33de0276a99d06e5c8f67c5cd18ffb2112fcfc81bae9c86d58910`, schema 3. Không backend/migration/runtime/mail/database change, không restart services. Vì vậy không chạy lại control/node suites trong mốc này. Vite vẫn cảnh báo chunk >500 kB; chưa benchmark production.

Browser reference/public đã đóng. Account fixture/root journal đã xóa, không tạo password/API key dài hạn; SSO một lần đã tiêu thụ nằm trong `.local` ngoài Git, không đưa vào source/evidence JSON. Health 2083/2087 và service active được kiểm sau deploy.

Checklist release_done 8, chỉ thêm CREATE_FILE. Bulk create, tạo cha tự động, template/encoding, full File Manager UI và các mục còn thiếu vẫn mở. Tạo file không có nghĩa đã tạo website/domain/application mới.
