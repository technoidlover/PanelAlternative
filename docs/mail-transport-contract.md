# Staged native SMTP transport

This is an installer and a verifier for parent review and manual execution. No server access, deployment, DNS change, certificate issuance, or live verification was performed while implementing them.

The only authorized identity is `hostingmail.minhtech.com.vn`, IPv4 `150.95.105.71`, on Ubuntu 24.04. The user reports PTR has been fixed. Both scripts independently require the system resolver's IPv4 answers to equal exactly that IP and its canonical PTR to equal that hostname. DNS must be DNS-only, without Cloudflare proxying. These checks do not independently consult authoritative DNS, Google, or Cloudflare resolvers, nor prove global propagation. IPv6 is disabled in Postfix pending separate verification; no system hostname or DNS records are changed.

## Deliberate acceptance policy

TCP25 advertises STARTTLS with a publicly trusted certificate for the pinned hostname. TLS is opportunistic on this inbound SMTP port, with TLS 1.2 or newer; a TLS handshake does not grant delivery rights. Both `smtpd_relay_restrictions` and `smtpd_recipient_restrictions` are exactly `reject`. Valid RCPT probes must return `554 5.7.1`, before and after STARTTLS, including connections from localhost. Protocol errors or resource exhaustion may be rejected earlier.

`mynetworks`, `mydestination`, relay domains, virtual domains and aliases are empty. There is no localhost trust exemption, mailbox, accepted root/postmaster domain, forwarding configuration, authenticated SMTP, submission listener on 587/465, or tenant outbound service. VRFY and ETRN are disabled. Connection count/rate, message/recipient rate, idle time and size limits are explicit and have no trusted-network exemptions.

`authorized_submit_users = root` restricts Postfix sendmail/postdrop submission to root, and the owned `master.cf` has no pickup service. Root can administratively manipulate queues/configuration; this is not a restriction against root. Tenant sendmail submission must fail, and even root maildrop submissions are not picked up. Necessary queue services and the SMTP delivery transport remain defined; outbound TLS policy is `may`. Never treat this stage as an outbound mail product or a network egress sandbox: tenant programs with arbitrary TCP access can independently attempt SMTP unless separate egress policy prevents it.

## Installer behavior and boundaries

Run only after reviewing `deploy/install-mail-transport-dev.sh`, with root privileges on the authorized host. It accepts no arguments and requires the pinned IPv4 on a local interface. Existing nginx, Python 3, OpenSSL, systemd, flock and iproute2 tools are prerequisites. The installer refuses unmanaged Postfix, residual Postfix paths, preexisting unowned ACME paths, unsafe writable/symlinked privileged paths, a conflicting hostname in nginx, existing systemd overrides/masks, or an existing `/usr/sbin/policy-rc.d`. It preserves an existing policy file by refusing to replace it. An administrator must reconcile such conflicts explicitly.

Ownership is recorded in `/var/lib/hosting-native-mail-transport/owner`, under a root-owned mode 0700 directory. Reruns recognize only that exact identity, use a lock, back up existing main.cf, master.cf, owned nginx configuration and renewal hook into a timestamped private directory, stop Postfix, and reapply the complete owned configuration. Activation refuses a nonempty message queue, preserving queued artifacts for administrator inspection rather than delivering or deleting them. These files are installer-owned; manual edits are backed up and replaced. This is not an importer for another Postfix installation or multiple instances.

Before apt runs, persistent owned masks protect `postfix.service`, `postfix@.service` and `postfix@-.service`, including across a reboot during installation. A temporary exclusive `policy-rc.d` denies service starts/restarts during noninteractive package installation. The default package configuration cannot start public SMTP during this window. Apt installs only `postfix` and `certbot` explicitly, using Postfix's `No configuration` debconf choice. Other packages' service actions are also deferred during that apt transaction.

The installer creates only `/etc/nginx/conf.d/hosting-native-mail-acme.conf`, with an exact `server_name`, port 80, root `/var/www/hosting-native-mail-acme`, and `/.well-known/acme-challenge/` file serving; all other paths return 404. No wildcard hostname, standalone Certbot listener, default nginx edit, stop or restart is used. It verifies the existing and proposed nginx configuration, verifies the dedicated file is included, then reloads nginx gracefully. A syntax failure restores the previous owned file without a reload. nginx must already include `conf.d/*.conf`; conflicts require administrator review. No interruption is intended, but availability on an actual host remains untested.

If UFW is active, explicit IPv4 destination rules for TCP80 (ACME and renewal) and TCP25 (staged SMTP) are added idempotently. UFW is never enabled, reset, or disabled. Existing firewall rules and other services are preserved. Provider firewalls, custom rule ordering and NAT may still prevent access; filtered ports are not proof of absent listeners. Ports 465/587 are never opened by this installer.

Certificate issuance uses Certbot webroot, `--non-interactive --agree-tos --register-unsafely-without-email`, the exact hostname as both `--cert-name` and `--domain`, and `--keep-until-expiring`. Certificate/key paths are `/etc/letsencrypt/live/hostingmail.minhtech.com.vn/fullchain.pem` and `privkey.pem`. No private key is copied into the webroot. Existing nginx must serve public port 80 for ACME, including future renewals. No notification email is registered; the operator must monitor renewal failures.

The root-owned deploy hook `/etc/letsencrypt/renewal-hooks/deploy/hosting-native-mail-postfix` acts only on that lineage, runs `postfix check`, and reloads an active default Postfix instance. `certbot.timer` is enabled. Certbot's existing global hooks/settings still apply and must be reviewed by the operator. No ACME dry run or external email test is automatically attempted beyond the requested issuance itself.

Only after certificate/key loading, configuration validation and policy checks succeed are the installer's masks removed and Postfix enabled/started. On handled failure, Postfix is stopped and owned masks are retained or recreated for review/rerun. This is intentionally fail-closed, not automatic rollback to a possibly accepting configuration. Private backups are not automatically restored. Safe ACME files, UFW rules, packages, timer state and certificate artifacts can remain after failure. A hard kill can leave the temporary policy file; inspect it and compare with the private `policy-template` before manual removal. A hard kill during final activation can leave a mixture of masks, but the reject-all configuration is already installed before any unmasking. Never blindly remove another administrator's policy or masks.

## Parent execution and verification

After review, the parent/operator may run:

```sh
sudo bash deploy/install-mail-transport-dev.sh
python3 deploy/verify-mail-transport-dev.py
# On the server, also verify localhost rejection:
python3 deploy/verify-mail-transport-dev.py --loopback
```

The verifier defaults to public IPv4 only. It connects to the pinned IP while checking the certificate chain, expiry, DNS hostname and SNI against the authorized hostname using the platform CA store. It requires EHLO without AUTH and plaintext STARTTLS; checks local-domain root/postmaster, localhost and foreign recipients with both ordinary and null senders, before and after TLS; and requires exact `554 5.7.1` RCPT rejection. It issues MAIL FROM, RCPT TO, RSET, EHLO, STARTTLS and QUIT only, never DATA, message contents, AUTH or external delivery. Probes consume rate limits and should not be run in a tight loop.

It checks TCP465/587 refuse connections. Timeout, filtering or unreachable paths fail verification because they cannot establish listener absence. A public IP hairpin failure on the server is also a verification failure, not proof that public SMTP is unavailable externally. Use an independent external vantage point plus on-host checks. `--loopback` adds 127.0.0.1 while retaining the public certificate hostname; it does not replace the public probe. JSON output reports partial evidence and exits 1 on failure, 0 only when every requested check passes.

The operator must also inspect `ss -lntp`, `postconf -n`, `postconf -M`, `postfix check`, systemd status/journal, nginx configuration, UFW and provider rules, Certbot lineage/timer and hook ownership. Confirm only IPv4 TCP25 SMTP, no AUTH, no pickup or 465/587 services, and `postconf -h authorized_submit_users` equals root. Do not use sendmail as a test: it could enqueue a message. The verifier cannot establish local file permissions, executable submission policy, absence of hidden services, future renewal success or every possible RCPT behavior from network samples alone.

This stage does not claim working mailboxes, MX/SPF/DKIM/DMARC setup, sending/receiving email end to end, spam filtering, reputation or deliverability. No external email sending or delivery test is authorized here.

## Local implementation checks

Git for Windows Bash passed `bash -n` for the installer. Python parsing passed for the verifier and all five embedded installer Python blocks. Eighteen in-memory verifier checks covered successful public/loopback flows and fail-closed DNS, PTR, SMTP, certificate, TLS and submission-port behavior without making network probes. These are implementation checks, not evidence of a working server installation. The 49 explicit main.cf parameter names were also checked against the [official Postfix parameter reference](https://www.postfix.org/postconf.5.html). Review deployment and renewal behavior against [Certbot's usage documentation](https://eff-certbot.readthedocs.io/en/stable/using.html).
