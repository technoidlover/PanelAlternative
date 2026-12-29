# Meridian/Jupiter và nền tảng parity — 06/12/2026

Đã triển khai lên VPS150.95.105.71, giữ public HTTPS hostingmail.minhtech.com.vn:2087/2083, tài khoản test hiện có và cấu hình firewall/mail. Không đổi SQL schema, ledger vẫn version1. Đây là kiểm chứng đợt UI/server status, không phải chứng nhận tương đương toàn bộ cPanel.

- Go toàn bộ package/test/vet trên máy phát triển đạt; Linux control integration135 nhóm PASS, gồm5 nhóm mới cho proc parsing/platform, scope/tenant isolation, probe timeout/redirect/secret redaction và counts thật. Log VPS `/opt/hosting-native/parity-control-test.log`.
- Frontend130 tests PASS, TypeScript/Vite build đạt. Bundle cuối index-BNK2h-2X.js / index-TuzU4WyB.css. Tests legacy đã cập nhật theo workspace mới và bỏ kỳ vọng thông tin rail không liên quan xuất hiện trong runtime page.
- Playwright Chrome chạy UI thật với API fixtures cục bộ: cả hai theme/admin-user ở1440/900/390px không overflow; mobile Escape trả focus về Menu, Ctrl+K focus search, theme giữ sau reload. Account shortcut mở đúng tool, chọn tool khác khi editor dirty có thể cancel, đổi theme giữ bản sửa, Back chỉ hỏi một lần. Các fixture503 ở chức năng ngoài phạm vi được cố ý mô phỏng.
- Browser fixture/actions lưu tại web/tests/browser/parity-fixture.cjs và parity-actions.cjs, chạy lần lượt qua playwright-cli run-code --filename với Vite127.0.0.1:5245. Screenshots `output/playwright/parity-{admin,user}-{meridian,jupiter}-{1440,900,390}.png` cùng server-status; dữ liệu ảnh là fixture, không phải số liệu production.
- Kiểm tra HTTPS từ máy ngoài VPS: admin-test lấy server status với Linux/CPU/RAM thật, DB/agent available; không auth401, user trên2083 không có route404 và cookie user ở2087 bị401. Hai port phục vụ đúng bundle mới và có cả hai theme.
- Hồi quy public login: admin API key và user password đạt, cookie role riêng, cross-port Origin/CSRF bị chặn, login link dùng đúng public origin và exchange thành công. Các phiên/link kiểm chứng đã logout/consume. Key/password usertest không đổi.
- Agent cũ và public TLS SNI/renewal drop-in giữ nguyên. Deploy script deploy/deploy-cpanel-parity-dev.sh lưu binary/index cũ để rollback, giữ old hashed assets. Log `/opt/hosting-native/cpanel-parity-deploy.log`.

Đã đối chiếu UI trực tiếp trên sample11.138.0.36 và xuất inventory111 feature flags/29 WHM categories/693 API identifiers. API metadata và flags không chứng minh mọi tính năng sample đã chạy thành công, và không được đếm thành tính năng native đã triển khai. Snapshot/theme account sample đã trở lại Meridian; không enable tính năng từ WHM Feature Showcase.

AGY review thiết kế/chênh lệch chức năng và regression cases;3 subagent thực hiện theme, account workspace, API/UI server-status. Phiên chính tích hợp shortcut/navigation, kiểm tra browser, sửa double-confirmation và triển khai. Chưa có native end-to-end cho những mục pending trong [parity plan](cpanel-parity-plan.md).
