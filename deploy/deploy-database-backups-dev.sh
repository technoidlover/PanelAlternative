#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
test "$(id -u)" = 0
test "$(tail -n 1 /opt/hosting-native/db-backups-node-test.log)" = PASS
test "$(tail -n 1 /opt/hosting-native/db-backups-control-test.log)" = PASS
test -s bin/panel.db-backups
test -s bin/hosting-agent.db-backups
chmod 0755 bin/panel.db-backups bin/hosting-agent.db-backups
runuser -u hostingpanel -- env 'DATABASE_URL=postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel' bin/panel.db-backups --migrate
backup="/opt/hosting-native/backups/db-backups-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$backup"
cp -p bin/panel bin/hosting-agent "$backup/"
rollback() {
  systemctl stop hosting-panel hosting-agent || true
  install -m 0755 "$backup/panel" bin/panel
  install -m 0755 "$backup/hosting-agent" bin/hosting-agent
  systemctl start hosting-agent hosting-panel
}
trap rollback ERR
systemctl stop hosting-panel hosting-agent
install -m 0755 bin/panel.db-backups bin/panel
install -m 0755 bin/hosting-agent.db-backups bin/hosting-agent
systemctl start hosting-agent hosting-panel
systemctl is-active hosting-agent hosting-panel
curl --fail --silent --show-error --retry 8 --retry-connrefused --retry-delay 1 --cacert /etc/hosting-native/tls/cert.pem https://127.0.0.1:2087/healthz
trap - ERR
