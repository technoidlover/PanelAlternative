# Admin đợt06 — SRV/CAA và xóa bản ghi DNS

Triển khai và kiểm chứng ngày **13/12/2026** trên VPS `150.95.105.71`. Admin vẫn được ưu tiên trước; runtime mở cho mọi gói/user, email tiếp tục tạm hoãn. Đợt này không hoàn tất toàn bộ DNS Zone Manager hoặc WHM.

## Phần hoàn thành trong đợt

- [x] SRV: nhập priority, weight, port, target; hỗ trợ target `.` cho dịch vụ không khả dụng; từ chối số ngoài uint16, thiếu trường, IP/relative target và target CNAME trong cùng zone.
- [x] CAA: nhập flags 0–255, tag chữ/số 1–15 ký tự, giá trị nguyên bản. Có gợi ý issue/issuewild/iodef và cho phép tag mở rộng hợp lệ. Quote/backslash được kiểm bằng render → parse → wire roundtrip để không biến dữ liệu thành cú pháp zone.
- [x] Frontend/API/native thống nhất tám loại A, AAAA, CNAME, MX, NS, TXT, SRV, CAA. Các trường không thuộc loại đang chọn bị từ chối ở backend; đổi loại trong form xóa các trường cũ tương ứng.
- [x] Xóa bản ghi: hiển thị đúng tên/loại/giá trị cần gỡ, có xác nhận và hủy, focus vào hành động giữ bản ghi. Không cho lưu khi xác nhận đang mở. Bản nháp chỉ có hiệu lực khi lưu toàn zone và native readback thành công.
- [x] Chặn gỡ apex NS bắt buộc ở cả UI và API; giữ các bản ghi không được chọn. Giữ version/serial, idempotency, audit, global scopes và CSRF của workflow đã triển khai.
- [x] Cập nhật mô tả giới hạn, không còn ghi sai rằng SRV chưa được hỗ trợ. Thu gọn lịch sử đã hoàn tất để giảm chiều dài trang; tác vụ queued/running/uncertain tự mở phần nhật ký để theo dõi hoặc khôi phục.
- [x] Public form desktop/mobile và truy vấn DNS từ máy Windows ngoài VPS qua cả UDP/TCP.

## Kiểm chứng và bằng chứng

- **295 control tests PASS** trên Linux/PostgreSQL; một native database opt-in cũ skip. Test mới đi qua API → worker → readback, kiểm SRV/CAA và chặn removal của apex NS.
- **221 node tests PASS** trên Linux/root; ba bài default skip (hai bài nền tảng khác, một systemd opt-in). Systemd/service implementation không thay trong đợt này. Native record tests kiểm wire bytes, canonical version và dữ liệu sai.
- **359 frontend tests PASS**, một browser opt-in skip trong bộ Node mặc định. Sau thay đổi copy/history/focus cuối, chạy lại **12 DNS focused tests PASS**; typecheck/build PASS, Go vet PASS. Browser public chạy riêng, không lấy bài opt-in skip làm bằng chứng.
- Native acceptance **11 kiểm tra PASS**, gồm create replay, authoritative port53, SRV/CAA cùng các loại cũ, required NS guard, edit thực, stale version, record deletion giữ dữ liệu khác và cleanup. Fixture native `b06-30619415.example.test` đã được xóa.
- Browser public tạo SRV/CAA; chặn port65536 và CAA tag sai; sửa owner/TTL/priority/weight/port SRV và flags/tag/value CAA; native version/serial readback. Xóa có cancel/confirmation, draft không publish trước save, chặn gỡ NS bắt buộc. Fixture public `b06ui-89d6c596.example.test` đã được xóa.
- Từ Windows tới `150.95.105.71:53`, UDP và TCP đều trả SRV `10 20 5060 www.<fixture>.` và CAA `128 issue "ca.example"` sau create; sau edit trả SRV `5 40 5222 www.<fixture>.` tại `_xmpp-client._tcp` và CAA `0 issuewild "ca2.example"`.
- Bản public cuối được kiểm lại corrected copy, history collapsed, safe-cancel focus và desktop/mobile không tràn document. Bản nháp dùng chụp ảnh được hủy, không tạo thêm zone.

Receipt công khai: [admin-batch-06-acceptance-record.json](reference/admin-batch-06-acceptance-record.json). Chỉ xuất `pass/checks`, không chép credentials, cookie, CSRF hoặc raw private logs vào hồ sơ công khai. Native helper `deploy/verify-admin-batch-06-dev.py` chỉ thay zone fixture riêng.

## Mã nguồn mở được tận dụng

Tiếp tục dùng **BIND9** native và **github.com/miekg/dns v1.1.74** đã được triển khai, không thêm dependency. Dùng `dns.SRV`/`dns.CAA` thay vì ghép chuỗi zone do người dùng nhập; BIND `named-checkzone`/`named-checkconf` vẫn kiểm trước publish, SOA readback xác nhận sau apply. BSD3 license của miekg/dns giữ trong [LICENSE](../licenses/miekg-dns-LICENSE.txt) và trên VPS.

Đối chiếu [cPanel Zone Editor](https://docs.cpanel.net/cpanel/domains/zone-editor/) và [WHM DNS Zone Manager](https://docs.cpanel.net/whm/dns-functions/dns-zone-manager/). Các kiểu RR khác vẫn tính trong catalogue gốc; không giảm mẫu số để tạo tỷ lệ hoàn tất cao hơn.

## Deploy và phục hồi

- Schema vẫn **6**, không chỉnh migration1–6 hoặc thêm migration. Các trường mới đều optional/omitempty, nên JSON/hash của zone cũ không thêm trường rỗng; có test hồi quy.
- Panel SHA256: `88c5611bf03544a4e9a4ba063e631bdfe2a60eef9d59de53d3e3a1bb1ac5b62b`.
- Agent SHA256: `7415e3a4ea486b5927f6d12fa250e7d110b08a6f35ed72737f88e0e7ce4767cc`.
- UI cuối: `index-BNGuk8F3.js`, `index-BO-B0XaT.css`; giữ asset cũ cho trang đang mở.
- Backup root-only trước deploy: `/opt/hosting-native/backups/admin-batch-06-20261213T141907Z` gồm binary/index, control DB dump và managed BIND tree. UI backup cuối: `/opt/hosting-native/backups/admin-batch-06-ui-20261213T142218Z`.
- Hai HTTPS health endpoints 2087/2083 và ba services hosting-panel/hosting-agent/named đã kiểm sau deploy. Không đổi resolver, delegation hoặc tài nguyên domain người dùng.
- Sau khi đã lưu SRV/CAA, **không quay về binary đợt05 chỉ vì cùng schema6**: parser cũ không chấp nhận các loại mới trong DB/catalog/journal. Phục hồi roll-forward, giữ lịch sử và journal; không xóa state để ép hạ phiên bản. Script deploy đợt06 có baseline hash guard và không dùng để chạy lặp tùy tiện.

## Checklist

Nghiệm thu thêm duy nhất **WHM.DNS_FUNCTIONS.DNS_ZONE_MANAGER.DELETE**: xóa bản ghi đúng phạm vi, đọc lại native absence, giữ dữ liệu khác, invalid/permission/version guards và public UX đã kiểm. Điều này không đóng toàn công cụ DNS.

CREATE/EDIT vẫn **partial**: catalogue còn AFSDB, ALIAS, DNAME, DS, HINFO, HTTPS, LOC, NAPTR, PTR, RP, SOA editing, SVCB và DMARC builder. DNSSEC, owner/reseller, import/template/reset, cluster và auto-account DNS vẫn mở. Backup/restore, SSL, security, reseller, transfers, IP và store/gateway không được tích từ đợt này.

Sau tái tạo, admin **11/454 thao tác nghiệm thu**, còn **443 (97,58%)**. Kỹ thuật **16 done /42 partial /396 missing**. Ba trên255 công cụ có mọi atomic rows đã nghiệm thu; full UI/UX parity vẫn đánh giá riêng. Tỷ lệ đếm dòng không phải ước lượng công sức/thời gian.
