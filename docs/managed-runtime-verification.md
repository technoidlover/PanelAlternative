# Java và .NET native

Ghi nhận mốc runtime trước đây. Server hiện đã thêm HTTP domain aliases; dùng deploy-domains.sh và xem [domains-verification.md](domains-verification.md) khi cập nhật node hiện tại. Các giới hạn runtime bên dưới vẫn áp dụng.

Đã triển khai mốc native-managed-runtime-foundation ngày03/12/2026 trên server phát triển150.95.105.71; chưa phải hoàn tất toàn bộ panel. Hợp đồng chi tiết: [managed-runtime-contract.md](managed-runtime-contract.md).

## Phạm vi

Java21 chạy runnable JAR trong app/; .NET10 chạy framework-dependent publish cho net10.0, gồm DLL, runtimeconfig.json, deps.json và assets cần thiết. Upload các file bằng file manager trước khi chọn runtime. Agent không build source, restore dependency hoặc chạy compiler; ứng dụng luôn chạy bằng UID hosting. Các runtime static/PHP8.3/Node24 tiếp tục được hỗ trợ.

File manager vẫn giới hạn8MiB mỗi file/32MiB tổng tệp qua API, độc lập với quota gói. JAR hoặc publish lớn hơn cần cơ chế upload/deploy tiếp theo; chưa có SFTP/chunk upload. Working directory là app/; nếu artifact ở subdirectory, ứng dụng cần cấu hình đường dẫn content/config phù hợp. Không tự nhận diện framework, đổi target framework hoặc tạo welcome JAR/DLL.

Chọn Java21/.NET10 theo runtime có thể cài native trên Ubuntu24.04 của server. Microsoft ghi .NET10 là LTS; .NET6 và8 đã hết hỗ trợ vào thời điểm kiểm tra. Catalog mốc này chỉ có .NET10, không tuyên bố chạy tất cả ứng dụng6+ hoặc tự chuyển ứng dụng cũ lên major mới. Nguồn: [.NET support policy](https://dotnet.microsoft.com/en-us/platform/support/policy/dotnet-core), [Ubuntu installation](https://learn.microsoft.com/en-us/dotnet/core/install/linux-ubuntu-install), [Java21 launcher](https://docs.oracle.com/en/java/javase/21/docs/specs/man/java.html), đã truy cập ngày03/12/2026.

## API và lifecycle

POST /api/v1/hosting-accounts/{id}/runtime cần hosting.runtime. Java body {"runtime":"java","runtime_version":"21","entrypoint":"app.jar"}; .NET {"runtime":"dotnet","runtime_version":"10.0","entrypoint":"App.dll"}. Version/entrypoint được mặc định nếu không gửi. Subdirectory tương đối hợp lệ; không nhận command, args hoặc đường dẫn binary tùy ý. Port node_port được giữ vì tương thích API, nay dùng chung cho Node/Java/.NET; cấp20000..29999 trong transaction, giữ khi chuyển static/PHP, chỉ trả sau xóa thành công.

GET /api/v1/runtimes lấy trạng thái cài đặt thật. Agent chỉ probe fixed binary của operator, không chạy file khách hàng dưới root. Java ứng dụng đọc HOST/PORT; .NET có ASPNETCORE_URLS trỏ loopback port đã cấp. Cả hai dùng per-user service/slice, sandbox filesystem và tmp chung volume quota. Network chỉ loopback như các runtime hiện tại; chưa có build/deploy workflow hoặc egress Internet.

## Cài đặt và triển khai

deploy/install-managed-runtimes-dev.sh cài openjdk-21-jdk-headless, dotnet-sdk-10.0 và aspnetcore-runtime-10.0 từ Ubuntu apt. JDK/SDK phục vụ operator tạo fixture kiểm thử; không mở build API cho tenant. Server đã cài Java21.0.13.1, ASP.NET10.0.15, SDK10.0.115. Java path /usr/lib/jvm/java-21-openjdk-amd64/bin/java; dotnet /usr/bin/dotnet → /usr/lib/dotnet/dotnet. Log /opt/hosting-native/managed-runtime-install.log.

Build/upload panel.managed và hosting-agent.managed rồi dùng deploy/deploy-managed-runtimes.sh, cùng frontend tương ứng. Script giữ yêu cầu volume quota, migrate trước thay binary và kiểm tra catalog sau khởi động. Không dùng script/binary trước quota để cập nhật node hiện tại.

## Kiểm chứng Linux và giao diện

Go test ./... và go vet ./... pass. Trên Linux, control46 và node78 top-level tests pass, gồm migration constraint3-runtime cũ/replay, payload/port Java→.NET, hai tenant không trùng port, scope và binary unavailable không sửa trạng thái. Probe Java/.NET không nhận502/503/504 là ready; test chờ upstream hoạt động. Root Linux artifact tests kiểm tra missing/directory/symlink/parent-symlink/hardlink/foreign UID/FIFO, bounded version parsing và sandbox unit. Logs control-managed-tests.log và node-managed-tests.log trong /opt/hosting-native.

scripts/smoke-managed-runtimes-linux.py do Antigravity xây dựng, parent review và chạy thật:9 nhóm pass. Hai hosting tạo riêng chạy đồng thời Java21 và ASP.NET10 qua Nginx, đúng UID/cgroup, port loopback riêng, không đọc hosting khác/panel.env hoặc kết nối Internet. Trusted Java/C# source trong tempfile operator được compile ngoài account; NuGet feeds được clear, dùng reference packs đã cài. Không chạy compiler hoặc customer artifact dưới root trong agent.

E2E kiểm tra missing JAR, symlink/hardlink và .NET DLL thiếu companion files không đạt ready; .NET companion lỗi bị runtime/startup probe từ chối, không phải agent parse tất cả publish metadata. Negative jobs giữ nguyên5 lần retry/backoff. /tmp và /var/tmp cùng account tmp, ghi2MiB tăng usage. Đổi alt.jar rồi Java→.NET→Node→static xác nhận PID đổi/process cũ dừng, port được giữ, static không lộ JAR/DLL. Suspend admin/billing và disk_over_limit độc lập dừng/mở .NET, xóa dọn units/config/Linux users/port. Log /opt/hosting-native/managed-runtime-smoke.log; hai fixture hosting đã dọn.

Frontend34 tests và TypeScript/Vite build pass. Báo cáo web/output/playwright/managed-runtime-review.md dùng mock rõ ràng, bao gồm loading/error/retry, permissions, payload, keyboard và mobile. Kiểm tra riêng trên server thật bằng Edge/SSH tunnel: tạo uimrt01, catalog5 runtime thật, .NET default App.dll, Java default app.jar; upload ui-app.jar bằng UI và apply Java21 thành công. HTTP thực trả app=java-ui cùng UID/PID không phải root. User qua one-time link chỉ xem runtime, không có selector và fragment được xóa. Desktop/mobile đã xem ảnh output/playwright/managed-live-desktop.png, managed-live-mobile.png; mobile innerWidth=scrollWidth=390.

Browser đã đóng, SSH tunnel đã dừng, key thử nghiệm đã revoke và file secret tạm đã xóa. Hosting UI và JAR operator đã xóa. SHA-256 panel/agent/index.html trên server khớp bản local.

deploy/verify-managed-runtimes-dev.sh cung cấp Linux tests và smoke PHP/Node/quota/managed tuần tự, giữ nghỉ60 giây giữa suite để không nới rate limit. Bash syntax đã kiểm tra; các lệnh test/smoke được chạy trực tiếp như mô tả tại đây. Không chạy lặp toàn bộ chỉ để kiểm tra wrapper.

## Hồi quy và trạng thái cuối

Smoke PHP8.3/Node24 và quota8 nhóm đã chạy lại trên cặp binary mới và đều pass. Runtime fixture cũ từng yêu cầu đúng3 runtime installed, nên dừng ở catalog khi Java/.NET xuất hiện; đã cập nhật assertion chấp nhận hai runtime mới hợp lệ nhưng vẫn bắt buộc static/PHP/Node, rồi chạy lại toàn bộ suite. Không bỏ test runtime, scope hoặc quota. Logs /opt/hosting-native/managed-regression-runtimes.log và managed-regression-quota.log.

Hồi quy xác nhận PHP/Node CRUD HTTP/sandbox/plan/suspend/delete; kernel EDQUOT bytes/inodes, tmp accounting, downgrade khóa web/app/DB, monitor tự phục hồi riêng disk_over_limit và clear UID quota trước user deletion. Mỗi suite dọn hai hosting riêng; fixture plans quota được dọn về catalog basic/business. Các phần database/file manager không đổi API trong mốc này; bộ managed smoke dùng file API thật để upload/delete artifact và kiểm tra quota recovery.

Kiểm tra cuối: không còn hosting active, Linux users hp_, DB roles/databases hoặc manifests của fixture; repquota chỉ còn UID0 cho volume metadata, không còn tenant quota usage/limits. Catalog chỉ basic/business. Panel/agent/Nginx/MariaDB/tenant PostgreSQL đang active, agent health xác nhận5 runtimes và disk_quota_enforced=true. Không reboot server hoặc mở public panel trong mốc này.
