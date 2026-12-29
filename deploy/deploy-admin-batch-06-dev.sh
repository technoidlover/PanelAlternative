#!/usr/bin/env bash
set -euo pipefail
umask 077
cd /opt/hosting-native
test "$(id -u)" = 0
test "$(sha256sum bin/panel | cut -d' ' -f1)" = 724590d95bdafc478195e902bb33938af9534bbba175ffdc0086506ca88b8430
test "$(sha256sum bin/hosting-agent | cut -d' ' -f1)" = db4244adbde710f576a15bab46ed5430f2f5417f0bf76e8ae0eef28d2f02e958
test "$(tail -n 1 admin-batch-06-control-test.log)" = PASS
test "$(tail -n 1 admin-batch-06-node-root-test.log)" = PASS
db='postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel'
stage=$(mktemp -d /opt/hosting-native/admin-batch-06-web.XXXXXXXX)
tar -xzf web-admin-batch-06.tar.gz -C "$stage"
test -s "$stage/index.html"
runuser -u hostingpanel -- env "DATABASE_URL=$db" bin/panel.admin-batch-06 --schema-status > "$stage/schema-status.json"
python3 -c 'import json,sys;d=json.load(open(sys.argv[1]));assert d["current_version"]==6 and d["compatible"]' "$stage/schema-status.json"
backup="/opt/hosting-native/backups/admin-batch-06-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$backup"
cp -p bin/panel bin/hosting-agent web/index.html "$backup/"
cp -a /etc/bind/hosting-native "$backup/bind-managed"
failure() {
 trap - ERR
 # Extended records may already be stored: retain the compatible binaries and
 # journal, never roll back to a parser that rejects SRV/CAA.
 systemctl start hosting-agent hosting-panel || true
 printf '\nForward recovery required. Protected backup: %s\n' "$backup" >&2
 exit 1
}
trap failure ERR
systemctl stop hosting-panel
runuser -u postgres -- pg_dump -Fc hosting_panel > "$backup/control-schema6.dump"
pg_restore --list "$backup/control-schema6.dump" > "$backup/control-inventory.txt"
cp -a "$stage/assets/." web/assets/
install -m 0755 bin/panel.admin-batch-06 bin/panel.next
mv -f bin/panel.next bin/panel
install -m 0755 bin/hosting-agent.admin-batch-06 bin/hosting-agent.next
mv -f bin/hosting-agent.next bin/hosting-agent
install -m 0644 "$stage/index.html" web/index.html.next
mv -f web/index.html.next web/index.html
systemctl restart hosting-agent
systemctl start hosting-panel
for port in 2083 2087; do
 curl --fail --silent --show-error --retry 8 --retry-connrefused --retry-delay 1 "https://hostingmail.minhtech.com.vn:$port/healthz"
done
systemctl is-active hosting-panel hosting-agent named
sha256sum bin/panel bin/hosting-agent
trap - ERR
printf '\nPASS admin batch06 schema6 deployed. Protected backup: %s\n' "$backup"
