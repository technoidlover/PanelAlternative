# UI review: browser-panel-foundation

## Bổ sung file manager (03/12/2026)

24 frontend tests và build pass. Edge thật kiểm tra admin mkdir/upload/edit/save/download, user save qua auto-login, typed delete, optimistic conflict giữ unsaved draft và xác nhận rời trang. Ảnh files-desktop.png/files-mobile.png được xem trực tiếp; root scrollWidth390 tại viewport390. Text/binary và read/write scopes tách biệt, nội dung upload không được render HTML trong panel. 401 trước login và409 khi cố ý tạo xung đột là expected HTTP errors; không có JS runtime error trong flow. Giữ antislop During và operational draft; không chạy lại inspector tự động ở mốc này.

Ghi chú mốc tiếp theo: native-database-foundation đã bổ sung DB thật, xem docs/database-verification.md. Các số liệu và inspector bên dưới thuộc mốc browser ban đầu, không phải lần kiểm tra inspector mới.

## Bổ sung database

- Frontend hiện có14 tests pass; TypeScript/Vite build pass.
- Edge trên backend thật: tạo PostgreSQL và MariaDB, xem job thành công, xác nhận xóa bằng tên vật lý; nhập sai vẫn giữ nút xóa disabled. Bản ghi absent được giữ và DB còn lại vẫn hiển thị.
- User auto-login chỉ thấy DB của hosting và không có nút tạo/xóa; fragment token được xóa sau exchange.
- Screenshot card DB desktop/mobile đã xem; viewport390 có scrollWidth390. Ảnh chụp giữa CSS transition lúc đổi viewport được chụp lại sau khi layout ổn định.
- Nút xóa có accessible name kèm engine để phân biệt cùng tên vật lý trên hai engine. Trạng thái mục tiêu, shared-service limits và Unix socket auth được nêu rõ.
- Antislop During theo lựa chọn trong phiên, giữ bản nháp vận hành và style hiện có. Không chạy lại inspector cho mốc DB; không suy diễn inspector cũ thành kết quả kiểm tra mới.

02/12/2026. antislop during do người dùng chọn trong phiên này. Bản nháp phát triển chưa có nhận diện thương hiệu phê duyệt: ENERGY 1 / RHYTHM 1 / MOTION 1.

## Bằng chứng

- React/TypeScript build thành công; unit tests 4/4 PASS, gồm StrictMode exchange một lần và nhãn/lọc trạng thái hosting bị khóa.
- Trình duyệt Edge thực tế qua HTTPS SSH tunnel tới Go/server Linux, không dùng mock cho các luồng chính được bàn giao.
- Đã thao tác đăng nhập, tạo hosting, đổi gói, khóa admin/billing độc lập, mở từng lý do, auto-login user, search/empty state, plans, xác nhận xóa và đăng xuất.
- API cookie GET/mutation chạy với PostgreSQL và agent Linux thật. Key thử nghiệm giới hạn loopback và có hạn, tách bootstrap key.
- Kiểm tra viewport 1440/768/390 bằng inspector trên DOM chụp từ dữ liệu live và CSS build; screenshot live desktop/mobile được xem trực tiếp.
- Inspector: 0 FAIL; cảnh báo font-fallback trên bản DOM đóng băng không phản ánh trang live. Live browser xác nhận document.fonts có IBM Plex Sans/Mono loaded, body dùng IBM Plex Sans. Không dùng warning này làm bằng chứng font đã tải; đã kiểm tra riêng trên trang live.
- Browser 390px: không overflow toàn trang. Menu đưa focus vào Đóng menu, main inert khi mở, Escape đóng và trả focus về Menu.
- Desktop sau reload có phiên hợp lệ: không có console error/warning ngoài các HTTP 401 được cố ý gây ra để kiểm tra chưa đăng nhập/thu hồi phiên. Không có JS runtime error hoặc lỗi CSP trong các flow đã kiểm tra.
- Không phát hiện credential trong localStorage/sessionStorage hoặc document.cookie. Cookie HttpOnly được kiểm chứng ở integration tests.

## Hard gate

- R-02 PASS: không có em dash trong chuỗi UI nguồn được kiểm tra bằng rg.
- R-03 PASS: inspector ba viewport không có overflow FAIL; browser 390px scrollWidth không vượt innerWidth.
- R-17 PASS: counts tính từ accounts API; không có số liệu marketing hay uptime giả.
- R-18 PASS: không có testimonial hoặc người dùng giả.
- R-23 PASS: text wordmark Hosting Native, bỏ biểu tượng logo tự tạo; không thêm ảnh/avatar. Font IBM có license kèm public assets.
- R-24 PASS: navigation chỉ gồm tài khoản, gói và phiên làm việc; đều mở view có nội dung.
- R-25 PASS: inspector không có contrast FAIL; primary/muted/pills dùng các cặp màu được đo trong sheet. Nội dung small trên phone tối thiểu 13px cho metadata.
- R-26 PASS: nút có native handler hoặc link thật; không dựng database/mail/store chưa có backend.
- R-27 PASS: có loading, empty search, API error/retry; logout lỗi giữ phiên và cho thử lại.
- R-28 PASS: không có FAQ trang trí.
- R-32 PASS: keyboard focus rõ, native fields/buttons; delete dialog giữ focus/Escape; menu mobile được kiểm tra focus/inert.
- R-33 PASS: thay đổi nằm trong TSX/CSS nguồn và được build bằng Vite.
- R-34 PASS: chỉ có theme light trong phạm vi được chọn, không có toggle hỏng.
- R-35 PASS: build chạy được; các luồng vận hành chính được click trên backend thật, lỗi logout/limited scope và StrictMode có kiểm thử bổ sung.
- R-36 PASS: không công bố performance/security certification chưa đo; UI nêu đúng giới hạn quota/static hiện tại.
- R-37 PASS: nhãn Bản nháp phát triển/vận hành và direction/dials được ghi tại web/DESIGN.md; không coi đây là thiết kế production đã duyệt.
- R-38 PASS: records chụp từ account thử nghiệm thật trên server; không hardcode số liệu thành tích.
- R-39 PASS: lang vi, title/landmarks, labels và focus; bộ lọc là native pressed buttons, không giả tabpanel; reduced-motion có CSS riêng.
- R-40 PASS: không có media hero/ảnh thiếu kích thước; font đóng gói local, script module; không công bố benchmark chưa đo.

## Purpose gate

- R-01 PASS: không gradient/glow.
- R-04 PASS: text navigation, không icon AI hoặc icon KPI trong hộp màu.
- R-06 PASS: IBM Plex Sans cho tiếng Việt vận hành; Mono dùng username/hostname/ID, không dùng làm display headline marketing.
- R-07 PASS: không background grid/dot/blueprint.
- R-08 PASS: không rải mũi tên trang trí trên CTA.
- R-09 PASS: badge chỉ diễn đạt trạng thái hosting/job, không có AI Powered/New giả.
- R-10 PASS: không glass/backdrop blur.
- R-12 PASS: shadow chỉ trên delete dialog nổi.
- R-13 PASS: không glow.
- R-14 PASS: bảng cho hosting, key-value cho chi tiết, settings cho gói; không grid feature card đồng dạng.
- R-19 PASS: chỉ chuyển động drawer 160ms, có prefers-reduced-motion; không hoạt ảnh template lặp.
- R-22 PASS: không minh họa stock không liên quan.

## Liveliness và craftsmanship

- Dials PASS: ENERGY 1 / RHYTHM 1 / MOTION 1 phù hợp công cụ làm việc lâu, ít motion.
- Focal point PASS: list hosting/chi tiết tài khoản là khối chính, thao tác tạo hoặc đổi gói đặt cạnh dữ liệu.
- Whitespace PASS: sheet có gutters thống nhất; table chuyển thành list trên phone, không cố giữ sidebar desktop.
- Accent PASS: một teal cho lựa chọn/focus; đỏ và warning chỉ có nghĩa trạng thái/destructive.
- Identity PASS: username Linux, gói, restriction độc lập và job lifecycle là nội dung riêng của hosting panel.
- Design read PASS: devtools/admin, framed-sheet, dữ liệu thật và wordmark tạm; ghi trước implementation trong browser-contract và web/DESIGN.md.
- C-1 PASS: lý do chọn typography, density, màu và layout được ghi trong DESIGN.md.
- C-2 PASS: không có điều khiển trang trí giả.
- C-3 PASS: không có hero, pricing marketing hoặc testimonial lấp chỗ.
- C-4 PASS: loading/error, desktop/mobile và keyboard được kiểm tra; còn các edge case production trong backlog.
- C-5 PASS: không claim khách hàng/performance giả.
- R-05/R-11/R-15/R-16 PASS: bố cục công cụ làm việc, radius theo sheet, nút mô tả hành động, không copy marketing sáo rỗng.
- R-20/R-21/R-29/R-30/R-31 PASS: dữ liệu/tác vụ hosting cụ thể, light theme phục vụ vận hành; một accent và semantic colors; không clone pixel cPanel/aaPanel; quyết định có lý do.

Review này không thay thế kiểm thử bảo mật production, MFA, quota đầy đủ hoặc đánh giá thiết kế thương hiệu trước phát hành.

## Quota filesystem — 03/12/2026

Tiếp tục antislop During theo lựa chọn trong phiên. UsageSection dùng bố cục dữ liệu vận hành hiện có, phân biệt measured/applied/target, báo rõ DB/mail chưa tính và xóa số liệu cũ khi tải lỗi. Frontend31 tests và build pass. Review mock tại web/output/playwright/quota-review.md kiểm tra loading/error/retry và responsive.

Kiểm tra riêng trên server thật bằng Edge: admin và user nhận số liệu kernel; upload/xóa tmp đổi16.384 byte/4 inode →20.480 byte/5 inode →16.384 byte/4 inode. Mobile390px không tràn ngang, đã xem ảnh desktop/mobile tại output/playwright/quota-live-*.png. Auto-login user xóa fragment. Chi tiết scope và giới hạn tại quota-verification.md.

## Java/.NET — 03/12/2026

Giữ antislop During và thiết kế vận hành hiện có. Runtime form lấy catalog thật, default entrypoint riêng, kiểm tra path/extension, hướng dẫn upload artifact và hiển thị port nội bộ chung; user chỉ đọc. Frontend34 tests/build và browser fixture có mock pass; chi tiết web/output/playwright/managed-runtime-review.md.

Kiểm chứng riêng trên server thật: chọn dotnet10.0 ra App.dll; chọn Java21, upload JAR qua file manager và apply thành công, HTTP chạy đúng UID. User portal hiển thị Java21, không có selector và xóa token fragment. Đã xem ảnh desktop/mobile trong output/playwright/managed-live-*.png; viewport390 không tràn ngang. Copy nêu rõ artifact đã build/publish, chưa có build workflow; không trình bày .NET6+ là đã hỗ trợ toàn bộ.

## Domain aliases — 03/12/2026

Tiếp tục antislop During, giữ typography/layout vận hành hiện có. DomainsSection có API thật, desired-state badges, scope-gated forms và exact-hostname delete confirmation; user chỉ đọc. Frontend40 tests/build và local browser mock kiểm tra loading/error/retry/conflict/busy/keyboard/mobile pass. Mock không được dùng để tuyên bố Nginx/DNS/TLS hoạt động.

Edge trên server thật: thêm www.uidom01.example.test bằng form và HTTP primary/alias trả cùng file; xóa alias qua xác nhận trả404, primary không đổi, record absent hiển thị không còn nút xóa. User one-time login xem domain/alias, không có textbox/delete và fragment đã xóa. Đã xem ảnh desktop/admin-mobile/user-mobile output/playwright/domains-live-*.png; cả hai mobile390px không tràn ngang. UI ghi rõ same website, chưa DNS/TLS/ownership và tên vẫn giữ chỗ sau xóa.

## SFTP — 03/12/2026

Antislop During và layout vận hành được giữ. SFTPSection có applied/desired riêng, host identity thật, SSH tunnel operator, public-key-only forms và typed revoke/disable. User read-only; File manager dùng metadata version cho tệp>8MiB, không đọc content để lấy SHA. Frontend47 tests/build pass. Các subagent hết hạn mức khi làm dở; parent review, sửa và kiểm chứng live.

Edge trên server thật: tạo uisftp01, thêm key/bật SFTP/đọc fingerprint, native client truyền12MiB; UI xóa file bằng expected_version và không gọi GET content. User one-time login không textbox, fragment xóa. Typed revoke cuối cùng làm native Đã dừng. Đã xem ảnh output/playwright/sftp-live-*.png desktop/admin-mobile/user-mobile; cả hai mobile390px không tràn ngang. Copy thông báo job sau đó được rút gọn, không thay đổi hành vi. Đây vẫn là bản nháp vận hành; chưa có public SFTP/gateway.
