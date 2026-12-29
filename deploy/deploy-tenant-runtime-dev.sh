#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
test "$(id -u)" = 0
test "$(tail -n 1 tenant-runtime-control-test.log)" = PASS
test -x bin/panel.tenant-runtime
test -x bin/panel.tenant-runtime-fallback
stage=$(mktemp -d /opt/hosting-native/tenant-runtime-web.XXXXXXXX)
tar -xzf web-tenant-runtime.tar.gz -C "$stage"
test -f "$stage/index.html"
test -d "$stage/assets"
backup="/opt/hosting-native/backups/tenant-runtime-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$backup"
cp -p bin/panel "$backup/panel.schema2"
cp -p bin/panel.tenant-runtime-fallback "$backup/panel.schema3-fallback"
cp -p web/index.html "$backup/index.html"
runuser -u hostingpanel -- pg_dump -h /var/run/postgresql -d hosting_panel -Fc > "$backup/database-before.dump"
chmod 0600 "$backup/database-before.dump"
rollback() {
 trap - ERR
 systemctl stop hosting-panel || true
 runuser -u hostingpanel -- env 'DATABASE_URL=postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel' bin/panel.tenant-runtime --schema-status > "$backup/rollback-schema-status.json" || true
 if python3 -c 'import json,sys; sys.exit(0 if json.load(open(sys.argv[1]))["current_version"]==3 else 1)' "$backup/rollback-schema-status.json"; then
   install -m 0755 "$backup/panel.schema3-fallback" bin/panel.rollback
 else
   install -m 0755 "$backup/panel.schema2" bin/panel.rollback
 fi
 mv -f bin/panel.rollback bin/panel
 install -m 0644 "$backup/index.html" web/index.html.rollback
 mv -f web/index.html.rollback web/index.html
 systemctl start hosting-panel
 exit 1
}
trap rollback ERR
cp -a "$stage/assets/." web/assets/
systemctl stop hosting-panel
runuser -u hostingpanel -- env 'DATABASE_URL=postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel' bin/panel.tenant-runtime --migrate
runuser -u hostingpanel -- env 'DATABASE_URL=postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel' bin/panel.tenant-runtime --schema-status
install -m 0755 bin/panel.tenant-runtime bin/panel.next
mv -f bin/panel.next bin/panel
install -m 0644 "$stage/index.html" web/index.html.next
mv -f web/index.html.next web/index.html
systemctl start hosting-panel
for port in 2083 2087; do
 curl --fail --silent --show-error --retry 8 --retry-connrefused --retry-delay 1 --cacert /etc/hosting-native/tls/cert.pem "https://127.0.0.1:$port/healthz"
 curl --fail --silent --show-error "https://hostingmail.minhtech.com.vn:$port/healthz"
done
systemctl is-active hosting-panel hosting-agent
trap - ERR
printf '\nPASS Tenant runtime deployed; schema 3 fallback and database backup: %s\n' "$backup"
