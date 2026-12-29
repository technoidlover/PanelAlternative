# Admin password authentication

Admin password login is available on the admin HTTPS listener (default port 2087). Operators create and recover identities with `panel --admin-user`; there is no public admin provisioning or disable endpoint. Hosting-user passwords on port 2083 remain separate. Schema 2, the matching binary, and frontend are deployed; native HTTPS lifecycle checks passed. See [verification status](admin-password-verification.md).

## Identity and authority

An admin username matches `^[a-z][a-z0-9_-]{2,31}$`: 3–32 lowercase ASCII characters, starting with a letter. It is a control-plane identity, not a contact email, hosting username, Linux login, or SSH credential.

Creation allocates an `adm_` identity and a unique private `admkey_` backing API-key identity. Only the digest of its random secret is stored; the secret is never returned. The backing key is global, initially has scope `*`, permits IPv4/IPv6 clients, and has no expiry. Password login and subsequent sessions still check its live revocation, expiry, scopes, and applicable address policy. Password login requires a global source key with `panel.login` authority.

This private identity is distinct from the reserved bootstrap/root API key. An admin named `root` would still be an ordinary password admin; its name grants no special bootstrap or OS authority. Password admin reset/disable does not rotate bootstrap, change its configuration, or revoke sessions and login links issued independently by bootstrap or another API key. Bootstrap rotation remains a separate [operator procedure](bootstrap-rotation-verification.md).

## Operator stdin JSON

Run the matching `panel` binary with the intended `DATABASE_URL` already supplied through the operator's protected environment. Database permissions authorize this operation; an HTTP API key is not an input. The command checks schema compatibility before reading the request, performs one operation, writes metadata JSON, and exits. Do not combine `--admin-user` with `--migrate`, `--schema-status`, `--bootstrap-status`, or `--rotate-bootstrap`.

Input is exactly one JSON object, at most 8192 bytes. Unknown fields, malformed JSON, and trailing JSON values fail. Successful output contains only `username`, `enabled`, `revision`, and `updated_at`; no password, password hash, backing-key secret, or session token is returned. Errors exit nonzero and use generic messages. A missing username's status is an error, not a synthetic revision-zero record.

The following POSIX-shell examples use deliberately synthetic passwords. Replace them through a protected stdin producer for real use; do not put real passwords in command arguments, shell history, tickets, or logs. No commands below were executed against a deployed database for this documentation.

### Status

```sh
printf '%s\n' '{"operation":"status","username":"ops_admin"}' | panel --admin-user
```

Omit `expected_revision` and `password` for status. It reads metadata without changing the identity. For example, after creation the output has this shape (timestamp is illustrative):

```json
{"username":"ops_admin","enabled":true,"revision":1,"updated_at":"2026-12-06T00:00:00Z"}
```

### Create

```sh
printf '%s\n' '{"operation":"set","username":"ops_admin","password":"Synthetic-Only-Admin!2026","expected_revision":0}' | panel --admin-user
```

`expected_revision: 0` creates an absent identity at revision 1. It fails if that username already exists. Creation is serialized per username, so concurrent creates cannot silently overwrite each other.

### Reset or re-enable

Read status first and use the exact returned revision. If it is 1:

```sh
printf '%s\n' '{"operation":"set","username":"ops_admin","password":"Synthetic-Only-Rotated!2026","expected_revision":1}' | panel --admin-user
```

Success enables the identity, advances the revision to 2, clears failed attempts and lockout, and revokes its entire session/login-token lineage. The operator does not need the old password. `set` also re-enables a disabled identity using its current revision; it does not recreate the username at revision zero.

### Disable

Continuing the example at revision 2:

```sh
printf '%s\n' '{"operation":"disable","username":"ops_admin","expected_revision":2}' | panel --admin-user
```

Success returns disabled metadata at revision 3, clears the password hash and lockout state, and revokes the identity's session/login-token lineage. Omit `password`. The identity and private source key remain stored; this is not deletion. Disable requires an existing identity and a positive expected revision.

`set` accepts expected revisions from 0 through 2147483645; `disable` accepts 1 through 2147483645. Every accepted mutation advances the revision. A stale revision fails without changing the credential. After an interrupted or ambiguous response, inspect status before deciding the next action; replaying the old revision is not an idempotent success. Revision 2147483646 cannot be advanced by these operations.

## Passwords and browser behavior

Passwords must be 16–128 bytes of non-space printable ASCII (bytes 33–126). There is no trimming or normalization. Stored verifiers use Argon2id v19 with 65536 KiB memory, 3 iterations, parallelism 1, a random 16-byte salt, and a 32-byte digest:

```text
$argon2id$v=19$m=65536,t=3,p=1$<raw-base64-salt>$<raw-base64-digest>
```

Verification uses strict parsing and constant-time digest comparison. Invalid, unknown, disabled, or blocked credentials use dummy verification work and a generic `401 invalid username or password` response. The shared hashing budget allows two concurrent KDF operations per process; exhaustion returns HTTP 503 with `Retry-After: 1`.

Five failed credential checks lock the identity for 60 seconds. Requests during the lock do not extend it. A failure after expiry starts a fresh counter at one; successful login clears the counter and lock. Wrong current-password checks during self-change also count. The admin password login/change routes share an additional in-memory limit of 10 requests per client IP per minute, alongside the existing browser/request limits. Rate rejection returns 429; it is separate from the persistent credential lockout. Operator reset/disable clears the persistent lockout state.

`POST /api/v1/browser/admin-password-login` accepts `{"username":"ops_admin","password":"Synthetic-Only-Admin!2026"}` on the admin listener. It requires same-origin HTTPS and `Content-Type: application/json`. Success returns admin username, scopes, and CSRF metadata, and sets a 30-minute `__Host-hn_admin` cookie with Secure, HttpOnly, Path=/, and SameSite=Strict. The browser cookie is not a Bearer token and does not authenticate as a hosting user on port 2083.

An authenticated password-admin browser session can read its own metadata at `GET /api/v1/browser/admin-password`. To change its own password, send `POST /api/v1/browser/admin-password` with `{"current_password":"Synthetic-Only-Admin!2026","new_password":"Synthetic-Only-Rotated!2026"}`, the same-origin JSON request, and a valid `X-CSRF-Token`. This self-service operation uses the authenticated identity, not an operator `expected_revision` field. API-key sessions cannot use it to manage a password identity. Success advances the revision, clears lockout, revokes all descendants including the caller, clears the admin cookie, and returns 204. Sign in again; after an ambiguous response, try the new password rather than automatically resubmitting the change.

MFA, email recovery, and self-service recovery are not implemented. Recovery is an operator reset. Admin panel passwords do not set Linux, SSH, database, mailbox, or hosting-user passwords.

## Transitive lineage and revocation

The admin identity and revision travel with all derived sessions and login tokens, not just the initial admin cookie. This includes admin login links, tenant login links minted by the admin, exchanged admin/tenant browser sessions, and tenant Bearer sessions obtained through token exchange. Deriving another link from an admin descendant retains the same identity/revision.

Operator set/reset, operator disable, and successful browser self-change delete every session and login-token row carrying that admin identity in the same transaction as the credential change and audit entry. Live identity/revision checks also reject stale descendants inserted by a racing request after deletion. Token exchange cannot shed the lineage. Changing the password does not retroactively undo completed actions or revoke independent API keys previously created by the admin.

Independent bootstrap/API-key sessions, another admin identity's descendants, and direct tenant-password sessions retain their own authority. A private source key's revocation/expiry or narrower live scope policy also constrains its descendants. Do not infer that password lockout alone revokes existing sessions; lockout gates credential verification, while revision changes/disable perform lineage revocation.

## Schema 2 upgrade and rollback boundary

The registry contains frozen version 1 `native-panel-baseline` plus version 2 `admin-password-auth`. Migration 2 creates `admin_users`, with a unique source-key foreign key to `api_keys`, and adds nullable `admin_user_id`/`admin_revision` lineage columns and constraints to `sessions` and `login_tokens`. Startup checks the v1 column contract and, once version 2 is applied, the admin column contract. Migration does not automatically create a password admin or assign an admin identity to legacy credentials.

For an operator-planned upgrade using the new binary and the correct protected `DATABASE_URL`:

```sh
panel --schema-status
# A valid v1 database reports current_version=1, required_version=2,
# compatible=false, pending=[2], and exits nonzero.
panel --migrate
panel --schema-status
# Success requires current_version=2, required_version=2,
# compatible=true, pending=[], and exit zero.
```

Normal startup and `--admin-user` fail while migration 2 is pending; they do not apply it automatically. The migration runner applies pending DDL and ledger writes in one transaction under its advisory lock. Repeat migration leaves already applied SQL and timestamps alone. Legacy credential values and existing source keys are preserved. The tests that delete a ledger simulate older fixtures only: operators must not delete or edit ledger rows to force adoption or rollback.

Plan a maintenance window and a protected, restorable database backup before applying this upgrade. **Once version 2 commits, the old version-1 binary is incompatible:** it rejects ledger version 2 even though the SQL changes are additive. Copying back the old executable, or using an older binary-only rollback script, is insufficient. There is no down migration. A rollback requires a separately planned restore of a consistent pre-v2 database and matching binary/configuration, with explicit treatment of writes made since the backup. A failed migration transaction rolls back its own batch; that does not provide rollback after a successful commit. Do not keep a v1 process running against the upgraded database as a compatibility strategy.
