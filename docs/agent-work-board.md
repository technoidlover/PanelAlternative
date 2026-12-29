# Phân công Codex và AGY

Ngày thiết lập: 15/12/2026. [12 gói lớn](checklist-work-packages.md) · [749 ID theo gói](reference/work-packages.json).

## AGY đã kiểm tra

`agy` có tại máy, `agy models` và `agy usage` trả kết quả xác thực. CLI cung cấp Claude Sonnet 5.5 Low/Medium/High, Opus 5.5 Low/Medium/High và các Gemini 4. Đây là danh sách trực tiếp từ tài khoản, không suy từ quảng cáo hoặc cấu hình cũ.

Tại thời điểm kiểm tra, quota tuần Gemini còn 9%, Claude/GPT còn 48%; cửa sổ ngắn đều trả 100%. CLI không trả tên gói thuê bao, nên chưa xác minh riêng nhãn Pro. Không nâng gói, mua credits hay thay tài khoản.

Chọn **`claude-sonnet-5-5-high`** cho task coding/QA có phạm vi rõ. Opus High dành cho thiết kế/phân quyền phức tạp khi thật sự cần; Gemini chưa giao batch lớn vì quota tuần thấp. Không khẳng định model nào tốt hơn bằng tên gọi; lựa chọn được đánh giá lại bằng kết quả task và quota.

## Task đầu tiên đã gửi

**AGY-B07-QA-01 — gói 07 Backup: kiểm thử điều phối lượt sao lưu.**

- Model: Claude Sonnet 5.5 High, chạy CLI trong workspace hiện tại.
- File sở hữu: `web/tests/admin-backup-run-agy.test.mjs`, `docs/agy-backup-qa-handoff.md`.
- Kết quả cần: test happy path 3 vùng tệp + PostgreSQL/MariaDB; không báo completed trước terminal job và readback; hủy không tạo bước tiếp theo; preflight sức chứa/nhãn; chạy test và bàn giao kết quả.
- Không được sửa source hiện có, checklist status, deploy, SSH hoặc đọc credentials. Nếu thấy bug, mô tả đề xuất cho Codex xử lý.
- Trạng thái: **hoàn tất task QA**, AGY exit0. AGY tạo 15 test mới; Codex chạy lại độc lập **15/15 PASS**, chạy cùng 6 test cũ **21/21 PASS**, không skip. [Handoff AGY](agy-backup-qa-handoff.md).
- Phát hiện còn mở: hủy trước khi gửi mutation có thể hiện `failed` thay vì `pending`; không có mutation được gửi. Để task UX kế tiếp, chưa sửa source/deploy trong đợt phân chia checklist này.
- Kết quả chỉ là unit QA, không thêm accepted vào checklist. Hai file đúng phạm vi đã được đọc và kiểm tra; không chạy native/public acceptance lại vì không đổi mã production.

## Nhịp làm việc tiếp theo

### Đợt triển khai song song gói 02 và bảo trì gói 07

- Codex: sở hữu App/whm routing, kiểm thử public, build/deploy và cập nhật bằng chứng/checklist.
- Subagent Feynman: `AdminModifyAccountPage.tsx/.css`, `admin-modify-account.test.mjs`; gom contact/quota/password với quyền theo tab và navigation guard. Bàn giao code, 3 test PASS; Codex đã kiểm lại.
- Subagent Lagrange: `AdminPackageClonePage.tsx/.css`, `admin-package-clone.test.mjs`; sao chép hạn mức native từ gói nguồn sang tên mới bằng API hiện có, frozen retry và readback. Đã bàn giao7testPASS, gồm unmount/session replacement guard sau review của Codex.
- AGY Sonnet High: `AdminBackupRunPage.tsx`, `admin-backup-stop.test.mjs`, `agy-backup-stop-handoff.md`; sửa Stop trước khi gửi giữ pending. Đã bàn giao; Codex chạy lại 30/30 test PASS. Quota lúc giao: Claude/GPT tuần39%, cửa sổ ngắn83%; Gemini tuần9%.

Các thay đổi đang chờ kết quả tích hợp/deploy không được tính là full parity. Sao chép gói là tiện ích trong Packages, không thêm menu hoặc ID giả vào catalogue WHM.

**Kết quả cuối đợt:** Codex đã triển khai và kiểm public PASS, fullfrontend437PASS1skip, focused19PASS. [Báo cáo](admin-parallel-verification.md). Cả ba nhánh đã tích hợp; các subagent đã được đóng sau bàn giao, không có task nền được ngầm coi là đang tiếp tục.

1. Codex chọn lát cắt gói 02 (tài khoản/gói/hạn mức) từ ID còn mở, chốt backend/API contract và ranh giới file.
2. AGY nhận UI hoặc test độc lập; subagent thường nhận adapter/backend hoặc review độc lập theo nhu cầu. Không giao cả gói không giới hạn cho một agent.
3. Codex review diff, chạy test, kiểm native/public phù hợp rồi tích đúng ID. Task/gói đang chạy giữ chưa hoàn tất; test mock không dùng thay nghiệm thu production.
4. Regenerate `build-parity-checklist.py`, `build-admin-progress.py`, `build-admin-mvp.py`, rồi `build-work-packages.py` để bảng gói luôn khớp checklist.

Ưu tiên nối tiếp: 02 → 04 → 06 → 05 → 08 → 07 → 03 → 11 → 10 → 12; UI/UX gói 01 làm song song. Gói 09 email đang hoãn theo yêu cầu. Các gói có phụ thuộc chéo vẫn có chủ sở hữu chính theo ID, không đếm hai lần.
