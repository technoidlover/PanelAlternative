# Admin dùng được trong ba phiên — kế hoạch ưu tiên MVP

Mục tiêu là admin thực dụng để vận hành các luồng chính trong **ba phiên làm việc**, ưu tiên chức năng hơn polish. Đây là phạm vi ưu tiên best-effort, **không cam kết hoàn thành toàn bộ 454 thao tác cPanel/WHM trong ba phiên**. Phiên 1 là đợt system-inspection hiện tại; phiên 2 và 3 là các đợt tiếp theo, không phải ba phiên bổ sung.

Giữ nguyên 255 menu và 454 thao tác admin trong danh mục hiện hành. Không đổi trạng thái strict parity/accepted từ việc thêm route, có endpoint, có test hoặc mở được menu. [Báo cáo MVP](admin-mvp.md) chỉ đếm menu có action mapping; [tiến độ nghiêm ngặt](admin-progress.md) và [checklist](checklist-cpanel-whm.md) tiếp tục quản lý nghiệm thu riêng.

## Phiên 1 / phase 1 — inspection dùng được, chỉ đọc

Phạm vi ưu tiên hiện tại: **bảy menu hiện có và năm mục inspection trong trang**, tương ứng các kind `network`, `time`, `software`, `security`, `certificates`. Các mục này chỉ xem dữ liệu; tên menu gốc có “Install”, “Delete” hoặc “Manager” không có nghĩa đã triển khai hành động đó.

**Bảy menu inspection khớp catalogue** dưới đây mở trang có bộ chuyển tới cả năm mục. `Server Time` được truy cập qua bộ chuyển mục trong `AdminSystemPage`, không thêm entry vào `whm-tools.json`. Parent sở hữu phần tích hợp điều hướng UI này; kế hoạch và metadata báo cáo mô tả đường vào, không tự xác nhận native test/UI acceptance/deploy. Không tính mục trong trang thành menu thứ tám, không cộng năm mục vào số menu enabled và không đổi mẫu số 255.

| Menu WHM | Kind | Giới hạn của phiên 1 |
|---|---|---|
| Resolver Configuration | network | Xem resolver/upstream; chưa sửa cấu hình. |
| Show IP Address Usage | network | Xem IP/interface/route; chưa cấp IP hoặc ánh xạ đầy đủ tài khoản. |
| Show or Delete Current IP Addresses | network | Chỉ xem; chưa thêm/xóa IP. |
| Install Distro Packages | software | Xem phiên bản package nền đã cài; chưa cài/gỡ/cập nhật. |
| Security Advisor | security | Xem SSH global policy, kernel settings, UFW; chưa audit toàn bộ hoặc hardening. |
| Manage SSL Hosts | certificates | Xem chứng chỉ public/admin panel, SAN/hạn dùng; chưa quản lý SSL mọi website. |
| SSL Storage Manager | certificates | Xem metadata chứng chỉ panel; chưa quản lý kho SSL toàn hệ thống, không xuất private key. |

Năm mục có thể chuyển trực tiếp trong trang: **Networking Setup**, **Server Time**, **Installed Software**, **Security Overview**, **SSL/TLS Certificates**. Riêng Server Time xem đồng hồ, múi giờ và NTP; chưa chỉnh thời gian. Các mục điều hướng này là metadata chức năng trong trang, không phải năm entry catalogue mới.

Điểm chốt đợt: parent hoàn tất backend, wrapper, routing và kiểm chứng tích hợp. API chỉ GET `/api/v1/admin/system/{kind}`, quyền `server.read` với global admin. Dữ liệu giới hạn 12 section, 64 dòng/section, 8 cột, 2048 byte/cell; timestamp và trạng thái partial/unavailable phản ánh đúng nguồn. UI có loading/error/empty, refresh, tìm trong snapshot, hủy request khi chuyển trang; không dùng ô trống hoặc số 0 thay dữ liệu không khả dụng.

Kế hoạch và báo cáo mapping này **không phải bằng chứng native test hoặc xác nhận đã deploy**. Kết quả native/public phải được parent ghi riêng sau khi thực hiện.

## Phiên 2 / phase 2 — ưu tiên mutation native, backup/SSL và security

**Đã triển khai lát cắt phiên2:** ZIP backup theo vùng, root-only archive, restore-to-private mới, delete/hosting cleanup và CSR ECDSA-P256; native/public đã kiểm. Xem [báo cáo phiên2](admin-session-2-verification.md). Full-account backup, lịch/off-site, CA issuance/install/renew và mutation security rộng hơn vẫn carryover. Không gọi CSR là SSL website đã cài. Tổng MVP hiện43/255menu có mapping, không phải full parity.

Thực hiện theo thứ tự dưới đây, chốt lát cắt nhỏ chạy được trước khi mở thêm mục. Tận dụng job/audit, phân quyền và workflow hiện có; không thêm nút mutation nếu chưa có backend native tương ứng.

1. **Backup/restore một hosting**: ưu tiên tạo backup, xem job và manifest, rồi restore vào fixture/đích phù hợp và đọc lại hậu điều kiện. Chỉ mở rộng schedule/retention/off-node sau khi luồng cơ bản chạy đúng; DB backup không được báo thành full-account backup.
2. **SSL website cơ bản**: chọn domain được quản lý, cấp/cài chứng chỉ và xem trạng thái/hạn dùng; xác nhận vhost phục vụ chứng chỉ mong đợi. Auto-renew và recovery chỉ báo hỗ trợ khi đã có luồng thực, chưa đủ thì ghi rõ còn mở. Metadata panel ở phase 1 không thay cho SSL website.
3. **Security và mutation vận hành ưu tiên**: chọn các thao tác native cần thiết cho vận hành, dùng quyền riêng, allowlist, xác nhận và readback/job thực. Ưu tiên hoàn thiện các luồng account/service/security đã có nền; resolver/IP/time, package install, firewall/SSH hay reboot chỉ mở khi có thiết kế an toàn và khả năng kiểm chứng tương ứng.

Mục tiêu bàn giao: các workflow đã chọn có quyền/ownership đúng, input lỗi bị từ chối, job không bị tạo lặp khi retry, lỗi không bị báo thành success, và có hướng phục hồi cụ thể. Nếu thời lượng không đủ, giữ backup/SSL lát cắt ưu tiên và ghi mutation còn lại vào carryover; không tăng enabled count bằng placeholder hoặc đổi nhãn chỉ đọc thành đã chỉnh được.

## Phiên 3 / phase 3 — inventory, database, plugin/gateway/reseller cơ bản và chốt nghiệm thu

**Đã chốt phiên 3 ngày 14/12/2026:** database admin cho từng hosting; extension manifest cài/bật/tắt/gỡ; gateway 10 thao tác provisioning có API key/scope/IP; OpenAPI và thử hai GET. Native 19 kiểm tra, public 5 luồng PASS. Không chạy mã plugin hoặc store thương mại; reseller ACL chưa triển khai và tiếp tục nằm trong backlog. Tổng MVP 45/255 menu có mapping, strict parity giữ 11/454 thao tác nghiệm thu. Xem [báo cáo phiên 3](admin-session-3-verification.md).

1. **Inventory và database admin**: củng cố list/filter/account context và dữ liệu unavailable; đưa các luồng database/users/backup hiện có vào đường đi admin rõ ràng. Ưu tiên quản trị MariaDB/PostgreSQL cơ bản với ownership và readback đúng; không tuyên bố đủ mọi grants/import/export/remote SQL hay toàn bộ WHM DB tools nếu chưa làm.
2. **Plugin/developer gateway cơ bản**: ưu tiên inventory plugin/khả năng đang có và một luồng API/gateway tối thiểu có auth/scope, mô tả contract, lỗi rõ và audit phù hợp. Install/uninstall plugin chỉ mở khi có lifecycle thực; store/license/billing/webhook rộng hơn để carryover nếu không đủ thời gian. Trang thông tin hoặc liên kết tài liệu không đồng nghĩa plugin lifecycle đã triển khai.
3. **Reseller cơ bản**: ưu tiên ownership/delegation và list/create theo phạm vi được cấp, kiểm tra không vượt tài khoản/tài nguyên của reseller. Nếu chưa thể bảo đảm ranh giới quyền trong phiên, giữ mutation chưa khả dụng và bàn giao phần đọc được cùng giới hạn cụ thể; không dùng global-admin flow thay cho reseller ACL.
4. **Acceptance closure cho phạm vi đã chọn**: kiểm UI/API/native, happy path và negative cases, job/retry/refresh, quyền và cleanup fixture; parent ghi bằng chứng, bản triển khai và giới hạn. Chỉ cập nhật từng atomic row strict khi đúng tiêu chí và có bằng chứng của row đó. Các mục chưa có bằng chứng vẫn mở.

## Cách chốt mỗi phiên và giữ phạm vi trung thực

- Ghi luồng thực sự dùng được, giới hạn chưa làm, lỗi/blocker và carryover theo mức ưu tiên. “Có menu” khác “đã chạy native” và khác “đã nghiệm thu đầy đủ”.
- Tái tạo `python -X utf8 scripts/build-admin-mvp.py` từ mapping thực. `enabled_readonly` là có lối vào đọc/list, `enabled_partial` là mapping workflow khác còn giới hạn, `not_available` là chưa có mapping. Nhiều menu mở cùng một action vẫn chỉ là nhiều entry menu, không phải nhiều implementation độc lập.
- Không sửa mẫu số, không loại placeholder/legacy, không tick group cha hoặc toàn bộ công cụ từ một lát cắt. Email đang hoãn; runtime tiếp tục mở theo chính sách hiện hành, không thêm hạn chế runtime để rút ngắn phạm vi.
- Khi hết ba phiên, bàn giao phạm vi MVP đã kiểm chứng và backlog cụ thể. Mục chưa hoàn tất vẫn có tên, trạng thái và giới hạn; không đổi định nghĩa “hoàn tất” để đạt mốc thời gian.
