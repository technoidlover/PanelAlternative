# Mở UFW và kiểm tra lại TCP25

04/12/2026. Theo yêu cầu trực tiếp của user, đã chạy `ufw disable` trên VPS150.95.105.71. UFW hiện inactive và không tự bật lúc khởi động. Rule cũ được giữ, không reset/xóa ruleset. IPv4/IPv6 iptables INPUT/FORWARD/OUTPUT đều ACCEPT; các chain UFW còn tên nhưng không có rule lọc bên trong.

## Kết nối từ máy ngoài VPS

Hai lượt kiểm thử từ máy Windows hiện tại:

| Cổng | Kết quả |
| --- | --- |
| TCP22 | Kết nối được |
| TCP80 | Kết nối được |
| TCP25443 | Kết nối được và nhận banner của listener thử tạm |
| TCP25 | Timeout5giây |
| TCP2087/2083/2525 | Connection refused; các service này chỉ bind127.0.0.1 |

Listener25443 chỉ bind IP được chỉ định, gửi banner chẩn đoán rồi đóng connection, tự dừng sau32giây. Đã xác minh không còn listener sau test. Không thay binding của panel, database hoặc SMTP staging.

Capture lần hai dùng tcpdump không promiscuous, lọc đúng target150.95.105.71 và các port thử trên eth0. Trong cửa sổ kiểm thử ghi nhận SYN vào25443 một lần, vào2087/2083/2525 mỗi port5 lần và VPS trả RST. Không thấy SYN vào25 của target. Đây là bằng chứng cho lượt thử từ nguồn hiện tại, không phải khẳng định mọi nguồn Internet đều không vào được25.

## Đối chiếu TCP25 và SMTP

- Trên VPS: Postfix listen0.0.0.0:25; probe tới127.0.0.1 và IP của chính VPS đạt SMTP/STARTTLS với xác minh certificate hostname. Public policy vẫn reject mọi RCPT, không AUTH hoặc DATA/email được gửi.
- VPS kết nối TCP25 tới `gmail-smtp-in.l.google.com` và `alt1.gmail-smtp-in.l.google.com`, nhận banner220, lần lượt khoảng0,93 và0,51giây. Chỉ đọc banner, không gửi mail.
- Từ máy Windows hiện tại: kết nối tới cả hai MX trên cũng timeout5giây, giống kết nối VPS:25.
- A `hostingmail.minhtech.com.vn` tại thời điểm kiểm thử trả đúng150.95.105.71; kiểm tra DNS/PTR trong verifier trên VPS đạt.

UFW không còn là nguyên nhân chặn trong các lượt thử này. Chưa thể quy riêng cho firewall phía nhà cung cấp VPS: việc máy test không vào được cả hai MX Google cho thấy khả năng lọc TCP25 ở máy/mạng nguồn hoặc đường truyền chung. Cần một nguồn Internet độc lập khác để kết luận inbound25. Không đồng nhất kết nối từ VPS tới IP của chính nó với kiểm thử inbound bên ngoài.

UFW được để inactive theo yêu cầu; SMTP công khai vẫn reject-all như trước. Không mở panel2087/2083 hoặc SMTP staging2525 ra interface public, không thay policy nhận/gửi email.

## Evidence

VPS `/opt/hosting-native/`:

- `ufw-open-inbound-target-capture.log`: capture lọc đúng target.
- `ufw-open-external-results.json` và `ufw-open-external-results-repeat.json`: kết quả từ máy ngoài, được sao chép sau kiểm thử.
- `ufw-open-smtp-paths-client.json`: thử TCP25 từ máy Windows tới VPS và hai MX.
- `ufw-open-smtp-paths-vps.json`: thử TCP25 tương ứng từ VPS.
- `ufw-open-smtp-local.json`: SMTP/TLS/DNS verifier trên VPS.

Các phép thử là IPv4. Chưa kiểm tra Internet IPv6 hoặc quét toàn bộ TCP/UDP. Queue vẫn rỗng, hosting-panel/hosting-agent/Postfix active sau khi hoàn tất.
