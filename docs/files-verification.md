# Native file manager foundation

Ghi nhận lịch sử mốc file manager trước quota. Sau đó đã thêm vùng tmp thứ tư và kernel disk/inode quota; budget API vẫn độc lập. Xem [quota-verification.md](quota-verification.md). Các script/binary deploy của mốc cũ bên dưới được giữ làm lịch sử.

Đã có mốc SFTP mới hơn: truyền tệp lớn qua SSH-key SFTP dev và panel delete bằng metadata version, vẫn giữ upload/read cap8MiB của File API. Xem [sftp-verification.md](sftp-verification.md) và dùng deploy-sftp.sh cho node hiện tại.

03/12/2026. Workspace D:/HostingPlatformNative, server phát triển150.95.105.71. Antigravity viết smoke test, các worker xử lý node/UI và parent tích hợp control plane, review, triển khai và chạy kiểm chứng Linux.

## Chức năng và giới hạn

Admin/user quản lý public_html, app, private theo scope hosting.files.read và hosting.files.write. Có list, upload/download nhị phân, editor UTF-8, mkdir, xóa file có hash và thư mục rỗng. Không có rename, recursive delete, giải nén, chmod, shell/SFTP hoặc lấy file từ URL.

8MiB mỗi file, editor256KiB,32MiB tổng regular bytes qua ba vùng và4000 mục khi scan. List một thư mục tối đa1000 mục, quá giới hạn trả lỗi thay vì giả danh sách đầy đủ. Đây là budget API, không phải filesystem quota; tiến trình ứng dụng có thể ghi ngoài API.

Lưu file hiện có cần expected_sha256, sai hash trả409 và giữ file cũ. Tạo mới dùng exclusive publication, không ghi đè tên vừa được tạo. Ghi qua temp file/fsync/publish, xóa temp khi lỗi. Hash check là optimistic concurrency giữa API requests, không phải atomic compare-and-swap với mọi lần ghi của ứng dụng.

Helper là current hosting-agent binary đáng tin, process riêng hạ UID/GID xuống hp_username, chỉ primary group. Root agent xác nhận ownership marker, deletion claim và serialize với lifecycle trước RPC. Helper không chạy server, không nhận UID/root/command từ request, từ chối root identity; dùng passwd home và os.Root để confine mọi thao tác.

Symlink và special files bị chặn; file phải regular, đúng UID, nlink1. Path traversal/absolute/control character, ancestor symlink, FIFO/hardlink đều có test. os.Root giữ containment khi path bị thay đổi; không tuyên bố mọi same-UID symlink race đều bị từ chối nguyên tử. Không mở toàn bộ filesystem cho file API.

Helper riêng đặt umask0022 sau xác nhận UID để ghi file public0644/thư mục0755 dù agent có umask0027. Private dùng0600/0700. Parent/root agent giữ umask cũ. Thiếu quyền Nginx do kế thừa umask được phát hiện qua smoke trên server và sửa ở helper.

## API và phân quyền

Hai listener đều có các route sau, cần credential gắn đúng hosting hoặc global scope phù hợp:

- GET /api/v1/hosting-accounts/{id}/files?area=...&path=...: scope hosting.files.read, directory root dùng path rỗng.
- GET /api/v1/hosting-accounts/{id}/files/content?area=...&path=...: scope read, trả content_base64/sha256/size.
- PUT .../files/content: scope write, JSON area/path/content_base64/expected_sha256.
- POST .../files/directories: scope write, JSON area/path.
- DELETE .../files?area=...&path=...&expected_sha256=...: scope write, hash bắt buộc với file, directory chỉ rỗng.

Mutation synchronous200, không tạo job và không cần Idempotency-Key. Có Origin/CSRF với cookie, audit không ghi nội dung và account row lock trong thời gian RPC. Ghi bị chặn khi provisioning/deleting/deleted hoặc có lifecycle job; được sửa/xóa lúc suspended hoặc failed nếu rảnh. Agent RPC cố định /v1/files, timeout20 giây, request/reply tối đa12MiB, panel tối đa hai file request đồng thời.

User link chỉ nhận snapshot file scopes mà issuer được cấp, không có wildcard/admin rights. Snapshot cũ không tự nhận quyền mới; live issuer narrowing/revocation được kiểm tra trên request sau. Legacy Bearer exchange vẫn trả access_token với status201. Key hosting-bound chỉ được hosting.read và file scopes. User browser không kế thừa CIDR của API issuer, API key trực tiếp vẫn kiểm tra CIDR; cùng chính sách user auto-login trước đây.

Lỗi agent được sanitize theo whitelist; nội dung/host paths không đi vào thông báo lỗi. Cookie/file response no-store. Không render HTML upload trong panel; editor text-only, binary tải qua Blob download. Khi API đã ghi file nhưng DB audit/commit bị lỗi, client cần reload/hash để đối chiếu; không có distributed transaction rollback filesystem.

## Kiểm chứng

- Linux integration control plane: authorization/tenant404, active-job guard, audit, suspended writes, cookie Origin/CSRF, legacy snapshot và live narrowing, reply hash integrity.
- Linux node tests: unsafe paths/strict framing, ownership/deletion, lifecycle lock, helper identity, CRUD/hash/preserved content, symlink/hardlink/FIFO/wrong UID, exclusive-create race, budgets/entry caps, inherited umask subprocess.
- scripts/smoke-files-linux.py qua11 nhóm trên server: permissions/static HTTP, binary/hash/delete guard, hostile paths/links/special files, scope/isolation/issuer revoke, admin/user CSRF, limits/recovery, PHP upload HTTP, Node upload/reconcile, change-plan và suspended edits. Chỉ tạo/xóa fixture được ghi nhận; lỗi cleanup không bị báo pass.
- Frontend24 tests, TypeScript/Vite build. Edge thật qua SSH tunnel: create folder, upload, read/save, stale hash409 giữ unsaved draft, hủy rời trang giữ editor, typed deletion và user auto-login sửa file. Viewport390 có scrollWidth390; ảnh card desktop/mobile được xem, vẫn là operational draft theo antislop During. Console401 trước đăng nhập và409 xung đột là trạng thái chủ động kiểm thử, không có JS runtime error.

Linux Go:39 tests control plane và59 tests node pass,2 tests non-Linux skip đúng nền tảng. Browser Blob download đã tải đúng browser-note.txt, nội dung khớp lần sửa của user; download.failure() trả null.

Hồi quy bản cuối: runtime10 nhóm, static9 nhóm và database11 nhóm đều pass. Fixture/key/browser/tunnel đã được dọn; không còn hosting hoạt động hoặc DB roles/database/manifest thử nghiệm. Panel/agent/Nginx/MariaDB/hai cluster PostgreSQL active; firewall chỉ cho OpenSSH. Bản source server ở /opt/hosting-native/source.tar.gz, không chứa .local, credential, node_modules hoặc output trình duyệt.

Các mismatch của test được sửa khi tích hợp: legacy exchange dùng201/access_token; path vào root marker phải là ../.hosting-native-owner, một file cùng tên bên trong area không phải marker thực. Smoke không in response body chứa credential khi assertion thất bại.

Log: /opt/hosting-native/files-smoke.log, control-files-tests.log và node-files-tests.log. Deploy bằng deploy/deploy-files.sh với panel.files/hosting-agent.files; không dùng lại binary của mốc cũ. Disk quota, DB resource accounting, password/MFA, public website TLS/DNS/email, Java/.NET, MongoDB/SQL Server và marketplace vẫn trong backlog.
