# File Manager — nén ZIP nhiều nguồn, 07/12/2026

Đã triển khai lên VPS 150.95.105.71, HTTPS 2083/2087. Đây là mốc kỹ thuật bổ sung cho [ZIP đơn nguồn](file-zip-verification.md), không đóng toàn bộ COMPRESS/EXTRACT hoặc File Manager parity.

## Phạm vi và giao diện

Checkbox chọn cộng dồn nhiều tệp/thư mục trong thư mục hiện tại; có Chọn tất cả/Bỏ chọn tất cả. Nén ZIP giữ nguyên danh sách nguồn và version lúc mở hộp thoại, hiển thị đầy đủ nguồn. Khi chọn nhiều, các thao tác chỉ hỗ trợ một mục bị khóa, kể cả đổi quyền theo hàng. Tạo thư mục/tải lên không phải thao tác trên selection. Chuyển thư mục/vùng, tải lại hoặc thành công sẽ xóa selection; không giữ nguồn từ thư mục khác.

409 do một nguồn thay đổi chặn toàn bộ yêu cầu, giữ thông tin để người dùng xem, không tự chọn lại subset hoặc tự retry. Pending khóa Cancel/Escape. Một nguồn vẫn dùng luồng compress hiện có. Modal có focus và Tab/Shift+Tab; đã kiểm Jupiter/Meridian ở 1440/900/390.

Đã vào File Manager mẫu cPanel 11.138.0.37, chọn public_html và tmp rồi mở Compress: có danh sách hai nguồn, Zip/Tar/GZiped Tar/Bzip2ed Tar, đường dẫn archive, Compress Files/Cancel. Chỉ quan sát và Cancel, không submit mutation trên mẫu. Ảnh `output/playwright/reference-multi-zip-compress.png`. Kết hợp tài liệu File Manager đã khảo sát ở mốc ZIP trước; chưa kết luận pixel parity hoặc đầy đủ format.

## API và native

POST `/api/v1/hosting-accounts/{id}/files/operations`:

```json
{"operation":"compress_many","area":"public_html","destination":"archive.zip","sources":[{"path":"source","expected_version":"<64 hex>"},{"path":"hello.txt","expected_version":"<64 hex>"}]}
```

Sources có 1–1.000 mục duy nhất, cùng cha trực tiếp và cùng vùng. Destination mới, đuôi ZIP, cha có sẵn, không bằng hoặc nằm trong bất kỳ nguồn nào. Không có path/version/hash/content/mode cấp trên. Các operation cũ từ chối field sources, kể cả null. Quyền files.write, cookie/CSRF/Origin, ownership, trạng thái hosting, row lock và audit vẫn áp dụng.

Agent trả compressed/area/destination và toàn bộ sources đúng thứ tự, đúng version; không có path cấp trên. Control/frontend từ chối thiếu mục, đổi thứ tự hoặc thay version. Không tự retry mutation.

Tái sử dụng Go archive/zip và walker có sẵn, không dependency hay Docker mới. Kiểm tất cả nguồn trước khi walk; kiểm lại metadata trước staging/publication. Một ZIP chung, một lần publish exclusive; lỗi nguồn sau không xuất archive một phần. UID tenant, descriptor parent và O_NOFOLLOW, owner/type/nlink/special bits và chống traversal giữ nguyên.

Budget áp dụng chung cho toàn bộ nguồn: 1.000 ZIP entries, 8 MiB/tệp, 32 MiB dữ liệu nguồn, 8 MiB archive; account API 32 MiB/4.000 mục và 1.000 mục/thư mục cùng quota kernel vẫn áp dụng. Không nhân budget theo nguồn. Preview/extract tiếp tục dùng validator CRC/path/size của mốc ZIP trước, giải nén một archive vào thư mục mới.

Version là kiểm tra lạc quan, không snapshot nguyên tử toàn bộ cây thư mục; directory version không đóng băng mọi child. App cùng UID vẫn có thể tranh chấp. Helper 20 giây/hai slot; SIGKILL có thể để stage ẩn, chưa có journal/reaper. Fsync/audit lỗi sau filesystem effect cần đọc lại hậu điều kiện, không có rollback transaction inode.

## Bằng chứng kiểm thử

- 197 top-level node tests PASS trên Linux, hai test non-Linux skip. `/opt/hosting-native/multi-zip-node-test.log`: mixed file/tree/binary/empty directories, tương thích một nguồn, stale bất kỳ nguồn, collision, unsafe member/parent, tổng budget và request contract.
- 184 top-level control tests PASS với PostgreSQL thật; một native DB opt-in skip. `/opt/hosting-native/multi-zip-control-test.log`: strict sources/null, scope/ownership, manifest và exact reply, audit. Agent trong integration control là mock; native được kiểm riêng.
- 199 frontend tests PASS; TypeScript/Vite và go vet PASS. `.local/multi-zip-frontend-test.log`, `.local/multi-zip-build.log`. Vite vẫn cảnh báo chunk lớn hơn 500 KB; không coi test là benchmark tốc độ.
- `deploy/verify-multi-zip-dev.py` chạy fixture tenant UID thật: archive hỗn hợp và nội dung/version echo, stale nguồn sau, unsafe symlink, trùng đích/nguồn/nesting đều bị chặn, không publish archive dở. Có regression preview/extract/transfer/suspend. `/opt/hosting-native/multi-zip-native-test.log` kết thúc `PASS native multi-source ZIP completed`; fixture riêng đã xóa, metadata các account có sẵn trong truy vấn baseline không đổi.
- Edge public `.local/multi-zip-public-check.log` trả pass:true: selection cộng dồn, khóa thao tác một mục, stale qua mutation phiên xác thực thứ hai; pending request thật khóa Escape/Cancel; preview/extract hai nguồn giữ nội dung; chọn tất cả/bỏ chọn/chuyển thư mục; hai theme ba viewport, focus, commit mobile và tương thích ZIP đơn nguồn. Ảnh `output/playwright/multi-zip-{meridian,jupiter}-{1440,900,390}.png` và `multi-zip-dialog-{meridian,jupiter}-{1440,900,390}.png`; đã xem desktop dialog và mobile list.
- Sub-agent thực hiện native, parent tích hợp/review/chạy Linux và public. AGY `.local/agy-multi-zip-review.json` chỉ review brief, không audit source.

## Deploy, dọn dữ liệu và phần còn mở

`deploy/deploy-multi-zip-dev.sh` kiểm test log/schema 3, backup matching panel/agent/web và health hai cổng, có rollback. Backup `/opt/hosting-native/backups/multi-zip-20261207T055741Z` (UTC). Assets `index-DEesWCVt.js`, `index-BT7IxENy.css`. SHA256 panel `01f3325976a1b63d492054dd0447f65a07257f68ef37b90cea15da5e63adc830`; agent `04ad3fe0701560c6f7c1d49c07c624ed370e67ddf3a14149e5659ff03fce5ff0`, khớp binary build cục bộ. Hai service active. Không migration hoặc đổi runtime/email/database.

Browser public/reference đã đóng. Fixture browser riêng và root journal đã xóa qua harness cleanup; fixture native cũng đã xóa. Không đưa mật khẩu/token vào hồ sơ nghiệm thu.

Checklist tick mốc kỹ thuật nén nhiều nguồn cùng thư mục. COMPRESS/EXTRACT giữ partial, release_done vẫn 5: TAR/GZip/BZip2, merge/overwrite, cross-directory/cross-area, batch copy/move/delete/chmod, nhiều archive cùng lần extract và toàn bộ UI/workflow cPanel vẫn chưa hoàn tất. Không tick nhóm cha.
