# File Manager — Show Hidden Files, 07/12/2026

Đã triển khai và kiểm chứng `CP.FILES.FILE_MANAGER.SHOW_HIDDEN`. Chỉ nghiệm thu thiết lập hiện/ẩn dotfiles; không đóng toàn File Manager hoặc Settings cPanel.

## Phạm vi

File Manager > Thiết lập > Hiện tệp ẩn (dotfiles), Lưu thiết lập/Hủy/Escape. Mặc định ẩn; draft trong dialog chỉ áp dụng khi lưu. Lựa chọn boolean được ghi vào localStorage `hosting-native.files.show-hidden.v1`, dùng cho trình duyệt/origin hiện tại; không lưu username, đường dẫn, credential hoặc nội dung file. Giá trị khác chuỗi true dùng mặc định false. Khi storage bị chặn vẫn áp dụng trong lần mở component hiện tại, có thông báo không lưu được. Không đồng bộ preference sang server/thiết bị/tab khác hoặc giữa hai port.

Lọc theo mọi segment trong path, không chỉ basename: `.env`, `.secret/file.txt`, `visible/.nested/file.txt` đều ẩn; `file.txt` và `dir.v2` không bị ẩn. Cùng predicate áp dụng danh sách desktop/mobile và cây thư mục tải lười, kể cả children đã cache. Không làm request phụ chỉ để đổi preference; API vẫn trả dữ liệu trong quyền hiện có.

Chọn tất cả chỉ chọn các mục đang hiển thị. Đổi preference xóa selection/đích thao tác, không giữ nguồn hidden cho ZIP/rename/delete/chmod. Nếu đang trong hidden directory, tắt hiển thị trở về cha trước segment ẩn đầu tiên. Hidden editor có draft phải xác nhận bỏ bản sửa; từ chối giữ nguyên draft và preference. Editor của file visible vẫn giữ draft qua cả hai chiều thay đổi. Settings bị khóa trong lúc file request pending hoặc mutation dialog khác đang mở.

Nhập trực tiếp đường dẫn hidden khi tắt nhận hướng dẫn bật thiết lập; không âm thầm điều hướng. Thư mục chỉ có hidden items hiển thị thông báo riêng, khác thư mục trống hoặc lỗi tải. Đây là bộ lọc UI, **không phải quyền bảo mật**: file API, UID ownership, CSRF và backend budgets không đổi. Nén cây vẫn bao gồm các child ẩn trong cây đã chọn, giống thao tác trên cây, không hứa loại chúng khỏi archive.

Không có dependency mới; tái sử dụng React, native dialog/useFileDialog, Lucide, listing/UID helper và CodeMirror đã có. Không dùng plugin File Manager khác để thay quyền/filesystem hiện hành.

## Đối chiếu và kiểm thử

Đã đọc [File Manager / Change Settings](https://docs.cpanel.net/cpanel/files/file-manager/), mở File Manager trên mẫu cPanel 138.0.37, Settings/Preferences có Show Hidden Files (dotfiles), Save/Cancel, giá trị đầu false. Tick rồi Cancel, không lưu preference hoặc sửa file trên mẫu. Snapshot `.local/hidden-reference-settings-snapshot-private.log`; ảnh `output/playwright/reference-hidden-files-settings.png`. Những trường khác (default directory/encoding verification) của mẫu chưa triển khai từ mốc này.

- **219 frontend tests PASS**, không skip; TypeScript/Vite build PASS. `.local/hidden-files-frontend-test.log`, `hidden-files-build.log`. Sáu test mới kiểm path-vs-extension, visible ancestor, immutable filtering và storage literal/malformed/unavailable/throw. Backend không đổi nên không chạy lại suite control/node trong mốc này.
- `.local/hidden-public-check.log` trả pass:true trên tenant thật: mặc định hide/list/tree, Cancel/Escape, selection/Select All, cây cache, manual hidden path, visible ancestor nhiều cấp, hidden-only folder; dirty hidden/visible editor, true/false qua reload, storage bị chặn, pending request khóa settings, hai theme 1440/900/390, focus/Tab/Escape và commit mobile.
- Nhánh chấp nhận/từ chối discard dùng `window.confirm` stub trong browser test để xác định cả hai kết quả; đã thấy native confirm thật trong lượt đầu. Lượt đầu harness bị ngắt vì native dialog và để route cũ; chạy lại bằng browser session mới, không sửa guard sản phẩm để làm test qua. Final log pass:true. Không lấy các lượt harness gián đoạn làm bằng chứng hoàn tất.
- Storage failure mô phỏng bằng override setItem chỉ cho preference key, khôi phục ngay sau kiểm tra. Pending dùng trì hoãn read request thật; không giả nội dung file.
- `deploy/verify-hidden-files-dev.py` tạo account/fixtures riêng, dotfile/hidden tree và visible files, dùng link đăng nhập một lần, không tạo password/API key lâu dài. Cleanup đọc lại SHA của **mọi fixture file**, xác nhận không đổi sau visibility/editor-discard, rồi xóa account/root journal. `/opt/hosting-native/hidden-files-native-test.log` có ba dòng PASS. Không ghi lưu editor trong test này.
- Ảnh `output/playwright/hidden-settings-{meridian,jupiter}-{1440,900,390}.png`, đã xem mobile/native dialog và reference; focus và không tràn document. Mechanical detector trả danh sách rỗng, không thay audit accessibility hoặc pixel parity.
- Sub-agent làm utility/tests, parent tích hợp/deploy/public. AGY `.local/agy-hidden-files-review.json` chỉ review brief, không audit source hoặc tự chạy native.

## Triển khai và giới hạn

Frontend-only, `deploy/deploy-hidden-files-dev.sh` kiểm binary baseline, stage assets, backup index và rollback khi health lỗi. Backup `/opt/hosting-native/backups/hidden-files-20261207T104631Z` UTC. Assets `index-Dzta6oyJ.js`, `index-DqLpR1sr.css`; CodeMirror lazy `CodeEditor-Ctae3Jhg.js`. Không restart service/migration/thay Go binary hoặc config hệ thống. Schema vẫn 3. Vite còn cảnh báo chunk lớn; chưa benchmark production.

Panel SHA256 giữ `d422d07793c4a62c3b2db7c42440ccf124ee5f54086b0bc979c9709b8e093686`; agent giữ `dd28aa073ab33de0276a99d06e5c8f67c5cd18ffb2112fcfc81bae9c86d58910`. Health 2083/2087 và services active. Browser reference/public đã đóng, fixture/root journal đã xóa; artifact SSO một lần đã tiêu thụ trong `.local` ngoài Git, không đưa vào source/evidence JSON.

Checklist tick SHOW_HIDDEN, release_done 7. Các thao tác archive formats, trash/search, encoding, batch và toàn UI File Manager vẫn mở. Preference không thể làm symlink/blocked file trở thành file truy cập được hoặc thay quota/budget.
