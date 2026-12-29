# Native quota foundation

Đây là ghi nhận mốc quota. Server hiện đã bổ sung Java21/.NET10; xem [managed-runtime-verification.md](managed-runtime-verification.md) và dùng cặp binary/script managed khi cập nhật node hiện tại, giữ yêu cầu volume quota.

03/12/2026. Server phát triển150.95.105.71, Ubuntu24.04/kernel6.8, Go backend và agent native. Đây là mốc phát triển, chưa hoàn thành toàn bộ hosting panel.

## Phạm vi thực thi

Kernel ext4 user quota giới hạn bytes/inodes theo UID hosting trên /srv/hosting-native/accounts. Kể cả ứng dụng ghi trực tiếp ngoài File API vẫn bị hard limit. Soft=hard, không dựa vào grace period. Số liệu từ quotactl, không phải du hoặc ước lượng phía browser.

Runtime /tmp và /var/tmp bind vào accountDir/tmp trên cùng volume. Tmp source thuộc HP UID/0700 nhưng parent account root-owned0751 nên khách hàng không thay thế được đường dẫn bind bằng symlink. /run dùng RAM và nằm ngoài disk quota. File manager có vùng tmp để phục hồi.

Shared PostgreSQL/MariaDB và dữ liệu mail không nằm trong quota này. Accounting, quota tổng gồm DB/mail, SFTP và I/O/bandwidth còn thiếu. Static traffic vẫn chạy trong Nginx chung, chưa tính CPU/RAM theo hosting.

Seed dev: basic128MiB/8192 inode, business512MiB/32768 inode. Plan API có disk_bytes/inodes, applied kernel hard limits được hiển thị tách desired plan limits. File API vẫn có budget32MiB/4 vùng,8MiB mỗi file và editor256KiB, độc lập với kernel limit theo gói.

Khi hard quota đầy, atomic replacement có thể cần xóa dữ liệu trước khi lưu. Không có root bypass hoặc tăng quota ngầm cho user writes. Read/delete vẫn dùng được nếu hosting rảnh; mutation bị chặn tạm khi lifecycle job đang chạy. File helper chuyển EDQUOT/ENOSPC thành413, không lộ native error/path.

## Storage phát triển

Root filesystem /dev/vda2 không bật quota. Vì thư mục hosting đang trống, đã tạo file8GiB sparse root-owned /var/lib/hosting-native/accounts.ext4, ext4 internal user quota, mount /srv/hosting-native/accounts với loop,usrquota,nodev,nosuid. Không format/remount root hoặc device có dữ liệu. Volume marker root:root0600 và ownership checks được agent xác nhận; thiếu quota/mount hợp lệ thì từ chối provisioning.

deploy/install-quota-dev.sh từ chối image/mount không được nhận diện sở hữu và thư mục tài khoản chưa trống. Có backup /etc/fstab.hosting-native-pre-quota; fstab thêm entry có đánh dấu và agent RequiresMountsFor. deploy/verify-quota-mount-dev.py đã kiểm tra unmount/remount bằng fstab khi không có hosting, sau đó restart agent/panel và xác nhận enforcement. Đây không phải một lần reboot server hay khuyến nghị loopback storage cho production; production cần dedicated storage, capacity/admission và backup/restore riêng.

Volume mất mount không được phép làm ứng dụng ghi sang filesystem gốc. Cấu hình systemd yêu cầu mount trước agent; agent còn kiểm tra exact mountpoint/ext4/device identity/internal quota feature/marker. Filesystem quota UID được claim trước gán ownership; UID có orphan usage/limits bị từ chối. Delete giữ durable journal, xóa tài nguyên/home, xóa hard limits khi usage/inodes đã0 rồi mới xóa Linux user; từ chối clear UID đã tái sử dụng ngoài ownership claim.

## Policy và API

- GET /api/v1/hosting-accounts/{id}/usage, scope hosting.read trên hai port. User chỉ đọc hosting của mình. Trả filesystem_quota, disk_used_bytes/disk_limit_bytes, inodes_used/inodes_limit, desired plan_disk_limit_bytes/plan_inodes_limit, over_limit, sampled_at và quota_scope=account_volume; DB/mail accounting=false.
- Status lấy mẫu kernel được kiểm tra kiểu/giới hạn/timestamp. Không truy cập được quota trả503, không giả0 hoặc giả enforcement. Deleted resource trả404, deleting409.
- Worker luôn gửi giới hạn gói. Agent trả quota_over_limit cùng apply; readiness kiểm tra đúng active/suspended theo kết quả mới. Update restriction nằm trong lease/attempt guard, không cho worker cũ đổi trạng thái.
- Đạt hoặc vượt bytes/inodes thêm disk_over_limit. Hạ gói khi dữ liệu hiện có vượt hard limit không xóa dữ liệu; web503, app dừng, DB identities khóa/ngắt phiên. Agent giữ fail-closed suspension nếu quota/DB lỗi.
- Monitor5 giây, batch20 và15 giây timeout, RPC3 giây; chạy riêng worker job loop, không overlap, có cursor và account lock. Chỉ queue normal apply cho idle ready/failed account khi trạng thái quota khác managed restriction. Không sửa trực tiếp admin/billing locks.
- Khi giảm dữ liệu xuống dưới mức, normal job tự gỡ disk_over_limit; admin/billing vẫn còn hiệu lực nếu chưa được gỡ riêng. DB storage không được tính dù DB access bị khóa cùng hosting.

## Kiểm thử

Control integration gồm downgrade, managed restriction/probe, monitor deduplication và billing preservation, stale lease, usage authorization/503, response validity. Full Linux control43 tests pass. Node Linux72 tests pass; gồm ABI layout/units, mount parser, stale UID claims, tmp root safety, quota failure suspension, cleanup/recovery, fourth file area và kernel-capacity error mapping. Frontend31 tests và TypeScript/Vite build pass.

scripts/smoke-quota-linux.py qua8 nhóm trên server: actual kernel EDQUOT cho disk/inode bằng HP UID, isolation hai tài khoản, Node /tmp và /var/tmp cùng quota source, downgrade dừng web/app/DB, giảm file tự phục hồi không gỡ admin/billing, clear quota trước user deletion. Fixture plans8MiB/128 inode và32MiB/1024 được chuyển về basic trước xóa để không giữ FK, rồi xóa khỏi catalog. Smoke không mount/format hoặc dừng dịch vụ.

Các vấn đề test đã sửa: static account mới chưa có index nên không mặc định HTTP200; tạo index bằng File API trước kiểm tra web. Monitor có thể queue job giữa hai thao tác, nên test chờ/retry chỉ các409 do lifecycle busy, không bỏ kiểm tra EDQUOT413. Control file-area validation đã nối tmp cùng node/UI.

Log: /opt/hosting-native/quota-smoke.log, control-quota-tests.log, node-quota-tests.log và quota-storage-install.log. Installer dùng quotaon -p chỉ để hiển thị (exit1 có nghĩa quota đang bật), repquota và actual quotactl xác nhận trạng thái. Deploy bằng deploy/deploy-quota.sh với binary cùng mốc; không dùng lại binary trước quota hoặc script bootstrap cũ để cập nhật node này.

## Giao diện trên server thật

Ngày 03/12/2026, Playwright/Edge qua SSH tunnel kiểm tra admin2087 và user2083 với hosting riêng uiquota01. Usage ban đầu16.384 byte/4 inode; upload quota-ui.txt vào tmp tăng thành20.480 byte/5 inode; xóa qua form xác nhận và refresh trở về16.384 byte/4 inode. Cổng user qua one-time login đọc cùng số liệu và xóa fragment token sau exchange. Không dùng dữ liệu mock cho các kiểm tra này.

Đã xem ảnh desktop và mobile390px; document.scrollWidth=innerWidth=390. Ảnh tại output/playwright/quota-live-desktop.png và quota-live-mobile.png. Báo cáo web/output/playwright/quota-review.md của frontend dùng API mock, là bằng chứng bổ sung cho UI states, không thay thế kernel smoke. Hosting UI đã xóa sau kiểm tra.

## Hồi quy sau triển khai

Đã build/deploy lại panel và agent cùng mốc native-quota-foundation; health xác nhận disk_quota_enforced=true. SHA-256 binary đang chạy và index.html frontend khớp bản local. Go test ./..., go vet ./... và43 control/72 node tests trên Linux đều pass. Chỉ gofmt lại một test runtime, không đổi hành vi.

Chạy lại tuần tự bốn smoke suite static, PHP/Node, PostgreSQL/MariaDB và file manager: tất cả pass, mỗi suite dọn hai tài khoản tạo riêng. Logs /opt/hosting-native/regression-linux.log, regression-runtimes-linux.log, regression-databases-linux.log, regression-files-linux.log. File suite kiểm tra scope/session revocation/CSRF, API budget recovery, PHP/Node và sửa file khi suspend.

Lượt database đầu chạm429 do dùng chung cửa sổ IP/key với hai suite chạy nhanh trước; cleanup hoàn tất, chạy lại trong cửa sổ mới pass. Không sửa hoặc bỏ rate limit. deploy/verify-quota-dev.sh thêm60 giây nghỉ trước từng suite để tái lập kiểm tra tuần tự, và fail ngay khi một suite lỗi. Kiểm tra bash syntax pass; không chạy lặp lại toàn bộ chỉ để thử wrapper.

Browser test key đã revoke, file secret tạm trên server/local đã xóa; browser và SSH tunnel kiểm thử đã đóng. Các tài khoản UI/quota smoke và fixture plans đã dọn. Nguồn đóng gói không chứa credential, node_modules, dist hoặc ảnh/log kiểm thử.
