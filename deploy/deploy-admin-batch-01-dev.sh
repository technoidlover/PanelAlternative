#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
test "$(id -u)" = 0
test "$(sha256sum bin/panel | cut -d' ' -f1)" = d422d07793c4a62c3b2db7c42440ccf124ee5f54086b0bc979c9709b8e093686
test "$(sha256sum bin/hosting-agent | cut -d' ' -f1)" = dd28aa073ab33de0276a99d06e5c8f67c5cd18ffb2112fcfc81bae9c86d58910
test "$(tail -n 1 admin-batch-01-control-test.log)" = PASS
chmod 0755 bin/panel.admin-batch-01
runuser -u hostingpanel -- env 'DATABASE_URL=postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel' bin/panel.admin-batch-01 --schema-status
stage=$(mktemp -d /opt/hosting-native/admin-batch-01-web.XXXXXXXX)
tar -xzf web-admin-batch-01.tar.gz -C "$stage"
test -s "$stage/index.html"
test -s "$stage/assets/code-editor-LICENSE-21475ef96f05.txt"
backup="/opt/hosting-native/backups/admin-batch-01-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$backup"
cp -p web/index.html "$backup/index.html"
cp -p bin/panel "$backup/panel"
rollback() {
 trap - ERR
 systemctl stop hosting-panel || true
 install -m 0755 "$backup/panel" bin/panel.rollback
 mv -f bin/panel.rollback bin/panel
 install -m 0644 "$backup/index.html" web/index.html.rollback
 mv -f web/index.html.rollback web/index.html
 systemctl start hosting-panel
 exit 1
}
trap rollback ERR
cp -a "$stage/assets/." web/assets/
systemctl stop hosting-panel
install -m 0755 bin/panel.admin-batch-01 bin/panel.next
mv -f bin/panel.next bin/panel
install -m 0644 "$stage/index.html" web/index.html.next
mv -f web/index.html.next web/index.html
systemctl start hosting-panel
for port in 2083 2087; do
 curl --fail --silent --show-error --retry 8 --retry-connrefused --retry-delay 1 "https://hostingmail.minhtech.com.vn:$port/healthz"
done
systemctl is-active hosting-panel hosting-agent
sha256sum bin/panel bin/hosting-agent
trap - ERR
printf '\nPASS admin batch 01 deployed; matching panel/index backup: %s\n' "$backup"
