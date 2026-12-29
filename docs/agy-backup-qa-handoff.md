# AGY backup-run QA handoff

Scope: local, isolated unit QA of `web/src/pages/AdminBackupRunPage.tsx` exports (`backupRunPlan`, `executeBackupRun`, `backupRunReceipt`). In-memory fakes only; no network, SSH, deploy or credentials. **This is not public/native acceptance and says nothing about live behaviour.**

## Changed files (new only)
- `web/tests/admin-backup-run-agy.test.mjs`
- `docs/agy-backup-qa-handoff.md`

No existing file was edited (page, existing tests, checklist, `.local` logs untouched).

## Commands and results
Run from `D:\HostingPlatformNative\web`:

| Command | Result |
|---|---|
| `node --test tests/admin-backup-run-agy.test.mjs` | tests 15, **pass 15**, fail 0, skipped 0 |
| `node --test tests/admin-backup-run.test.mjs tests/admin-backup-run-agy.test.mjs` | tests 21, **pass 21**, fail 0, skipped 0 (6 existing + 15 new) |

The suite bundles the page with esbuild like the existing one, plus a temp entry that re-exports the real `ApiError` so 4xx/5xx classification is tested with genuine instances. The temp dir is removed in `test.after`.

## Coverage
- **Happy path:** 3 file areas + MariaDB + PostgreSQL, using a stateful fake with real-shape receipts (`fbk_`/`fbop_`/`bkp_` ids, sha256, sizes) and jobs (queued, running, succeeded). An absent DB is skipped. An event log proves each file `completed` comes after its create and a readback, and each DB `completed` comes after the terminal job and a later matching `ready` readback. Rows are strictly sequential, and evidence (ids, sha, size, jobId) matches what the server returned.
- **Never completed without evidence:**
  - DB job succeeded but the record is still queued, has the wrong engine, source id, source name or label, is missing, or fails shape validation. Each gives `uncertain` with no further mutation.
  - File readback missing, sha or size mismatch, still uncertain, or for another account. Receipt area or label differs from the request.
  - DB job `failed` gives `failed`. A job that never terminates gives `uncertain` after exactly 60 polls. Neither does a readback.
  - ApiError 400/403/409 give `failed`. 408/429/500/503 and a plain Error with a `status` field give `uncertain`.
- **Stop/abort:**
  - Abort during an in-flight file create: the request signal is aborted, the row is `uncertain`, and nothing more is sent.
  - Abort between steps: completed rows survive and there are no further session/account reads or mutations, including after a delay.
  - Pre-aborted signal: zero client calls.
  - Abort before send (during the account re-read): no mutation.
  - Abort during DB polling: no further job reads, no readback, no second create, and the `jobId` is retained.
  - Abort during a non-abortable DB create, with the server response arriving late: no polling or follow-up.
- **Preflight (`backupRunPlan`):**
  - File capacity: 7 present is allowed, 8 is refused. Absent records are not counted, uncertain ones are.
  - DB capacity: 8 present backups with 2 DBs is allowed, 9 is refused. History 38 absent is allowed, 39 is refused. More than 20 present DBs and duplicate DB ids are refused.
  - Label collisions: file and DB labels, including absent and failed history. A different prefix does not collide. A `_d3` label does not collide when only two DBs are present.
  - Unsafe account or DB lifecycle, restrictions, bad prefixes, and wrong account/username or capabilities in the inventory.

## Skipped scenarios
None skipped. Not covered by design: React component rendering and `choose`/`start` wiring (no DOM harness in this suite), the real `api` client, and real server behaviour.

## Source findings (no defect that blocks correctness; page not edited)
1. **Minor UX/state nit:** if stop or a timeout hits *before* the mutation is sent (during the session or account re-read inside `bounded`), the row ends `failed` rather than staying `pending`. The catch computes `!sent => 'failed'`, and `bounded` rejects with 'stopped' even when `signal.aborted`. No mutation is sent, so it is safe. But the page text says "pending chưa được gửi", and the count line reports it as "thất bại". The new test deliberately asserts only that nothing was sent and the row is not `completed` or `uncertain`, so it will not fail if this changes.
   - **Optional patch** in the `catch` of `executeBackupRun`: `if (!sent && signal.aborted) { row.status = 'pending'; emit(); break; }` placed before the status assignment.
2. **Observation:** `ApiError` classification relies on `instanceof ApiError`. A different `ApiError` copy (for example a duplicated bundle) would downgrade definitive 4xx to `uncertain`. This is the safe direction, so no action is needed.
3. **Observation:** the DB create call is not abortable (documented in the page comment). After stop the server may still run the backup. The test confirms the client does not follow up. The row is `uncertain` and `jobId` is not recorded, because the ack never arrived. An operator must find the job by label.

## Not claimed
No claim of public or native acceptance, or of live backup/restore correctness. The checklist status is unchanged.
