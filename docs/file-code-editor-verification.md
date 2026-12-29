# File Manager — CodeMirror 6, 07/12/2026

Đã triển khai editor mã nguồn mở MIT trên HTTPS 2083/2087. Mốc kỹ thuật editor đạt kiểm thử; `CP.FILES.FILE_MANAGER.EDIT_TEXT` vẫn partial vì chưa có lựa chọn encoding và toàn bộ UI/quy trình cPanel. Không đóng HTML Editor hoặc File Manager tổng thể.

## Phạm vi

CodeMirror 6 cung cấp số dòng, tìm/thay thế (hoa thường, regex, nguyên từ), undo/redo, ngắt dòng, dòng/cột và Ctrl/Cmd+S. Tab thoát editor. Nhận JavaScript/TypeScript/JSX/TSX, HTML, CSS, JSON, PHP, Java, Python; đuôi khác là văn bản thuần. Parser không thực thi code hoặc xác nhận code chạy được.

EditorView destroy khi unmount. Prop echo giữ cursor/history; external reload reset state/history để undo không phục hồi revision cũ. Key area/path cách ly file. Chuyển file/tải lại vẫn xác nhận bỏ draft. CRLF/LF/CR đồng nhất dùng separator tương ứng; mixed newline giữ CR literal, có thể hiện ký hiệu control character.

Save chỉ chạy khi có quyền, dirty, không pending và nội dung hợp lệ. Readonly dùng editable/readOnly facets và transaction filter: tìm được nhưng replace/undo/edit không đổi document. Callback lấy props đã commit.

Giữ PUT `/api/v1/hosting-accounts/{id}/files/content`, cookie/CSRF/Origin, SHA conflict và UID helper. Chỉ UTF-8 hợp lệ, không NUL, tối đa 256 KiB theo byte; UI đếm byte/khóa Save, backend kiểm lại. 409 giữ draft, không tự ghi đè/retry. Hash vẫn là kiểm tra lạc quan, không snapshot nguyên tử trước app/SFTP.

## Mã nguồn mở và CSP

CodeMirror trực tiếp, không React wrapper/CDN, dependency pin ở package-lock. [Khảo sát nguồn mở](opensource-integrations.md). 30 notices MIT được phân phối tại `/assets/code-editor-LICENSE-21475ef96f05.txt`.

Editor/parser tải lazy khi mở file; lỗi chunk có textarea dự phòng vẫn sửa/lưu được. Initial JS 609,33 kB (gzip 163,42 kB), editor 769,95 kB (gzip 266,59 kB). Vite vẫn cảnh báo >500 kB; chưa benchmark production hoặc tách parser chunk theo ngôn ngữ.

Browser đầu phát hiện stylesheet runtime bị CSP chặn. Backend hiện tạo nonce ngẫu nhiên 192 bit riêng mỗi GET/HEAD `/` hoặc `/index.html`, chèn meta/style-src, document no-store. `EditorView.cspNonce` cấp nonce cho stylesheet. Script vẫn self, không unsafe-inline/unsafe-eval; assets/API giữ CSP mặc định. Index thiếu head fail closed. Nonce không lấy từ input hoặc build cố định.

CDP insertText thay toàn bộ contenteditable từng tạo style attribute bị CSP chặn; không nới style-src-attr vì vậy. Harness cuối dùng paste handler CodeMirror khi thay toàn bộ văn bản, chạy đầy đủ và ghi `cspViolations: []`. Stylesheet nonce/computed layout được kiểm riêng.

## Kiểm chứng

- **202 frontend tests PASS**, không skip; TypeScript/Vite/go vet PASS. `.local/code-editor-frontend-test.log`, `code-editor-build.log`, `code-editor-vet.log`. Test byte đa byte/NUL/surrogate, parser thật và BOM/CRLF/mixed roundtrip trong EditorState.
- **186 top-level control tests PASS trên Linux với PostgreSQL thật**, một native DB opt-in skip. `/opt/hosting-native/code-editor-control-test.log`. Hai test mới kiểm nonce fresh/CSP/cache/HEAD, assets, đường dẫn, static mutation và invalid document. Agent/helper không đổi, không chạy lại node suite mốc này.
- `.local/code-editor-public-check.log` pass:true, cspViolations rỗng: PHP/search/replace/undo/redo/wrap; native PUT; pending readonly/no duplicate qua request thật trì hoãn; external write gây 409 giữ draft; hủy/đồng ý bỏ draft; reload reset undo; native CRLF/mixed bytes; quá 256 KiB không gửi API; đổi file/Tab; hai theme 1440/900/390 không tràn document, mobile save.
- `.local/code-editor-fallback-check.log` pass:true: chặn chunk, textarea lưu UTF-8 thật; reload khôi phục CodeMirror, stylesheet nonce đúng document và layout được áp dụng.
- `.local/code-editor-harness-check.log` pass:true trên local harness chỉ chứa HTML/CSS/bundle test: StrictMode, readonly replace/undo/save, callback/canSave cập nhật, external reload, Tab. Không lấy harness thay native public.
- Ảnh `output/playwright/code-editor-{meridian,jupiter}-{1440,900,390}.png`, đã xem desktop/mobile. Cuộn ngang trong editor. Mechanical detector trả danh sách rỗng, không phải audit accessibility đầy đủ.
- Sub-agent làm component/parser/CSS, parent tích hợp/kiểm. AGY `.local/agy-code-editor-review.json` chỉ review brief và nêu newline/history/readonly risks, không audit source/native.

## Deploy và giới hạn

`deploy/deploy-code-editor-dev.sh` kiểm baseline binary/test log/schema 3, stage assets, backup matching panel/index, có rollback; giữ agent. Backup cuối `/opt/hosting-native/backups/code-editor-20261207T062728Z` (UTC). Assets `index-csbw5JdM.js`, `CodeEditor-Ckqxj2Bv.js`, `CodeEditor-C-lbD4yS.css`, `index-BT7IxENy.css`.

Panel SHA256 `c9316693f6556bdeb73647cf68ada1db1511c539eb0507e6858ecfaa867ace52`, khớp build cục bộ. Agent giữ `04ad3fe0701560c6f7c1d49c07c624ed370e67ddf3a14149e5659ff03fce5ff0`. Không migration/runtime/email/database changes. Service active, health hai cổng PASS.

Deploy đầu kiểm notice `/licenses/` thất bại do static allowlist, index đã rollback. Notice được chuyển sang asset tên hash; không mở rộng allowlist. Sau đó sửa CSP/kiểm như trên, không nghiệm thu bản trung gian.

Browser đóng, local HTTP harness dừng, account fixture/root journal đã xóa. Auto-review chặn xóa ba tệp local credential thử, chỉ báo blocked by policy; chúng còn trong `.local` (ngoài Git), account tương ứng đã xóa. Không sửa account khách hàng khác.

Checklist chỉ tick mốc editor, release_done vẫn 5. Encoding khác UTF-8/lựa chọn encoding, HTML WYSIWYG, nhiều tab và toàn bộ File Manager/UI parity vẫn mở.
