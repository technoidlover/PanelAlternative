# Operator bootstrap rotation — 05/12/2026

Đã triển khai và xoay khóa bootstrap trên VPS phát triển150.95.105.71. Backend/frontend hiện có tiếp tục hoạt động; email vẫn tạm gác, UFW inactive và panel TLS tiếp tục loopback2087/2083. Không thay đổi cấu trúc SQL; migration ledger vẫn version1 và baseline đã đóng băng được giữ nguyên.

## Hành vi

- Công cụ operator `panel --bootstrap-status` trả initialized/key_id/created_at, không trả secret hoặc hash. Dùng DSN/UID của panel và kiểm tra schema trước thao tác.
- `panel --rotate-bootstrap` nhận JSON current_key/new_key qua stdin tối đa8192bytes; không truyền secret qua argv, không dùng BOOTSTRAP_API_KEY để tự xoay và không in secret trong kết quả/lỗi. New key là64 ký tự hex thường, được helper sinh bằng secrets.token_hex(32). Current key legacy cho phép48–4096 ký tự ASCII hiển thị, giữ nguyên nội dung.
- Bootstrap ban đầu dùng ID bootstrap. Mỗi lần xoay tạo ID boot_ với24hex ngẫu nhiên, đánh dấu revoked ID cũ, giữ verifier cũ để audit/không tái sử dụng, xóa mọi session và login token có source_key_id cũ, và ghi audit chỉ chứa ID. API key độc lập cùng phiên của nó được giữ nguyên; khóa panel user/SSH/DB/mail không đổi.
- ID bootstrap và namespace boot_ được bảo vệ khỏi API revoke. API tạo key tiếp tục sinh key_, không cho caller chọn ID. Chỉ operator có quyền database mới gọi thao tác xoay; chưa có chức năng xoay bootstrap trong giao diện/API public.
- Startup Bootstrap và rotation dùng chung advisory transaction lock20870009, READ COMMITTED, lock_timeout5giây/statement_timeout15giây. Startup đòi đúng một identity reserved active, global scope[*], đúng hai CIDR loopback127.0.0.0/8 và::1/128, không expiry. Không tự sửa policy hoặc tạo lại bootstrap nếu đã có lịch sử nhưng tất cả đều revoked.
- Retry đúng cặp old/new là no-op nếu active verifier khớp new và reserved old có revoked_at bằng created_at của active key. Hai timestamp được ghi bằng now() trong cùng transaction. Retry không xóa phiên mới hay ghi audit mới; replay cặp đã lỗi thời và tái sử dụng secret đã retired bị từ chối. Không tái dùng ID nên credential được cấp muộn bởi request mang ID cũ vẫn bị từ chối khi xác thực/exchange.

## Công cụ trên VPS

Chạy qua SSH root:

```sh
python3 /opt/hosting-native/deploy/rotate-bootstrap-dev.py
```

Mỗi lần chạy thành công khi không có journal pending là một lần xoay khóa mới. Kết quả chỉ gồm key_id/previous_key_id/replayed. Các script đọc `/etc/hosting-native/panel.env` sẽ dùng khóa mới; không cần sao chép khóa vào chat hoặc dòng lệnh.

Helper kiểm tra thư mục/credential root-owned, từ chối symlink hoặc mode ngoài0600/0640. Dùng flock và journal0600 trong `/var/lib/hosting-native-bootstrap`0700; journal chứa secret cũ/mới và bản cấu hình gốc để phục hồi, tuyệt đối không đưa vào source/archive công khai. Helper dừng panel, gọi CLI bằng UID hostingpanel với JSON qua stdin, thay env bằng file tạm trong cùng thư mục, fsync file+directory, giữ mode/group, khởi động lại rồi kiểm tra HTTPS old401/new200. HTTP verifier kết nối loopback trực tiếp và xác minh certificate, không qua proxy môi trường. Chỉ sau kiểm tra thành công mới unlink journal/fsync thư mục.

Nếu bị gián đoạn hoặc chưa xác nhận thành công, giữ journal và chạy lại đúng lệnh trên. Không phục hồi khóa cũ sau khi DB đã commit. Nếu cấu hình bị sửa ngoài quy trình hoặc permission thay đổi, helper dừng để operator kiểm tra và không ghi đè. Không in journal/config ra log/ticket. Khi lỗi xảy ra sau bước dừng, panel có thể còn dừng đến khi phục hồi; các service hosting/agent không bị dừng theo.

## Kiểm chứng

- Go toàn bộ package và go vet đạt; Linux/PostgreSQL integration130 nhóm PASS, không skip. Test log `/opt/hosting-native/bootstrap-control-test.log`.
- Bao gồm cookie admin/user, Bearer user và autologin cũ bị thu hồi, key/session/link độc lập còn nguyên, login bằng key mới, startup không chấp nhận key cũ, replay giữ phiên mới, concurrent rotation chỉ một winner, rollback khi audit lỗi, policy drift, lịch sử không active, CIDR/scope/expiry/account sai, shared advisory lock, namespace và late-issued credentials. Test retired-secret reuse xác nhận rollback cả key lẫn phiên.
- Native CLI/TLS trên hosting_panel_test với schema/process/thư mục fixture riêng:10 nhóm PASS. Giả lập dừng ở journal/database/environment/verified rồi resume, xác nhận phiên mới còn nguyên sau replay; từ chối env0644/symlink/flock đang bận/sửa env ngoài quy trình; JSON lỗi/unknown field/trailing/oversize không echo secret. Log `/opt/hosting-native/bootstrap-recovery-test.log`; fixture process/schema và file chứa khóa đã dọn. Xem `deploy/verify-bootstrap-dev.py`.
- Đã deploy binary hỗ trợ rotation trước khi xoay khóa thật. Native HTTPS trên control DB xác nhận old key/cookie/admin link401, new key200, API key/session độc lập200, config/status khớp và journal removed. Key/session verification độc lập đã logout/revoke. Log `/opt/hosting-native/bootstrap-live-test.log`; script `deploy/verify-bootstrap-live-dev.py` thực hiện một lần xoay thật mỗi lần chạy thành công.
- Hồi quy hosting sau khi dùng bootstrap ID mới:7 nhóm HTTPS mật khẩu/file/CSRF/reset/lockout PASS, fixture hosting và verifier đã dọn; log `/opt/hosting-native/bootstrap-password-regression.log`.
- AGY review thiết kế crash windows, identity/replay/namespace và secret handling; subagent bổ sung integration cùng native recovery harness. Phần tích hợp/deploy/live verification hoàn tất trong phiên chính.

## Giới hạn

Đây là operator rotation cho single-node dev deployment, chưa có UI quản lý API key/rotation của key billing, secret manager, MFA/recovery hoặc multi-node coordination. Không nâng binary cũ không hiểu identity boot_; đặc biệt không restore env cũ hay dùng rollback của mốc trước sau khi đã xoay. Lịch sử revoked và idempotency/audit được giữ; chưa có retention tự động.

Quy tắc một active reserved key được thực thi trong các writer của ứng dụng qua advisory lock và startup/status validation, chưa có partial unique index chống writer SQL ngoài luồng. Người có quyền sửa DB/root phải tuân thủ quy trình, không sửa/xóa lịch sử để ép tạo lại khóa. CLI raw không đồng bộ file systemd env; dùng helper cho máy đang chạy. Rotation không hủy ngược request đã được chấp nhận hoặc API key độc lập đã tạo trước đó; helper dừng panel để đóng cửa sổ request trong lúc xoay. Restore trên node sạch và drift audit đầy đủ còn trong backlog.
