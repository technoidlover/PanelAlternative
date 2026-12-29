# File Manager: toolbar, cây thư mục và hộp thoại — 07/12/2026

Đã triển khai trên VPS 150.95.105.71, HTTPS 2083/2087, schema 3. Đây là mốc giao diện và hardening tiếp theo [file transfers](file-transfers-verification.md). **Chưa đạt toàn bộ File Manager parity cPanel**; các dòng release RENAME/COPY/MOVE tiếp tục mở, dù chức năng native đã chạy.

## Đối chiếu trực tiếp bản mẫu

SSH kiểm lại 118.27.117.204: bản cài đã lên **11.138.0.37**; baseline 11.138.0.36 trong khảo sát trước vẫn được giữ làm lịch sử. Mở File Manager của tài khoản mẫu hiện có bằng session tạm, chọn public_html và lần lượt mở Copy, Rename, Move, rồi Cancel. Không submit mutation và không sửa/xóa tệp trên mẫu.

Quan sát: toolbar có Copy/Move/Rename; Copy/Move có đường dẫn nguồn, ô đường dẫn đích và nút xác nhận/Cancel; Rename có tên mới được focus. Layout là File Manager riêng, cây home trái, bảng Name/Size/Last Modified/Type/Permissions và toolbar dày ở trên. Ảnh Copy đã xem: `output/playwright/reference-file-copy-138-37.png`; snapshot chứa session URL giữ ngoài Git, không đưa token vào hồ sơ. Nguồn docs bổ sung: [File Manager](https://docs.cpanel.net/cpanel/files/file-manager/). Chỉ các hộp thoại đã quan sát, không gọi đó là thử toàn bộ tính năng cPanel.

## Thay đổi native

- `FileWorkspace.tsx`/`.css`: toolbar chọn một mục, Copy/Move/Rename, download/read, tạo thư mục/upload shortcuts và tải lại. Không hiển thị thao tác ghi trên phiên chỉ đọc; khóa khi thiếu lựa chọn/version, lifecycle không cho ghi, đang xử lý hoặc tệp vượt giới hạn đọc/copy. Xóa vẫn ghi rõ **vĩnh viễn**, không giả làm thùng rác.
- `FilesSection.tsx`: checkbox dùng chung selection giữa desktop/mobile, đổi thư mục/vùng xóa lựa chọn, mutation thành công bỏ selection. Tên được render dạng text; mục blocked không chọn được. Nhấp đúp tên để mở, có nút mở riêng để dùng bằng bàn phím/mobile. Vẫn giữ editor/CSRF/navigation guard.
- Cây thư mục bốn vùng public_html/app/private/tmp tải lười từ API, không giả lập thư mục hay mở đường dẫn panel. Queue một request tree cùng lúc, tận dụng listing hiện tại, abort khi ngữ cảnh thay đổi; error/retry khác empty. Có giới hạn API sẵn có; không quét toàn cây trước khi mở trang. Root area khác home đầy đủ của cPanel.
- Native HTML dialog giữ background inert, focus trường đầu, Tab/Shift+Tab trong dialog, Escape/Cancel khóa khi pending. Pending/error giữ focus ở dialog; thành công trả focus về trigger hoặc heading nếu trigger đã bị vô hiệu hóa. 409 giữ input và chặn retry, Cancel tải lại listing/clear selection. Hai loại conflict chưa có mã tách riêng nên cùng yêu cầu làm mới.
- Bổ sung `preflightTenantMove` trước rename/move directory: kiểm toàn bộ đường dẫn đích của con trong 32 phần/1.024 byte, owner/type và giới hạn 4.000 mục/1.000 mục mỗi thư mục. Không mở byte tệp nên tệp lớn hơn budget copy vẫn được di chuyển. Symlink/hardlink/tệp đặc biệt hoặc directory không thuộc tenant trong cây làm cả thao tác bị từ chối; không đi theo link. Exclusive destination và version checks vẫn giữ.

## Kiểm chứng

- **190 frontend tests PASS**, TypeScript/Vite build PASS; `.local/file-workspace-frontend-test.log`, `.local/file-workspace-build.log`. Tests mới kiểm toolbar read-only/busy/no-selection/oversized và selection escaping. Lỗi harness ESM ban đầu do React server dùng Node require, đã chuyển bundle test sang CJS; không sửa production để né test.
- **168 top-level node tests PASS trên VPS Linux**, hai test non-Linux skip. `/opt/hosting-native/file-workspace-node-test.log` kết thúc PASS. Bốn test mới kiểm move/rename depth/byte boundaries, unsafe descendants, file lớn/stale version, entry bounds và không đổi nguồn/đích khi từ chối. Fixture stale version ban đầu tạo entry quá nhanh khiến metadata có thể chưa đổi; sửa bằng thay mtime thật, xác định trước/sau, rồi chạy lại toàn suite PASS.
- `go vet ./...` và Linux cross-compilation PASS. Control không thay đổi mốc này; log 178 control tests PostgreSQL ở mốc trước được giữ, không báo là suite mới vừa chạy. Sub-agent làm preflight và tests trong hai file node, parent review và chạy Linux thật.
- `deploy/verify-file-workspace-dev.py`: cookie user + helper UID tenant thật, kế thừa positive/negative của native transfer, bổ sung directory move quá sâu và nested symlink bị từ chối mà nguồn còn nguyên. Fixture riêng và so metadata account sẵn có. Log `/opt/hosting-native/file-workspace-native-test.log`; kết luận cuối chỉ sau PASS và cleanup.
- Edge public `.local/file-workspace-final-check.log` trả `pass:true`: rename thư mục/file giữ byte; tree copy/move qua toolbar/dialog; real 409 trong modal; Tab/Shift+Tab không thoát; trì hoãn gửi request thật để kiểm pending Escape/Cancel/focus; bốn vùng, hai theme ở 1440/900/390 không overflow; mobile rename và resize dialog. Dirty-buffer test cuối tiêm lựa chọn confirm false/true để kiểm guard xác định; không lấy đó làm test native confirm browser. Lượt đầu dùng native confirm khiến CLI xuất trạng thái modal trước khi script hoàn tất, nên báo cáo cuối dùng lượt xác định có kết quả rõ.
- Đã xem trực tiếp `output/playwright/file-workspace-{meridian,jupiter}-{1440,900,390}.png`, `file-workspace-dialog-{mobile,desktop}.png`; sửa header bảng chồng chữ và thu gọn vùng/path sau khi xem ảnh. Ảnh thuộc fixture, không chứa mật khẩu/token.
- AGY phản biện brief UX `.local/agy-file-manager-ui-review.json`, không audit source. Giữ copy cần quyền ghi theo hợp đồng thực tế dù brief review gợi ý khác; không suy ra quyền từ hình thức nút.

## Triển khai, rollback và phần mở

`deploy/deploy-file-workspace-dev.sh` tái sử dụng pipeline backup/atomic install panel-agent-index và health check. Backup đầu `/opt/hosting-native/backups/file-workspace-20261206T234931Z`, sau sửa focus `/opt/hosting-native/backups/file-workspace-20261206T235322Z`, bản UI cuối `/opt/hosting-native/backups/file-workspace-20261206T235633Z`. Các timestamp là UTC; ngày kiểm chứng theo Việt Nam là 07/12. Assets `index-DCs0oRSZ.js`, `index-B-HwJSLY.css`; giữ asset cũ. Không migration DB hoặc thay chính sách runtime/email.

UI còn khác bản mẫu: vẫn trong shell panel thay vì File Manager riêng, font/mật độ/thứ tự cột chưa đồng nhất, chưa có permissions/path column, home đầy đủ, settings/hidden preference, select-all/multi-select/batch, archive, trash, search, history/back/forward hoặc dialog tạo mới/upload tương đương. Vì vậy tick **mốc triển khai hẹp**, giữ mở ba dòng release và toàn nhóm; không gán kết quả functional thành pixel parity.

Preflight là kiểm tra metadata lạc quan, không snapshot/CAS trước tiến trình cùng UID tranh chấp. Giới hạn RPC 20 giây/hai slot, staging copy sau SIGKILL và lỗi fsync/audit sau filesystem effect vẫn như báo cáo trước; chưa có journal/reaper. Không công bố benchmark hoặc production-ready từ số tests.

Chốt: native log kết thúc `PASS native file workspace completed`, hai service active, fixtures/journal đã xóa và metadata account có sẵn không đổi. Credential/login/session URL artifacts riêng đã dọn, browser đã đóng. SHA-256 agent local trùng VPS `f156336c23067950f4f9b13690f9adcce0146093ed366706b0d31f1a1ad9a44d`. Sample session URL đã được sử dụng, không công bố hoặc giữ trong hồ sơ; không khẳng định đã thu hồi mọi session phía cPanel chỉ từ việc đóng browser.
