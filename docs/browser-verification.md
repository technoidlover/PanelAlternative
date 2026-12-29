# Kiểm chứng browser-panel-foundation

Ngày 02/12/2026. Server phát triển: 150.95.105.71; workspace: D:\HostingPlatformNative.

## Phạm vi hoàn thành

- React/TypeScript/Vite cùng origin với Go, hai listener HTTPS admin 2087/user 2083.
- Admin: danh sách/tìm/lọc hosting, tạo, chi tiết, đổi gói, khóa/mở từng lý do, job history, plans, auto-login user, xác nhận xóa, logout.
- User: auto-login, thông tin hosting của mình và lý do khóa; không có thao tác admin.
- Browser cookie/CSRF và auto-login admin API; API Bearer cũ vẫn hoạt động.
- UI là bản nháp vận hành, chưa phải thiết kế thương hiệu hoặc sản phẩm production đầy đủ.

## Backend và tích hợp

`go test ./...`, `go vet ./...`, build Linux amd64 PASS. PostgreSQL tests chạy thật bằng role hostingpanel trên database test riêng, mỗi test schema ngẫu nhiên. Đợt cuối: **52 top-level Go tests PASS, 1 test non-Linux SKIP đúng điều kiện OS**.

Trong đó có 7 nhóm integration browser mới:

1. Admin login cần HTTPS/JSON/Origin đúng port và panel.login; cookie flags đúng.
2. Mutation/logout cookie bị chặn nếu thiếu/sai CSRF, Origin hoặc dùng origin cổng user.
3. Phiên không nhận thêm scope khi key nguồn được cấp thêm quyền; quyền bị gỡ có hiệu lực.
4. Revoke/expiry/CIDR hoặc binding key không còn phù hợp làm session admin không hợp lệ.
5. User exchange một lần, đúng role và không đọc tenant khác.
6. admin.autologin là scope riêng; token và cookie giữ scope giới hạn.
7. Luồng Bearer trước đó vẫn chạy; cookie logout thu hồi đúng phiên.

Reviewer độc lập đã đọc browser.go/auth.go/static.go/server.go sau sửa scope, không tìm thêm lỗi bảo mật cụ thể trong phạm vi review. Đây không phải chứng nhận audit production.

E2E static cũ được chạy lại trên bản server có browser auth: **9/9 nhóm PASS**, bao gồm Linux user/Nginx/systemd thật, idempotency, symlink, giới hạn memory, restriction độc lập, token race, key scopes/IP, delete và recovery xóa dở. Verify script chỉ kiểm tra bản đang cài, không còn tự cài lại binary .next cũ.

## Frontend

- npm test: **4/4 PASS** (StrictMode exchange/fallback, trạng thái/lọc hosting bị khóa và timezone).
- TypeScript check + Vite production build PASS.
- Bundle JS khoảng 288.9 kB, gzip khoảng 85.6 kB trong đợt build này; đây là kích thước build, không phải benchmark tốc độ.
- npm audit --omit=dev: 0 vulnerabilities tại thời điểm kiểm tra.
- IBM Plex Sans/Mono được đóng gói local; bản license OFL có trong public/assets/licenses.
- Design lint: 0 FAIL, 4 WARN được giải thích: padStart tạo ID hex, monospace cho IDs/hostnames, shadow chỉ cho modal.

## Trình duyệt thật và thao tác

Edge qua SSH tunnel tới Go HTTPS, không mock backend trong các flow chính. Chỉ profile thử nghiệm bỏ kiểm tra chứng chỉ dev; không thay trust store của máy.

- Đăng nhập bằng key thử nghiệm loopback có thời hạn, không dùng bootstrap key trong browser.
- Tạo uiverify20261202a từ form; job succeeded và Linux account/vhost thật được tạo.
- Đổi business từ dropdown: job succeeded; systemd MemoryMax=536870912 và TasksMax=128.
- Khóa billing + admin; website HTTP 503. Gỡ billing vẫn 503; gỡ admin mới trở lại active.
- Tạo link từ nút auto-login, mở cổng user trong tab mới, URL không còn token fragment; đúng hosting và chỉ đọc.
- Search không khớp hiển thị empty state, search đúng trả đúng record; plans hiển thị dữ liệu API và enforcement metadata.
- Delete dialog: Escape đóng; nhập sai username nút xác nhận disabled; đúng username mới gửi. Sau xóa, record deleted, Linux user/home/vhost không còn và session user không còn hợp lệ.
- Logout admin đưa về màn hình login và browser/session trả 401. Revoke key nguồn cũng được kiểm tra bằng reload live: phiên admin không còn dùng được.
- Mobile 390x844: không overflow toàn trang; menu focus vào Đóng menu, phần chính inert, Escape trả focus về Menu. Desktop 1440 và tablet 768 cũng được kiểm tra layout.
- Browser storage: localStorage/sessionStorage rỗng, document.cookie không đọc được session. Fonts live có IBM Plex Sans và Mono ở trạng thái loaded.
- Sau reload với phiên hợp lệ không có lỗi JS runtime/CSP/fetch bất thường. HTTP 401 xuất hiện có chủ đích khi chưa login, logout, xóa hosting hoặc revoke key.

Antigravity tham gia xây web và sửa StrictMode, logout retry và polling resume. Các kiểm tra của Antigravity bằng mock được tách biệt với kiểm tra backend thật của parent.

## Thiết kế và bằng chứng

Skill antislop during do người dùng chọn. Framed-sheet light, text wordmark, dữ liệu thật, không có module giả. Review tại docs/ui-review.md và web/DESIGN.md.

Inspector trên DOM đóng băng từ UI live với CSS build, 1440/768/390: 0 FAIL; còn warning font-fallback ở môi trường export tĩnh. Đã xác nhận riêng font loaded trên live browser; không coi export là kiểm thử tương tác. Chữ metadata mobile được tăng lên 13px sau warning tiny-text.

Ảnh local (gitignored): output/playwright/panel-desktop.png, accounts-mobile-final.png, user-desktop.png. Ảnh có thể thể hiện record thử nghiệm trước khi dọn; không phải dữ liệu khách hàng.

## Trạng thái cuối

- hosting-panel, hosting-agent, nginx và postgresql active.
- Chỉ bind loopback 2087/2083; UFW vẫn chỉ mở OpenSSH.
- Không còn thư mục hosting thử nghiệm trong managed root; không còn schema integration tạm.
- Key thử nghiệm đã revoke và file secret trên server đã xóa. Local private test artifacts được dọn riêng.
- Log đầy đủ: /opt/hosting-native/browser-final-verification.log; bản local .local/browser-final-verification.log.
- Password/MFA, runtime động, database khách hàng, email, quota đầy đủ và marketplace vẫn trong backlog.
