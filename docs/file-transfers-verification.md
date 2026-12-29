# Kiểm chứng đổi tên, sao chép và di chuyển — 06/12/2026

Đã triển khai native trên VPS 150.95.105.71, public HTTPS 2083/2087, schema vẫn là 3. Đây là mốc chức năng File Manager; **chưa nghiệm thu UI parity cPanel**. Ba ID `CP.FILES.FILE_MANAGER.RENAME`, `.COPY`, `.MOVE` giữ trạng thái release mở; không thêm vào ledger hoàn thành.

## Phạm vi đã chạy

- Đổi tên tệp/thư mục trong cùng cha; di chuyển đến cha có sẵn; sao chép tệp hoặc cây thư mục. Cùng một vùng public_html/app/private/tmp, không chuyển xuyên vùng.
- Đích phải chưa tồn tại; Linux dùng `renameat2(RENAME_NOREPLACE)`, không fallback ghi đè hoặc copy-then-delete. Kernel/filesystem không hỗ trợ hoặc khác filesystem trả unsupported.
- Nguồn kèm version metadata từ list, có cả directory; nguồn đổi trước thao tác trả 409. Chặn đường dẫn tuyệt đối, `..`, symlink, tệp đặc biệt và hardlink của tệp thường; kiểm owner, mở thư mục bằng descriptor neo trong vùng tài khoản. Directory có link count thông thường được phép.
- Helper chạy dưới UID hosting; control giữ account lock, ownership, scope `hosting.files.write`, Origin/CSRF và audit. Suspend vẫn cho sửa tệp; không gỡ restriction.
- Copy kiểm quota hiện hành và budget xử lý API: 32 MiB tệp thường qua bốn vùng, 4.000 mục, 1.000 mục/thư mục, sâu 32, tối đa 8 MiB/tệp copy. Budget API không thay quota kernel theo gói. Rename/move không đọc byte, đã kiểm tệp 9 MiB.
- Copy xây staging ngẫu nhiên, publish khi hoàn tất. Lỗi thông thường xóa staging, không xuất hiện cây đích dở dang. Giữ rwx an toàn, không SUID/SGID, không giữ mtime gốc.

## API và giao diện

`POST /api/v1/hosting-accounts/{id}/files/operations`

```json
{"operation":"copy","area":"public_html","path":"source","destination":"target/copied","expected_version":"<64 hex từ list>"}
```

200 trả `status` renamed/copied/moved, chính xác area/path/destination. Client kiểm phản hồi và không tự retry. Control/node: `internal/control/files.go`, `internal/node/files.go`, `files_linux.go`, `files_transfer_linux.go`. UI `web/src/components/FilesSection.tsx`: disclosure từng mục, form đích, validation cạnh trường, giữ input khi lỗi, chặn retry sau xung đột.

## Bằng chứng

- Linux node: **164 top-level tests PASS**, hai test non-Linux skip đúng nền tảng. `/opt/hosting-native/file-transfer-node-test.log` kết thúc PASS. Năm test transfer mới: binary/tree, unsafe/version/conflict, lỗi copy không publish, hai nguồn cạnh tranh cùng đích và đường dẫn con vượt 32 thành phần/1.024 byte.
- Control + PostgreSQL thật: **178 top-level tests PASS**, một native database opt-in skip. `/opt/hosting-native/file-transfer-control-test.log` kết thúc PASS. Test mới kiểm read-only scope, foreign account, version/path, payload/audit. Agent trong các integration này là mock; native được kiểm riêng.
- **187 frontend tests PASS**, TypeScript/Vite và `go vet ./...` PASS. Log `.local/file-transfer-frontend-test.log`, `.local/file-transfer-build.log`. Assertion “chỉ xóa” cũ cập nhật vì tệp lớn nay rename/move được; kiểm download bị khóa vẫn giữ.
- `deploy/verify-file-transfers-dev.py`: cookie mật khẩu user + helper UID thật trên hosting mới; file/directory rename, tree copy, move, binary, CSRF/foreign-account, trùng đích, traversal/self-descendant, stale version, symlink/hardlink, copy size, rename tệp lớn, sửa khi suspend. Xóa fixture và so metadata hosting có sẵn không đổi. `/opt/hosting-native/file-transfers-native-test.log` kết thúc `PASS native file transfers completed`.
- Edge public: Meridian desktop rename/copy/move; Jupiter desktop cả ba thao tác tệp và đọc byte bản sao bằng editor; Jupiter mobile cả ba thao tác thư mục, mở/đóng drawer. Trùng đích báo tiếng Việt, giữ form, khóa retry; hủy xóa lỗi cũ. Browser logs `.local/file-transfer-ui.log`, `.local/file-transfer-final-ui.log`, `.local/file-transfer-conflict-ui.log`.
- Ảnh `output/playwright/file-transfers-{meridian,jupiter}-{1440,900,390}.png`, đã xem trực tiếp desktop/mobile. Không tràn ngang document, sidebar đóng không che nội dung. Ảnh đầu chụp giữa resize transition/ở vị trí cuộn cũ gây sai hình; bộ cuối scroll về đầu và tắt animation khi chụp, không lấy ảnh đầu kết luận lỗi CSS.
- AGY phản biện brief kiến trúc, **không audit source**: `.local/agy-file-transfer-review.json`; không thay thế test.

Copy kiểm đường dẫn đích đầy đủ cho từng con, không chỉ tên staging. Test depth/byte đầu dùng fixture byte chưa vượt ngưỡng nên thất bại đúng kỳ vọng harness; đã sửa fixture lên trên 1.024 byte và chạy lại toàn node suite PASS.

## Triển khai và giới hạn

`deploy/deploy-file-transfers-dev.sh` kiểm test log và schema, stage rồi đổi panel/agent/index, rollback bộ tương thích khi health thất bại. Backup trước backend `/opt/hosting-native/backups/file-transfer-20261206T163134Z`; trước copy UI cuối `/opt/hosting-native/backups/file-transfer-20261206T163613Z`. Assets cuối `index-innyOB4T.js`, `index-BYzf-D0k.css`; giữ assets cũ. Health HTTPS hai port và hai service active.

Nguồn: [File Manager chính thức](https://docs.cpanel.net/cpanel/files/file-manager/), catalog/ảnh bản mẫu 11.138.0.36 đã khảo sát. Native còn dùng menu từng dòng/form inline; cPanel có toolbar, cây, lựa chọn hàng và dialog. Chưa có batch copy/move, drag/drop, cross-area, overwrite/merge, chmod, archive, trash/restore, search hoặc encoding selector. Không tick ba dòng release chỉ từ kết quả chức năng; cả nhóm File Manager chưa hoàn thành.

Version là kiểm tra lạc quan, không phải CAS kernel hoặc snapshot toàn cây. App cùng UID có thể sửa nguồn giữa kiểm tra/syscall; chưa bảo đảm snapshot trước tiến trình chủ động tranh chấp. RPC 20 giây, hai slot file toàn hệ thống; account lock giữ đến timeout. SIGKILL/crash có thể để lại staging ẩn cần operator dọn; chưa có journal/reaper. Nginx static/PHP chặn dot-path HTTP; app cùng UID vẫn đọc dữ liệu của mình. Lỗi fsync/audit sau hiệu ứng filesystem không rollback filesystem: làm mới kiểm hậu điều kiện, không tự retry. Những mục này còn trong backlog hardening.

Bản chốt agent có kiểm đường dẫn con triển khai với backup `/opt/hosting-native/backups/file-transfer-20261206T164225Z`; chạy lại toàn bộ native smoke PASS, fixtures đã xóa. SHA-256 binary local trùng bản cài VPS: agent `482f88dfff759c91eeb15d0bc923d06769655abff5dfac33de8455561804c364`, panel `0c7972fb89f48e0bbb16ebf326188b27ee2fc71281c171229f4815b3a96fbf53`. Browser fixture/journal và credential local đã dọn; không để tài khoản test mới chạy tiếp. Các ảnh có username fixture đã xóa, không chứa mật khẩu/token.
