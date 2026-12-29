#!/usr/bin/env bash
set -Eeuo pipefail
umask 077

HOST=hostingmail.minhtech.com.vn
IP=150.95.105.71
STATE=/var/lib/hosting-native-mail-transport
WEB=/var/www/hosting-native-mail-acme
SITE=/etc/nginx/conf.d/hosting-native-mail-acme.conf
HOOK=/etc/letsencrypt/renewal-hooks/deploy/hosting-native-mail-postfix
POLICY=/usr/sbin/policy-rc.d
UNITS=(postfix.service postfix@.service postfix@-.service)
die() { echo "ERROR: $*" >&2; exit 1; }
[[ $EUID == 0 ]] || die 'Run as root on the authorized Ubuntu host.'
[[ $# == 0 ]] || die 'No arguments are supported; hostname and IP are pinned.'
source /etc/os-release
[[ $ID == ubuntu && $VERSION_ID == 24.04 ]] || die 'Ubuntu 24.04 required.'
for cmd in python3 nginx systemctl flock ss ip openssl; do
  command -v "$cmd" >/dev/null || die "Missing prerequisite: $cmd"
done
systemctl is-active --quiet nginx || die 'Existing nginx must be running.'
ip -4 -o addr show | awk '{split($4, a, "/"); print a[1]}' | grep -Fxq "$IP" || die "This host does not own IPv4 $IP."

# Reject symlinks and tenant-writable ancestors before writing privileged paths.
safe_path() {
  python3 - "$1" <<'PY'
import os, pathlib, stat, sys
p = pathlib.Path(sys.argv[1])
assert p.is_absolute()
for part in [*reversed(p.parents), p]:
    if not os.path.lexists(part):
        continue
    s = part.lstat()
    if stat.S_ISLNK(s.st_mode) or s.st_uid != 0 or s.st_mode & 0o022:
        raise SystemExit(f"Unsafe path: {part}")
PY
}
for path in "$STATE" "$WEB" "$SITE" "$HOOK" "$POLICY" /etc/postfix/main.cf /etc/postfix/master.cf /etc/systemd/system /run/systemd/system; do
  safe_path "$path"
done
[[ ! -e $POLICY ]] || die 'Existing policy-rc.d is preserved; administrator must reconcile it first.'
if [[ -e $STATE/owner ]]; then
  safe_path "$STATE/owner"
  [[ $(cat "$STATE/owner") == "hosting-native-staged-smtp-v1:$HOST:$IP" ]] || die 'Unknown ownership marker.'
else
  [[ ! -e $STATE ]] || die 'Unmarked state directory exists.'
  if dpkg-query -W postfix >/dev/null 2>&1 || command -v postconf >/dev/null || [[ -e /etc/postfix || -e /var/spool/postfix ]]; then
    die 'Existing unmanaged Postfix or residual configuration; refusing takeover.'
  fi
  for path in "$SITE" "$WEB" "$HOOK" "/etc/letsencrypt/live/$HOST" "/etc/letsencrypt/renewal/$HOST.conf"; do
    [[ ! -e $path && ! -L $path ]] || die "Unmanaged path exists: $path"
  done
  install -d -m 0700 "$STATE"
  printf '%s\n' "hosting-native-staged-smtp-v1:$HOST:$IP" > "$STATE/owner"
fi
exec 9>"$STATE/lock"
flock -n 9 || die 'Another installer is running.'

python3 - "$HOST" "$IP" <<'PY'
import socket, sys
host, ip = sys.argv[1:]
answers = {x[4][0] for x in socket.getaddrinfo(host, 25, socket.AF_INET, socket.SOCK_STREAM)}
if answers != {ip}:
    raise SystemExit(f"A must be exactly {ip}, got {answers}; disable DNS proxying")
ptr = socket.gethostbyaddr(ip)[0].rstrip('.').lower()
if ptr != host:
    raise SystemExit(f"PTR must be {host}, got {ptr}")
print(f"System DNS: A={ip}, PTR={ptr}; IPv6 remains disabled")
PY
nginx -t
nginx -T > "$STATE/nginx-before.txt" 2> "$STATE/nginx-before.stderr"
python3 - "$STATE/nginx-before.txt" "$SITE" "$HOST" <<'PY'
import re, sys
text, own, host = sys.argv[1:]
skip = False
for line in open(text):
    m = re.match(r'# configuration file (.*):\s*$', line)
    if m:
        skip = m[1] == own
    if not skip and host in line and not line.lstrip().startswith('#'):
        raise SystemExit(f"Hostname already appears in another nginx configuration: {line.strip()}")
PY

BACKUP=$(mktemp -d "$STATE/backup-$(date -u +%Y%m%dT%H%M%SZ)-XXXXXX")
for path in /etc/postfix/main.cf /etc/postfix/master.cf "$SITE" "$HOOK"; do
  if [[ -f $path ]]; then cp --parents --preserve=mode,ownership,timestamps "$path" "$BACKUP"; fi
done

success=0
policy_created=0
cleanup() {
  local rc=$?
  trap - EXIT
  if (( policy_created )); then
    if cmp -s "$POLICY" "$STATE/policy-template"; then rm -- "$POLICY"; else echo 'policy-rc.d changed; preserved for administrator review.' >&2; fi
  fi
  if (( ! success )); then
    systemctl stop postfix.service postfix@-.service >/dev/null 2>&1 || true
    for unit in "${UNITS[@]}"; do
      path=/etc/systemd/system/$unit
      if [[ -f $STATE/mask-$unit && ! -e $path && ! -L $path ]]; then
        ln -s /dev/null "$path" || true
      fi
    done
    systemctl daemon-reload >/dev/null 2>&1 || true
    echo "Installation incomplete. Postfix remains masked; backups: $BACKUP. Review and rerun this installer." >&2
  fi
  exit "$rc"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# Persistent masks also protect a reboot between apt unpack and configuration.
for unit in "${UNITS[@]}"; do
  path=/etc/systemd/system/$unit
  if [[ -L $path && $(readlink "$path") == /dev/null && -f $STATE/mask-$unit ]]; then
    :
  else
    [[ ! -e $path && ! -L $path ]] || die "Preserving existing systemd override: $path"
    [[ ! -e /run/systemd/system/$unit && ! -L /run/systemd/system/$unit ]] || die "Existing runtime override: $unit"
    touch "$STATE/mask-$unit"
    systemctl mask "$unit"
  fi
done
systemctl stop postfix.service postfix@-.service || true
if ss -lntH | awk '{print $4}' | grep -Eq ':(25|465|587)$'; then
  die 'A mail listener remains on 25, 465 or 587.'
fi
printf '#!/bin/sh\n# Temporary hosting-native installation guard.\nexit 101\n' > "$STATE/policy-template"
(set -o noclobber; cat "$STATE/policy-template" > "$POLICY") || die 'policy-rc.d appeared concurrently.'
policy_created=1
chmod 0755 "$POLICY"
export DEBIAN_FRONTEND=noninteractive
printf 'postfix postfix/main_mailer_type select No configuration\n' | debconf-set-selections
apt-get update
apt-get install -y --no-install-recommends postfix certbot

install -d -m 0755 "$WEB" "$WEB/.well-known" "$WEB/.well-known/acme-challenge"
cat > "$STATE/nginx-candidate" <<EOF
# Owned by hosting-native staged SMTP installer.
server {
    listen 80;
    server_name $HOST;
    root $WEB;
    location ^~ /.well-known/acme-challenge/ {
        default_type text/plain;
        try_files \$uri =404;
    }
    location / { return 404; }
}
EOF
install -m 0644 "$STATE/nginx-candidate" "$SITE"
if ! nginx -t; then
  if [[ -f $BACKUP$SITE ]]; then cp "$BACKUP$SITE" "$SITE"; else rm -- "$SITE"; fi
  die 'nginx candidate rejected; previous file restored without reload.'
fi
nginx -T > "$STATE/nginx-after.txt" 2> "$STATE/nginx-after.stderr"
grep -Fq "# configuration file $SITE:" "$STATE/nginx-after.txt" || die 'nginx does not include the dedicated conf.d file.'
systemctl reload nginx
if command -v ufw >/dev/null && ufw status | grep -q '^Status: active'; then
  ufw allow proto tcp from any to "$IP" port 80 comment 'hosting-native mail ACME'
fi

certbot certonly --non-interactive --agree-tos --register-unsafely-without-email \
  --webroot --webroot-path "$WEB" --cert-name "$HOST" --domain "$HOST" --keep-until-expiring
openssl x509 -in "/etc/letsencrypt/live/$HOST/fullchain.pem" -noout -checkhost "$HOST"
openssl x509 -in "/etc/letsencrypt/live/$HOST/fullchain.pem" -noout -checkend 86400
python3 - "$HOST" <<'PY'
import ssl, sys
p = '/etc/letsencrypt/live/' + sys.argv[1]
ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
ctx.load_cert_chain(p + '/fullchain.pem', p + '/privkey.pem')
PY

cat > "$STATE/main.cf" <<EOF
# Owned by hosting-native staged SMTP installer. All RCPT commands are rejected.
compatibility_level = 3.6
myhostname = $HOST
myorigin = \$myhostname
inet_interfaces = all
inet_protocols = ipv4
mynetworks =
mynetworks_style = host
mydestination =
relay_domains =
relayhost =
virtual_alias_domains =
virtual_alias_maps =
virtual_mailbox_domains =
virtual_mailbox_maps =
transport_maps =
alias_maps =
alias_database =
local_recipient_maps =
local_transport = error:staged transport has no local delivery
authorized_submit_users = root
smtpd_relay_restrictions = reject
smtpd_recipient_restrictions = reject
smtpd_reject_unlisted_recipient = no
smtpd_delay_reject = yes
smtpd_sasl_auth_enable = no
smtp_sasl_auth_enable = no
smtpd_tls_auth_only = yes
smtpd_tls_security_level = may
smtpd_tls_cert_file = /etc/letsencrypt/live/$HOST/fullchain.pem
smtpd_tls_key_file = /etc/letsencrypt/live/$HOST/privkey.pem
smtpd_tls_protocols = >=TLSv1.2
smtpd_tls_mandatory_protocols = >=TLSv1.2
smtpd_tls_received_header = yes
smtpd_tls_loglevel = 1
smtp_tls_security_level = may
smtp_tls_CApath = /etc/ssl/certs
disable_vrfy_command = yes
smtpd_etrn_restrictions = reject
smtpd_helo_required = yes
smtpd_banner = \$myhostname ESMTP staged transport
smtpd_client_connection_count_limit = 10
smtpd_client_connection_rate_limit = 30
smtpd_client_message_rate_limit = 30
smtpd_client_recipient_rate_limit = 60
smtpd_client_event_limit_exceptions =
smtpd_timeout = 60s
smtpd_soft_error_limit = 20
smtpd_hard_error_limit = 30
message_size_limit = 10485760
mailbox_size_limit = 0
EOF
# No pickup, submission, submissions, smtps, or local delivery service.
cat > "$STATE/master.cf" <<'EOF'
smtp      inet  n       -       n       -       20      smtpd
cleanup   unix  n       -       n       -       0       cleanup
qmgr      unix  n       -       n       300     1       qmgr
rewrite   unix  -       -       n       -       -       trivial-rewrite
bounce    unix  -       -       n       -       0       bounce
defer     unix  -       -       n       -       0       bounce
trace     unix  -       -       n       -       0       bounce
verify    unix  -       -       n       -       1       verify
tlsmgr    unix  -       -       n       1000?   1       tlsmgr
flush     unix  n       -       n       1000?   0       flush
showq     unix  n       -       n       -       -       showq
smtp      unix  -       -       n       -       -       smtp
relay     unix  -       -       n       -       -       smtp
error     unix  -       -       n       -       -       error
retry     unix  -       -       n       -       -       error
discard   unix  -       -       n       -       -       discard
anvil     unix  -       -       n       -       1       anvil
scache    unix  -       -       n       -       1       scache
EOF
install -m 0644 "$STATE/main.cf" /etc/postfix/main.cf
install -m 0644 "$STATE/master.cf" /etc/postfix/master.cf
postfix check
[[ $(postconf -h smtpd_relay_restrictions) == reject ]] || die 'Relay rejection not effective.'
[[ $(postconf -h smtpd_recipient_restrictions) == reject ]] || die 'Recipient rejection not effective.'
[[ -z $(postconf -h mynetworks) ]] || die 'Unexpected trusted networks.'
python3 - <<'PY'
from pathlib import Path
# Starting qmgr must not flush mail left by an interrupted or modified setup.
for name in ('active', 'incoming', 'deferred', 'hold', 'maildrop', 'corrupt', 'saved', 'bounce', 'defer', 'trace'):
    queue = Path('/var/spool/postfix') / name
    if queue.exists() and any(p.is_file() or p.is_symlink() for p in queue.rglob('*')):
        raise SystemExit(f"Nonempty queue {queue}; preserve and inspect it before activation")
PY

install -d -m 0755 /etc/letsencrypt/renewal-hooks/deploy
cat > "$STATE/renewal-hook" <<'EOF'
#!/bin/sh
set -eu
[ "${RENEWED_LINEAGE:-}" = /etc/letsencrypt/live/hostingmail.minhtech.com.vn ] || exit 0
/usr/sbin/postfix check
if /usr/bin/systemctl is-active --quiet postfix@-.service; then
    /usr/sbin/postfix reload
fi
EOF
install -m 0750 "$STATE/renewal-hook" "$HOOK"
systemctl enable --now certbot.timer
if command -v ufw >/dev/null && ufw status | grep -q '^Status: active'; then
  ufw allow proto tcp from any to "$IP" port 25 comment 'hosting-native staged SMTP'
fi
for unit in "${UNITS[@]}"; do
  [[ -L /etc/systemd/system/$unit && $(readlink "/etc/systemd/system/$unit") == /dev/null && -f $STATE/mask-$unit ]] || die "Mask ownership changed: $unit"
  systemctl unmask "$unit"
done
systemctl enable postfix.service
systemctl start postfix.service
systemctl is-active --quiet postfix@-.service || die 'Postfix default instance did not start.'
success=1
for unit in "${UNITS[@]}"; do rm -- "$STATE/mask-$unit"; done
echo "Staged SMTP ready for independent verification: $HOST ($IP), TCP25 STARTTLS, all recipients rejected."
echo "No mailbox, relay, AUTH, submission or tenant outbound capability configured. Backup: $BACKUP"
