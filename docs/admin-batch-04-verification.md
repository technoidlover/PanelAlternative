# Admin đợt 04 — triển khai ngày 09/12/2026

Đây là nghiệm thu từng thao tác, **chưa phải hoàn tất toàn bộ admin hoặc toàn bộ WHM**. Không đánh dấu các màn hình có liên kết nhưng chưa có xử lý native.

## Đã triển khai và kiểm tra thật

- Feature Manager: tạo/sửa/xóa danh sách, gán hoặc bỏ gán theo tên gói, version/revision và idempotency. Sáu nhóm native: file manager, databases, database backups, domains, mail, SFTP. Chính sách được áp dụng lại mỗi request cho cả phiên cũ. Runtime luôn mở. Frontend cũng ẩn công cụ bị tắt và không chặn đăng nhập khi file manager bị tắt.
- Quota Modification: giá trị hữu hạn, **0 = Unlimited**, **null = quay lại quota gói**. Worker truyền cờ explicit nên payload legacy không bị hiểu nhầm. Kernel giữ trần inode. Fixture user ghi được 12 MiB khi gói 8 MiB và quota Unlimited; usage xác nhận hạn mức thực tế bằng 0. Public UI kiểm tra 9 MiB → Unlimited → dùng lại gói, mỗi bước chờ job và đọc lại kernel quota.
- Service Manager: trạng thái native, start/stop/restart/reload theo khả năng từng dịch vụ; quyền `server.read`/`server.manage`, confirmation, durable operation, audit và root journal. Retry cùng operation ID, lease fencing, giới hạn timeout, kết quả chưa xác định không được báo thành công. NGINX/PostgreSQL chỉ start/reload vì là dependency của controller; chưa có bộ điều phối độc lập để restart chúng.
- Kiểm kê alias/domain: dữ liệu thật từ tài khoản và domain đã lưu, có lọc/phân trang. Over-quota dùng mẫu quota do monitor lưu, kèm tuổi mẫu và số tài khoản thiếu/lỗi dữ liệu. Không giả lập số 0 khi chưa đo được. Chưa hỗ trợ website subdomain độc lập và bộ đếm bandwidth.
- Diagnostics: CPU phần trăm lấy mẫu khoảng 250 ms; cây PID/PPID, CPU model, kernel/OS release; tốc độ I/O theo khoảng đo thay vì gắn nhãn tốc độ cho bộ đếm tích lũy. Không lộ argv/environment.

## Kiểm chứng

- Frontend: 340 PASS, 1 bài browser opt-in bỏ qua trong lượt mặc định; typecheck/build thành công. Sau đó kiểm tra bằng Edge thật trên public panel, không thay API bằng mock.
- Control: 279 bài Linux/PostgreSQL PASS; 1 bài native database opt-in cũ không chạy. Lượt bổ sung service control bằng binary mới cũng PASS.
- Node chạy root: 206 PASS; 2 bài dành nền tảng khác và 1 bài systemd opt-in không chạy trong lượt mặc định. Systemd opt-in được chạy riêng và PASS trên service fixture riêng, đã cleanup.
- Native acceptance: Unlimited, quyền phiên cũ, đăng nhập khi tắt file manager, runtime vẫn mở, bỏ binding, coverage inventory, NGINX reload qua hàng đợi, replay cùng operation và journal durable đều PASS. Account fixture đã xóa; package fixture giữ lịch sử và chuyển inactive.
- Public browser: Feature Manager CRUD/binding/reset/delete với exact-name guard; Service Manager chờ kết quả native và fresh readback; quota hữu hạn/Unlimited/reset; desktop/mobile. Ảnh mobile chỉ hợp lệ sau khi drawer hoàn tất transition đóng.
- AGY đã review nội dung source được cung cấp, không tự đọc repo hoặc chạy test. Parent đã xử lý các điểm có căn cứ về bounded output, journal publish, cancellation, lease fencing/retry. Scope vẫn được middleware và handler kiểm tra. Native journal không tự xóa lịch sử vì replay cũ không được phép chạy lại hành động.

## Triển khai và phục hồi

Schema **5**, migration 1–4 giữ nguyên. Đã diễn tập 4 → 5 trên database mới tách biệt: dữ liệu account và checksum 1–4 giữ nguyên; binary cũ từ chối schema 5; migrate lặp không thay ledger.

- Panel SHA256: `f12d03157a1729642004f097cfaf386bfe0a52fa98b1f86fe5262881a13856a3`.
- Agent SHA256: `5128885978978414d44629b448f92c74df2cb727656ad4ce318e9bccdcdd283c`.
- Backup root-only: `/opt/hosting-native/backups/admin-batch-04-20261209T071828Z`, chứa binary/index và dump trước schema 5. Dump không được đưa vào workspace.
- Hai cổng HTTPS 2087/2083 và hai systemd service đã kiểm health thành công.
- Khi có quota Unlimited hoặc chính sách mới, phục hồi bằng roll-forward. Không xóa feature policy, quota hoặc lịch sử để ép downgrade.

## Những phần vẫn mở

Feature Manager chưa có toàn bộ cPanel feature flags và semantics default/disabled/provider. Service Manager chưa có enable-at-boot/monitor/TailWatch và restart dependency qua bộ điều phối độc lập. Chưa có bandwidth, website subdomain độc lập, argv/trace/root-process control đầy đủ. DNS/BIND9, bulk account changes và login refinement đang triển khai ở lượt kế tiếp, không được tính là đã deploy trong hồ sơ này.
