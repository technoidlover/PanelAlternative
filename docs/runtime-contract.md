# Native runtimes milestone contract

Current override (06/12/2026): all hosting users may manage every supported installed runtime, regardless of package. Tenant self-service and schema 3 supersede historical admin-only/read-only notes below; see [tenant-runtime verification](tenant-runtime-verification.md). Antislop was uninstalled at the owner's request and its historical workflow notes no longer apply.

Parent owns internal/control, cmd/panel, deploy/scripts/docs and integration. Antigravity owns ONLY internal/node/** and cmd/hosting-agent/** for this task. Another agent may own web/**. No SSH or installing packages by delegated agents.

## Apply request additions

Existing static payload remains valid. Extend ApplyAccountRequest with:

```json
{"runtime":"node","runtime_version":"24","node_port":20001,"entrypoint":"server.js"}
```

runtime: empty/static, php, node. PHP version empty or 8.3. Node version empty or 24. Static version must empty. Node node_port in 20000..29999 allocated uniquely by control plane; entrypoint relative path under `<accountDir>/app`, .js/.mjs/.cjs, no parent/dot segments, absolute path, quotes, whitespace, shell chars or symlinks. Defaults server.js. Reject node fields on php/static except zero/empty. Apply user/host/limits validations remain.

Fixed binaries: `/usr/sbin/php-fpm8.3`, `/opt/hosting-native/runtimes/node24/bin/node`. Config root `/etc/hosting-native-runtime/<username>` root-owned, separate from protected panel config. Service `hosting-native-app-<username>.service`, Slice `hosting-native-<username>.slice`. Runtime dir `/run/hosting-native-apps/<username>`. Node uses validated loopback TCP port; PHP Unix socket in runtime dir. Control plane exposes runtime/version/entrypoint/allocated node_port on account. Node port remains reserved even switching away, released only after deletion success. On non-node apply, parent omits node_port/entrypoint.

GET /v1/runtimes (Unix socket): `{data:[{id:"static",version:"",installed:true},{id:"php",version:"8.3",installed:bool},{id:"node",version:"24",installed:bool}]}`. Check fixed executable existence on Linux; non-Linux cannot report php/node installed. No user-provided command/version/paths. Health advertises supported runtime IDs but distinguish installed catalog.

## Lifecycle and safety

- Runtime startup must happen as hp_<username>, no root FPM master. PHP gets a separate FPM master/service per hosting.
- Every app process and child belongs in hosting slice. Native systemd sandbox required: User/Group hosting UID, NoNewPrivileges, empty capabilities, PrivateTmp/Devices, ProtectHome, ProtectSystem=strict, ProtectKernel*, ProtectControlGroups, RestrictSUIDSGID, Proc hiding where supported. Hide other account directories using TemporaryFileSystem over managed root and BindPaths of this account, and verify on real Linux in parent integration. Hide /etc/hosting-native, /run/hosting-native and panel database data. Config must remain readable from separate runtime-config root.
- Network MVP policy loopback-only (IPAddressDeny=any, allow loopback); document outbound external APIs unavailable until per-tenant egress policy exists. Node bind allow only selected IPv4 TCP port with SocketBindDeny/Allow when supported by systemd255.
- PHP socket group hosting primary GID, mode0660, runtime dir0750. Grant Nginx www-data membership in that one hosting group via structured usermod args; never grant hosting user www-data/hosting-panel group. Reload nginx so new workers get memberships. No unrestricted PHP socket modes.
- Per-account writable app/public_html/private dirs owned hosting UID. No arbitrary shell/startup command, no process manager npm as root.
- Validate requested runtime binary BEFORE user/vhost changes. Validate configured entrypoint and root-owned config/unit paths; reject symlink leaves and unsafe path components. Account ownership journal protections stay intact.
- Fresh empty hosting may receive small welcome PHP/Node app so selected runtime really responds. Never overwrite existing content. Nondefault missing entrypoint fails clearly. Default Node server listens HOST=127.0.0.1, PORT env. Welcome responses include runtime and username, no secrets. Create files safely with O_EXCL and proper ownership.
- Runtime switch stops old account service before replacing it, starts desired service if not suspended, and checks active before reporting applied. Keep Nginx syntax validation/rollback. Failed startup must NOT report applied. Failures must not expose raw PHP source.
- All static vhosts explicitly deny PHP-like source extensions; changing PHP→static must not disclose PHP source. PHP serves only existing .php scripts, no path-info or arbitrary file execution; Nginx disable_symlinks applies. Node reverse proxy loopback only, no supplied upstream URL.
- Include account/state/runtime header on vhost (`X-Hosting-Native-Runtime: static/php/node`); parent readiness probe checks desired runtime marker too. Avoid header spoofing by Node upstream: hide corresponding upstream headers.
- Suspend stops runtime as well as returning503. Unsuspend starts it; plan change updates slice. Delete stops/disables/removes only owned app unit and runtime config/dir before user/slice removal; retry works after missing unit/file. Ownership journal remains external until all deletion succeeds.
- Service enablement/boot policy: non-suspended apps enabled for reboot; suspended apps must not run on boot. Tests for transitions and failures. Ensure no side effects if requested binary not installed.

Use standard Go library only in node package. Write meaningful validation/render/lifecycle/rollback tests with fake runner/backend. Existing static tests remain passing. Do not weaken security checks or silently catch startup errors just to pass. Parent installs versions, deploys, runs actual Linux tests and reviews.

## Public API / frontend contract

Parent adds `GET /api/v1/runtimes` on admin (hosting.read), proxy catalog from local agent; `POST /api/v1/hosting-accounts/{id}/runtime` admin scope hosting.runtime, JSON `{runtime,runtime_version?,entrypoint?}`. Idempotency+CSRF/role checks apply; response202 job. Existing hosting create remains static (no new fields required). Switching does not delete application files; UI must say this and not offer arbitrary command or upstream URL.

Account adds runtime(default static), runtime_version, entrypoint, node_port. Frontend detail can select installed runtime, Node entrypoint (default server.js), apply with job polling; user portal shows assigned runtime read-only. Runtime choices from actual catalog, not fake installed claims. Bootstrapped star admins can change runtime; limited keys need hosting.runtime and re-login if existing cookie snapshot lacks newly added scopes.
