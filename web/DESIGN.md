# Hosting Native Web UI — cPanel/WHM

## Mốc WHM/database và capture mới 06/12/2026

- Dùng capture WHM/Jupiter đầy đủ do chủ dự án cung cấp cùng bản mẫu 138.0.36 để đối chiếu thứ tự nhóm, header, sidebar và cột thông tin. Không sao chép license/quảng cáo hoặc hiển thị capability chưa làm như đang hoạt động.
- Admin 2087 có shell WHM riêng, không dùng selector Meridian/Jupiter; user 2083 giữ hai theme. Header server và Statistics đọc API thật, thiếu dữ liệu dùng —; Favorites chỉ lưu ID công cụ. Các mục chưa triển khai được ghi rõ và disabled.
- User database dùng form và bảng theo luồng Manage My Databases: Create Database, Current Databases, Add User, Current Users, rotate/delete với xác nhận. Chưa có rename/check/repair/custom grants/phpMyAdmin hoặc quota DB theo gói.
- Bằng chứng, giới hạn và checklist nghiệm thu: `docs/whm-database-verification.md`, `docs/checklist-cpanel-whm.md`. Những ghi nhận theme/admin gộp bên dưới là lịch sử, không phải chuẩn của shell admin mới.

## Hướng hiện tại: 06/12/2026

Theo yêu cầu chủ dự án: lấy cPanel/WHM138 làm chuẩn luồng thao tác và cấu trúc giao diện, hỗ trợ Meridian và Jupiter; giữ nhận diện Hosting Native và implementation riêng. Bộ skill antislop đã được gỡ theo yêu cầu chủ dự án ngày 06/12/2026; không tự áp dụng hoặc hỏi lại chế độ của bộ skill này. Các ghi chép bản nháp bên dưới là lịch sử; cập nhật này được ưu tiên.

- Meridian: sidebar sáng, tổng quan tài khoản, dung lượng thật và gói được gán, tác vụ tiếp theo rồi danh mục công cụ. Jupiter: sidebar navy, danh mục công cụ theo nhóm, General Information/thống kê ở cột bên.
- Admin chia nhóm tài khoản/gói/máy chủ/tùy chọn, chỉ mở tính năng thực sự có. Không đếm tổng từ danh sách bị cắt. Tìm kiếm/lọc/phân trang backend25 dòng/trang.
- Văn bản tiếng Việt nhất quán theo thuật ngữ hosting; tên cPanel tiếng Anh là alias tìm kiếm. Thông tin raw API, CSRF, revision không nằm trên bề mặt chính. Chi tiết phiên và lỗi tác vụ có disclosure đóng mặc định.
- Giữ API, CSRF, role/ownership, password clearing, job progress và file-navigation guard. Thiếu số liệu hiển thị dấu gạch và thử lại. Không thêm kết quả DNS/SSL hoặc trạng thái gửi mail giả.
- Desktop1440/tablet900/mobile390 đã kiểm tra cả role/theme; xem `docs/cpanel-ux-verification.md`.

## Quota milestone

- Giữ bản nháp vận hành ENERGY 1 / RHYTHM 1 / MOTION 1 làm thông tin thiết kế lịch sử; không áp dụng quy trình skill đã gỡ.
- Dung lượng dùng chung `UsageSection` trên chi tiết admin và portal user, quyền `hosting.read`, số liệu từ GET usage. Dùng các hàng định nghĩa hiện có để đối chiếu byte/inode, hạn mức cứng đã áp dụng và gói mục tiêu; không thêm gauge hoặc số mặc định.
- Chỉ xác nhận kernel enforcement sau phản hồi usage hợp lệ cho `account_volume`; 503 xóa số liệu cũ và cho thử lại. Badge gói dùng capability do backend kiểm tra.
- Giữ font, màu, khoảng cách và nút hiện có để không đổi thứ bậc tác vụ. Cho nhãn usage xuống dòng trên mobile để giữ đủ tên hạn mức và không tràn ngang.
- File manager có public_html, app, private, tmp; phân biệt ngân sách ghi API 32 MiB với quota kernel. Đọc/xóa phục hồi vẫn hoạt động khi có `disk_over_limit`, khóa quản trị hoặc thanh toán, tùy quyền và lifecycle hiện có.
- Kiểm chứng cục bộ và các đường dẫn thay đổi: `output/playwright/quota-review.md`. Kiểm chứng này dùng fixture; Linux kernel enforcement thuộc integration run.

## Cập nhật sau kiểm thử backend thật

- Wordmark chỉ dùng chữ, bỏ biểu tượng tự tạo.
- Lifecycle ready còn restriction hiển thị Đang khóa; bộ lọc/count loại trừ nhau, không tính record deleted vào Đang khóa.
- Bộ lọc là native pressed buttons; menu mobile có focus trap, inert và Escape. Metadata mobile tối thiểu 13px.
- Giờ hiển thị Asia/Ho_Chi_Minh, ngữ cảnh UTC+7; scope chi tiết nằm ở view Phiên làm việc, không lặp dài trong sidebar.
- Bốn unit tests PASS; kiểm chứng live backend, storage/cookie, desktop/mobile và review antislop ở docs/browser-verification.md và docs/ui-review.md.
- Bản license font OFL được phân phối trong public/assets/licenses. UI vẫn là bản nháp, không tự coi là nhận diện thương hiệu đã phê duyệt.

Trạng thái: **Bản nháp phát triển chưa có bộ nhận diện thương hiệu được phê duyệt** (`ENERGY 1 / RHYTHM 1 / MOTION 1`).

## 1. Hướng thiết kế và bố cục

- **Mẫu giao diện**: `framed-sheet` (từ `.taste-skill/direction.json`), nền sáng phục vụ tác vụ vận hành hạ tầng Linux.
- **Khung L-frame và tờ làm việc trắng**:
  - Sidebar trái (`228px`) và thanh trên cùng (`48px`) dùng chung nền xám xanh rất nhạt (`#f9fbfc`), không có đường kẻ ngăn cách giữa sidebar và thanh trên.
  - Nội dung chính nằm trên tờ trắng (`#ffffff`) thụt lề `8px` ở cạnh phải và đáy trên màn hình desktop, bo góc `16px`, viền `1px solid #e8eaec`, không đổ bóng.
  - Trên màn hình nhỏ (`<= 860px`), sidebar gập thành ngăn kéo truy cập qua nút `Menu` (`44px`), hỗ trợ `Escape` để đóng. Dưới `640px`, bảng dữ liệu chuyển thành danh sách thẻ 2 dòng để không phát sinh cuộn ngang toàn trang.
- **Hệ màu và tương phản**:
  - Văn bản chính `#131416`, văn bản phụ `#5d5f60`, viền điều khiển `#8e9298` (đạt chuẩn WCAG AA >= 4.5:1 cho chữ và >= 3:1 cho biên điều khiển).
  - Một màu nhấn xanh ngọc lạnh `#1b6c80` dùng cho đường gạch chân tab đang chọn (`2px`), viền focus bàn phím, nút tác vụ chính và huy hiệu tác vụ đang chạy.
  - Màu đỏ `#c4242a` chỉ dùng cho lỗi và thao tác xóa tài khoản.
- **Kiểu chữ**:
  - `IBM Plex Sans` (`400`, `500`, `600`) đóng gói cục bộ qua `@fontsource/ibm-plex-sans` (bao gồm bộ ký tự tiếng Việt) để hoạt động hoàn toàn nội bộ qua SSH tunnel mà không gọi CDN ngoài.
  - `IBM Plex Mono` (`400`, `500`) chỉ dùng cho ID, username, tên miền, mã lỗi và token tạm thời. Số liệu bảng dùng `tabular-nums` căn phải.
- **Nguyên tắc chống thừa thãi**:
  - Một thẻ `<h1>` duy nhất trên mỗi màn hình.
  - Không có số liệu thống kê giả, biểu đồ trang trí, avatar mẫu, thanh điều hướng chết hay màn hình giả lập cho database/email/store chưa triển khai.

## 2. Danh mục dữ liệu, màn hình và vòng đời job

### Màn hình Admin (`:2087`)
1. **Đăng nhập (`LoginView`)**:
   - Đọc vai trò listener từ `GET /healthz`.
   - Hỗ trợ `POST /api/v1/browser/login` (`{ api_key }`), xóa `apiKey` khỏi state ngay khi gửi, không lưu vào `localStorage`/`sessionStorage`.
   - Hỗ trợ `POST /api/v1/browser/exchange` (`{ token }`) cho liên kết một lần. Nếu tải trang có `#login_token=...`, token được đọc vào bộ nhớ và xóa ngay khỏi URL bằng `window.history.replaceState` trước khi gọi bất kỳ API nào.
2. **Danh sách tài khoản (`AccountsPage`)**:
   - Nạp từ `GET /api/v1/hosting-accounts`, lọc theo tab trạng thái và tìm kiếm theo `username`, `hostname`, `email`, `id`.
   - Biểu mẫu tạo tài khoản (`hosting.create`) kiểm tra `username` (`^[a-z][a-z0-9]{2,23}$`), email và tên miền DNS nhiều nhãn trước khi gửi `POST /api/v1/hosting-accounts`.
3. **Chi tiết tài khoản (`AccountDetailPage`)**:
   - Đọc `GET /api/v1/hosting-accounts/{id}` và `GET /api/v1/jobs?account_id=...`.
   - Đổi gói (`hosting.change_plan`), khóa/mở khóa độc lập `billing_suspended` (`hosting.suspend`) và `admin_suspended` (`hosting.suspend` + `hosting.admin_suspend`), đồng bộ lại khi lỗi (`hosting.create`), tạo liên kết đăng nhập user 60 giây (`hosting.autologin`, giữ tạm trong bộ nhớ và tự xóa khi hết hạn hoặc chuyển màn hình), và xóa tài khoản (`hosting.delete`) qua hộp thoại yêu cầu nhập lại đúng `username`.
4. **Danh sách gói (`PlansPage`)**:
   - Nạp từ `GET /api/v1/plans`, hiển thị giới hạn `cpu_percent`, `memory_bytes`, `tasks_max`, `version` và trạng thái thực thi thực tế từ trường `enforcement` của backend.
5. **Phiên làm việc (`SessionPage`)**:
   - Hiển thị vai trò, danh sách `scopes`, trạng thái `X-CSRF-Token` trong bộ nhớ và nút đăng xuất `DELETE /api/v1/session`.

### Màn hình User (`:2083`)
- **Cổng người dùng (`UserPortalPage`)**: chỉ đọc thông tin tài khoản của chính mình (`GET /api/v1/browser/session`, làm mới qua `GET /api/v1/hosting-accounts/{id}`), giải thích rõ các lý do `restrictions[]` và giới hạn thực tế hiện tại, không có nút thao tác quản trị.

### Vòng đời job bất đồng bộ (`useJobPoller`)
- Mọi mutation trả `202 Accepted` với `{ job_id, account_id, status }` đều kèm `Idempotency-Key` (`crypto.randomUUID()`) và `X-CSRF-Token`.
- Không suy luận thành công từ `202`. Hook `useJobPoller` kiểm tra `GET /api/v1/jobs/{id}` mỗi `1.75` giây, loại trùng theo `job_id`, tạm dừng khi `document.visibilityState === 'hidden'`, hủy `AbortController` khi đăng xuất/unmount, và chỉ làm mới danh sách/chi tiết tài khoản sau khi job đạt `succeeded` hoặc `failed`.
