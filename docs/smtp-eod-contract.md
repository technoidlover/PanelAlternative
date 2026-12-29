# Staged SMTP end-of-message authorization

This extends [the staged routing contract](smtp-routing-contract.md) for the development host `hostingmail.minhtech.com.vn` (`150.95.105.71`). The overrides and seven-file ownership ledger below supersede that document's earlier five-file installation and RCPT-only configuration. Only `127.0.0.1:2525` admits eligible native recipients. Public TCP25 retains global reject-all recipient and relay restrictions, AUTH remains disabled, and no public listener or outbound SMTP delivery is enabled.

## Parent deployment and ownership

The parent stages both binaries, `/opt/hosting-native/bin/hosting-mail-router` and `/opt/hosting-native/bin/hosting-mail-policy`. The installer requires root-owned, non-writable privileged paths and sets both binaries to 0755; it does not build or replace them. It requires the existing owned Ubuntu 24.04 Postfix bootstrap, pinned local IP, active managed Postfix instance, and existing hostingpanel/hosting-panel/Postfix identities. Parent deployment, SQL changes, Go tests and remote execution remain separate work.

`deploy/install-smtp-routing-dev.sh` supports three entry states:

1. Initial bootstrap: exact saved bootstrap main.cf/master.cf, empty routing maps, and no existing environment, units, socket directory or socket enablement links. Existing first-install checks remain in force.
2. Owned legacy installation: the ledger contains exactly the original five targets, with matching SHA-256, mode, UID and GID, plus the original root-owned router enablement link. Both new policy unit files, the policy enablement link and `/run/hosting-native-smtp/policy` must be absent. The installer refuses unknown policy files even when their content matches the supplied units.
3. Owned current installation: the ledger contains exactly all seven targets, with matching file metadata/content and both expected root-owned enablement links. Manual drift is refused before mutation.

The seven targets are `/etc/postfix/main.cf`, `/etc/postfix/master.cf`, `/etc/hosting-native/mail-router.env`, and the router and policy `.service`/`.socket` files under `/etc/systemd/system`. The owner marker and state directory stay unchanged. The links under `/etc/systemd/system/sockets.target.wants` point respectively to `../hosting-mail-router.socket` and `../hosting-mail-policy.socket`. There is one enablement record per socket; services are activated by sockets. Competing vendor/runtime units and unit-specific drop-ins are refused for both daemons.

Each transaction backs up existing files and metadata. Replacement preserves existing UID/GID; rollback restores prior content, mode, UID and GID. The installer validates all four units, Postfix syntax, exact staged overrides, routing fallbacks and public rejection before reload. It stops both sockets and both services together, creates only missing owned enablement links, starts both sockets, reloads Postfix and verifies both daemon activations before committing the seven-file ledger. The legacy ledger stays untouched on failure. Rollback restores only transaction-installed files whose installed snapshots still match, removes only links created by that transaction with the expected owner/target, restores binary modes, and restores prior socket/service activity with sockets first. Concurrent changes are preserved; configuration conflicts or rollback reload failure stop Postfix for inspection. Queued mail is never deleted. A hard interruption requires explicit backup/ledger reconciliation before a rerun.

## Policy socket and isolation

`hosting-mail-policy.socket` owns one stream listener at `/run/hosting-native-smtp/policy`, root:postfix 0660, in the shared root:root 0755 directory. It uses `Accept=no`, `RemoveOnStop=yes`, descriptor name `policy`, and activates `hosting-mail-policy.service`. The standalone binary must validate its current `LISTEN_PID`, exactly one inherited listener, the expected Unix path, and root/Postfix peer credentials. It must not create TCP listeners.

The service runs as hostingpanel:hosting-panel and imports only `/etc/hosting-native/mail-router.env`, whose root-only contents remain:

```text
DATABASE_URL=postgres:///hosting_panel?host=/var/run/postgresql&user=hostingpanel
```

`BOOTSTRAP_API_KEY` is explicitly unset. As with the router, `PrivateNetwork=yes`, `RestrictAddressFamilies=AF_UNIX`, no capabilities, no new privileges, strict filesystem protection and private temporary storage apply. Agent configuration/runtime, tenant data, native mail configuration/runtime and TLS certificate paths are inaccessible. The filesystem PostgreSQL Unix socket remains available. Memory/tasks are bounded at 256 MiB/128; shutdown is bounded at 20 seconds. No panel environment or TLS credentials are imported.

## One endpoint and one protocol context

The policy protocol is the Postfix [delegated SMTPD policy protocol](https://www.postfix.org/SMTPD_POLICY_README.html): LF-terminated `name=value` attributes followed by one empty line, with one `action=...` response followed by one empty line. Keep probe frames below 16 KiB. This is separate from the router's socketmap netstrings. Both RCPT and END-OF-MESSAGE use the same endpoint and exact `policy_context=hosting-native-staged-eod-v1`; endpoint-specific contexts would break transaction continuity.

The policy daemon retains an ordered list of accepted RCPT addresses, including duplicate recipients, scoped to the same policy connection, Postfix transaction `instance` and sender. An RCPT is recorded only after its current authorization succeeds. This call must be the last RCPT restriction, so no later recipient restriction or Milter can reject a recipient that the daemon counted. `smtpd_milters` must be empty; this installer refuses a pre-existing nonempty global value and explicitly clears it on the staged listener.

At END-OF-MESSAGE the daemon must reauthorize the entire accepted list against current database state. Postfix's `recipient` field is available at this stage only for a single-recipient message; it cannot replace the retained list. The reported `recipient_count` must equal the retained list length including duplicates. Missing, expired, restarted or inconsistent state, changed sender, unknown request/context, unavailable database or authorization failure must defer with the constant response:

```text
action=451 4.3.0 Recipient authorization unavailable; retry later

```

Successful authorization returns `action=DUNNO` and an empty line. No permanent acceptance cache is introduced. SQL and eligibility semantics belong to the parent's daemon implementation and tests. End-of-message checking narrows the admission race; it does not revoke mail already queued or LMTP delivery already in progress.

The staged master service remains `127.0.0.1:2525 inet n - n - 10 smtpd` with these exact overrides (space-containing values are braced when written to master.cf):

```text
smtpd_relay_restrictions=reject_unauth_destination
smtpd_recipient_restrictions=reject_non_fqdn_recipient,reject_unlisted_recipient,check_policy_service unix:/run/hosting-native-smtp/policy
smtpd_end_of_data_restrictions=check_policy_service unix:/run/hosting-native-smtp/policy
smtpd_policy_service_policy_context=hosting-native-staged-eod-v1
smtpd_policy_service_timeout=5s
smtpd_policy_service_try_limit=1
smtpd_policy_service_default_action=451 4.3.0 Recipient authorization unavailable; retry later
smtpd_policy_service_max_idle=60s
smtpd_policy_service_max_ttl=120s
smtpd_policy_service_request_limit=0
smtpd_recipient_limit=50
smtpd_milters=
smtpd_reject_unlisted_recipient=yes
smtpd_sasl_auth_enable=no
smtpd_authorized_xforward_hosts=
smtpd_authorized_xclient_hosts=
message_size_limit=1048576
```

The 5-second policy-service timeout exceeds the daemon's 2-second query deadline; timeout or communication failure uses the explicit constant 451 default action. The zero request limit preserves the policy connection across RCPT calls and END-OF-MESSAGE; this is required for retained state. Idle/TTL expiry or connection replacement during a transaction causes a 451 when retained state is missing, rather than reconstruction from an incomplete EOD recipient field. Postfix's smtpd process reuse (`max_use`) is unchanged. No restrictions follow the EOD policy call. See the official [Postfix parameter reference](https://www.postfix.org/postconf.5.html) for policy connection controls.

Public `smtpd_recipient_restrictions=reject` and `smtpd_relay_restrictions=reject` stay unchanged. The installer also verifies `default_transport=retry:4.3.0 Outbound disabled`, `relay_transport=retry:4.3.0 Outbound disabled`, and `virtual_transport=error:5.1.1 Unknown native mailbox`. Socketmap routing, disabled pickup/submission and removed network SMTP delivery services remain in force.

## Global development queue bounds

The owned development Postfix instance has no active customers. The installer sets these global parameters:

```text
maximal_queue_lifetime = 1h
bounce_queue_lifetime = 1h
delay_warning_time = 0h
minimal_backoff_time = 60s
maximal_backoff_time = 300s
queue_run_delay = 60s
queue_minfree = 268435456
```

These configure retry lifetimes and require 256 MiB of free queue filesystem space at admission; they do not allocate or reserve those bytes. Concurrent writers and queue scheduling can change actual free space and delay expiration processing. These settings do not provide per-tenant queue quotas or an absolute queue byte bound. DSNs can still be generated and queued; outbound-disabled retry transports do not make the queue empty. Preserve queued mail and inspect it during parent acceptance testing.

## Verification boundary

Installer verification checks loopback TCP2525 binding, both root:postfix sockets, public rejection/no AUTH and unknown router netstrings. It also connects directly as root to the policy Unix socket, sends a well-framed unknown request, a request without an instance, and the following valid EOD request without preceding RCPT state. Each must return the exact constant 451 frame:

```text
request=smtpd_access_policy
policy_context=hosting-native-staged-eod-v1
protocol_state=END-OF-MESSAGE
instance=probe.1
sender=
recipient=
recipient_count=1
size=1

```

These probes activate the policy service without accepting or enqueuing mail. An unknown-recipient SMTP probe alone cannot establish policy activation: earlier recipient checks reject it before policy is called. Installer SMTP probes stop before DATA.

Parent/operator acceptance must cover actual eligible RCPT and DATA delivery, multi-recipient and duplicate RCPT counting, and eligibility changes between RCPT and EOD. In particular, revoke ownership, suspend/restrict/delete an account or mailbox, or introduce an active job after RCPT and require EOD deferral with no delivered message. Test mismatched/missing instance, sender or count, expired/lost connection state, reconnect/restart, malformed/oversized frames and unavailable PostgreSQL. Stop both policy socket and service to test fail-closed admission, then restore the socket and probe recovery; repeat the existing stopped-router checks. Confirm public25 still rejects, no AUTH/outbound paths appear, no public ports open, queue bounds are effective, and native LMTP behavior is unchanged.

Run both a real legacy-five-file upgrade and a clean seven-file rerun, verify exact relative enablement links and ledger contents, inject activation/reload failures to verify rollback, and confirm manual unit/environment/Postfix drift is preserved and refused. Pre-create each new policy unit/link/socket independently on a legacy installation and require refusal without adoption. Local syntax/static checks are implementation evidence only; real Ubuntu/Postfix/SQL/SMTP acceptance remains parent-owned.
