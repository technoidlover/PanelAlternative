# cPanel UI/UX follow-up — 06/12/2026

Deployed to admin2087 and user2083 with the existing public hostname and credentials. This extends the [parity foundation](cpanel-parity-verification.md); it does not complete every cPanel/WHM feature.

## Interface and behavior

- Meridian has a real account overview, storage/file statistics, assigned plan limits and useful next actions. Jupiter keeps the grouped tool catalog beside General Information and statistics. Unavailable usage is a dash with retry, never a fabricated zero. Assigned limits remain distinct from actual consumption.
- WHM-style administration groups navigation into account information, packages, server information and preferences. The home page opens account creation directly and labels the selected hosting context. The account shortcut selector still uses the initially loaded subset; the full searchable list is the way to locate other accounts.
- Tool names and actions use consistent Vietnamese hosting terminology. English cPanel aliases remain searchable. Account identifiers, API responses, revision numbers and session internals are removed from primary guidance or placed under closed details. Password/API-key/one-time authentication paths remain distinct. Job details remain available without declaring success at request acceptance.
- File-navigation guards, password secret clearing, permission checks and asynchronous jobs remain intact. Opening a one-time login link in an already open panel tab now re-enters the boot exchange after the unsaved-file guard; cancelling leaves the existing workspace and scrubs the fragment. Email is still internal staging, with a concise availability disclosure; no public mail work was performed.

## Account search and pagination

`GET /api/v1/hosting-accounts` accepts `q`, `status`, `page`, `per_page`. Defaults retain page1/per_page200 for existing callers. The UI requests25 rows and searches the server after explicit submission. Search matches literal, case-insensitive substrings of username, domain, email and ID. Status values are all/ready/provisioning/suspended/failed/deleted; deleting counts as provisioning and restrictions do not override failed/deleted states.

Page is1–1000000 and per_page1–200; q is at most128 Unicode codepoints and cannot contain NUL or invalid UTF-8. Invalid recognized parameters or repeated values return400. Counts and rows share a read-only REPEATABLE READ snapshot and tenant predicate. Ordering is created_at DESC,id DESC. Responses preserve data/limit and add pagination: page/per_page/total/total_pages. Empty results have total_pages0. OFFSET pages are individually consistent; they are not a frozen snapshot across multiple HTTP requests.

The list cancels old reads, rejects mismatched pagination metadata, hides old rows on query/error and resets to page1 after filter/search changes. It never infers global counts from the current subset. Native verification included237 accounts, literal percent/underscore matching, tenant boundaries and a concurrent deletion between count and row retrieval.

## Verification

- `go test ./...` and `go vet ./...`: PASS. Full Linux control binary against isolated schemas in hosting_panel_test:152 top-level groups PASS, zero skips. VPS log: `/opt/hosting-native/cpanel-ux-control-test.log`.
- `npm --prefix web test`:156 PASS. TypeScript/Vite production build: PASS.
- Edge/Playwright with an isolated API fixture: admin/user × Meridian/Jupiter ×1440/900/390px, no page overflow or JavaScript exceptions. Drawer keyboard focus/Escape restoration, command search, direct create shortcut, page2, search, error clearing, collapsed session details and mobile create/list forms passed. Storage contains only the theme preference; sessionStorage is empty. Artifacts: `.local/cpanel-ux-browser.log`, `output/playwright/cpanel-ux-*.png`. The fixture intentionally returns503 for the error case.
- External trusted HTTPS: both role logins, actual global search/page metadata, empty search and invalid parameter rejection passed. User listener does not expose admin account listing; real user usage metadata remains available. Both ports serve `index-D7TTqqu2.js` and `index-DZkmWoOI.css`.
- Real public browser checks also passed admin/user sessions in both themes, actual account search and logout of both roles. A same-tab one-time admin login link was used successfully after the hash-navigation fix; no passwords were written to browser scripts. Temporary single-use link scripts/logs were kept private and removed after verification. Screenshots: `output/playwright/cpanel-ux-live-*.png`; sanitized result: `.local/cpanel-ux-live-result.json`.
- Contrast spot checks: Meridian muted text on white5.87:1; Jupiter navigation text on navy11.16:1. Control border on white3.13:1 meets the non-text threshold; this is not a complete accessibility audit.
- AGY reviewed the proposed UX and acceptance checks without source access. Its points about truthful usage, account context, stale page results, technical detail disclosure and real job completion informed the implementation.

## Deployment and remaining work

Schema remains2; no migration or credential change. `deploy/deploy-cpanel-ux-dev.sh` checks compatibility, deploys assets before the index, retains old hashed files and keeps a schema-compatible binary/index backup at `/opt/hosting-native/backups/cpanel-ux-20261206T064247Z`. Both services are active; UFW remains inactive. This backup supports reverting this milestone's binary/index, not undoing the earlier schema2 upgrade.

Account editing, delegated administration, feature lists, user database self-service, website SSL/DNS management, advanced file operations, MFA/recovery and the remaining [parity backlog](cpanel-parity-plan.md) are still incomplete. MongoDB/SQL Server and plugin/store/gateway work remain separate milestones.
