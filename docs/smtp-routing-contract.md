# Staged SMTP routing contract

This stage accepts test mail only through Postfix at **127.0.0.1:2525**. Public TCP25 retains unconditional `smtpd_relay_restrictions = reject` and `smtpd_recipient_restrictions = reject`. AUTH stays disabled on both listeners. No pickup, submission, trusted networks, firewall changes, or external messages are introduced. `authorized_submit_users = root` remains unchanged; the absent pickup service still prevents normal local sendmail injection.

## Installation boundary

On the authorized Ubuntu 24.04 host, the parent deployment stages the built router at `/opt/hosting-native/bin/hosting-mail-router`, alongside the existing control plane and native mailbox changes. Copy these installer/unit files into a root-owned deployment directory with root-owned, non-writable ancestors, then run `bash deploy/install-smtp-routing-dev.sh` as root from that checkout. The installer sets the already staged binary to 0755 before activating it. It does not build or replace the binary, update the native agent, change Dovecot, install packages, or contact a remote host. Postfix 3.8.6 with `socketmap` support is the target.

The existing Postfix bootstrap must have the exact marker `/var/lib/hosting-native-mail-transport/owner`:

```text
hosting-native-staged-smtp-v1:hostingmail.minhtech.com.vn:150.95.105.71
```

The host must own `150.95.105.71`, have its managed Postfix instance active, and have the `hostingpanel` user, `hosting-panel` group, and Postfix identities. First installation requires main.cf/master.cf to match the bootstrap's saved files exactly, all three routing maps empty, and no pre-existing router unit, environment, runtime directory, enablement link, or TCP2525 listener. Unknown configuration is refused rather than adopted. Privileged paths reject symlinks, hard-linked regular files, non-root ownership, and writable group/other ancestors. Competing vendor/runtime router units and unit-specific drop-ins are refused.

The installer owns `/var/lib/hosting-native-smtp-routing` (root:root 0700), its owner marker, backups, and `current-hashes.json`. The manifest records SHA-256, mode, UID, and GID for `/etc/postfix/main.cf`, `/etc/postfix/master.cf`, `/etc/hosting-native/mail-router.env`, and the two units under `/etc/systemd/system`. Reruns accept only the exact last recorded files and the root-owned `sockets.target.wants/hosting-mail-router.socket` link targeting `../hosting-mail-router.socket`. Manual drift is refused. Source unit updates can be applied only after the installed versions pass this check.

Each transaction saves existing files and metadata in a private `backup-*` directory. It runs `systemd-analyze verify`, `postfix check`, and effective configuration checks before reloading Postfix, then verifies loopback binding, socket permissions, activation, unknown lookups, public rejection, and no AUTH before recording the new hashes. SMTP probes stop before DATA. Failure restores only files changed by that transaction, removes its newly created enablement link/directories where safe, restores the binary's prior mode, and restores prior router active states. Concurrent file changes are preserved and Postfix is stopped; a failed rollback reload also stops Postfix. The installer never deletes queued mail. An uncatchable interruption can leave uncommitted files: inspect the backup and manifest and reconcile explicitly before rerunning; do not delete the marker to bypass ownership checks.

**The mail transport and mailbox bootstrap installers are superseded for Postfix configuration once this stage is installed.** In particular, `install-mailboxes-dev.sh` requires empty global routing maps and cannot be rerun after socketmaps are configured. This stage deliberately does not modify that historical check. Parent native-agent deployment and its tests remain separate.

## Socket activation and isolation

`hosting-mail-router.socket` owns one AF_UNIX stream listener at `/run/hosting-native-smtp/socketmap`, root:postfix 0660, with `RemoveOnStop=yes`. Its directory is root:root 0755. The installer creates and checks the directory; systemd recreates missing directories after reboot using `DirectoryMode=0755` from the system manager. No tenant-writable runtime directory or service-owned `RuntimeDirectory` is used. The matching `hosting-mail-router.service` receives the listener using `Sockets=`; the optional descriptor name is `socketmap`.

The router requires its current `LISTEN_PID`, exactly `LISTEN_FDS=1`, and that exact Unix listener path. It neither binds a TCP socket nor creates another listener. It accepts peers whose Linux `SO_PEERCRED` UID is root or the Postfix UID. Directory and socket permissions restrict access before that check.

The service runs as hostingpanel:hosting-panel with `PrivateNetwork=yes`, AF_UNIX only, strict filesystem protection, no new privileges, no capabilities, 256 MiB memory and 128 tasks. Its separate root-only `/etc/hosting-native/mail-router.env` contains only:

```text
DATABASE_URL=postgres:///hosting_panel?host=/var/run/postgresql&user=hostingpanel
```

There is no panel.env import or bootstrap key; `BOOTSTRAP_API_KEY` is explicitly unset. Private networking leaves the host filesystem PostgreSQL Unix socket available. Startup SQL has a 10-second deadline; each lookup SQL deadline is 2 seconds. Socket reads are bounded at 10 seconds and writes at 5 seconds, with at most 100 requests per connection and 32 concurrent clients. Request and reply bodies are at most 512 bytes, excluding netstring framing; address and map validation keep normal requests below this bound. Lookup cache TTL is zero, including negative and eligibility results. Service shutdown allows 20 seconds, bounding termination even when graceful connection draining cannot complete.

Postfix's own socketmap client has fixed connection/request/reply limits of 100 seconds and idle close after 10 seconds. **No `socketmap_*` timeout or request-count parameters are installed**: they do not exist in Postfix 3.8.6. Its reply limit is 100000 bytes; `socketmap_max_reply_size` is configurable only from 3.10. The router enforces its tighter limits independently. See the official [socketmap protocol and limits](https://www.postfix.org/socketmap_table.5.html) and [Postfix parameter reference](https://www.postfix.org/postconf.5.html).

## Lookup semantics

Each request and response is one netstring: decimal byte length, `:`, body, `,`. The request body is `MAP KEY`; replies use `OK VALUE`, `NOTFOUND`, or `TEMP 4.3.0 REASON`. Database, backend, or operational failures return TEMP or fail the connection; they never become a successful route. Malformed framing is closed. Lookup values are ASCII and contain no control characters. This is a local protected protocol, without cryptographic peer authentication.

| Map | Key | Result |
| --- | --- | --- |
| `domains` | Exact DNS domain | `OK 1` only while the domain exists, has a present web domain and current verified ownership proof, and its account is not deleting/deleted. Suspension and temporary account restrictions do not remove the local destination classification. |
| `recipients` | Exact full mailbox address | `OK 1` when the mailbox exists, domain proof is current, the account is ready and unrestricted, has no active job, and the required native mailbox port assignment is present. Existing but temporarily ineligible mailboxes return `TEMP 4.3.0 ...`. |
| `transport` | Exact full mailbox address | With the same delivery eligibility as `recipients`, `OK lmtp:unix:/run/hosting-native-mail/USERNAME/lmtp-postfix`. Temporarily ineligible mailboxes return TEMP. |

Unknown/deleted domains or mailboxes return NOTFOUND. Domain/wildcard queries to `transport` return NOTFOUND; Postfix may perform destination-domain transport lookups, so the router must never synthesize a domain-wide LMTP route. Recipient maps do not implement catch-all, aliases, wildcard recipients, or plus-address fallback. The literal localpart is validated by the router; SMTPUTF8 is disabled and the recipient delimiter is empty. The transport endpoint derives only from the validated native account username. Router SQL checks the current database on every lookup; a previous OK is never retained as an eligibility cache.

These checks govern admission and route resolution. They do not revoke an LMTP transaction already in progress, and queued recipients may be retried after account state changes. The parent native mailbox service supplies `/run/hosting-native-mail/USERNAME/lmtp-postfix` as postfix:postfix 0600 while preserving the original root:root 0600 `lmtp` socket. This installer does not create or broaden either Dovecot socket. Parent smoke tests must verify LMTP traversal/access and actual delivery.

## Postfix configuration

```text
virtual_mailbox_domains = socketmap:unix:/run/hosting-native-smtp/socketmap:domains
virtual_mailbox_maps = socketmap:unix:/run/hosting-native-smtp/socketmap:recipients
transport_maps = socketmap:unix:/run/hosting-native-smtp/socketmap:transport
virtual_transport = error:5.1.1 Unknown native mailbox
default_transport = retry:4.3.0 Outbound disabled
relay_transport = retry:4.3.0 Outbound disabled
recipient_delimiter =
smtputf8_enable = no
smtpd_authorized_xforward_hosts =
smtpd_authorized_xclient_hosts =
lmtp_destination_recipient_limit = 1
lmtp_connection_cache_on_demand = no
lmtp_connection_cache_destinations =
```

The map syntax follows [socketmap_table(5)](https://www.postfix.org/socketmap_table.5.html). A missing full-address route reaches the permanent unknown-mailbox error transport; lookup failures still return TEMP. Nonlocal destinations reach retry, and the `smtp`/`relay` Unix delivery services are removed as an additional outbound guard. The retry service remains the bootstrap's `error` daemon. No SMTP network delivery is enabled. Delivery status notifications may still be generated and queued; outbound being disabled does not imply that the queue remains empty. Preserve and inspect queued mail rather than flushing or deleting it.

The added [master.cf services and overrides](https://www.postfix.org/master.5.html) are:

```text
lmtp unix - - n - - lmtp
127.0.0.1:2525 inet n - n - 10 smtpd
  -o smtpd_relay_restrictions=reject_unauth_destination
  -o smtpd_recipient_restrictions=reject_non_fqdn_recipient,reject_unlisted_recipient
  -o smtpd_reject_unlisted_recipient=yes
  -o smtpd_sasl_auth_enable=no
  -o smtpd_authorized_xforward_hosts=
  -o smtpd_authorized_xclient_hosts=
  -o message_size_limit=1048576
```

Only this listener overrides the global reject-all restrictions. There are no permit_mynetworks/permit_sasl_authenticated exceptions, XFORWARD/XCLIENT injectors, or network-dependent recipient DNS checks; `.smoke.test` fixture domains need no public DNS. Existing global TLS certificate settings are retained. Public SMTP keeps its existing size limit; staged messages are capped at 1 MiB. The LMTP daemon is non-chrooted for access to `/run`; limiting deliveries to one recipient avoids cross-user LMTP batching. Existing alias maps remain empty and no canonical rewrites are added.

## Operator acceptance tests (parent-owned)

Run these only on authorized local fixture accounts. They are required before calling the stage end-to-end verified; installer activation alone does not prove mailbox delivery.

1. Check `postfix check`, `postconf -n`, and `postconf -M`. Confirm the exact public reject restrictions, no AUTH, no pickup/submission, no outbound SMTP transport, the three socketmaps, and the unknown-mailbox/outbound fallbacks. Confirm `ss -lnt` shows TCP2525 only on 127.0.0.1 and no new public listener.
2. Query all maps with `postmap -q KEY socketmap:unix:/run/hosting-native-smtp/socketmap:MAP`. Check eligible fixture routes, unknown/deleted NOTFOUND, domain-only transport NOTFOUND, suspension/restriction/job TEMP for recipients and transport while domains remain local, and revoked/expired proof outcomes. Repeat immediately after DB state changes to verify TTL zero.
3. From loopback TCP2525, deliver only to the eligible `.smoke.test` fixture and confirm mailbox contents through the parent native tests. Exercise unknown recipient, arbitrary external recipient, suspended/restricted/job-active account, invalid proof, SMTPUTF8/plus-address rejection, oversized message, and multiple native users. Confirm old root-only LMTP permissions remain unchanged and the separate Postfix LMTP socket is 0600 postfix:postfix.
4. **Stopped-router fail-closed test:** stop both `hosting-mail-router.socket` and `hosting-mail-router.service` (stopping only the service permits immediate reactivation). With both stopped, confirm the socket is removed and a new staged RCPT for a previously eligible fixture receives 4xx with no DATA accepted; a direct map lookup must fail. Existing accepted mail must defer rather than route externally. Public TCP25 must still reject every tested RCPT with no AUTH. Restore `hosting-mail-router.socket`, repeat a map lookup to activate the service, and confirm recovery. Never send an external message during this test.
5. Run the separate PostgreSQL-unavailable test and parent DB/native smoke suite. Inspect the queue and logs for deferred mail/DSNs. Confirm a clean installer rerun and explicit refusal after manual managed-file drift; restore the exact original file afterward. Record results separately from implementation and local syntax checks.
