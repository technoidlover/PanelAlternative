# Initial Linux agent contract

The API calls a root agent through a group-restricted Unix socket. No arbitrary commands or paths are accepted. Initial support is static websites only; unsupported runtimes are rejected.

POST /v1/accounts/apply JSON:

```json
{"username":"example01","hostname":"example.test","suspended":false,"cpu_percent":100,"memory_bytes":268435456,"tasks_max":64}
```

PUT-style reconciliation: create or update only platform-owned Linux account, home, Nginx vhost and systemd slice. Validate username `^[a-z][a-z0-9]{2,23}$`, DNS hostname (no wildcards), limits (CPU 1..1600; memory 64 MiB..16 GiB; tasks 16..4096). Static traffic in shared Nginx is not per-tenant cgroup-accounted. Disk quota is not yet enforced and must not be advertised as enforced.

POST /v1/accounts/delete JSON: `{"username":"example01"}`. Idempotent, refuse unrelated accounts/directories. Namespaced Linux username is `hp_` + username. Managed root `/srv/hosting-native/accounts`; Nginx vhost prefix `hosting-native-`. Ownership marker is required before deleting an account. No global nginx stop; validate configurations before reload and restore prior file if validation fails. No shell interpolation of user data. Structured argument exec.Command only. Unix socket `/run/hosting-native/agent.sock`, group `hosting-panel`, mode 0660. CLI --socket, --group, --root flags may exist for local tests but production defaults above.

GET /healthz returns JSON. Success operations return JSON `{"status":"applied"}` or `{"status":"deleted"}`; non-2xx failures have `{"error":"..."}` without secrets. Agent should honor HTTP timeouts, serialize mutations and validate requests strictly with unknown fields rejected. Linux-only operations must fail clearly on other OS, while validation tests run cross-platform.

Package ownership: Antigravity owns `internal/node/**` and `cmd/hosting-agent/**` only. Other agents must not write those files during implementation. Use standard library, no third-party dependencies. Add validation/security tests. Do not connect to the development server; deployment is coordinated by the parent agent.
