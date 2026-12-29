# Admin tăng tốc — phiên1/3

Ngày **13/12/2026**. Theo yêu cầu mới, ưu tiên bản dùng được và kiểm tra native, giảm polish. Đây là phiên đầu của [kế hoạch ba phiên](admin-three-session-plan.md); không thay định nghĩa nghiệm thu đầy đủ của checklist cPanel/WHM.

## Đã có trên VPS

- [x] **Networking Setup:** interface, IPv4/IPv6 CIDR, flags/MTU, resolver/stub/upstream systemd-resolved và IPv4 routing table.
- [x] **Server Time:** đồng hồ UTC/local, timezone file, uptime, NTP và NTPSynchronized qua timedatectl.
- [x] **Installed Software:** phiên bản cài thật của nginx, MariaDB, PostgreSQL16, PHP8.3-FPM, BIND, Postfix, Dovecot và OpenSSH qua dpkg-query.
- [x] **Security Overview:** SSH global policy allowlist, kernel settings và UFW status. Không trả toàn sshd_config, authorized keys hoặc key material.
- [x] **SSL/TLS Certificates:** public/admin-node cert metadata, SAN, issuer, thời gian hiệu lực, hạn còn lại và SHA256 fingerprint.
- [x] **UI/API:** bảy mục menu hiện có, bộ chuyển năm màn hình, refresh/search/timestamps, trạng thái unavailable/partial, abort khi chuyển trang; desktop/mobile public đã kiểm.

Menu mới nối vào workflow: Resolver Configuration, Show IP Address Usage, Show or Delete Current IP Addresses, Install Distro Packages, Security Advisor, Manage SSL Hosts, SSL Storage Manager. Server Time ở bộ chuyển trong trang, không thêm menu giả vào catalogue. Các tên menu có Install/Delete vẫn ghi rõ chỉ xem; không có nút mutation chưa được triển khai.

## Kiểm chứng

- **298 control tests Linux/PostgreSQL PASS**, một bài nativeDB opt-in cũ skip.
- **231 node tests Linux/root PASS**, ba default skip (hai nền tảng khác, một systemd opt-in); systemd operation code không đổi trong đợt này.
- **368 frontend tests PASS**, một browser opt-in skip; sau bổ sung navigation chạy lại9 focused tests và build/typecheck PASS. **1 shared systemview contract test PASS**, Go vet PASS.
- **15 native acceptance checks PASS**: năm kind có response đúng phạm vi/giới hạn; interface khớp hệ điều hành; clock khớp thời gian thật; NGINX version khớp dpkg; public cert fingerprint khớp OpenSSL; arbitrary command/path/unknown kind bị chặn.
- **10 public browser checks PASS**, không page error: bảy menu mở dữ liệu thật; đủ năm kind; package search/refresh; cert metadata mobile không tràn document hoặc xuất PEM. Không tạo/xóa tài nguyên hosting để chạy acceptance này.
- Cả hai health endpoints HTTPS2087/2083 và hosting-panel/hosting-agent/named hoạt động sau deploy.

Receipt đã lọc secrets: [admin-session-1-acceptance-record.json](reference/admin-session-1-acceptance-record.json). Log/script đăng nhập nằm trong `.local` gitignored; không in credentials hoặc copy raw private log vào hồ sơ.

## Mã nguồn mở và giới hạn

Tận dụng Go `crypto/x509` để đọc cert, OpenSSH `sshd -T`, UFW, systemd `timedatectl` và Debian `dpkg-query` đang có sẵn; không thêm thư viện frontend hoặc service ngoài. Collector chỉ dùng absolute command/argument allowlist và fixed certificate paths, timeout/output limits. Không có shell command từ caller.

API GET `/api/v1/admin/system/{kind}` yêu cầu **global admin + server.read**; account-bound credential bị chặn độc lập trong handler. Node agent chỉ qua đường truy cập riêng hiện có. Response có timestamp; tối đa12sections/64rows/8columns/2048byte mỗi cell và toàn response1MiB. Không PEM/private key, environment hay arbitrary paths; thiếu nguồn phải hiện unavailable/partial.

Chưa chỉnh resolver/time/NTP/firewall/SSH; chưa cài package; chưa cấp/xóa IP hoặc NAT mapping; chưa CVE scan/remediation. Cert mới có hai nguồn panel, chưa kho key/CSR hoặc vhost SSL toàn tenant, chưa verify trust/hostname. IPv6 có địa chỉ nhưng chưa routing table IPv6. Các hành động mutation và parity đầy đủ vẫn mở.

## Bản triển khai

- Schema vẫn **6**, không thêm/chỉnh migration và không thêm trạng thái mutation.
- Panel SHA256 `5621b1347ad6b90dca186d962b1dd172ab5a65e8638790f79416ec844497ce6c`.
- Agent SHA256 `44ef661e701ad9bf66f98ace4f1c69b30e4623c524f7d0cbfeb3f7799cd09f00`.
- UI `index-DOJdxitL.js`, CSS `index-fFqinhmG.css`.
- Backup root-only `/opt/hosting-native/backups/admin-session-1-20261213T143803Z`: binary/index/controlDB dump. Asset cũ giữ lại cho browser đã mở.
- Không đổi quyền SSH/UFW, resolver/delegation, tài khoản, mật khẩu, quota hoặc runtime của người dùng.
- Không chạy lại script deploy dựa baseline cũ tùy tiện. Các ràng buộc không downgrade parser SRV/CAA của đợt06 vẫn còn hiệu lực.

## Cách tính tiến độ

[Sổ MVP](admin-mvp.md) ghi **40/255 menu có mapping tới workflow cơ bản**:17 read/list,23 workflow một phần;215 chưa có mapping. Mới nối7 menu, năm kind không phải năm menu bổ sung. Đây không phải bằng chứng rằng mọi action của40 menu đã được triển khai hoặc nghiệm thu.

Checklist nghiêm ngặt giữ **11/454 accepted,443 còn mở**; đợt này chỉ đổi7 dòng sang partial kèm giới hạn/bằng chứng. Không tick các hành động Install/Delete/Configure từ chức năng chỉ đọc.

Phiên2 ưu tiên native backup/restore và SSL/security mutations; phiên3 ưu tiên database/admin inventory, plugin/gateway/reseller theo mức khả thi rồi chốt acceptance/backlog. Không hẹn hoàn tất mọi chức năng cPanel trong ba phiên bằng cách giấu phần thiếu.
