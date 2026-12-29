# SMTP native và TLS — giai đoạn transport

03/12/2026, hostname do người dùng cung cấp: hostingmail.minhtech.com.vn, IPv4150.95.105.71. Đây là transport nền tảng, chưa phải hệ thống email khách hàng hoàn chỉnh.

## Đã triển khai

A ban đầu trả Cloudflare proxy. Sau khi người dùng chuyển DNS only, cả resolver1.1.1.1/8.8.8.8 và resolver hệ thống trả đúng150.95.105.71; PTR trả hostingmail.minhtech.com.vn. Không có AAAA trong lần kiểm tra; Postfix chỉ bậtIPv4.

Đã cài Postfix native và Certbot trên Ubuntu24.04. Installer sở hữu marker/backups riêng, dùng policy-rc.d và systemd masks khi cài để Postfix mặc định không mở nhận thư trước cấu hình. Main SSH/PAM và panel listeners không đổi. Nginx có vhost ACME riêng `/etc/nginx/conf.d/hosting-native-mail-acme.conf`; UFW thêm ruleIPv480 cho HTTP challenge,25 cho transport, không mở toàn bộ firewall.

Let's Encrypt cấp chứng chỉ đúng hostname, hết hạn03/03/2027. Certbot timer active; deploy hook root-owned chạy postfix check/reload khi đúng lineage. Đã chạy lại installer thành công và `certbot renew --cert-name hostingmail.minhtech.com.vn --dry-run --run-deploy-hooks` thành công, gồm hook reload. Đây là renewal drill hiện tại, không bảo đảm mọi lần gia hạn tương lai.

SMTP listen0.0.0.0:25, STARTTLS1.2+, không AUTH, không465/587, không pickup. mynetworks rỗng, relay và recipient đều reject. Local submit giới hạn root và pickup không chạy. Chưa có domain/mailbox accepted: mọi RCPT bị5545.7.1, kể cả localhost/root/postmaster/null sender. Queue trống. Không cấp chức năng gửi thư cho ứng dụng/tenant ở mốc này.

## Kiểm chứng và giới hạn mạng

`deploy/verify-mail-transport-dev.py --loopback` trên VPS PASS cho publicIPv4 hairpin và127.0.0.1: certificate chain/hostname/expiry hợp lệ với CA mặc định, TLS1.3, EHLO khôngAUTH, mọi envelope recipient được thử đều5545.7.1 trước/sauTLS,465/587 connection-refused. Không có DATA, nội dung thư hay gửi email ra ngoài. LogJSON `/opt/hosting-native/mail-transport-verification.json`.

Kiểm tra mới từ máy Windows ngoài VPS: TCP22 và80 kết nối được; TCP25 timeout ở bước TCP connect. Capture20giây chỉ SYN TCP25 trên VPS trong lúc thử lại ghi0packet. Vì thế đường đi bên ngoài VPS hiện chưa được xác nhận hoạt động, dù kiểm tra banner inbound trước đó từng thành công trong `smtp-network-verification.md`. Không suy ra lỗi chắc chắn thuộc nhà cung cấp hay mạng phía client. UFW cho25, Postfix đang listen và kiểm tra nội bộ đạt; không nới firewall toàn bộ để xử lý timeout không thấy gói đến.

Evidence: local `.local/mail-transport-external.json`, `.local/mail-external-tcp.py`; remote `mail-inbound-syn-check.log`, `mail-transport-install.log`, `mail-transport-rerun.log`, `mail-renewal-dry-run.log`. Không đưa private key/certificate key hoặc API secret vào báo cáo/source archive.

## Còn thiếu

Dovecot, IMAP/LMTP/mailboxes/password, domain ownership, cấu hình MX cho domain gửi/nhận, SPF/DKIM/DMARC, authenticated submission và sender ownership, webmail, spam/abuse controls, giới hạn queue/pertenant, mail accounting/quota và lifecycle suspend/delete/recovery. Chưa có kiểm tra email end-to-end hoặc deliverability. Không hiển thị nút mailbox hoạt động trên panel trước khi backend có đủ quyền và enforcement.

Hợp đồng installer và policy: `docs/mail-transport-contract.md`. Không chạy bootstrap mail của hệ khác đè lên cấu hình này. Hosting alias hiện chỉ admin quản lý; operator cần giữ hostname hạ tầng mail khỏi primary/alias của hosting cho đến khi có namespace hạ tầng riêng.
