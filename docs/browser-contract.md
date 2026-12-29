# Browser milestone contract

Parent owns Go backend/deployment. Antigravity owns `web/**` only. UI mode antislop during explicitly chosen by user; no additional skill installation or AGENTS changes. No fake data or placeholder controls for unimplemented modules. Product name Hosting Native (provisional text only, no invented logo). Initial UI is a functional development draft, not production release.

## Same-origin cookie authentication

- Build React + TypeScript + Vite to `web/dist`; Go serves built files on both HTTPS listeners. No SSR.
- `GET /healthz` public -> role `admin` or `user`.
- `GET /api/v1/browser/session` -> 200 `{role, scopes: string[], csrf_token, hosting?: Account}` or 401. Use `credentials: same-origin` for all API calls.
- Admin `POST /api/v1/browser/login` JSON `{api_key}` -> 200 same session object, sets Secure HttpOnly SameSite Strict role-specific cookie. Bootstrap API key supports first login; never persist it in browser storage or query strings. Form clears key immediately after submission.
- Both roles `POST /api/v1/browser/exchange` JSON `{token}` -> 200 same session object; only matching-role token works. Fragment `#login_token=...` read and removed via history.replaceState before any API call. No automatic token exchange on GET.
- Browser login/exchange require exact same-origin Origin and JSON (fetch sends Origin). Other unsafe cookie-auth calls require `X-CSRF-Token` with the provided token.
- `DELETE /api/v1/session` -> 204; revoke cookie session and clear client state.
- No localStorage/sessionStorage for credentials/session/CSRF. CSRF kept only in memory; reload retrieves it from browser/session.
- Existing Bearer API remains supported for integrations. Browser UI uses cookies only.

## Admin data and mutations

See docs/api.md for existing routes, Account/Plan/Job types. Account fields: id, username, email, hostname, plan_name, lifecycle, restrictions[], created_at. Plan fields: name, version, cpu_percent, memory_bytes, tasks_max. Data responses `{data:[],limit?:number}`. Add `GET /api/v1/jobs?account_id=...` -> `{data: Job[],limit:50}` (admin) and `GET /api/v1/plans` as before.

Create/change-plan/suspend/unsuspend/reconcile/delete require Idempotency-Key (crypto.randomUUID) and CSRF header. Response 202 `{job_id,account_id,status}`. Poll returned job every 1.5-2 seconds until succeeded/failed then refresh accounts. Never infer mutation success from 202. No interval polls when page hidden, no duplicate polls, clean up on logout/unmount. Show retry/error/loading/empty states. Refresh manually is sufficient when no active job.

Admin screens: hosting account list with search/status filter + create form; account detail with plan selector, independent suspension reasons, reconcile on failure, explicit delete confirmation typing username, job history; package list showing actual configured limits and backend enforcement metadata. Show only permitted controls based on scopes; `*` includes all. No fake database/email/store screens. User view: own hosting details, suspension reasons, actual plan/limitations where available, logout; no admin mutations.

`POST /api/v1/hosting-accounts/{id}/login-links` -> existing fields plus `login_url` (configured user origin, fragment token). User origin default https://localhost:2083 for SSH tunnels. UI can show a temporary link in memory (expires 60 seconds) after an explicit click; do not log it, do not persistent-cache. Use noreferrer/noopener for a new tab. Do not leak API login response into global errors.

Errors JSON `{code,error}`, X-Request-ID response header. Display useful errors, no raw token/credential request bodies. Browser session response scopes indicate what controls are available. Basic admin session requires `panel.login`; auto-login admin capability separate `admin.autologin`.

## Visual brief

Use light operational devtools layout: framed sheet style from design-taste-frontend, quiet neutral navigation, compact Vietnamese tables, one cool teal accent for meaningful states/actions, red reserved destructive/error. One h1, no decorative metrics/charts or stock avatars. Show current role and working scope in shell. System/runtime facts must come from API, not hardcoded server vanity numbers. Small screens reflow into readable account rows; no whole-page horizontal scroll. Keyboard focus, form labels, errors/live regions, dialog focus/Escape, touch targets and reduced motion required.

Design is a development draft without approved branding: ENERGY 1 / RHYTHM 1 / MOTION 1. Document direction, data/job inventory and design choices in `web/DESIGN.md`, and complete browser verification before claiming done. Use skill app draw sheet in `.taste-skill/` as a reference; no new external logo/image assets. Load a locally bundled suitable font with Vietnamese glyphs if using non-system type.

Run npm install/build/typecheck, keep lockfile. Do not modify Go/backend/deploy/docs outside web. No SSH. Parent handles serving assets and real integration tests.
