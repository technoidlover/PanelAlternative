# Admin tăng tốc — phiên2/3

Triển khai và kiểm chứng ngày **13/12/2026**. Đợt này đưa backup/restore tệp và tạo CSR vào thao tác native. Chưa hoàn tất backup toàn hosting, SSL website hoặc toàn bộ admin.

## Đã dùng được

- [x] Chọn hosting, tạo ZIP backup theo vùng `public_html`, `app` hoặc `private`; nhãn và xác nhận đúng username.
- [x] Archive nằm ở `/var/lib/hosting-native-file-backups`, root-only0700/0600; không viết ZIP vào website public. Có metadata, SHA256 và thời điểm tạo.
- [x] Khôi phục vào `private/recovered_<operation-id>`, chứa thư mục vùng nguồn và dữ liệu snapshot. Không ghi đè website hiện tại; đọc được kết quả qua file manager/API của tenant.
- [x] Xóa backup, đối chiếu native absence; xóa hosting dọn archive liên quan và nội dung đã restore trong account. Giữ tombstone/receipt phục vụ audit/replay.
- [x] Idempotency từ control SQL cache và root journal: cùng request/key không tạo archive, thư mục restore hoặc CSR khác. Không tự chạy lại native operation có journal chưa xác định kết quả.
- [x] Tạo private key ECDSA-P256 root-only và public CSR cho hostname; CSR có SAN, signature và DER fingerprint được kiểm. Khóa riêng không đi qua browser, API response hoặc SQL receipt.
- [x] Nối ba menu: Backup Restoration, File and Directory Restoration, Generate an SSL Certificate and Signing Request. Public desktop/mobile được thử trên fixture riêng.

## Tận dụng nguồn mở hiện có

Tái sử dụng Go `archive/zip`, UID-dropped file helper, anchored `os.Root`, archive safety checks và quota enforcement đã có; Go `crypto/ecdsa`/`crypto/x509` tạo CSR. OpenSSL dùng để xác minh độc lập trong acceptance. Không cài thêm daemon, framework, container hoặc hệ backup ngoài để đạt lát cắt này nhanh hơn.

Nguồn tệp được đọc theo UID tenant thay vì root; reject symlink/hardlink/special file và thay đổi metadata trong lúc đóng ZIP theo cơ chế helper. Có CRC/size/ZIP validation trước restore, destination mới và atomic publish. Root lưu archive và journal với ownership/symlink/hardlink guard.

## Kiểm chứng

- **303 control tests Linux/PostgreSQL PASS**, một native DB opt-in cũ skip. Sau khi siết receipt identity và Cache-Control cuối, chạy lại **5 focused control tests PASS** trên PostgreSQL; binary final được build từ nguồn sau các thay đổi này.
- **242 node tests Linux/root PASS**, ba default skip (hai nền tảng khác, một systemd opt-in). Bao gồm ZIP export/unsafe members/bounds, backup replay/corrupt archive/isolated restore và CSR storage/replay/partial-artifact checks.
- **378 frontend tests PASS**, một browser opt-in skip. Sau bổ sung accessible label cho public CSR, chạy lại **10 focused frontend tests PASS**; typecheck/build và Go vet PASS.
- **17 native acceptance checks PASS**: root archive ownership/SHA256; recovery lấy đúng bytes snapshot; live file giữ bytes mới; create/restore replay; confirmation guard; archive delete; hosting delete purges archive; CSR public-only, DER hash, OpenSSL signature, private key mode và replay. Native hosting và unpublished CSR fixture đã dọn.
- **4 public workflow checks PASS**,0pageerrors: tạo/restore/delete qua UI với readback, private recovery bytes đúng và source không bị ghi đè; exact confirmation; CSR-only PEM và desktop/mobile không tràn document. Một lần thử ban đầu phát hiện label của textarea bao gồm PEM trong accessible name; đã thêm `aria-label`, chạy lại toàn luồng public PASS. Hosting fixture của cả hai lượt được xóa; CSR fixture được dọn bằng helper kiểm exact ID+hostname.

Receipt: [admin-session-2-acceptance-record.json](reference/admin-session-2-acceptance-record.json). Không chép auth/cookie/CSRF/raw private logs vào receipt. Các fixture chỉ dùng tên riêng `s2bk...`, `s2ui...`; không gửi mail hoặc đổi DNS/domain người dùng.

## Giới hạn cố định của MVP

- Tệp nén tối đa **8MiB**, tổng giải nén **32MiB**, **1000 mục**,10backup hiện có và40record lịch sử/hosting; tối đa200native operation records/hosting. Backup lớn hoặc app có symlink/node_modules rộng có thể bị từ chối rõ ràng.
- Không phải full-account backup: không dump database, mail, DNS, user/password hoặc account settings. Database backup/restore đang có luồng riêng. Snapshot tệp live không phải transaction-consistent snapshot của database/application.
- Chưa lịch tự động, off-site storage, encryption repository, download, import archive ngoài, browse/chọn từng file từ snapshot hoặc overwrite restore. Restore cần dung lượng/inode/quota còn đủ.
- Đây là synchronous bounded workflow, không tạo job giả. UI giữ frozen request nếu timeout/chưa xác nhận; root journal không complete sẽ từ chối replay để tránh áp dụng trùng. Có thể đọc lại catalogue; bản create `uncertain` có thể xóa bằng yêu cầu xác nhận mới. Chưa tự reconcile mọi partial native restore; operator cần xem journal khi có lỗi này. Temporary import trong private có thể cần dọn nếu deadline đã hết.
- CSR dùng một hostname, ECDSA-P256. Chưa sinh self-signed certificate, RSA/subject editor, CA issuance, SSL website install, renew/revoke hoặc private key export. CSR requests là tài nguyên SSL admin toàn cục, không thuộc một hosting cụ thể; không suy thành toàn bộ SSL Manager.

## API và quyền

- Admin global `hosting.read`: GET `/api/v1/hosting-accounts/{id}/file-backups`.
- Thêm `backups.manage`: POST tạo, POST `{backup_id}/restore`, DELETE `{backup_id}`; tất cả yêu cầu exact username confirmation, account ready/idle; browser theo same-origin+CSRF middleware.
- Global `ssl.manage`: POST `/api/v1/admin/tls/csr`, exact hostname confirmation. CSR request ID ổn định qua control rollback/retry; root replay xác minh public CSR khớp private key đã lưu.
- Account-bound/user credentials không được vào các handler này. Hai scope mới nằm trong admin token UI và không được thêm vào tenant scope whitelist.

## Deploy

- Schema vẫn **6**, migration1–6 giữ nguyên. Root backup/CSR ledgers mới, không tạo bảng hoặc sửa SQL schema.
- Panel SHA256 `26bf966959d1058f1b73925e21e5bacdc98496d8d6f18a1a7a28cd40c953c10d`.
- Agent SHA256 `318b6944f1f664e7b980b73b9833c896f22b9b4b9e2b30d8a3cfb809e75affbe`.
- UI cuối `index-DWb2jbUg.js`, CSS `index-CiFoHYsE.css`.
- Root-only backup `/opt/hosting-native/backups/admin-session-2-20261213T160242Z`; UI backup `/opt/hosting-native/backups/admin-session-2-ui-20261213T160718Z`.
- Hai HTTPS2087/2083 và panel/agent/named được kiểm sau deploy. Không đổi mật khẩu, DNS, SSH/UFW hoặc runtime user.
- Ưu tiên roll-forward: binary cũ không có cleanup archive khi xóa hosting và không hiểu workflow mới. Không xóa root journals/tombstones để ép rollback, không chạy lại script deploy dùng old-hash guard tùy tiện.

## Checklist và carryover

Sổ MVP tăng từ40 lên **43/255 menu nối workflow cơ bản**;212chưa có mapping. Đây không phải full cPanel parity. Ba atomic rows master ghi partial: full Backup Restoration, File and Directory Restoration for WHM, Generate key/CSR/self-signed certificate. Không tick đầy đủ khi chỉ restore-to-private hoặc mới có CSR.

Tiến độ nghiêm ngặt vẫn **11/454 accepted,443 còn mở**. Phiên3 tiếp tục database/admin/API/plugin/reseller theo nền hiện có; SSL website issuance/install/renew và backup full-account/schedule/off-site vẫn là backlog phải báo rõ, không được che bằng menu hoặc trang thông tin.
