# Account contact editing — 06/12/2026

Implemented the contact-email part of WHM-style Modify an Account. Admins can expand “Sửa email liên hệ” in the account overview, edit/cancel, and save without creating a resource job. Both Meridian and Jupiter use the same form. Username, primary domain and other account modifications remain separate backlog items.

## API and authorization

`PATCH /api/v1/hosting-accounts/{id}/contact` is exposed only on the admin listener and requires a global credential with `hosting.modify`. Hosting-bound keys cannot use this operation even if their stored scopes contain that permission. Browser mutations require same Origin and valid CSRF. An `Idempotency-Key` of8–128 characters is required.

```json
{"email":"owner@example.com","expected_email":"old@example.com"}
```

Both fields are required strings. New email is1–254 ASCII bytes, printable without whitespace, parsed by Go net/mail as exactly the supplied address without a display name. Single-label domains follow the existing contact-address policy; this operation does not verify deliverability. Legacy current values can be supplied verbatim as expected_email, including values that do not satisfy the new input policy. The UI trims the new draft before sending and leaves the expected value unchanged. Multiple accounts may share a contact email.

The account row is locked and its current email compared exactly with expected_email. Ready and failed accounts can be edited, including accounts with suspension restrictions. Provisioning, deleting and deleted states return409 account_unavailable; stale expected email returns409 contact_conflict; missing account returns404. The value comparison is not a monotonic revision: changing A→B→A allows a request expecting A. This operation updates only accounts.email, leaving lifecycle, restrictions, plan, runtime, node generation, resource jobs, credentials and sessions unchanged.

Success is200:

```json
{"account_id":"host_example","email":"owner@example.com"}
```

The existing synchronous response ledger, audit event `hosting.contact.update` and email change commit in one transaction. Exact same-key/body replay returns the original success without overwriting later changes or emitting another audit event. Different method/path/body, including changed JSON bytes, conflicts with an already used key. Replay is a historical operation result, not a current-state read; it can still replay after later contact changes or account deletion.

## UI safeguards

Failed validation preserves the draft. A conflict blocks stale submission until an explicit reload; reload preserves the draft while showing the current email and rebasing the expected value by explicit user action. Ordinary prop refreshes do not silently rebase the edit or lock the form merely because an equivalent object was returned.

An ambiguous POST result retains the exact payload/key and offers an explicit same-key retry, without automatic resubmission. A user can first read current metadata and explicitly discard the pending request. Every successful PATCH is followed by a fresh account GET before publishing success. A historical replay that differs from current email is reported as changed information instead of replacing the visible current value. If PATCH succeeded but the confirmation read fails, the UI requests a reload rather than treating the write as unknown. Permission/lifecycle changes and unmounts suppress stale UI publication.

## Verification and deployment

- Go packages compile and `go vet ./...` passed. Full Linux PostgreSQL control run:163 top-level test groups PASS, zero skips. Log: `/opt/hosting-native/account-contact-control-test.log`.
- Contact coverage includes scope/tenant/browser boundaries, validation/legacy values, shared email, lifecycle restrictions, concurrent CAS, serialized deletion, cross-operation key conflicts, original-result replay and ledger/audit failure rollback with same-key recovery. Test-only legacy scope injection verifies bound-key defense without weakening key issuance rules.
- Frontend:169 tests PASS, including13 contact tests; TypeScript/Vite build passed. Edge/Playwright checked both themes at1440/900/390px, cancel without a request, validation draft retention, conflict/reload behavior and exact-key/body ambiguous retry. Artifacts: `.local/contact-browser.log`, `output/playwright/contact-*.png`.
- Trusted public HTTPS smoke used the existing admin-password identity to create its own temporary hosting, reject bad CSRF, save/replay contact, reject stale email and delete the fixture. It confirmed usertest metadata was unchanged and logged out. Credentials remain private.
- Schema remains2. Deployed binary and assets on both public ports; JavaScript `index-DaU-xpex.js`, CSS `index-DZkmWoOI.css`. Compatible binary/index backup: `/opt/hosting-native/backups/account-contact-20261206T085520Z`. Deployment script: `deploy/deploy-account-contact-dev.sh`.
- AGY reviewed the design, including value-CAS semantics, legacy validation, historical replay, source-key boundaries and stale UI state. It was a design review, not a source-code audit. No mail delivery configuration was changed.

The deployed native development smoke `deploy/verify-account-contact-dev.py` passed all five groups. It created/deleted only its own hosting and checked metadata preservation, shared email, replay, suspension maintenance and deletion rejection. Log: `/opt/hosting-native/account-contact-native-test.log`. Full Modify an Account, verified contact ownership and user self-service contact changes are not claimed.
