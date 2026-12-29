#!/usr/bin/env bash
# Native authoritative BIND, no change to public domain delegation or resolv.conf.
set -euo pipefail
umask 077
cd /opt/hosting-native
test "$(id -u)" = 0
test -x bin/hosting-agent.admin-batch-05
# This development server previously had only systemd-resolved's stub on :53.
if systemctl is-active --quiet named; then
 test -f /etc/bind/hosting-native/owner
 test "$(cat /etc/bind/hosting-native/owner)" = hosting-native-dns-v1
fi
DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends bind9 bind9-utils dnsutils > .local/admin-dns-package-install-private.log 2>&1
backup="/opt/hosting-native/backups/admin-dns-provision-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$backup"
cp -p /etc/bind/named.conf /etc/bind/named.conf.options "$backup/"
if [[ ! -e /etc/bind/hosting-native ]]; then
 bin/hosting-agent.admin-batch-05 --initialize-dns
fi
test "$(cat /etc/bind/hosting-native/owner)" = hosting-native-dns-v1
cat > /etc/bind/named.conf.options.next <<'BIND'
options {
 directory "/var/cache/bind";
 listen-on port 53 { 127.0.0.1; 150.95.105.71; };
 listen-on port 5353 { 127.0.0.1; };
 listen-on-v6 { none; };
 recursion no;
 allow-query { any; };
 allow-query-cache { none; };
 allow-transfer { none; };
 dnssec-validation auto;
 minimal-responses yes;
 version none;
};
BIND
chmod 0644 /etc/bind/named.conf.options.next
mv -f /etc/bind/named.conf.options.next /etc/bind/named.conf.options
python3 - <<'PY'
from pathlib import Path
p=Path('/etc/bind/named.conf')
s=p.read_text()
include='include "/etc/bind/hosting-native/zones.conf";'
assert s.count(include)<=1
if include not in s:
 p.write_text(s.rstrip()+'\n'+include+'\n')
PY
chmod 0644 /etc/bind/named.conf
/usr/bin/named-checkconf -z /etc/bind/named.conf
systemctl enable named
systemctl restart named
/usr/sbin/rndc status > .local/admin-dns-rndc-status.txt
dig @127.0.0.1 -p 5353 example.org A +norecurse +time=2 +tries=1 > .local/admin-dns-authoritative-only.txt
grep -q 'status: REFUSED' .local/admin-dns-authoritative-only.txt
if grep -q 'flags:.* ra[ ;]' .local/admin-dns-authoritative-only.txt; then
 echo 'Unexpected recursive DNS capability' >&2; exit 1
fi
systemctl is-active named
printf 'PASS authoritative-only BIND provisioned; root-only config backup: %s\n' "$backup"
