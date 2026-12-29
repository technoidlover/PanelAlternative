#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
test "$(id -u)" = 0
test "$(tail -n 1 bootstrap-control-test.log)" = PASS
test "$(tail -n 1 bootstrap-recovery-test.log)" = 'PASS bootstrap CLI/recovery checks completed; isolated fixtures removed'
chmod 0755 bin/panel.bootstrap
runuser -u hostingpanel -- env 'DATABASE_URL=postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel' bin/panel.bootstrap --schema-status
runuser -u hostingpanel -- env 'DATABASE_URL=postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel' bin/panel.bootstrap --bootstrap-status
backup="/opt/hosting-native/backups/bootstrap-binary-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$backup"
cp -p bin/panel "$backup/panel"
# This rollback only covers binary installation, before any operator key rotation.
rollback() {
 systemctl stop hosting-panel || true
 install -m 0755 "$backup/panel" bin/panel.rollback
 mv -f bin/panel.rollback bin/panel
 systemctl start hosting-panel
}
trap rollback ERR
systemctl stop hosting-panel
install -m 0755 bin/panel.bootstrap bin/panel.next
mv -f bin/panel.next bin/panel
systemctl start hosting-panel
for port in 2083 2087; do
 curl --fail --silent --show-error --retry 8 --retry-connrefused --retry-delay 1 --cacert /etc/hosting-native/tls/cert.pem "https://127.0.0.1:$port/healthz"
done
systemctl is-active hosting-panel hosting-agent
trap - ERR
printf '\nPASS bootstrap-capable binary deployed; key rotation is a separate operator step\n'
