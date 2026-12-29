# MariaDB database-user UI verification

2026-12-05. Frontend only. Existing Jupiter layout and antislop During session preference preserved. ENERGY 1 / RHYTHM 1 / MOTION 1, matching the incumbent operational interface.

## Contract and policy checks

PASS: `node --test tests/database-users.test.mjs tests/databases.test.mjs` from `web`: 18 tests.

PASS: `npm test` from `web`: 102 tests, zero failures, including Jupiter regressions.

Mixed PostgreSQL/MariaDB envelopes validate exact generated identities, fixed socket/authentication metadata, 10 present users and 40 historical records shared across engines, and unique labels across the hosting account. MariaDB requires its capability and metadata. Legacy `mariadb: false` with missing MariaDB fields still validates and offers PostgreSQL only. Database eligibility comes from the matching present record in the account's DB list.

## Production build

PASS: `npm run build` from `web`: TypeScript and Vite production build completed, 72 modules transformed. This check generates the normal `web/dist` output; no backend or native files were edited. Main emitted files: `web/dist/index.html`, `web/dist/assets/index-0itk6XAj.js`, `web/dist/assets/index-D96JnISR.css`, plus the existing bundled IBM Plex font assets and copied public assets.

## Local browser checks

PASS: `database-users.cjs` with Playwright CLI against Vite at `http://127.0.0.1:5227`. All API responses intercepted locally; unexpected external origins rejected. No VPS, SSH, or real keys used.

PASS: admin with only `hosting.read` and `hosting.database_users` creates a MariaDB user, retries an ambiguous 503 with identical body/key, rotates a password with expected revision, cancels deletion, then deletes with the exact generated username and revision. No engine or host field is sent. Queued jobs disable mutations. Tombstones have no mutation controls.

PASS: passwords reject whitespace, fields clear on submission, server error text containing the synthetic password never appears in UI, and no synthetic password appears in browser storage.

PASS: old response hides MariaDB choices and connection instructions. User role remains read-only even with wildcard scopes. Refresh works; keyboard navigation shows a visible focus ring. Zero page errors.

PASS: 390, 900 and 1440 pixel viewport overflow checks. Desktop and mobile full-page screenshots inspected visually; identifiers/socket paths wrap within their containers and Jupiter navigation/rail remain intact. Browser console includes expected 503 diagnostics from unavailable fixture-only unrelated services; these are not native integration results.

## UI delivery gate

- Hard gate PASS: supplied capabilities and limits only; no invented statistics, assets or claims. No added navigation, media, themes or animation. Native labeled select/password/confirmation inputs and existing button states retained. Empty/loading/error/read-only and tombstone states covered by tests; changed actions clicked in local browser. Mobile layout and visible keyboard focus verified above.
- Purpose gate PASS: no new decorative technique, palette, icon, font or layout. Existing Jupiter card/list/definition-row patterns keep database identity, assigned engine and connection settings scannable; monospace identifies machine values only.
- Liveliness PASS: incumbent ENERGY 1 / RHYTHM 1 / MOTION 1 retained. Database users heading and primary create action identify the task; existing Jupiter navy shell, Plex type and accent/focus states preserve identity.
- Craftsmanship PASS: capability copy describes fixed PostgreSQL schema CREATE/read-write and MariaDB table operations plus excluded views/routines/triggers/events. SHA-1 compatibility is explicitly distinguished from SCRAM. UID peer/unix_socket copy remains separate and accurate. No idempotency jargon in UI. Mechanical Impeccable detector returned `[]` for both changed components.

## Exact authored file list

- `D:/HostingPlatformNative/web/src/api/types.ts`
- `D:/HostingPlatformNative/web/src/utils/databaseUsers.ts`
- `D:/HostingPlatformNative/web/src/components/DatabaseUsersSection.tsx`
- `D:/HostingPlatformNative/web/src/components/DatabasesSection.tsx`
- `D:/HostingPlatformNative/web/tests/database-users.test.mjs`
- `D:/HostingPlatformNative/web/tests/browser/database-users.cjs`
- `D:/HostingPlatformNative/web/tests/browser/database-users-review.md`

## Retained review artifacts

- `D:/HostingPlatformNative/web/tests/browser/database-users-desktop.png`
- `D:/HostingPlatformNative/web/tests/browser/database-users-mobile.png`

Native MariaDB authentication and privilege enforcement are outside this frontend verification and remain the parent integration task.
