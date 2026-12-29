# API mốc static-hosting-foundation

Database self-service 06/12/2026: catalog engine và mutation database/DB user có trên cả 2087/2083; scope hosting.databases/hosting.database_users, tenant chỉ thao tác own account/DB/user. Password sessions có thêm hai capability; SSO snapshot/live ceiling giữ nguyên. Backup mutation vẫn admin-only. Xem [kiểm chứng và giới hạn](whm-database-verification.md).

Runtime self-service 06/12/2026: `GET /api/v1/runtimes` (`hosting.read`) và `POST /api/v1/hosting-accounts/{id}/runtime` (`hosting.runtime`) có trên cả cổng admin/user. User chỉ đổi hosting của mình; mọi gói dùng toàn bộ runtime hỗ trợ đã cài trên node. Mutation trả 202/job, cần idempotency và CSRF nếu dùng cookie. Xem [hợp đồng và kiểm chứng hiện tại](tenant-runtime-verification.md).

Tài liệu cho API static ban đầu. Browser auth, URL auto-login hiện đã có; phần mô tả "chưa có frontend" bên dưới là trạng thái lịch sử, được thay thế bởi `docs/browser-api.md`.

VPS hiện có public HTTPS: admin `https://hostingmail.minhtech.com.vn:2087`, user `https://hostingmail.minhtech.com.vn:2083`, chứng chỉ Let's Encrypt. Đường operator localhost2087/2083 qua tunnel giữ chứng chỉ dev, xác minh bằng CA dev trên server. Không bỏ kiểm tra TLS cho tích hợp. Xem [public panel](public-panel-verification.md).

Header cho API được bảo vệ:

```http
Authorization: Bearer <api-key-or-session>
Content-Type: application/json
```

Không tin `X-Forwarded-For`/`X-Real-IP` từ caller. IP allowlist hiện xét địa chỉ socket trực tiếp; chưa cấu hình reverse proxy.

## API admin

| Method | Path | Scope |
| --- | --- | --- |
| GET | `/healthz` | Public, kiểm tra DB và role |
| GET | `/api/v1/me` | `hosting.read` |
| GET | `/api/v1/plans` | `plans.read` |
| GET | `/api/v1/hosting-accounts` | `hosting.read` |
| GET | `/api/v1/hosting-accounts/{id}` | `hosting.read` và ownership |
| PATCH | `/api/v1/hosting-accounts/{id}/contact` | Global `hosting.modify`; email/expected_email, Idempotency-Key; xem account-contact-verification.md |
| POST | `/api/v1/hosting-accounts` | `hosting.create`, global key |
| POST | `/api/v1/hosting-accounts/{id}/change-plan` | `hosting.change_plan` |
| POST | `/api/v1/hosting-accounts/{id}/suspend` | `hosting.suspend` |
| POST | `/api/v1/hosting-accounts/{id}/unsuspend` | `hosting.suspend` |
| POST | `/api/v1/hosting-accounts/{id}/reconcile` | `hosting.create` |
| DELETE | `/api/v1/hosting-accounts/{id}` | `hosting.delete` |
| POST | `/api/v1/hosting-accounts/{id}/login-links` | `hosting.autologin` |
| GET | `/api/v1/jobs/{id}` | `hosting.read` và ownership |
| POST | `/api/v1/api-keys` | `keys.manage`, global key |
| DELETE | `/api/v1/api-keys/{id}` | `keys.manage`, global key |

`*` cấp mọi scope trong mốc hiện tại. Thao tác lý do `admin_suspended` còn yêu cầu `hosting.admin_suspend`. Key billing chỉ nên được cấp scope cần thiết và không có quyền đó.

### Tạo hosting

```http
POST /api/v1/hosting-accounts
Idempotency-Key: order-example-0001

{"username":"shop01","email":"owner@example.com","plan_name":"basic","hostname":"shop01.example.com"}
```

Username 3–24 ký tự chữ thường/số, bắt đầu bằng chữ. Email có thể trùng giữa nhiều hosting. Hostname DNS ASCII nhiều label, không wildcard hoặc IP literal. Chưa có xác minh quyền sở hữu domain/SSL website; không mở API này cho caller không tin cậy.

Mutation hosting yêu cầu `Idempotency-Key` dài 8–128 ký tự. Scope key + idempotency key xác định request; fingerprint gồm method/path/body nguyên bản. Retry phải gửi lại cùng body bytes. Body khác trả `409`. Việc thay body nhưng giữ JSON nghĩa tương đương vẫn có thể conflict do khác byte.

Response `202` chứa `job_id`, `account_id` và `status: accepted`; replay hiện chỉ bảo đảm cùng `job_id`. Poll `GET /api/v1/jobs/{id}` tới `succeeded` hoặc `failed`. Job thành công sau agent và bước xác nhận trạng thái vhost HTTP. Lỗi chưa thành công được retry tối đa 5 lần với backoff; mất worker được lấy lại sau lease.

### Đổi gói và khóa/mở

Đổi gói: `{"plan_name":"business"}`. Hiện chỉ có hai gói seed; chưa có API sửa gói hoặc disk over-limit downgrade.

Suspend/unsuspend: `{"reason":"billing_suspended"}` hoặc `{"reason":"admin_suspended"}`. Hai lý do độc lập. Hosting có restriction còn lại tiếp tục trả 503. Panel/API user vẫn đọc được trạng thái hosting.

Chỉ một job đang chạy/đợi trên hosting; mutation đồng thời khác trả `409` để caller retry sau. Lỗi apply có thể dùng reconcile với idempotency key mới. Xóa thất bại giữ `deleting`; chỉ cho retry DELETE để tránh phục hồi nhầm hosting đang xóa.

Account đã xóa được giữ như tombstone phục vụ audit; username và hostname hiện vẫn được giữ duy nhất. Chính sách tái sử dụng tên sẽ được bổ sung trước production.

### API key

```json
{"name":"billing","scopes":["plans.read","hosting.read","hosting.create","hosting.change_plan","hosting.suspend","hosting.delete","hosting.autologin"],"cidrs":["203.0.113.10/32"],"expires_at":"2027-01-01T00:00:00Z"}
```

Response `201` trả `id` và `secret` đúng một lần; server chỉ lưu hash. Không thể cấp scope mà key hiện tại không có. CIDR allowlist bắt buộc. `account_id` tùy chọn; key gắn hosting hiện chỉ được cấp `hosting.read`.

Bootstrap key chỉ dùng từ loopback; ID bootstrap và namespace boot_ không revoke qua API. Không đổi env rồi kỳ vọng tự rotate DB. Đã có operator CLI/stdin và root-only journal đồng bộ DB/config; xem [quy trình và kiểm chứng rotation](bootstrap-rotation-verification.md). Key/session/link từ ID cũ bị thu hồi; API key độc lập được giữ nguyên.

## API user và auto-login

Port 2083 chỉ chấp nhận credential gắn hosting, không chấp nhận global admin key.

Admin tạo token qua `POST .../{id}/login-links`. Hiện response là dữ liệu tích hợp, gồm `login_token`, `expires_in: 60`, `exchange_path` và `port: 2083`; **chưa có frontend hoặc URL trình duyệt hoàn chỉnh**.

Exchange không cần Bearer:

```http
POST /api/v1/sessions/exchange

{"token":"<login_token>"}
```

Response `201`: `access_token`, `token_type: Bearer`, `expires_in: 1800`, `account_id`. Token ban đầu chỉ dùng một lần kể cả request đồng thời. Session dùng cho `/api/v1/me`, đọc hosting của mình và job của mình. `DELETE /api/v1/session` thu hồi session hiện tại.

Session khác tenant trả `404` cho tài nguyên không thuộc quyền. Xóa hosting thu hồi session, login token và key gắn hosting. Auto-login admin, browser cookie/MFA/OAuth chưa triển khai.

## Lỗi và giới hạn

Lỗi JSON gồm `code` và `error`. Các mã thường gặp: 400 input, 401 credential, 403 scope/IP, 404 ownership/not found, 409 concurrency/idempotency, 429 rate limit, 500 lỗi nội bộ. `X-Request-ID` có trên response.

Rate limit cơ bản: 120 request/phút theo nguồn IP và credential; login exchange giới hạn riêng theo IP. Danh sách hosting hiện tối đa 200 bản ghi, chưa có pagination hoàn chỉnh. Mutation JSON giới hạn 16 KiB, không nhận unknown fields.

Không gửi API key hoặc token vào URL/log. Scope, quota và TLS cần được kiểm thử lại khi bổ sung proxy hoặc public gateway.

# PostgreSQL credential API extension — 05/12/2026

`GET /api/v1/hosting-accounts/{id}/database-users` requires `hosting.read`; hosting users may read only their account. Mutations require global admin credentials and the independent scope `hosting.database_users`, including browser CSRF/Origin protections. Tenant-bound keys cannot mutate credentials.

`POST .../database-users` accepts `{database_id,name,password}`. `POST .../database-users/{user_id}/password` accepts `{expected_revision,password}`. `DELETE .../database-users/{user_id}` accepts `{expected_revision}`. All mutations require `Idempotency-Key`, return 202/job_id and reconcile asynchronously. GET never returns passwords or verifiers. Credentials target PostgreSQL or MariaDB according to the assigned database. PostgreSQL uses private socket5433/SCRAM; MariaDB uses `/run/mysqld/mysqld.sock` and mysql_native_password, with fixed table/DDL privileges. GET adds mariadb_socket/mariadb_authentication and capabilities.mariadb while retaining PostgreSQL metadata. Limits10 present/40 historical apply to the whole account across engines. See [PostgreSQL contract](database-users-verification.md) and [MariaDB extension](mariadb-users-verification.md).

# Local database backup API extension — 05/12/2026

`GET /api/v1/hosting-accounts/{id}/database-backups` requires hosting.read and enforces tenant ownership. Global admin mutations require the independent scope hosting.database_backups, Idempotency-Key and existing browser CSRF/Origin checks. POST collection accepts `{database_id,label}`; POST `/{backup_id}/restore` accepts `{name}` for a fresh same-engine DB; DELETE `/{backup_id}` has no body. All mutations return202/job_id. GET metadata includes status/size/SHA256 but no filesystem path or archive content. Source deletion does not remove its backup; hosting deletion removes all local archives. No download, uploaded SQL import or overwrite restore. See [current scope, limits and verification](database-backups-verification.md).

# Tenant panel password extension — 05/12/2026

`GET /api/v1/hosting-accounts/{id}/panel-password` requires hosting.read and enforces tenant ownership. Global admin POST accepts `{expected_revision,password}`; DELETE accepts `{expected_revision}`. Both need the independent scope hosting.panel_passwords and Idempotency-Key, use synchronous200 metadata responses, and revoke all tenant sessions/unconsumed login links. GET never returns a password/verifier. Credential mutations remain possible while node jobs run, except deleting/deleted accounts. Passwords are16–128 printable ASCII characters without spaces and are never normalized. Browser login/self-change require HTTPS/same-origin JSON; self-change additionally needs the current password and session CSRF. See [exact contract](panel-password-contract.md), [browser endpoints](browser-api.md) and [verification](panel-password-verification.md).

