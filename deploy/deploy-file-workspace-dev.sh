#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
test "$(id -u)" = 0
test "$(tail -n 1 file-transfer-control-test.log)" = PASS
test "$(tail -n 1 file-workspace-node-test.log)" = PASS
chmod 0755 bin/panel.file-transfer bin/hosting-agent.file-workspace
runuser -u hostingpanel -- env 'DATABASE_URL=postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel' bin/panel.file-transfer --schema-status
stage=$(mktemp -d /opt/hosting-native/file-workspace-web.XXXXXXXX)
tar -xzf web-file-workspace.tar.gz -C "$stage"
test -f "$stage/index.html"
backup="/opt/hosting-native/backups/file-workspace-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$backup"
cp -p bin/panel "$backup/panel"
cp -p bin/hosting-agent "$backup/hosting-agent"
cp -p web/index.html "$backup/index.html"
rollback() {
 trap - ERR
 systemctl stop hosting-panel hosting-agent || true
 install -m 0755 "$backup/panel" bin/panel.rollback
 mv -f bin/panel.rollback bin/panel
 install -m 0755 "$backup/hosting-agent" bin/hosting-agent.rollback
 mv -f bin/hosting-agent.rollback bin/hosting-agent
 install -m 0644 "$backup/index.html" web/index.html.rollback
 mv -f web/index.html.rollback web/index.html
 systemctl start hosting-agent hosting-panel
 exit 1
}
trap rollback ERR
cp -a "$stage/assets/." web/assets/
systemctl stop hosting-panel hosting-agent
install -m 0755 bin/panel.file-transfer bin/panel.next
mv -f bin/panel.next bin/panel
install -m 0755 bin/hosting-agent.file-workspace bin/hosting-agent.next
mv -f bin/hosting-agent.next bin/hosting-agent
install -m 0644 "$stage/index.html" web/index.html.next
mv -f web/index.html.next web/index.html
systemctl start hosting-agent hosting-panel
for port in 2083 2087; do
 curl --fail --silent --show-error --retry 8 --retry-connrefused --retry-delay 1 "https://hostingmail.minhtech.com.vn:$port/healthz"
done
systemctl is-active hosting-panel hosting-agent
trap - ERR
printf '\nPASS file workspace deployed; compatible panel/agent/index backup: %s\n' "$backup"
