# Tái sử dụng mã nguồn mở — 07/12/2026

Ưu tiên thư viện hoặc dịch vụ chuyên biệt có thể gắn vào Go API, Linux UID/quota và vòng đời hosting hiện có. Không cài chồng một control panel khác trên VPS đang chạy vì có thể tranh chấp user, vhost, cổng và cấu hình dịch vụ.

## Đã tích hợp trong mốc hiện tại

**[CodeMirror 6](https://codemirror.net/)** thay ô soạn thảo tệp bằng editor có số dòng, syntax highlighting, search/replace, undo/redo và line wrapping. Giấy phép MIT được xác minh từ [LICENSE chính thức](https://github.com/codemirror/dev/blob/main/LICENSE), cùng LICENSE của từng package npm; GitHub metadata trả NOASSERTION nên không dùng metadata đó để kết luận giấy phép.

- Package `codemirror` 6.0.2 và các package `@codemirror/*`, `@lezer/*` được pin trong package.json/package-lock.json. Không dùng React wrapper bổ sung.
- 30 thông báo giấy phép của thư viện và dependency liên quan được giữ ở `web/public/assets/code-editor-LICENSE-21475ef96f05.txt`, đi cùng build và phục vụ từ `/assets/code-editor-LICENSE-21475ef96f05.txt`.
- Tải editor/language trong chunk riêng khi mở tệp; không gọi CDN. Có textarea dự phòng khi tải lỗi. CSP dùng nonce stylesheet riêng mỗi document, không thêm unsafe-inline/unsafe-eval.
- Backend lưu UTF-8, SHA conflict, tenant ownership và CSRF vẫn dùng implementation hiện có. Editor không chạy PHP/JavaScript hoặc nội dung tệp.

Xem [kiểm chứng tích hợp](file-code-editor-verification.md). Không suy ra đã hoàn thành toàn bộ Edit Text/HTML Editor/encoding của cPanel.

**[miekg/dns](https://github.com/miekg/dns)** v1.1.74, BSD-3-Clause, đã tích hợp Domain Lookup thật. Có DNS wire/parser, UDP/TCP fallback; panel tự quản quyền, thời gian, concurrency, output và UI. LICENSE đúng phiên bản ở [bản lưu](licenses/miekg-dns-v1.1.74.txt), phân phối trong assets. Xem [kiểm chứng](dns-lookup-verification.md). Đây là DNS client chẩn đoán, chưa phải authoritative DNS daemon/Zone Editor.

## Ứng viên cho các mốc tiếp theo — chưa tích hợp

Khảo sát repository chính thức và metadata giấy phép qua GitHub API ngày 07/12/2026. Khi triển khai phải pin phiên bản, đọc LICENSE/NOTICE đầy đủ của bản đó và các dependency.

| Nhu cầu | Dự án / giấy phép khảo sát | Cách tận dụng và phần panel vẫn phải làm |
|---|---|---|
| Website AutoSSL | [go-acme/lego](https://github.com/go-acme/lego), MIT | Go ACME client/challenge providers; panel quản lý domain ownership, credentials, issuance jobs, renewal và reload dịch vụ an toàn. |
| DNS Zone Editor | miekg/dns đã dùng cho lookup; daemon authoritative chưa chọn | Tái sử dụng parse/validate RR. Còn tenant zone ownership, serial, publish/reload/rollback và UI mutation; không tick Zone Editor từ lookup. |
| Cron Jobs | [robfig/cron](https://github.com/robfig/cron), MIT | Parse lịch và scheduler; panel vẫn phải chạy job theo UID, áp quota/suspend, chống chạy trùng và lưu logs. Không chạy lệnh tenant bằng root. |
| Backup ngoài node | [restic](https://github.com/restic/restic), BSD-2-Clause | Repository backup mã hóa, snapshots và retention; panel cần credential isolation, khóa jobs, kiểm restore ownership và tính nhất quán DB/mail. |
| Webmail | [Roundcube](https://github.com/roundcube/roundcubemail), GPL-3.0 theo metadata | Tận dụng IMAP/SMTP web client; cần đọc đầy đủ các ngoại lệ/plugin license, thiết kế SSO một lần và cấu hình mail public. Email vẫn tạm hoãn. |
| SQL web client MariaDB | [phpMyAdmin](https://github.com/phpmyadmin/phpmyadmin), GPL-2.0 theo metadata | Cài app riêng với auth/SSO hạn chế; không truyền root credential hoặc để user nhìn database tenant khác. Không đáp ứng client cho mọi engine. |

Rspamd cũng đã được tìm thấy ở [repository chính thức](https://github.com/rspamd/rspamd), nhưng metadata giấy phép trả NOASSERTION trong lần khảo sát này; chưa chốt giấy phép hoặc tích hợp. Không tick checklist chỉ vì đã tìm thấy dự án.

## Thứ tự áp dụng đề xuất

Editor và Domain Lookup đã triển khai. Tiếp theo: website/domain ownership và ACME bằng lego; DNS Zone Editor sau khi chốt authoritative daemon; Cron Jobs theo UID; backup/restore account dùng restic. Mỗi mốc phải có UI/API/native test, cleanup fixture và rollback trước khi tick đúng thao tác con.
