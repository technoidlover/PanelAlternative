# File Manager ZIP — 07/12/2026

Đã triển khai nén, xem trước và giải nén ZIP native trên VPS 150.95.105.71, HTTPS 2083/2087, schema 3. **Mốc ZIP đã kiểm chứng; COMPRESS/EXTRACT vẫn partial**, chưa đưa hai ID vào ledger release hoàn thành. Chỉ một nguồn mỗi lần, không phải toàn bộ archive/UI parity cPanel.

## Phạm vi và đối chiếu mẫu

`Nén ZIP` tạo archive mới từ tệp hoặc cây thư mục, gồm basename của nguồn. `Xem ZIP` dùng quyền đọc, trả danh sách đường dẫn/loại/kích thước đã kiểm tra. `Giải nén ZIP` xem trước trước khi xác nhận, tạo một thư mục đích mới; đích và cha phải hợp lệ, không overwrite/merge. Hoạt động trong cùng vùng public_html/app/private/tmp.

Đã mở trực tiếp Compress của public_html trên cPanel 11.138.0.37: mẫu có Zip/Tar/GZiped Tar/Bzip2ed Tar, nguồn và tên archive. Sau đó tạo một fixture ZIP riêng trong `/home/inhtechcom/tmp/hn-zip-survey-*`, mở Extract và quan sát nguồn/đường dẫn đích/Extract Files/Cancel, rồi Cancel. Không submit mutation archive bằng cPanel; fixture do harness tạo đã được dọn, không sửa tệp có sẵn. Ảnh `output/playwright/reference-zip-compress.png`, `reference-zip-extract.png` đã xem. Đã đọc [File Manager docs](https://docs.cpanel.net/cpanel/files/file-manager/) qua HTTPS; công cụ web lỗi kết nối nên dùng bản tải cục bộ `.local/zip-cpanel-doc.html`, không suy ra kết quả submit từ docs.

Native chỉ đề xuất ZIP thực sự hỗ trợ. Preview là bước bổ sung trước extract. Còn thiếu định dạng TAR/GZip/BZip2, nhiều nguồn, merge/overwrite có chính sách, cross-area và hình thức File Manager độc lập/đầy đủ như mẫu. Hai dòng release giữ mở vì phạm vi này.

## API, quyền và native

```text
GET /api/v1/hosting-accounts/{id}/files/archive?area=public_html&path=source.zip&expected_version=<64 hex>
POST /api/v1/hosting-accounts/{id}/files/operations
{operation:"compress"|"extract",area,path,destination,expected_version}
```

Preview dùng `hosting.files.read`, không CSRF/mutation; trả `{area,path,version,format:"zip",entries:[{path,type,size}],total_bytes}`. Hai mutation dùng `hosting.files.write`, Origin/CSRF, account ownership/row lock/idle/lifecycle, audit `files.compress`/`files.extract`; trả exact status compressed/extracted và area/path/destination. Control/client kiểm reply; không auto retry. Source version bắt buộc, nội dung ZIP đọc thành buffer có kiểm metadata trước/sau. Read-only vẫn xem được ZIP, không có nút ghi. Dialog giữ lỗi/draft, 409 chặn retry và Cancel refresh; pending khóa Escape/Cancel. Danh sách preview có vùng cuộn nhận focus bàn phím.

Tái sử dụng Go `archive/zip`, không shell, dịch vụ ngoài hoặc Docker. Helper chạy UID tenant, kiểm owner/regular/nlink và parent descriptor, không đi theo symlink hay chấp nhận tệp thiết bị/socket/FIFO. ZIP không thực thi nội dung.

- Tối đa 8 MiB archive và mỗi tệp nguồn/giải nén, 1.000 ZIP entries, tổng dữ liệu giải nén 32 MiB. Budget account API hiện có: 32 MiB/4.000 mục qua bốn vùng, 1.000 mục/thư mục; tính cả thư mục tổng hợp. Mutation vẫn kiểm quota kernel, preview không cấp phát file.
- Kiểm central directory trước `zip.NewReader` để chặn cấp phát theo hàng trăm nghìn records: ZIP một disk thông thường, offset/extent/count/extra/local-header hợp lệ. Không ZIP64, encrypted/strong-encryption/header-mask, thuật toán ngoài Store/Deflate hoặc metadata link legacy. Reject vùng dữ liệu nén chồng lặp/tổng compressed bytes không hợp lý.
- Tên canonical không tuyệt đối, `..`, `.`, phần rỗng, backslash, colon, control/UTF-8 lỗi, quá 32 phần/1.024 byte/255 byte mỗi tên. Không normalize đường dẫn nguy hiểm thành hợp lệ. Reject tên trùng, file-as-parent, symlink/special type/special bits. Directory trailing slash được chuẩn hóa một lần; directory data khác rỗng bị từ chối.
- Preview/extract dùng chung validator và đọc hết stream có giới hạn, kiểm actual size/CRC, kể cả directory; không chỉ tin header. Prefix đích cũng được tính vào path limits.
- Stage tên ngẫu nhiên trong cha, O_EXCL/O_NOFOLLOW, mở parent bằng descriptor, exclusive rename publication. Extract tạo file 0644/dir 0755, không giữ special bits/timestamp/owner archive; chỉ UID tenant. Lỗi thường dọn stage; không publish cây dở dang. Nguồn ZIP vẫn còn sau extract.

Kiểm version là lạc quan, không atomic snapshot/CAS trước app cùng UID tranh chấp. Timeout helper 20 giây/hai slot, SIGKILL có thể để stage ẩn cần operator dọn; chưa journal/reaper. Fsync/audit lỗi sau filesystem effect không có transaction rollback inode; đọc lại hậu điều kiện trước khi xử lý tiếp. Không công bố “bomb-proof”, full security audit hoặc benchmark từ các giới hạn/test này.

## Kiểm chứng

- **190 top-level node tests PASS** trên VPS Linux; hai test non-Linux skip đúng nền tảng. `/opt/hosting-native/zip-node-test.log`. Archive tests gồm binary/nested/empty roundtrip, names/types/CRC/encryption/bombs, budgets/paths/cleanup, CD/count/overlap/truncation. Một fixture collision ban đầu dùng đích trùng chính source ZIP, đúng ra validation 400; sửa thành đích khác đã có để kiểm đúng 409, rồi chạy lại toàn suite PASS. Không nới validation.
- **182 top-level control tests PASS**, PostgreSQL thật; một native DB opt-in skip. `/opt/hosting-native/zip-control-test.log`. Preview read-only GET, thiếu version, foreign account, mutation scope, traversal, ZIP suffix, exact reply và audit. Agent trong các control integration là mock, native riêng bên dưới.
- **195 frontend tests PASS**, TypeScript/Vite và `go vet ./...` PASS. `.local/zip-frontend-test.log`, `.local/zip-build.log`. Kiểm preview malformed/path/size/duplicate/parent-file, CSRF/version/destination, không retry, readonly preview và khóa archive mutation đúng quyền.
- `deploy/verify-zip-dev.py` dùng cookie tenant + UID helper thật: ZIP tree/binary/empty roundtrip, preview, owner/mode, trùng đích và version cũ; traversal/parent-file/duplicate/bomb/CRC/symlink bị từ chối, không có đích hoặc stage dở dang. Có compress khi suspend và regression file transfer. `/opt/hosting-native/zip-native-test.log` kết thúc `PASS native ZIP completed`, fixture đã xóa, metadata account có sẵn không đổi.
- Edge public `.local/zip-public-check.log` trả `pass:true`: compress/preview/extract giữ nội dung; preview chỉ đọc, Tab/Shift+Tab trong modal; real destination 409; chmod phiên xác thực thứ hai làm source stale sau preview và bị chặn; trì hoãn request extract thật để kiểm Escape/Cancel pending; invalid ZIP không biến thành danh sách rỗng hoặc cho submit; mobile commit. Hai theme 1440/900/390 không tràn document.
- Ảnh `output/playwright/zip-{meridian,jupiter}-{1440,900,390}.png`, `zip-dialog-{meridian,jupiter}-{1440,900,390}.png` đã xem trực tiếp desktop/mobile và so trường/quy trình với mẫu. Không dùng ảnh shell để kết luận đủ formats hoặc pixel parity.
- Sub-agent làm node, parent review/chạy Linux/tích hợp. AGY `.local/agy-zip-review.json` chỉ review brief, không audit source; các gợi ý CD heap/overlap đã được chuyển thành code/tests, không lấy nhận định brief thay cho bằng chứng chạy.

## Deploy và checklist

`deploy/deploy-zip-dev.sh` kiểm test log/schema, stage web, backup rồi đổi bộ panel/agent/index và health hai cổng. Backup `/opt/hosting-native/backups/zip-20261207T053523Z` (UTC). Assets `index-BXzlBFNV.js`, `index-BT7IxENy.css`; giữ asset cũ. Không migration, thay runtime hoặc email.

Hash VPS: panel `2f1e43270f5f3a1dad1a37e832fffd5004c6dcd618ead3077ba2d8bcdfc2b190`, agent `504b6a245bb236a5f65ccf1a453fcb6c5547f42540d85361fdba79d9d14788cc`. Tick mốc ZIP hẹp trong backlog/checklist, giữ `CP.FILES.FILE_MANAGER.COMPRESS` và `.EXTRACT` partial/open; release count không tăng chỉ vì thêm API hoặc tests.

Chốt: hash local trùng bản cài, hai service active; browser public/reference đã đóng. Fixture hosting public và journal đã xóa; fixture/journal trên server mẫu cũng đã dọn bằng kiểm tra đường dẫn cha/prefix trước recursive cleanup. Credential/login/session artifacts riêng ngoài Git đã xóa; ảnh chỉ chứa nội dung fixture. Không thay hoặc xóa account có sẵn.
