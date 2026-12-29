# Track DNS — Domain Lookup, 07/12/2026

Đã triển khai Domain Lookup trên VPS 150.95.105.71, user 2083, API admin/user 2087/2083. Nghiệm thu thao tác `CP.ADVANCED.TRACK_DNS.LOOKUP`; không đóng toàn Track DNS, Traceroute hoặc DNS Zone Editor. UI nghiệm thu luồng tra cứu, không tuyên bố pixel parity toàn shell cPanel.

## Phạm vi và nguồn mở

Dùng **github.com/miekg/dns v1.1.74**, BSD-3-Clause, thay việc tự viết DNS wire/parser hoặc gọi shell `host/dig`. Dependency pin ở go.mod/go.sum; go mod tidy đưa miekg/dns thành direct dependency. Module yêu cầu nâng x/crypto 0.59.0, x/sys 0.50.0, x/net 0.63.0, x/sync 0.25.0, x/text 0.44.0; vì vậy chạy lại cả control và node trên Linux. LICENSE của đúng phiên bản tại [docs/licenses/miekg-dns-v1.1.74.txt](licenses/miekg-dns-v1.1.74.txt), phân phối cùng web `/assets/miekg-dns-LICENSE-v1.1.74.txt`.

Đã đọc [tài liệu cPanel Track DNS](https://docs.cpanel.net/cpanel/advanced/track-dns/) qua HTTPS và README/LICENSE chính thức của miekg/dns; web tool lỗi kết nối nên dùng bản tải cục bộ. Đã mở cPanel mẫu 138.0.37: Track DNS, Domain Lookup, trường dns, submit-button Look Up và Trace Route riêng. Submit tra cứu `hostingmail.minhtech.com.vn` trả `150.95.105.71`, Zone Information có bản ghi A. Ảnh `output/playwright/reference-track-dns.png`, `reference-track-dns-result.png`. Không submit Trace hoặc thay DNS/config trên mẫu. Welcome consent che liên kết; không chọn đồng ý tracking, sau đó đi theo href net/index.html đã quan sát từ DOM. Session browser mẫu đã đóng.

## API và giới hạn

GET `/api/v1/hosting-accounts/{id}/dns/lookup?domain=example.com&type=ALL`, quyền hosting.read và account boundary hiện có. Không có CSRF mutation vì chỉ đọc. Tài khoản deleting/deleted bị chặn; suspend vẫn được chẩn đoán, không tự mở hosting. Không ghi zone, thay resolver, tạo job hoặc lưu DNS result vào DB.

- Domain ASCII ít nhất hai nhãn, tối đa 253 ký tự, nhãn 1–63, cho underscore; lowercase và bỏ đúng một dấu chấm cuối. Không URL/IP/IPv4-like/port/wildcard/control/whitespace hoặc Unicode IDN trực tiếp; có thể dùng ASCII punycode. Không search suffix/ndots của resolver.
- Loại ALL gồm A/AAAA/MX theo đúng thứ tự; riêng A/AAAA/MX/CNAME/NS/TXT/SOA/CAA. NS cho nameserver/zone information. Không ANY, custom resolver, parameter lạ/trùng, query quá 1.024 byte hoặc body GET.
- Chỉ lấy tối đa hai literal IP từ `/etc/resolv.conf`, cổng 53. Không nhận nameserver từ user. Bốn lookup đồng thời trong process, rate limit auth hiện có, tổng năm giây/yêu cầu; từng exchange tối đa hai giây. UDP trước, TCP fallback khi TC; TCP vẫn TC bị từ chối. Buffer datagram có giới hạn 65.535 byte, không quảng cáo EDNS payload lớn.
- Miekg dùng connected socket; kiểm response flag/opcode/ID và đúng question, type/class IN, tên question so không phân biệt hoa thường. Retry server tiếp theo chỉ khi lỗi transport; không biến malformed reply thành fallback thành công.
- Trả domain/query_type/queried_at và queries đúng thứ tự; mỗi query có rcode/status/truncated/records. NOERROR có/không record, NXDOMAIN, DNS error và transport failure khác nhau. NXDOMAIN có thể kèm CNAME khi đích không tồn tại; giữ chain, không gọi thành công.
- Chỉ hiển thị Answer RRs: name/type/TTL/text, tối đa 64 records/query, vượt có truncated=true. Mỗi text tối đa 4.096 byte UTF-8, không control ngoại trừ tab; record quá dài bị lỗi, không cắt sai nội dung. Validate cả records ngoài giới hạn. Không xuất Authority/Additional như toàn zone dump.
- Resolver lỗi 502, timeout 504, canceled 408, quá tải 429; không tiết lộ đường dẫn/config nội bộ. Kết quả dùng resolver cache, không phải truy vấn authoritative trực tiếp và không xác minh DNSSEC. Không lưu cache ở panel.

## UI và kiểm chứng

Tools/Nâng cao và sidebar có Theo dõi DNS. Form prefill domain hosting nhưng không auto-query; có loại record, Tra cứu/Thử lại/Hủy, thời gian UTC+7, TTL và output. Kết quả cũ bị xóa khi đổi input/type; AbortController và generation guard bỏ reply cũ. Loading chặn submit lặp. Lỗi giữ input, không giả empty success. React escape RR text; result contract kiểm exact domain/type/query order, timestamp/status/limits trước render. Bảng cuộn trong vùng focusable trên mobile.

- **213 frontend tests PASS**, không skip; TypeScript/Vite/go vet PASS. `.local/dns-frontend-test.log`, `dns-build.log`, `dns-vet.log`. Thêm normalization, response spoof/malformed, byte/TTL bounds, timestamp, error states, escaped output và API cancellation/no retry.
- **202 top-level control tests PASS** trên Linux/PostgreSQL thật; một native DB opt-in skip. `/opt/hosting-native/dns-control-test.log`. Fake DNS UDP/TCP tests cover truncation/fallback, malformed questions/IDs, CNAME/TXT/negative replies, timeout/cancel/retry/budgets. Integration kiểm scopes, hai account, invalid inputs, lifecycle, suspended read, capacity, typed failure.
- **197 top-level node tests PASS**, hai test non-Linux skip đúng nền tảng. `/opt/hosting-native/dns-node-test.log`. Đây là regression cho Go dependency refresh, không tuyên bố node DNS daemon mới.
- Lần test đầu phát hiện fixture dùng cột admin_suspended không tồn tại (thực tế restrictions JSON) và timeout assertion quá chặt do socket deadline có thể đến trước context timer. Đã sửa fixture/assertion (chấp nhận net.Error.Timeout), không nới production timeout hoặc bỏ failure; toàn suite chạy lại PASS.
- `deploy/verify-dns-dev.py init`: tạo hai account riêng, user bearer từ token một lần; query DNS thật mọi loại, ALL, nameserver example.com, A hostname VPS và .invalid NXDOMAIN. Input/custom resolver bị chặn, user không tra theo account kia, suspend vẫn lookup và giữ khóa. `/opt/hosting-native/dns-native-test.log` PASS. Không đổi resolver hoặc DNS record để test.
- `.local/dns-public-check.log` pass:true: cookie tenant thật, public hostname A/ALL/NS, NODATA/NXDOMAIN, invalid URL không gửi network; pending/cancel/input clear; synthetic 502/504/429 và sai domain trong 200 bị từ chối; Meridian/Jupiter 1440/900/390 và mobile Enter tra cứu thật. HTTP lỗi synthetic là browser fixtures, không phải outage upstream thật.
- `.local/dns-public-visual.log` pass:true: đợi responsive drawer kết thúc chuyển động trước capture; region focusable/scroll ngang, không tràn document. Ảnh `output/playwright/dns-lookup-{meridian,jupiter}-{1440,900,390}.png`; đã xem desktop/mobile và mẫu. Mechanical detector trả danh sách rỗng. Font/spacing/shell khác mẫu vẫn thuộc checklist UI toàn cục.
- Hai sub-agent làm resolver và component/validator; parent tích hợp/kiểm native/public. AGY `.local/agy-dns-lookup-review.json` chỉ review brief, không audit source; các gợi ý question/FQDN/resource/cancel được đối chiếu bằng code/tests.

## Deploy và phần còn mở

`deploy/deploy-dns-dev.sh`: gate test logs/schema, baseline hashes, backup matching panel/agent/index, stage assets, đổi binaries/index, rollback khi lỗi và health hai cổng. Backup `/opt/hosting-native/backups/dns-20261207T065813Z` UTC. Schema 3 giữ nguyên, không migration. Assets `index-B_ZvoTzG.js`, `index-B0jOwWJV.css`, CodeEditor lazy chunk `CodeEditor-Be2AkLH4.js`.

SHA256 panel `d422d07793c4a62c3b2db7c42440ccf124ee5f54086b0bc979c9709b8e093686`; agent `dd28aa073ab33de0276a99d06e5c8f67c5cd18ffb2112fcfc81bae9c86d58910`, khớp local build. Agent đổi do dependency refresh. Không cấu hình lại runtime/mail/database/webserver hoặc firewall.

Chỉ tick Domain Lookup (release_done 6); Track DNS UI tổng thể partial, Trace Route và Zone Editor vẫn mở. Chưa authoritative DNS/DNSSEC, reverse-IP/PTR UI, custom resolver, zone mutation, full dig output hoặc benchmark. Resolver hoàn toàn phụ thuộc mạng/cấu hình VPS; NXDOMAIN/timeout không chứng minh website chắc chắn ngừng hoạt động.

Đã đóng browser mẫu/public, xóa hai account fixture và root journal qua `verify-dns-dev.py cleanup`. Không tạo mật khẩu hoặc API key tồn tại lâu dài; token native chỉ lưu root journal, browser dùng link một lần đã tiêu thụ. Các session tương ứng không còn account hoạt động. Log/screenshot/SSO artifact tạm ở `.local` bị Git ignore; không ghi chúng vào hồ sơ nghiệm thu hoặc source.
