# Đợt triển khai song song — tài khoản, gói và backup

Ngày 15/12/2026, đã triển khai lên VPS150.95.105.71. UI `index-DjZzXtxi.js`, CSS `index-ov4-vyR4.css`; backend/schema giữ baseline Session3. Backup index trước triển khai: `/opt/hosting-native/backups/admin-parallel-ui-20261215T163823Z`.

## Phần thực hiện

- Subagent Feynman: Modify an Account có ba tab contact/quota/password panel, scope riêng và navigation guard, dùng các trang/API thật hiện có. Mỗi tab chọn lại hosting; chưa sửa username/hostname/mailnode/OS password.
- Subagent Lagrange: sao chép gói từ nguồn active sang tên mới; sao chép CPU/RAM/tasks/disk/inodes, preflight nguồn và danh mục, payload/key cố định khi retry, readback đích v1 đúng hạn mức trước success. Gói mới không kế thừa feature binding; runtime luôn mở. Không khóa nguyên tử phiên bản nguồn qua nhiều danh mục. Review tích hợp đã bổ sung invalidation khi unmount để chặn gửi create sau khi rời màn hình.
- AGY Claude Sonnet5.5High: hủy backup trước khi gửi mutation giữ pending; sau khi có thể đã gửi vẫn uncertain. 9 test mới, cùng21 test cũ thành30PASS. [Handoff AGY](agy-backup-stop-handoff.md).
- Codex: review, routing App/whm, nút Sao chép gói trong Packages, tests tích hợp, deploy, public fixture và checklist.

## Kiểm chứng

- Build/typecheck PASS.
- Toàn bộ frontend cuối: **437 PASS, 1 opt-in skip**; focused mới **19 PASS** (lượt riêng, không cộng vào unique count).
- Public: clone `basic` sang tên riêng, đọc API đối chiếu năm hạn mức; tạo hosting test, đổi contact qua UI và đọc API; áp128MiB quota qua UI, job succeeded và account readback đúng; mở tab password và chọn đúng hosting; mobile390px không tràn,0pageerrors.
- Fixture hosting và gói clone được xóa trong `finally` của bài kiểm tra. Không thay mật khẩu admin hoặc tài khoản có sẵn. Password tab chỉ kiểm load, không tuyên bố đã test lại mutation mật khẩu trong đợt này.
- [Receipt đã lọc secret](reference/admin-parallel-acceptance.json). Backup-stop được kiểm qua unit, không tuyên bố đã kiểm lại native cancellation. Không chạy lại backend suite vì không đổi Go/schema.

## Trạng thái checklist

Hai dòng Modify an Account IDENTITY/LIMITS được cập nhật bằng chứng partial; không tick fullWHM từ ba tab giới hạn. Package clone là tiện ích, không thêm ID/menu giả để tăng tiến độ. MVP vẫn46/255menu, strict11/454accepted và443open. Gói02 chưa hoàn tất; privilege/hostname/username/OSpassword/bandwidth/shell/KeepDNS còn theo checklist gốc.
