# Database backup UI review

Parent follow-up: thêm hướng dẫn tạm dừng migration/thay đổi cấu trúc bảng khi backup.109 frontend tests và production build được chạy lại PASS; bundle hiện tại `index-Rm_-oRVP.js`. Sáu screenshot dưới đây có trước câu hướng dẫn bổ sung, vẫn là fixture browser và không phải phiên VPS.

2026-12-05. Frontend implementation only, using the existing Jupiter interface and antislop During preference. ENERGY 1 / RHYTHM 1 / MOTION 1. No backend/native implementation, VPS access, SSH, real credentials, deployment, or production data used by this UI task.

## Tests

PASS: `npm test` in `D:/HostingPlatformNative/web`: 109 tests, zero failures, including seven new backup tests and existing Jupiter regressions.

New coverage: exact GET envelope/metadata validation; independent read/admin scopes; lifecycle/restriction/busy policy; permanent labels; 10 present/40 historical limits; per-engine fresh database names including tombstones; source-absent restore; exact-label deletion; standard job/account acknowledgment; encoded paths; CSRF; stable retry keys; bodyless DELETE; rejection of malformed responses and unexpected HTTP status; read-only markup; explicit initial native scope and interrupted-restore guidance.

## Build

PASS: `npm run build`: TypeScript and Vite production build, 74 modules transformed. Normal generated `web/dist` output was rebuilt. Final bundles after the hosting-deletion warning follow-up: `index-BuUuiJvN.js`, `index-DznQWUnl.css`.

## Local mock browser

PASS: `database-backups.cjs`, run through Playwright CLI against `http://127.0.0.1:5231`. Every API request is intercepted locally. Unexpected external origins are rejected. Nine mutation requests including an ambiguous 503 retry; zero page errors. Expected network console diagnostics come from deliberate 503 fixtures for unrelated services and failure cases.

PASS: admin with only `hosting.read` and `hosting.database_backups` creates and restores both engines. Other database permissions do not grant backup mutation rights. User role with wildcard scopes remains read-only.

PASS: ambiguous retry preserves the exact body/key and sends browser Origin and CSRF. Queued jobs disable further actions through the existing parent busy/polling flow; completion reloads API state. No success is inferred from HTTP 202.

PASS: source DB deletion does not block a ready backup restore. Same-engine labels from deleted databases cannot be reused. A label used only by the other engine is allowed. Restore sends only `{name}` and never supplies credentials or a target database ID.

PASS: suspended/disk-over hosting blocks create/restore but allows exact-label deletion of ready/failed backups while idle. Extra whitespace does not confirm deletion. Cancel clears the confirmation. Absent/queued/deleting rows have no actions; failed rows have delete only.

PASS: backup failure leaves hosting ready. Restore failure reflects failed hosting and retains the fresh present DB; recovery instructions require Reconcile and a different new DB label. No frontend lifecycle/status changes are invented.

PASS: malformed backup GET clears stale rows. Database-history failure blocks create/restore while leaving deletion available. Ten present backups and forty historical records block creation. Empty state and refresh work. Identifier disclosure toggles and source IDs are verified.

PASS: no document overflow at 390, 900 or 1440 pixels. Keyboard focus is visible; selecting restore focuses the new-name input. Identifier disclosures and mobile controls have 44px touch targets. Six final viewport screenshots reviewed visually; the Jupiter shell, wrapped metadata, labels and action hierarchy remain consistent. Screenshots show viewport slices rather than stitched section captures, so the fixed toolbar appears in its real position.

## Exact limitation copy

The UI states:

- “Bản sao lưu cục bộ trên cùng máy chủ, không phải bản dự phòng ngoài máy chủ cho khôi phục thảm họa. Không sao lưu toàn bộ máy chủ.”
- “Phạm vi ban đầu: bảng thường và sequence trong schema public của PostgreSQL; bảng InnoDB của MariaDB. Máy chủ từ chối view, routine, event, trigger, cột sinh, kiểu dữ liệu tùy chỉnh, phân vùng và tên bảng ngoài ASCII hoặc định danh không đơn giản.”
- “Tệp PostgreSQL không nén.” The archive cap is rendered from `limits.max_archive_bytes` (64 MiB), alongside API-provided 10/40 limits.
- “Khôi phục chỉ vào cơ sở dữ liệu mới cùng tài khoản và engine, không ghi đè, không sao chép hay tạo thông tin đăng nhập. Có thể khôi phục bản sẵn sàng khi DB nguồn đã xóa.”
- “Nếu khôi phục bị gián đoạn, kết quả chưa xác định và DB mới được giữ lại. Đồng bộ lại hosting bị lỗi (Reconcile), rồi khôi phục vào DB mới với nhãn khác. Không chạy lại lượt nhập dang dở.” This also appears as recovery guidance when hosting is failed.

There are no download, upload/import, overwrite or off-node storage controls. The standard mutation acknowledgment is used without `target_database_id`. Native/production smoke remains the parent integration task; local mocks do not demonstrate native archive correctness.

## Antislop delivery gate

All checks below apply to the added backup UI and its integration, preserving the authorized Jupiter system.

- R-02 PASS: source scan found no em dash in backup copy.
- R-03 PASS: browser checks at 390/900/1440 found no document overflow; metadata wraps in screenshots.
- R-17 PASS: limits and backup metadata come from the validated API response.
- R-18 PASS: no testimonials or avatars added.
- R-23 PASS: no visual assets or navigation structure added; existing database tool gains search terms only.
- R-24 PASS: no new navigation links; existing account/detail and database workspace used in browser.
- R-25 PASS: measured contrast ratios: body 12.82:1, muted 6.31:1, primary 6.80:1, danger 5.78:1. Status text 6.84:1 or higher. Control border/focus exceed the 3:1 non-text threshold (border 3.64:1).
- R-26 PASS: browser exercised refresh, source select, create, retry, restore, delete, cancel and identifier disclosure.
- R-27 PASS: empty/loading/error, invalid response, history failure, pending and accepted-job states covered.
- R-28 PASS: no FAQ added.
- R-32 PASS: native forms/buttons/details; keyboard focus and focused restore input verified.
- R-33 PASS: feature implemented directly in TSX/TypeScript/CSS through source patches.
- R-34 PASS: no theme toggle introduced; existing Jupiter light workspace retained.
- R-35 PASS: production build and recorded local mock click-through passed.
- R-36 PASS: native scope and limitations are explicitly stated; no disaster-recovery guarantee.
- R-37 PASS: supplied Jupiter direction and incumbent operational dials preserved.
- R-38 PASS: fixture data exists only in tests; production section renders API records.
- R-39 PASS: labeled native controls, disabled/hover/focus styles and live validation; no new motion; mobile disclosure target measured at 44px.
- R-40 PASS: no media, remote fonts, third-party scripts or performance claims introduced.
- R-01 PASS: no gradients or glows added.
- R-04 PASS: no new icons introduced.
- R-06 PASS: existing Plex typography retained; monospace is restricted to identifiers and machine input.
- R-07 PASS: no background grids added.
- R-08 PASS: no decorative arrows added.
- R-09 PASS: status pills convey the API backup state, paired with readable labels.
- R-10 PASS: no glassmorphism added.
- R-12 PASS: no shadows added.
- R-13 PASS: no glow added.
- R-14 PASS: existing record-list rows convey individual backup metadata; no feature-card grid.
- R-19 PASS: no entrance or decorative animations added.
- R-22 PASS: no illustrations added.
- Liveliness/dials PASS: ENERGY 1 / RHYTHM 1 / MOTION 1, matching the existing operational panel.
- Liveliness/consistency PASS: restrained rows and existing control styles preserve those dials.
- Liveliness/focal point PASS: section title and active create/restore/delete form identify the task.
- Liveliness/space PASS: existing card/list/form spacing groups metadata and separates actions.
- Liveliness/accent PASS: existing blue action/focus accent; semantic state colors reserved for status and deletion.
- Liveliness/identity PASS: existing Jupiter navy shell, Plex type, square controls and account scope retained.
- Liveliness/design read PASS: incumbent system was inspected before implementation; no new direction was invented.
- C-1 PASS: existing control/list patterns serve scanability and safe database actions.
- C-2 PASS: each new control has verified behavior.
- C-3 PASS: every added section field serves backup inspection or a contracted operation.
- C-4 PASS: permissions, lifecycle, busy state, errors, missing source, keyboard and widths verified.
- C-5 PASS: production data remains API-owned; tests explicitly use local fixtures.
- R-05 PASS: existing operational list/form layout retained.
- R-11 PASS: existing 4px Jupiter radii retained.
- R-15 PASS: action labels name backup creation, fresh-DB restore or deletion.
- R-16 PASS: no marketing copy or AI buzzwords added.
- R-20 PASS: account-scoped database metadata and native engine limitations remain specific to Hosting Native.
- R-21 PASS: existing authorized light workspace retained.
- R-29 PASS: no new palette introduced.
- R-30 PASS: supplied Jupiter-inspired direction preserved as requested.
- R-31 PASS: visual choices reuse the surrounding system for consistency; disclosure touch height serves accessibility.

Mechanical Impeccable detector returned `[]` for the backup component/utilities and both integration pages. Final copy and touch-target adjustments preserve the same visual system.

## Exact authored paths

- `D:/HostingPlatformNative/web/src/api/client.ts`
- `D:/HostingPlatformNative/web/src/api/types.ts`
- `D:/HostingPlatformNative/web/src/components/DatabaseBackupsSection.tsx`
- `D:/HostingPlatformNative/web/src/components/ConfirmDeleteDialog.tsx`
- `D:/HostingPlatformNative/web/src/components/DatabasesSection.tsx`
- `D:/HostingPlatformNative/web/src/pages/AccountDetailPage.tsx`
- `D:/HostingPlatformNative/web/src/pages/UserPortalPage.tsx`
- `D:/HostingPlatformNative/web/src/styles/app.css`
- `D:/HostingPlatformNative/web/src/utils/databaseBackups.ts`
- `D:/HostingPlatformNative/web/src/utils/tools.ts`
- `D:/HostingPlatformNative/web/tests/database-backups.test.mjs`
- `D:/HostingPlatformNative/web/tests/browser/database-backups.cjs`
- `D:/HostingPlatformNative/web/tests/browser/database-backups-review.md`

## Hosting deletion warning follow-up

The existing account deletion description in `AccountDetailPage.tsx` now warns that deleting hosting permanently deletes its local database backups and retains no backup for restoring the deleted hosting.

The actual confirmation dialog's accessible description in `ConfirmDeleteDialog.tsx` now includes: “Tất cả tệp sao lưu cơ sở dữ liệu cục bộ của hosting cũng bị xóa vĩnh viễn; không được giữ để khôi phục hosting sau khi xóa.” The minimal backend deletion fence is bookkeeping only, not retained recovery data.

PASS: all 109 tests rerun successfully, including rendered confirmation-dialog assertions for both permanent local-backup deletion and no recovery retention. PASS: production build rerun; the emitted `index-BuUuiJvN.js` bundle was checked and contains the new warning. No behavior or layout changes were made in this follow-up; earlier backup-screen screenshots remain applicable and no new dialog screenshot is claimed. Frontend is ready for the parent web deployment pipeline; this task did not deploy it.

## Reviewed screenshots

- [Admin desktop](D:/HostingPlatformNative/web/tests/browser/database-backups-admin-desktop.png)
- [Admin mobile](D:/HostingPlatformNative/web/tests/browser/database-backups-admin-mobile.png)
- [Restore desktop](D:/HostingPlatformNative/web/tests/browser/database-backups-restore-desktop.png)
- [Restore mobile](D:/HostingPlatformNative/web/tests/browser/database-backups-restore-mobile.png)
- [User desktop](D:/HostingPlatformNative/web/tests/browser/database-backups-user-desktop.png)
- [User mobile](D:/HostingPlatformNative/web/tests/browser/database-backups-user-mobile.png)
