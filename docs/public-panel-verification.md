# Public panel HTTPS — 05/12/2026

Đã mở panel trên VPS150.95.105.71 theo yêu cầu, dùng domain hostingmail.minhtech.com.vn:

- Admin: https://hostingmail.minhtech.com.vn:2087
- User: https://hostingmail.minhtech.com.vn:2083

Không cần SSH tunnel. Go phục vụ TLS trực tiếp để giữ RemoteAddr thật cho IP allowlist/rate limit; không thêm reverse proxy hoặc tin forwarded headers. Nginx80 và dịch vụ mail giữ nguyên. UFW vẫn inactive theo yêu cầu trước đó.

## TLS và vận hành

Systemd drop-in30-public-panel.conf mở listener2087/2083 trên mọi địa chỉ và đặt admin-url/user-url theo domain. Binary hỗ trợ public-tls-cert/public-tls-key tùy chọn: DNS SNI của domain dùng chứng chỉ Let's Encrypt hiện có, localhost/IP không SNI vẫn dùng chứng chỉ dev để các helper operator hiện tại tiếp tục xác minh TLS. Public pair phải hợp lệ thời gian và khớp cả hai origin trước khi mở listener; callback giữ pair trong bộ nhớ và không fallback khi public pair tải lỗi lúc startup.

Root helper deploy/refresh-panel-public-tls.py kiểm tra CA chain, hostname, thời hạn hơn24giờ và key pair, xuất cặp file root:hosting-panel0640 trong generation directory0750. current symlink được đổi atomically; loader pin thư mục generation trước khi đọc cặp file. File/key gốc Let's Encrypt không đổi quyền. Certbot deploy hook hosting-native-panel-public chỉ xử lý đúng lineage và try-restart panel, không sửa/restart mail. Go có shutdown drain15giây; restart vẫn có khoảng ngắt nhận kết nối ngắn, chưa có hot reload hoặc zero-downtime guarantee. Generation cũ được giữ, chưa tự prune.

## Tài khoản thử

Hosting usertest/gói basic được giữ lại. API key admin-test cũ chỉ loopback đã thu hồi; key thử mới có scope[*] và CIDR0.0.0.0/0,::/0 để người dùng test từ Internet. Bootstrap vẫn giữ đúng loopback CIDR, không mở rộng quyền truy cập mạng. Admin hiện nhập API key, chưa có username/password admin.

Secret chỉ lưu trong file riêng root0600 ở /var/lib/hosting-native-test-access, và bản .local/test-access.md cùng JSON trên máy người dùng với ACL riêng; không đưa vào tài liệu/source archive. Các phiên xác minh đã logout và link thử đã exchange/thu hồi phiên. File riêng có URL và thông tin hiện hành để người dùng test.

## Kiểm chứng

- Go test/vet đạt.130 nhóm control integration Linux/PostgreSQL PASS;4 nhóm TLS với CA/cert tạm riêng PASS trên Windows và Linux, gồm verified handshakes, SNI đúng domain, localhost fallback, pair lỗi/hết hạn/chưa hiệu lực/sai hostname và TLS version. Log VPS public-panel-control-test.log/public-panel-tls-test.log.
- Public deployment xác nhận health2083/2087 bằng CA hệ thống cho domain và bằng CA dev cho127.0.0.1. Services panel/agent active; listener public đã xuất hiện. Log public-panel-deploy.log.
- Từ máy ngoài VPS: HTTPS domain2087/admin và2083/user dùng trust mặc định đạt, đăng nhập cả hai role thành công. Cookie tên riêng không chấp nhận qua cổng khác; cross-port Origin/CSRF403; login link sinh đúng public origin, exchange sai Origin403, đúng Origin thành công và logout.
- Từ VPS qua địa chỉ public: admin-test dùng được; bootstrap nhận403 ngay cả khi spoof X-Forwarded-For/X-Real-IP loopback. Gọi bootstrap qua127.0.0.1 tiếp tục thành công.
- Đã chạy riêng hook với lineage/chứng chỉ hiện tại, rồi lặp kiểm tra HTTPS/login từ máy ngoài và helper localhost đều đạt. Đây là deploy-hook drill, chưa phải lần ACME cấp lại chứng chỉ thực tế.

AGY review kiến trúc/IP/cookie/renewal; subagent bổ sung kiểm thử TLS. Frontend giữ nguyên giao diện Jupiter. Tính năng production còn lại theo [backlog](backlog.md); mốc này chỉ mở truy cập public cho hệ thống phát triển, không đánh dấu panel hoàn thiện production.
