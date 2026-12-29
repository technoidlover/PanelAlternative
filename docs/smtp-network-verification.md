# Kiểm tra mạng SMTP

Cập nhật04/12/2026: đã tắt UFW theo yêu cầu user và thử lại từ ngoài. Cổng22/80 và listener tạm25443 vào được;25 vẫn timeout từ máy test, máy này cũng timeout tới hai MX Google trong khi VPS kết nối được. Chưa thể quy riêng cho nhà cung cấp VPS; xem [báo cáo UFW mới](ufw-open-network-verification.md).

Báo cáo lịch sử trước khi cài Postfix. Trạng thái mới nhất: [SMTP transport/TLS](mail-transport-verification.md); kiểm tra TCP25 bên ngoài mới nhất timeout, không thay bằng kết luận inbound cũ ở dưới.

03/12/2026. User báo đã mở các port và yêu cầu nhà cung cấp mở port25. Đây là kiểm tra kết nối mạng, chưa triển khai hệ thống email.

## Chiều đi

Tra MX gmail.com bằng DNS trên VPS, kết nối TCP25 tới gmail-smtp-in.l.google.com và alt1.gmail-smtp-in.l.google.com. Cả hai kết nối thành công, nhận banner SMTP220, lần lượt khoảng0,63 và0,72 giây. Chỉ đọc banner rồi đóng socket; không gửi MAIL FROM/RCPT TO/DATA hoặc email.

## Chiều vào

UFW trong guest ban đầu vẫn active, default reject incoming và chỉ allow22 dù lớp mạng nhà cung cấp đã được mở. Đã thêm allow25/tcp có comment hosting-native SMTP development, cho IPv4/v6; không mở toàn bộ UFW và không thay listener quản trị panel.

Listener TCP25 tạm trên0.0.0.0 gửi banner cố định220 hosting-native-inbound-probe-20261203 trong25 giây, không đọc/nhận thư. Từ máy Windows bên ngoài VPS đã kết nối150.95.105.71:25 và nhận đúng banner này sau khi thêm rule UFW. Listener ghi một kết nối rồi tự tắt; ss xác nhận không còn listener25 sau test. Phép thử chiều vào làIPv4; chưa kiểm traIPv6.

## Giới hạn kết luận

TCP25 IPv4 hai chiều đã được xác nhận. Chưa có Postfix/Dovecot/mailbox/webmail/SMTP auth hoặc kiểm tra gửi-nhận thư đầu cuối. SPF/DKIM/DMARC, MX/PTR/rDNS, TLS và reputation/deliverability chưa được thiết lập/đo; kết nối25 không thay thế các phần này. Hiện kết nối public25 có thể bị từ chối vì listener thử đã tắt, dù rule firewall vẫn allow.

Các service panel2087/2083 và SFTP dev vẫn bindloopback. Root SSH22 và PAM không đổi. Evidence outbound /opt/hosting-native/smtp-network-check.json; inbound là kết quả client ngoài VPS và stdout listener tạm trong phiên này.
