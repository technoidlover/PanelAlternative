#!/usr/bin/env bash
set -euo pipefail
umask 077
cd /opt/hosting-native
test "$(id -u)" = 0
test "$(sha256sum bin/panel | cut -d' ' -f1)" = 5621b1347ad6b90dca186d962b1dd172ab5a65e8638790f79416ec844497ce6c
test "$(sha256sum bin/hosting-agent | cut -d' ' -f1)" = 44ef661e701ad9bf66f98ace4f1c69b30e4623c524f7d0cbfeb3f7799cd09f00
test "$(tail -n 1 admin-session-2-control-test.log)" = PASS
test "$(tail -n 1 admin-session-2-node-root-test.log)" = PASS
test "$(tail -n 1 admin-session-2-control-focused-test.log)" = PASS
stage=$(mktemp -d /opt/hosting-native/admin-session-2-web.XXXXXXXX)
tar -xzf web-admin-session-2.tar.gz -C "$stage"
test -s "$stage/index.html"
db='postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel'
runuser -u hostingpanel -- env "DATABASE_URL=$db" bin/panel.admin-session-2 --schema-status > "$stage/schema-status.json"
python3 -c 'import json,sys;d=json.load(open(sys.argv[1]));assert d["current_version"]==6 and d["compatible"]' "$stage/schema-status.json"
backup="/opt/hosting-native/backups/admin-session-2-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$backup"
cp -p bin/panel bin/hosting-agent web/index.html "$backup/"
runuser -u postgres -- pg_dump -Fc hosting_panel > "$backup/control-schema6.dump"
pg_restore --list "$backup/control-schema6.dump" > "$backup/control-inventory.txt"
trap 'systemctl start hosting-agent hosting-panel || true; printf "\nForward recovery required; backup: %s\n" "$backup" >&2' ERR
systemctl stop hosting-panel
cp -a "$stage/assets/." web/assets/
install -m 0755 bin/panel.admin-session-2 bin/panel.next
mv -f bin/panel.next bin/panel
install -m 0755 bin/hosting-agent.admin-session-2 bin/hosting-agent.next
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
printf '\nPASS accelerated admin session2 deployed. Protected backup: %s\n' "$backup"
