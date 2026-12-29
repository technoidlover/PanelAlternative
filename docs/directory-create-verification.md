# File Manager — Create New Folder, 07/12/2026

Đã triển khai và nghiệm thu `CP.FILES.FILE_MANAGER.CREATE_DIRECTORY`: tạo thư mục rỗng đúng vị trí, đường dẫn ngoài vùng bị chặn. Không đóng toàn File Manager hoặc các thao tác con khác.

## Phạm vi

Toolbar Thư mục mở dialog Tạo thư mục mới gồm tên và vị trí cha; mặc định cwd, để trống là gốc vùng. Dùng chung FileCreateDialog với Tạo tệp mới qua kind=file/directory, mặc định file giữ tương thích. Bỏ biểu mẫu tạo thư mục inline cũ, tránh hai cách tạo khác nhau trên cùng màn hình. Giữ upload và các thao tác khác.

Tái sử dụng POST `/api/v1/hosting-accounts/{id}/files/directories`, body area/path, cookie/CSRF/lifecycle/UID/quota và exclusive mkdir hiện có. Không thêm API/daemon/dependency. Tên một segment, cha tương đối phải có sẵn; kiểm traversal, absolute/backslash/control, Unicode surrogate, byte/depth limits chung với Create File. Không tạo cha đệ quy hoặc thay tệp/thư mục trùng tên.

Dialog có draft/Cancel/Escape, lỗi giữ input, đổi input bỏ lỗi cũ. Pending khóa tên/cha/Cancel/close/Escape/submit lặp; timeout client 30 giây, không tự retry. Abort/transport failure không đảm bảo filesystem rollback: hủy và làm mới để kiểm tra trước khi thử lại. Tạo folder không đóng/đổi editor khác; draft giữ nguyên. Dotfolder tạo khi Show Hidden tắt có hướng dẫn bật preference, không tự hiện hoặc đổi thiết lập.

Backend giữ mode **0755 ở public_html/app, 0700 ở private/tmp**. Không dùng quyền mới để làm test qua hoặc sửa runtime/access policy. Đây là quyền mặc định của mkdir hiện có; dùng Permissions nếu cần đổi riêng sau đó.

## Bằng chứng

Đã đọc [File Manager docs](https://docs.cpanel.net/cpanel/files/file-manager/), mở + Folder trên cPanel mẫu 138.0.37: New Folder Name, New Folder will be created in, Create New Folder/Cancel. Đợi opacity transition kết thúc rồi chụp `output/playwright/reference-create-directory.png`, xem snapshot `.local/directory-reference-snapshot-private.log`, sau đó Cancel và đóng browser. Không submit tạo thư mục hoặc đổi dữ liệu trên mẫu.

- **243 frontend tests PASS**, không skip; TypeScript/Vite PASS. `.local/directory-create-frontend-test.log`, `directory-create-build.log`. Mười test mới kiểm POST body/path/CSRF/cookie/signal, strict success, conflict/no retry, invalid path trước fetch, timeout ambiguous-state, directory dialog và default file compatibility/toolbar gating.
- `deploy/verify-directory-create-dev.py` tạo account riêng, mkdir và list empty trong bốn vùng; đúng mode theo vùng, không thay existing directory/file, traversal bị chặn. Lượt đầu fixture giả định tất cả 0755 nên fail tại private; đã đối chiếu native source/policy, sửa fixture kỳ vọng 0700 cho private/tmp, dọn fixture cũ và chạy lại. Không nới quyền hoặc đổi backend.
- `/opt/hosting-native/directory-create-native-test.log`: PASS native four-area empty mkdir, collision/path, original existing.txt SHA unchanged, own account/root journal deleted. Browser tests chỉ sửa draft của existing.txt, không lưu nó.
- `.local/directory-create-public-check.log` pass:true: toolbar/dialog duy nhất; invalid path không gửi API; real existing file/directory 409 và missing parent 404 giữ inputs; nested folder rỗng/mode0755; cwd prefill/navigation; Create File vẫn tạo được inside.txt trong thư mục mới; hidden folder notice/preference; Cancel/success giữ editor khác có draft; delayed real POST khóa pending và không duplicate Enter; Meridian/Jupiter 1440/900/390 focus/Tab/Escape/no document overflow; mobile Unicode folder.
- Lượt browser đầu helper kiểm success notice bằng exact string nên không khớp hướng dẫn bổ sung cho hidden folder. Đã sửa matcher của harness, dọn fixture, tạo mới và chạy lại pass:true; không đổi logic sản phẩm để né failure. Nhánh đóng editor sau kiểm dùng confirm stub chấp nhận bỏ draft, guard sản phẩm vẫn giữ nguyên.
- Ảnh `output/playwright/directory-create-{meridian,jupiter}-{1440,900,390}.png`, đã xem mobile và dialog mẫu. Mechanical detector trả danh sách rỗng; không phải audit accessibility đầy đủ hoặc pixel parity toàn shell. Các HTTP 409/404 trong console là negative fixtures, không có JS error mới được ghi nhận.
- Sub-agent viết test file, parent làm source/integration/deploy/native/public. AGY `.local/agy-directory-create-review.json` chỉ review brief, không audit source hoặc tự chạy native.

## Deploy và giới hạn

Frontend-only: `deploy/deploy-directory-create-dev.sh` kiểm binary baseline, stage assets, backup/đổi index và rollback khi health lỗi. Backup `/opt/hosting-native/backups/directory-create-20261207T164009Z` UTC. Assets `index-poN0LOkp.js`, `index-DqLpR1sr.css`, CodeMirror lazy `CodeEditor-BDdkj23A.js`.

Panel SHA256 giữ `d422d07793c4a62c3b2db7c42440ccf124ee5f54086b0bc979c9709b8e093686`; agent giữ `dd28aa073ab33de0276a99d06e5c8f67c5cd18ffb2112fcfc81bae9c86d58910`, schema 3. Không restart/migration/backend/runtime/mail/database changes; không chạy lại control/node suites cho mốc này. Vite còn cảnh báo chunk lớn, chưa benchmark production.

Browser reference/public đã đóng, mọi fixture riêng của lượt fail và final đã dọn; root journal final đã xóa. Không tạo password/API key lâu dài; artifact SSO một lần đã tiêu thụ lưu trong `.local` ngoài Git, không đưa vào source/evidence JSON.

Checklist release_done 9, chỉ thêm CREATE_DIRECTORY. Bulk/recursive parent creation, template, toàn UI File Manager, trash/search/archive formats và các chức năng khác vẫn mở. Thư mục mới không tự tạo website/domain/runtime.
