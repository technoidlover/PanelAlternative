# Admin password verification — 2026-12-06

Status: deployed and verified. Native PostgreSQL verification passed all 148 top-level test groups with no skips; five migration CLI checks, eight native HTTPS smoke groups, external trusted-HTTPS checks, and direct browser checks passed. See the [operator contract](admin-password-auth.md).

## Local Go checks — PASS

`go test ./...`, `go test ./internal/control`, and `go vet ./...` passed. PostgreSQL-dependent tests skip when `TEST_DATABASE_URL` is unset; the native PostgreSQL run below executed with a test database and no skips.

## Local web checks — PASS

From `web/`, `npm test` passed 135 tests. `npm run build` passed TypeScript checking and the Vite production build.

## Direct browser verification — PASS

Microsoft Edge through Playwright CLI verified Meridian and Jupiter at 1440×1000 and 390×844 against the local app and isolated synthetic API fixture at `127.0.0.1:5257`, without production credentials. Login, password settings, and expanded API-key inputs fit both viewports without horizontal overflow. API-key and one-time-token forms start collapsed; the API-key disclosure opens with Enter and closes by pointer. Failed login clears the password and hides backend error text.

Across all four theme/viewport combinations, password metadata matched the session identity. Self-change sent exactly one POST with current/new passwords and valid CSRF, without an idempotency key. A 204 cleared the local session and password state directly, returned to login, and issued zero logout DELETE requests; login with the new synthetic password succeeded.

Jupiter mobile also passed the uncertain-503 case: inputs cleared and became disabled, no automatic retry occurred, backend text stayed hidden, and guidance offered login with the new password. An API-key admin session displayed no password section and made no password-metadata request. Browser storage contained only `hosting-native.theme.v1`; sessionStorage was empty. No JavaScript exceptions occurred; fixture 401/503 console responses were expected. A nonblocking browser password-manager hint noted the change form's missing username input; the username is displayed in metadata.

Artifacts: `.local/admin-password-browser-report.md`, `.local/admin-password-browser-result.json`, `.local/admin-password-browser-check.log`, and 18 screenshots under `.local/admin-password-browser/`. The fixture/browser were stopped after verification. These checks validate frontend behavior against a synthetic API; native backend lifecycle results are recorded separately below.

## Native PostgreSQL verification — PASS

The full native control test binary passed **148 top-level test groups, zero skips**. It ran as `hostingpanel` with the following environment and command:

```sh
TEST_DATABASE_URL='postgresql:///hosting_panel_test?host=/var/run/postgresql&user=hostingpanel' /opt/hosting-native/bin/control-admin-password.test -test.v
```

Log: `/opt/hosting-native/admin-password-control-test.log`. Integration fixtures use isolated random schemas in `hosting_panel_test`.

| Area | Test source and coverage |
| --- | --- |
| Provisioning and revisions | `internal/control/admin_password_test.go`: operator create/reset/disable, metadata, stale revision rejection, concurrent create with one winner, disabled hash clearing. |
| Login and isolation | Same file: admin login/cookie, scoped mutation, user-port and Bearer boundaries, identity isolation, source-key policy, generic failures, lockout and expiry. |
| Browser self-change | Same file: Origin/CSRF/current-password checks, caller-session recheck, revision/hash recheck after verification, caller revocation, replay failure. |
| Transitive lineage | `TestIntegrationAdminPasswordDerivedLineageAndRootIsolation`: admin and tenant links/exchanges inherit identity/revision; reset invalidates initial and derived sessions, pending links, and stale late-issued tokens, while independent root and tenant-password access remains valid. |
| Frozen baseline and registry | `internal/control/admin_migrations_test.go`: exactly two named registry entries and a pinned normalized v1 SHA-256 checksum. The registry assertion itself runs without PostgreSQL. |
| Real v1 upgrade | `TestIntegrationMigrationUpgradesRealV1`: initialize only frozen v1 in an empty schema; report required version 2/pending `[2]`; reject startup; migrate without changing legacy account/catalog, password credentials, source keys, sessions, tokens, or v1 ledger timestamp. |
| Admin schema and replay | Same file: reject missing/type/nullability drift in new columns; preserve admin data when adopting a fixture with its ledger removed; detect v2 SQL replay with an optional-index marker. |
| Runner safety | `internal/control/migrations_integration_test.go` and `migrations_safety_test.go`: synthetic versions append after the registry, concurrent exactly-once application, atomic batch rollback/retry, read-only status, name/hash mismatch, obsolete/future/gapped ledgers, CRLF checksums, column drift, lock cancellation, and explicit READ COMMITTED isolation. |

The test suite's missing-ledger fixtures are synthetic adoption scenarios and do not authorize removing a real migration ledger. A local run without `TEST_DATABASE_URL` can still skip PostgreSQL tests; it is distinct from the completed native run above.

## Native operator CLI verification — PASS

Five native CLI checks passed using:

```sh
python3 deploy/verify-migrations-dev.py
```

Log: `/opt/hosting-native/admin-password-cli-test.log`. See [operator stdin JSON and revision examples](admin-password-auth.md). CLI verification is separate from the native HTTPS lifecycle smoke run.

## Deployment verification — PASS

Schema version 2, its matching backend binary, and the frontend are deployed. Both public panel ports (2087 admin and 2083 hosting user) serve trusted HTTPS.

| Evidence | Result |
| --- | --- |
| Schema and binary | Schema 2 and matching binary deployed. |
| Frontend JavaScript | `index-Cr5K_H2E.js` deployed. |
| Frontend CSS | `index-TuzU4WyB.css` deployed. |
| Backup | Root-only backup at `/opt/hosting-native/backups/admin-password-20261206T011826Z`. |
| Existing application data | Existing-row digests preserved; comparisons strip only the newly added nullable columns. This is data-preservation evidence, not an identical-schema claim. |
| Password identity | Independent admin username `admin` created privately, with its own private backing identity. No password or private key is recorded here. |

The root-only backup is evidence of backup creation, not a completed restore rehearsal. The schema-2 rollback boundary still applies: the v1 binary rejects the committed v2 ledger, so binary-only rollback is incompatible. A rollback needs a planned consistent database/binary/configuration restore; no down migration is available.

## External trusted-HTTPS verification — PASS

External checks over trusted HTTPS passed real username/password login for the privately provisioned `admin` identity, session reload, server-status access, cross-port isolation, and CSRF protection. Existing API-key access and the user test remained unaffected.

## Design review

AGY reviewed the private design record `.local/agy-admin-password-review.json` without source access. The review was a design assessment, not a source-code audit. Addressed items include denying direct API-key authentication for internal backing identities, preserving and validating transitive lineage, enforcing cross-role boundaries, and documenting schema-2 forward recovery and the incompatible binary-only rollback boundary.

## Native HTTPS lifecycle smoke — PASS

`python3 deploy/verify-admin-password-dev.py` completed against the deployed service with eight PASS groups. It verified malformed/oversized/trailing/stale operator input rejection, secure cookie and own-metadata boundaries, cross-role/Bearer and CSRF/Origin enforcement, and a real temporary plan mutation with idempotent replay backed by the admin's private principal FK. Self-change returned204 and cleared the caller cookie. Self-change, exact-revision operator reset, and disable each removed initial/derived admin sessions, tenant browser/Bearer sessions, and unconsumed login links. Independent bootstrap access and the selected hosting remained intact.

Cleanup disabled the random fixture admin, cleared its verifier, retired its temporary plan, and logged out the root smoke session. Immutable audit/plan/idempotency history remains; the persistent `admin` and `usertest` identities were not changed. Log: `/opt/hosting-native/admin-password-native-test.log`.

MFA, email recovery, zero-downtime upgrade compatibility, and automatic down migration are not acceptance claims for this milestone.
