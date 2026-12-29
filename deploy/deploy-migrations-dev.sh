#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
test "$(id -u)" = 0
test "$(tail -n 1 migrations-control-test.log)" = PASS
test "$(tail -n 1 migrations-cli-test.log)" = 'PASS migration CLI checks completed; isolated schema removed'
chmod 0755 bin/panel.migrations
backup="/opt/hosting-native/backups/migrations-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$backup"
cp -p bin/panel "$backup/panel"
umask 077
runuser -u hostingpanel -- pg_dump -Fc --no-owner -d hosting_panel > "$backup/control-before.dump"
rollback() {
 systemctl stop hosting-panel || true
 install -m 0755 "$backup/panel" bin/panel.rollback
 mv -f bin/panel.rollback bin/panel
 systemctl start hosting-panel
}
trap rollback ERR
systemctl stop hosting-panel
python3 deploy/verify-migrations-dev.py snapshot "$backup/application-rows.json"
runuser -u hostingpanel -- env 'DATABASE_URL=postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel' bin/panel.migrations --migrate
runuser -u hostingpanel -- env 'DATABASE_URL=postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel' bin/panel.migrations --schema-status
python3 deploy/verify-migrations-dev.py compare "$backup/application-rows.json"
runuser -u hostingpanel -- env 'DATABASE_URL=postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel' bin/panel.migrations --migrate
python3 deploy/verify-migrations-dev.py compare "$backup/application-rows.json"
install -m 0755 bin/panel.migrations bin/panel.next
mv -f bin/panel.next bin/panel
systemctl start hosting-panel
systemctl is-active hosting-panel hosting-agent
for port in 2083 2087; do
 curl --fail --silent --show-error --retry 8 --retry-connrefused --retry-delay 1 --cacert /etc/hosting-native/tls/cert.pem "https://127.0.0.1:$port/healthz"
done
trap - ERR
printf '\nPASS versioned migration baseline deployed; root-only recovery backup: %s\n' "$backup"
