# Khảo sát server phát triển

Ngày khảo sát: 02/12/2026. Kết nối SSH key tới `root@150.95.105.71` thành công.

| Hạng mục | Quan sát trước triển khai |
| --- | --- |
| OS | Ubuntu 24.04.5 LTS, x86_64 |
| Kernel | 6.8.0-151-generic |
| CPU | 4 vCPU |
| RAM | Khoảng 3.8 GiB |
| Swap | 2 GiB |
| Disk | ext4 khoảng 50 GiB; khoảng 42 GiB trống |
| Root mount | rw,relatime; chưa bật filesystem quota |
| systemd | 255 |
| cgroups | v2; cpu, cpuset, io, memory, hugetlb, pids, rdma, misc |
| Dịch vụ trước triển khai | SSH, fail2ban, cron, NTP và dịch vụ hệ thống |
| Web/database trước triển khai | Chưa phát hiện Nginx/PostgreSQL đang cài hoặc listen |
| UFW | Active, cho phép OpenSSH; chưa mở web/panel |
| /srv và /opt | Không thấy dữ liệu ứng dụng trong lần khảo sát |

Chưa xác nhận PTR, domain production, SMTP outbound, licensing database hoặc khả năng chịu tải. Đây không phải chứng nhận máy không có dữ liệu ở mọi đường dẫn.

Topology phát triển ban đầu: control plane, PostgreSQL nội bộ, agent và Nginx trên cùng máy. Panel chỉ bind loopback trên 2087/2083, truy cập qua SSH tunnel; không thay đổi UFW hoặc cấu hình SSH.

Không cài đồng thời SQL Server, MongoDB và mail stack ở bước đầu vì giới hạn RAM. Các dịch vụ đó vẫn thuộc phạm vi kế hoạch, cần thử nghiệm/tách node theo milestone.
