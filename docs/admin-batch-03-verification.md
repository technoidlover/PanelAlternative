# Admin WHM — đợt triển khai 03

Đã triển khai schema4, quota đĩa riêng theo account và các công cụ Password Modification/Modify an Account lên [admin2087](https://hostingmail.minhtech.com.vn:2087). Tạo hosting có thêm **mật khẩu panel ban đầu tùy chọn**, tương thích với request cũ không có mật khẩu. Không tuyên bố hoàn tất toàn bộ admin hoặc toàn bộ chức năng WHM.

## Chức năng đã hoạt động và được kiểm chứng

- [x] Create a New Account nhận password tùy chọn; thiếu trường này giữ hành vi/idempotency cũ. Khi có password, credential enabled revision1 được ghi cùng transaction với account, chỉ lưu Argon2 hash. Password không đi vào Account/job/audit hoặc dữ liệu replay dạng plaintext; fingerprint dùng HMAC theo credential, kể cả field name case-fold/escaped. Null/nonstring/duplicate/unknown/không đạt chính sách bị từ chối.
- [x] UI nhập và xác nhận mật khẩu ban đầu, xóa input sau khi gửi, không lưu secret vào storage. Khi kết quả không chắc chắn, payload và idempotency key được giữ trong bộ nhớ, không tạo yêu cầu mới khi retry. Đổi credential/unmount sẽ quên secret và bỏ callback cũ.
- [x] Mở lại menu Create sau khi hủy/hoàn tất sẽ mở form mới. Không cho navigation làm mất request đang gửi; nếu bỏ request chưa xác định thì tra cứu username với lượt GET mới, kể cả bộ lọc đó đã đang được chọn.
- [x] Quota đĩa riêng: `POST /api/v1/hosting-accounts/{id}/quota`, scope global `hosting.quota`, body chính xác `{expected_revision, disk_bytes}`. Byte hữu hạn 8MiB–8GiB/bội1024; `null` là bỏ override và dùng package. Có CSRF/Origin, account lock, idle checks, revision, replay và audit; apply qua worker chuẩn.
- [x] Base package/revision giữ nguyên khi đổi quota. Worker và quota reconciliation dùng hạn mức hiệu lực; usage trả cả base `plan_disk_limit_bytes` và effective `disk_limit_bytes`. Đổi package xóa override, tăng quota revision và giữ các khóa billing/admin.
- [x] Quota Modification có chooser phân trang/tìm kiếm rồi form riêng, hiển thị base/override/desired/actual/sample time. Chỉ báo thành công sau job đúng account succeeded, revision/metadata đúng và native usage khớp. Lỗi đọc có retry GET, lỗi mutation không xác định chỉ retry frozen key/body.
- [x] Password Modification có trang riêng dùng credential panel: enable/rotate/disable; password cũ và cookie cũ hết hiệu lực, password mới đăng nhập được. **Không đổi mật khẩu OS/SFTP**.
- [x] Modify an Account có trang riêng sửa contact email với expected comparison và readback; chưa đổi primary domain/locale/privileges. Form đã save/cancel sạch không còn hỏi bỏ draft sai; trạng thái dirty lấy từ component thay vì mọi cú click.

Tick ở đây là mốc chức năng hẹp. Release checklist đợt này chỉ đóng **CREATE account có password panel**. Quota SET vẫn partial so WHM vì thiếu Unlimited/chỉnh hàng loạt; Password/Identity vẫn partial vì giới hạn phạm vi nêu dưới.

## Kết quả kiểm thử

- **301 frontend PASS**, typecheck/Vite build và `go vet ./...` PASS. Vite vẫn cảnh báo bundle lớn; chưa tuyên bố tối ưu toàn bộ tải trang.
- **251 control tests PASS trên Linux/PostgreSQL**,1 native database-engine test opt-in cũ không chạy. Agent binary không đổi nên không chạy lại toàn agent suite.
- Backend mới kiểm schema migration4/column contract, scope/role/bound/user404/CSRF, required/null/duplicate/invalid JSON, revision/replay/concurrency, effective/base quota, worker payload/usage, reset theo package và initial-password atomicity/credential-keyed replay/no plaintext persistence.
- Native fixture riêng dùng gói basic/business có sẵn, **không tạo thêm package**: tạo kèm password và đăng nhập sau provision; sửa email/readback/stale; cấp12MiB dưới UID thật, set9MiB giữ package, kiểm kernel UID quota/slice và HTTP503. Khi quá quota vẫn đọc/shrink-edit/delete, trim dưới hạn mức và background tự hồiHTTP200.
- Native reset-null trở lại base128MiB; đổi business xóa override/tăng revision trong lúc giữ billing/admin locks. Rotate/disable password kiểm cookie/password cũ401, password mới200 rồi401 khi disable. Cleanup xóa home/UID/vhost/slice/quota, disable credential; không đổi package có sẵn.
- Public Edge/HTTPS: tạo bằng password ban đầu và user2083 login200; set9MiB/reset, sửa contact, rotate/disable password, cookie/password rejection đúng. Kiểm1440/390px, không tràn ngang trang, không lưu secret, không có discard-dialog sai sau save.
- Public negative: fake503 có message chứa secret vẫn không hiển thị secret; tạo retry giữ nguyên key/body và password hoạt động. Quota503 giữ request, khóa navigation và retry đúng key/body. Phiên role user bị từ chối trước chooser. Đã kiểm menu Create mở lại sau Cancel.
- OS cleanup riêng kiểm **6 hosting browser** tạo qua các lần thử đều deleted và không còn home/UID/vhost/slice; credential không còn enabled. Account tombstones/history giữ lại, không xóa dữ liệu có sẵn để làm đẹp test.

[Acceptance record](reference/admin-batch-03-acceptance-record.json) chứa kết quả không có credentials. Script native: `deploy/verify-admin-batch-03-dev.py`; cleanup readonly: `deploy/verify-admin-batch-03-cleanup-dev.py`.

## Schema và rollout

Migration **4 / account-disk-quota** chỉ thêm `accounts.disk_quota_override_bytes bigint NULL`, `quota_revision bigint NOT NULL DEFAULT0` và constraints. Không sửa SQL/checksum migrations1–3. Checksum migration4: `41c302b330ad613c22e27b5ece0fd7ba971b1f59d2af9ec4cc9aeb6f74098670`.

Trước rollout đã rehearsal trong database cô lập: migrate4 thành công; binary3 từ chối4; rollback không có override cho binary3 chạy lại; migrate4 lại được; còn override thì rollback bị từ chối và dữ liệu giữ nguyên. Kiểm tra bổ sung ledger rỗng cũng bị từ chối. Ephemeral DB được drop sau thử. Public upgrade có cảnh báo reset quota riêng và kiểm revision/override vềNULL sau khi đổi business; quota thay đổi cũng làm preflight cũ mất hiệu lực.

Triển khai tạm dừng panel, tạo `pg_dump -Fc` được bảo vệ0700/0600 và kiểm archive inventory, migrate4, thay panel/index rồi kiểm health hai cổng. Backup panel/index/DB trước schema4: `/opt/hosting-native/backups/admin-batch-03-20261208T170852Z`. Backup UI cuối: `/opt/hosting-native/backups/admin-batch-03-ui-20261208T172924Z`.

**Không chỉ thay binary3 để rollback schema4.** `deploy/rollback-account-quota-v4.sql` chỉ cho rollback khi mọi override đềuNULL, kể cả tombstone. Nếu đã dùng quota tùy chỉnh và còn lịch sử non-null thì giữ schema4 và sửa tiến về trước; không xóa metadata để ép downgrade. Restore UI index cũ tương thích với backend4 là thao tác riêng. Dump chứa dữ liệu nhạy cảm nên giữ root-only trên VPS, không đưa vào repo hoặc log.

Panel SHA256: `b42c7a45cee00fbf34e3b12ff59f4ce81a45202cf8fc4808076b987b3bc3eff9`. Agent giữ `dd28aa073ab33de0276a99d06e5c8f67c5cd18ffb2112fcfc81bae9c86d58910`. Frontend: `index-BC52pzTf.js`, `index-CgOQy92R.css`; schema **4**. Hai service active, public2087/2083 health OK.

## Đối chiếu mẫu và phần còn thiếu

Đã mở readonly trên WHM11.138.0.37 tại118.27.117.204: Quota Modification, Password Modification, Modify an Account, Create a New Account; không submit thay đổi lên account mẫu. Nguồn: [Quota Modification](https://docs.cpanel.net/whm/account-functions/quota-modification/) và các form mẫu. Không đồng nhất chức năng hữu hạn native với full WHM.

| Công cụ | Còn mở |
|---|---|
| Quota Modification | Chưa Unlimited, bảng sửa nhiều account cùng lúc hoặc toàn visual parity. Chỉ disk account-volume; không quota riêng mailbox/database/bandwidth hoặc đổi inode ngoài package. Vì vậy release SET giữ partial. |
| Password Modification | Chỉ password panel; chưa sync OS/FTP/SFTP/Web Disk/Digest, password generation/strength UI tương đương WHM và toàn bộ quy trình. Release CHANGE giữ partial. |
| Modify an Account | Chỉ email; domain/locale/resource overrides ngoài disk/reseller/DNS/enhancements và các quyền nâng cao còn thiếu. Release IDENTITY vẫn partial. |
| Create a New Account | Chỉ nghiệm thu CREATE domain/username/package/password và provision/login đúng. Manual limits, DNS/mail routing, reseller/enhancements và các options WHM khác vẫn mở ở các dòng riêng. |
| Quota lifecycle | Desired state được lưu trước apply; job fail không được gọi là quota đã áp dụng. UI đọc lại actual và không tự lặp mutation. |
| Runtime/mail | Mọi runtime vẫn mở cho mọi hosting; không thêm gate theo package/runtime. Email và phần user ngoài regression liên quan tiếp tục theo ưu tiên sau admin. |

Ba sub-agent đã triển khai/review song song; Antigravity review source được cung cấp, không tự đọc cả repo/chạy native. Các cảnh báo chung về lock/replay/reset được đối chiếu helper gốc và test thực tế; không báo lời khuyên chưa kiểm như lỗi đã xác nhận.

Ảnh và dữ liệu nghiệm thu được lưu dưới `output/playwright/batch03-*` và acceptance record. [Tiến độ admin](admin-progress.md) đếm gate từng dòng, không đo công sức/thời gian. Đợt tiếp theo ưu tiên các trường Create/Modify còn thiếu, password đồng bộ dịch vụ, Unlimited quota và Feature Manager.

Ảnh: [CREATE desktop](../output/playwright/batch03-create-password-1440.png), [quota mobile](../output/playwright/batch03-quota-custom-390.png), [password](../output/playwright/batch03-password-1440.png), [contact](../output/playwright/batch03-contact-1440.png), [quota mẫu](../output/playwright/batch03-reference-Quota-Modification.png).
