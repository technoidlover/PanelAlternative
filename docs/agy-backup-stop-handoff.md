# AGY handoff: backup run Stop before send

## Change
`web/src/pages/AdminBackupRunPage.tsx`, `executeBackupRun` catch block:

```ts
if (signal.aborted && !sent) break;   // row stays 'pending', not counted failed
```

- Stop during `getSession` / `getAccount` (before `sent = true`): no request was sent, so the row and all later rows stay `pending`. The run stops without a `failed` count.
- Stop after `sent = true` (file create, DB create, readback, job polling): unchanged. The row is `uncertain` unless a definitive failure applies. There is no auto retry and no later step.
- Non-abort failures before send (bad session/CSRF, account mismatch, read error) are still `failed`.

## Tests
New `web/tests/admin-backup-stop.test.mjs` (esbuild bundle pattern, in-memory fakes, no network). It covers:
- abort pending in `getSession`
- abort pending in `getAccount`
- abort where the read resolves late
- abort at a later step, with completed rows preserved
- non-abort pre-send failure, which stays `failed`
- abort during file create
- abort during file readback
- abort during a non-abortable DB create

Run from `web/`:

```
node --test tests/admin-backup-stop.test.mjs tests/admin-backup-run.test.mjs tests/admin-backup-run-agy.test.mjs
```

Result: 30 pass, 0 fail.
