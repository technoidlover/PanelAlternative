# Giao diện theo bố cục Jupiter

Yêu cầu người dùng03/12/2026: hoàn tất gói/SMTP đang làm, chuyển giao diện theo Jupiter của cPanel, rồi tiếp tục backlog. Đây là triển khai giao diện cho Hosting Native; không đổi tên sản phẩm thành cPanel hoặc tuyên bố tương thích đầy đủ với cPanel.

Tham chiếu: [cPanel Interface](https://docs.cpanel.net/cpanel/the-cpanel-interface/the-cpanel-interface/) và [ảnh Jupiter chính thức](https://docs.cpanel.net/img/jupiter-tools-page-132.png). Dùng sidebar xanh navy, topbar trắng có tìm kiếm, công cụ chia nhóm trên nền sáng và cột thông tin bên phải. Logo/icon là tài sản mã nguồn riêng, không chép logo/icon cPanel.

## Công việc và dữ liệu

- User2083 mở trang Công cụ hosting, chọn tệp/SFTP/database/domain/runtime/dung lượng/giới hạn/an ninh; từng công cụ mở khu vực làm việc riêng.
- Admin2087 mở Công cụ quản trị, chuyển tới tài khoản, gói hoặc phiên; tìm hosting bằng username/hostname/email trong danh sách đã tải.
- Search chỉ nhận công cụ từ danh sách đã lọc quyền, hỗ trợ dấu tiếng Việt và phím `/`; không thay thế quyền API phía server.
- Thông tin chung lấy hostname/contact/plan_version từ account đang đăng nhập; hạn mức hiển thị theo snapshot đã gán.
- Chưa có CPU/RAM realtime, IP login trước, IP shared hay trạng thái TLS website từ API; không điền số đo giả vào các vị trí này.
- Dữ liệu thiếu/lỗi phân biệt với số0. Admin count chỉ từ danh sách tối đa200 accounts; chưa gọi là tổng số toàn máy chủ.
- Email/mailbox/webmail chưa có backend, chỉ ghi đang phát triển; không tạo nút thao tác giả hoặc mô tả gửi thư đã hoạt động.
- Luồng file dirty guard, API scopes, idempotency, CSRF, one-time login và logout giữ nguyên chức năng.
- Mobile drawer giữ Escape/focus trap/inert, search và tool groups dùng keyboard được; không persist API key hoặc token trong browser storage.
- Tông navy là lựa chọn theo Jupiter do người dùng yêu cầu, thay thế hướng Plex/teal framed sheet trước đó. Antislop During tiếp tục áp dụng cho độ rõ ràng, states, contrast và responsive.

## Kiểm chứng

Đã triển khai frontend trên VPS, cùng control `versioned-plans-foundation`; không đổi worker/node vì đây là thay đổi giao diện.76 frontend tests và TypeScript/Vite build PASS.

Live Edge qua tunnel: tạo hostingjupiterui01/basicv1 từ giao diện quản trị và chờ job native thành công; tìm theo username mở đúng tài khoản. Tạo link user60giây, mở tab2083, fragment được xóa sau exchange. User home dùng hostname/contact/runtime/snapshot thật.

File flow thật: uploadjupiter-proof.txt, mởUTF8, sửa nhưng chưa lưu; từ chối điều hướng giữ bản sửa, đồng ý bỏ sửa quay home; mở lại vẫn là nội dung gốc. Phím `/` khi đang gõ trong textarea không lấy focus. Sau đó lưu, tải lại nhận đúng nội dung mới, typed delete thành công. Tìm `co so du lieu` và Enter mở Database; user không có form ghi DB. Tìm `quản trị` ở user không trả công cụ admin.

Mobile390: group thu gọn/mở lại được, Menu mở dialog, Tab quay vòng trong drawer và Escape trả focus về nút Menu. Lượt đầu phát hiện focus rơi về body; đã sửa bằng opener ref trước inert, focus sau layout và lọc controls visible. Lượt live sau sửa PASS. innerWidth=scrollWidth ở390 và900; desktop1440 không tràn ngang. Đã xem ảnh thực tế `output/playwright/jupiter-{admin-desktop,user-desktop,user-mobile,user-tablet,files-desktop}.png`.

Design lint:0FAIL/6WARN; padding số dùng cho biểu diễn byte/hex, monospace dùng ID/code, shadow thuộc menu/dialog hoặc declarationnone. Inspector chính thức chạy trên DOM đã render từ user live, bỏ script và phục vụ tạm từ dist để fontURL đúng; đây là đo visual snapshot, không thay cho live API test.1440/900/390:0FAIL/1WARN. WARN màu ở900 do sidebar navy theo yêu cầu Jupiter; giữ có chủ đích. Font fallback của lượt snapshot đầu là lỗi đường dẫn audit, đã sửa và chạy lại, không phải thay font sản phẩm. Ảnh/report nằm trong `.taste-skill/inspect-jupiter-user/`; file HTML audit tạm không được đóng gói frontend.

## Nhận xét sau kiểm tra hình ảnh

ROUND1

Seen in one second: hosting panel có công cụ và thông tin dịch vụ thật.
Idea (one sentence): bố cục Jupiter cho các chức năng native hiện có, có search nhanh và workspace riêng theo công cụ.
Live thing: hosting/snapshot/quyền lấy từ API và thao tác tệp native.
Layout words by section: shell=sidebar/topbar / tools=grouped links / identity=right rail / editor=workspace.
Scores: design7 · usability6 · creativity6.5 · content8 → overall6.7.
Caps applied: lỗi focus mobile khiến usability chưa đạt.
Top three problems: header summary mặc định chưa có padding; tiêu đề admin giãn sang phải và mô tả nút dính chữ; focus drawer bị race với visibility/inert. Đã sửa CSS và lifecycle focus, rồi kiểm tra lại.

ROUND2

Seen in one second: công cụ hosting, username/domain và trạng thái, tìm kiếm nằm cố định trên đầu.
Idea (one sentence): giữ sự quen thuộc của Jupiter và chỉ đưa ra hành động có quyền/API thật.
Live thing: tạo hosting, tìm tài khoản, tự đăng nhập user và đọc/ghi/xóa tệp hoạt động trên server.
Layout words by section: shell=nav / groups=tool links / information=stacked rail / files=editor.
Scores: design7.5 · usability8 · creativity6.5 · content8 → overall7.5.
Caps applied: none sau khi sửa focus; không tự chấm mức sáng tạo cao vì người dùng yêu cầu tham khảo một bố cục đã có.
Remaining limits: nhóm công cụ còn ít do backend chưa đầy đủ; tablet chuyển cột thông tin xuống dưới và cần search để mở nhanh; admin chỉ có count của danh sách hiện tải. Các giới hạn này được giữ đúng dữ liệu thực tế.

Bổ sung04/12: nhóm Email có công cụ xác minh tên miền DNS TXT thực tế.83 frontend tests PASS sau tích hợp; chưa có mailbox/webmail/submission. Hosting fixture Jupiter đã dọn, API key browser đã revoke và các file secret tạm đã xóa. Xem docs/mail-domain-verification.md.
