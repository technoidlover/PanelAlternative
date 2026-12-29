# Admin tăng tốc — phiên 3/3

Đã triển khai và kiểm chứng **PASS ngày 14/12/2026**. Native **19 kiểm tra PASS**; public browser **5 workflow PASS, 0 page errors**. Các fixture nghiệm thu đã được dọn.

## Bản production

- Schema: **6**.
- Panel SHA256: `516df87793bb6bfb40cbca501d40ad0d5b4cc633d8a86ad10faa3db57d557fd6`.
- Agent SHA256: `ce078beeb53a26cb3912c54ff9d89a39ad527952e3ae5a0377bbad128d7a6f55`.
- UI: `index-CMkZBSa_.js`, CSS `index-CEV093YR.css`.
- Backup: `/opt/hosting-native/backups/admin-session-3-20261214T151247Z`.

Các hash cũ chỉ là lịch sử. Giữ journal, receipt và tombstone; cùng schema 6 không có nghĩa có thể downgrade an toàn.

## Phạm vi đã làm

**Database admin:** bộ chọn hosting dùng lại các luồng native MariaDB/PostgreSQL, database users và database backups. Chưa phải toàn bộ công cụ quản trị database của WHM.

**API extensions:** registry do root quản lý, tối đa 20 manifest; cài mặc định tắt, bật/tắt và xóa khi đã tắt. UI xác nhận đúng ID, dùng CAS, giữ payload/key khi retry và đọc lại registry trước khi báo thành công. Đọc cần global `plugins.read`; thay đổi qua UI cần thêm `plugins.manage` và phiên quản trị viên toàn cục. Không chạy mã plugin bên thứ ba, mã giao diện hay executable tải ngoài; chưa có paid store/billing.

**Provisioning gateway:** chỉ API key toàn cục, không nhận cookie hoặc reseller-bound/account-bound keys. Có đúng 10 operation: `list_accounts`, `list_plans`, `get_account`, `create_account`, `change_plan`, `suspend`, `unsuspend`, `delete_account`, `create_login_link`, `get_job`. Dùng handler và scope của API chuẩn; manifest không cấp thêm quyền cho key.

Đường dẫn: `/api/v1/extensions/{plugin_id}/gateway/{operation}`. Extension phải bật và khai báo operation; `account_id`/`job_id` truyền qua query theo thao tác, body theo API chuẩn. **`create_login_link` trả HTTP 201, không idempotent; không tự gửi lại khi chưa rõ kết quả.**

**Developer API:** catalog/OpenAPI còn dùng schema tổng quát. Runner chỉ gọi hai API chuẩn chỉ đọc `list_accounts` và `list_plans` bằng phiên admin; không thực thi gateway trong browser, không phải WHM API đầy đủ hoặc arbitrary shell.

## Kết quả kiểm chứng

| Lượt chạy | Kết quả cuối |
|---|---|
| Go control | **310 PASS, 1 skip** |
| Go node | **247 PASS, 3 skip** |
| Web suite | **397 PASS, 1 skip** |
| Web focused sau đó | **19 PASS**, lượt riêng, không cộng thành unique count |
| Build/typecheck | **PASS** |
| Native acceptance | **19 kiểm tra PASS** |
| Public browser | **5 workflow PASS, 0 page errors** |

Native đã kiểm tra đăng nhập database thật cho cả MariaDB và PostgreSQL, giá trị đọc được **17**; clone từ backup giữ **17** trong khi source là **99**. Kiểm tra key thiếu quyền bị từ chối; gateway tạo tài khoản/replay, đổi package, suspend/unsuspend, login link HTTP 201, xóa tài khoản và tắt extension có CAS đều PASS.

Public browser đã kiểm tra lifecycle extension qua GUI; cookie gọi gateway bị **403**; hai lời gọi API chỉ đọc và OpenAPI; database/user PostgreSQL, snapshot trạng thái ready và job kết thúc. Giao diện vừa màn hình **390px**. Fixture đã dọn.

[Biên bản kiểm chứng](reference/admin-session-3-acceptance-record.json) lưu kết quả đã lọc secrets. Năm dòng checklist được cập nhật bằng chứng ở mức **partial**; không thêm strict accepted.

## Tiến độ và việc còn lại

MVP **45/255 menu có mapping: 17 chỉ đọc + 28 partial; 210 unavailable**. Strict giữ **11/454 accepted, 443 mở (97,58%)**. Trạng thái implementation hiện **16 done, 55 partial, 383 missing**. Đây là đếm dòng, không phải ước tính khối lượng kỹ thuật. Nghiệm thu lát cắt Session 3 không đồng nghĩa hoàn tất toàn bộ công cụ WHM.

- Reseller: ownership, delegation, ACL, giới hạn tài nguyên và reseller-bound keys.
- Transfers, clusters; thêm/xóa/gán IP và thay đổi mạng.
- Full SSL: cấp/cài chứng chỉ website, renew/revoke, service certificates và recovery. CSR/metadata chưa đủ.
- Full-account backup/restore: DB/mail/DNS/settings, lịch, retention và off-site. ZIP theo vùng và DB backup riêng chưa đủ.
- Database mở rộng: grants/remote SQL/import-export, MongoDB và MSSQL.
- Developer API: schema chi tiết từng field/response/error; store, license/billing và thực thi plugin chưa hỗ trợ.
- Email tiếp tục hoãn. Account/package/security/service/DNS còn thiếu theo checklist vẫn mở; mọi runtime tiếp tục mở theo chính sách hiện hành.

Xem [bàn giao tiếp theo](admin-next-session.md), [tiến độ admin](admin-progress.md) và [báo cáo phiên 2](admin-session-2-verification.md).
