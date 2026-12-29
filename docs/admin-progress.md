# Tiến độ admin WHM

**Ưu tiên admin trước.** Các chức năng user còn mở được tạm xếp sau, không bị bỏ khỏi phạm vi sản phẩm.

- Thao tác con: **11/454** nghiệm thu; còn **443 (97.58%)**.
- Đầu mục công cụ/ngữ cảnh: **3/255** đã nghiệm thu mọi thao tác con được liệt kê; còn **252 (98.82%)**. Đây chưa phải số công cụ đạt toàn bộ UI/UX WHM.
- Nhóm menu lớn: **32**. Số lượng test, menu mở được hoặc code đã có không tự làm tăng tỷ lệ.

Trạng thái triển khai ghi trong checklist: **382 chưa có triển khai theo dòng (84.14%)**, **56 một phần**, **16 có triển khai kỹ thuật**. Đây là đối chiếu theo từng thao tác, không phải đếm module/code nền; có triển khai kỹ thuật vẫn chưa đồng nghĩa đã nghiệm thu UI/parity.

Phần trăm là tỷ lệ đếm dòng có trọng số bằng nhau, **không phải** phần trăm khối lượng kỹ thuật hoặc thời gian còn lại. Cột đầu mục tính mọi thao tác con trong catalogue đã nghiệm thu; đánh giá đầy đủ UI/UX theo từng ngữ cảnh nằm riêng trong survey-ui-acceptance.json. Legacy/phụ thuộc môi trường vẫn tính mở cho tới khi chốt phạm vi rõ.

| Nhóm admin | Đầu mục hoàn tất/tổng | Thao tác nghiệm thu/tổng | Còn mở | Tỷ lệ còn mở |
|---|---:|---:|---:|---:|
| Account Functions | 2/20 | 5/30 | 25 | 83.33% |
| Account Information | 0/6 | 1/10 | 9 | 90.0% |
| Backup | 0/5 | 0/27 | 27 | 100.0% |
| Clusters | 0/3 | 0/9 | 9 | 100.0% |
| DNS Functions | 0/14 | 1/24 | 23 | 95.83% |
| Database Services | 0/13 | 0/23 | 23 | 100.0% |
| Development | 0/5 | 0/7 | 7 | 100.0% |
| Email | 0/13 | 0/22 | 22 | 100.0% |
| IP Functions | 0/9 | 0/15 | 15 | 100.0% |
| Locales | 0/6 | 0/6 | 6 | 100.0% |
| Market | 0/1 | 0/3 | 3 | 100.0% |
| Multi Account Functions | 0/2 | 0/2 | 2 | 100.0% |
| Networking Setup | 0/2 | 0/2 | 2 | 100.0% |
| Packages | 1/4 | 3/9 | 6 | 66.67% |
| Plugins | 0/4 | 0/11 | 11 | 100.0% |
| Resellers | 0/9 | 0/20 | 20 | 100.0% |
| Restart Services | 0/1 | 0/10 | 10 | 100.0% |
| SQL Services (legacy) | 0/12 | 0/12 | 12 | 100.0% |
| SSL/TLS | 0/7 | 0/14 | 14 | 100.0% |
| Security Center | 0/20 | 0/38 | 38 | 100.0% |
| Server Configuration | 0/33 | 0/39 | 39 | 100.0% |
| Server Contacts | 0/2 | 0/3 | 3 | 100.0% |
| Server Status | 0/5 | 0/5 | 5 | 100.0% |
| Service Configuration | 0/19 | 0/35 | 35 | 100.0% |
| Software | 0/15 | 0/29 | 29 | 100.0% |
| Support | 0/3 | 0/4 | 4 | 100.0% |
| System Health | 0/4 | 0/6 | 6 | 100.0% |
| System Reboot | 0/1 | 0/2 | 2 | 100.0% |
| The WHM Interface | 0/2 | 1/4 | 3 | 75.0% |
| Themes | 0/1 | 0/5 | 5 | 100.0% |
| Transfers | 0/6 | 0/15 | 15 | 100.0% |
| cPanel | 0/8 | 0/13 | 13 | 100.0% |

## Đợt mới nhất

Đợt song song15/12: hai subagent làm Modify an Account ba tab và sao chép gói; AGY sửa backup Stop trước send; Codex tích hợp/review/deploy. Frontend437PASS1skip, publicclone/contact/quota-native/passwordtab/mobilePASS. Hai dòng Modify vẫn partial, không thêm strict releases. [Báo cáo](admin-parallel-verification.md).

Ngày 15/12: thêm Backup User Selection cho một lượt ba vùng tệp + database MariaDB/PostgreSQL, tiến trình từng bước, dừng khi lỗi/chưa rõ và biên bản JSON. Public fixture xác nhận 3 file + 2 DB snapshot ready; mobile390px PASS. MVP46/255menu; chưa lịch/off-site/full-account backup nên SELECT chỉ partial. [Hướng dẫn và kết quả](admin-backup-run.md).

Phiên tăng tốc 3/3 đã deploy workspace database admin (MariaDB/PostgreSQL, DB user, backup), lifecycle extension khai báo và gateway provisioning cố định 10 thao tác; Developer API có OpenAPI và hai GET thử trực tiếp. Native19checks/public5workflow PASS, MVP45/255menu. Không chạy plugin code, chưa paid store/reseller, không phải WHM API shell đầy đủ; các dòng chỉ partial. [Báo cáo phiên3](admin-session-3-verification.md).

Phiên tăng tốc 2/3 đã deploy ZIP backup theo vùng, root-only archive, restore-to-private không ghi đè, delete/cleanup hosting và tạo CSR ECDSA-P256. Native17checks/public4workflow PASS; MVP43/255menu. Full-account restore/schedule/off-site và CA issuance/install/renew vẫn mở, ba dòng master chỉ partial. [Báo cáo phiên2](admin-session-2-verification.md).

Phiên tăng tốc 1/3: năm màn hình native read-only (mạng/time/software/security/certificates), bảy menu nối vào dữ liệu thật, public desktop/mobile PASS. Sổ MVP có40/255 menu nối workflow cơ bản; tách khỏi full parity. Bảy dòng implementation chuyển partial, không tick mutation từ dữ liệu chỉ xem. [Báo cáo phiên1](admin-session-1-verification.md) · [Kế hoạch3phiên](admin-three-session-plan.md) · [Sổ MVP](admin-mvp.md).

Đợt 06 bổ sung native SRV/CAA, typed fields, xác nhận/cancel khi gỡ bản ghi và thu gọn lịch sử DNS. Kiểm public desktop/mobile và truy vấn ngoài VPS qua UDP/TCP; nghiệm thu atomic DNS record DELETE. CREATE/EDIT vẫn partial vì catalogue còn nhiều loại RR khác; không đóng toàn DNS Zone Manager. [Báo cáo đợt06](admin-batch-06-verification.md).

Đợt 05 đã triển khai schema6, BIND9 authoritative native, bulk package có CAS, pidfd signal và login Việt/English. Native/public DNS, hai account bulk, hosting process, desktop/mobile và cleanup đã kiểm. DNS/types/owner/DNSSEC, bulk owner/locale/theme và system process parity vẫn partial. [Báo cáo đợt05](admin-batch-05-verification.md).

Đợt 04 đã triển khai quota Unlimited=0/reset=null, Feature Manager sáu nhóm native (runtime luôn mở), service operations durable và diagnostics sampling. Nghiệm thu thêm atomic Quota SET + Feature CREATE/DELETE; full WHM contexts vẫn tách riêng. [Báo cáo đợt04](admin-batch-04-verification.md).

Lịch sử đợt 03: schema4, initial panel password khi CREATE và công cụ quota/password/contact. Khi đó Quota Unlimited còn mở; đã được bổ sung ở đợt04. OS/SFTP password và domain/locale vẫn thiếu. [Báo cáo đợt03](admin-batch-03-verification.md).

Đợt 02 đã triển khai công cụ riêng Account Functions và Packages; nghiệm thu CHANGE package, UNSUSPEND, DELETE hosting và DELETE package. Native quota/recovery, public desktop/mobile và negative PASS. Add/Edit Package đầy đủ, reseller ACL và Keep DNS vẫn mở. [Báo cáo đợt02](admin-batch-02-verification.md).

Đợt 01: token manager, diagnostics, jobs và CSV đã kiểm native/public; chỉ EXPORT nghiệm thu release, token full visual/diagnostics/queue semantics vẫn mở. [Báo cáo đợt01](admin-batch-01-verification.md).

## Hàng đợi triển khai admin

1. Account Information/Functions, Packages và Security: hoàn thiện các luồng quản trị đã có nền tảng.
2. Server Status/System Health/Service Configuration: diagnostics, queue, service management và logs có phân quyền.
3. DNS/SSL, backup/restore, database administration; email giữ thứ tự sau theo yêu cầu tạm hoãn trước đây.
4. Reseller, transfers, IP, clusters, marketplace/plugins/developer gateway, production hardening.

Mỗi đợt triển khai phải có báo cáo phần hoàn tất, phần chưa đạt và giới hạn thực tế. Các thao tác restart/kill/reboot/migration phải thử trên fixture/phạm vi phù hợp, không đánh dấu từ màn hình chỉ đọc.

Nguồn: [checklist chi tiết](checklist-cpanel-whm.md), [dữ liệu tiến độ](reference/admin-progress.json). Tái tạo bằng `python scripts/build-parity-checklist.py` rồi `python scripts/build-admin-progress.py`.
