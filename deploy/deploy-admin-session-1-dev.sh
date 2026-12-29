#!/usr/bin/env bash
set -euo pipefail
umask 077
cd /opt/hosting-native
test "$(id -u)" = 0
test "$(sha256sum bin/panel | cut -d' ' -f1)" = 88c5611bf03544a4e9a4ba063e631bdfe2a60eef9d59de53d3e3a1bb1ac5b62b
test "$(sha256sum bin/hosting-agent | cut -d' ' -f1)" = 7415e3a4ea486b5927f6d12fa250e7d110b08a6f35ed72737f88e0e7ce4767cc
test "$(tail -n 1 admin-session-1-control-test.log)" = PASS
test "$(tail -n 1 admin-session-1-node-root-test.log)" = PASS
stage=$(mktemp -d /opt/hosting-native/admin-session-1-web.XXXXXXXX)
tar -xzf web-admin-session-1.tar.gz -C "$stage"
test -s "$stage/index.html"
db='postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel'
runuser -u hostingpanel -- env "DATABASE_URL=$db" bin/panel.admin-session-1 --schema-status > "$stage/schema-status.json"
python3 -c 'import json,sys;d=json.load(open(sys.argv[1]));assert d["current_version"]==6 and d["compatible"]' "$stage/schema-status.json"
backup="/opt/hosting-native/backups/admin-session-1-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$backup"
cp -p bin/panel bin/hosting-agent web/index.html "$backup/"
runuser -u postgres -- pg_dump -Fc hosting_panel > "$backup/control-schema6.dump"
pg_restore --list "$backup/control-schema6.dump" > "$backup/control-inventory.txt"
trap 'systemctl start hosting-agent hosting-panel || true; printf "\nForward recovery required; backup: %s\n" "$backup" >&2' ERR
systemctl stop hosting-panel
cp -a "$stage/assets/." web/assets/
install -m 0755 bin/panel.admin-session-1 bin/panel.next
mv -f bin/panel.next bin/panel
install -m 0755 bin/hosting-agent.admin-session-1 bin/hosting-agent.next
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
printf '\nPASS accelerated admin session1 deployed. Protected backup: %s\n' "$backup"
