# Sao lưu tài khoản theo lượt

Đã triển khai public ngày **15/12/2026**. Kiểm thử hồi quy frontend: **401 PASS, 1 skip**; sau bản sửa phân loại lỗi đọc lại, bộ focused **6 PASS** và build/typecheck PASS. Kiểm public trên hosting fixture có PostgreSQL/MariaDB: đủ **3 snapshot tệp + 2 snapshot DB ready**, không lỗi JavaScript, mobile390px PASS; hosting test đã xóa trong cleanup. [Biên bản](reference/admin-backup-run-acceptance.json). Số focused là lượt riêng, không cộng vào unique test count.

Bản UI cuối: `index-CFij_dsL.js`, CSS `index-Dmmo6Co0.css`; backend/schema giữ baseline phiên3. Backup index trước bản cuối: `/opt/hosting-native/backups/backup-run-ui-20261215T162613Z`. Lượt public 5 snapshot chạy trước bản sửa phân loại lỗi đọc lại; thay đổi cuối này được kiểm bằng focused test rồi rebuild/deploy. Không tự suy ra full backup từ kết quả MVP.

Mở **Backup → Backup User Selection**, chọn một hosting, đặt tiền tố nhãn mới và nhập đúng username. Luồng này tạo bản sao ba vùng `public_html`, `app`, `private`, sau đó sao lưu từng database MariaDB/PostgreSQL trong danh sách đã chọn lúc bắt đầu.

Đây là thao tác theo yêu cầu trên máy chủ hiện tại. Chưa có lịch, off-site, retention tự động, email/DNS/settings, tài khoản hệ điều hành hoặc một gói full-account có thể nhập lại. Snapshot từng thành phần được tạo tuần tự, không đồng thời. Nên tạm dừng ghi dữ liệu ứng dụng nếu cần sự nhất quán giữa tệp và database.

## Kiểm tra và phục hồi

- Chỉ coi từng bước thành công sau khi đọc lại snapshot ở trạng thái ready; database còn cần job kết thúc thành công đúng tài khoản.
- Biên bản JSON chỉ là metadata kiểm tra: danh tính tài khoản, nhãn, thời gian, snapshot, SHA256 và kết quả. Không chứa archive, SQL dump hoặc mật khẩu; không dùng làm file import.
- Tệp: mở Backup Restoration/File and Directory Restoration, chọn bản sao theo nhãn và phục hồi vào thư mục private mới. Không ghi đè dữ liệu live.
- Database: mở Manage Databases → Sao lưu cơ sở dữ liệu, chọn snapshot rồi phục hồi vào DB mới. Kiểm tra dữ liệu và tạo DB user phù hợp trước khi đổi ứng dụng sang DB mới.
- Khi dừng hoặc lỗi, giữ các snapshot đã tạo. Kiểm tra danh sách backup/job trước khi chạy lượt mới với tiền tố mới; không tự gửi lại thao tác chưa rõ kết quả.

Giới hạn ZIP hiện có: 8 MiB/archive, 32 MiB dữ liệu thô, 1.000 entries và tối đa 10 snapshot còn tồn tại cho mỗi hosting. Database cũng có giới hạn snapshot và lịch sử riêng. Lượt sao lưu không nâng giới hạn này hoặc tự xóa bản cũ.

Quyền cần thiết: phiên admin toàn cục, `hosting.read`, `backups.manage`, `hosting.database_backups` và CSRF hợp lệ. Các endpoint native vẫn kiểm tra quyền và trạng thái độc lập; kiểm tra phía UI không phải khóa giao dịch cho toàn lượt.
