#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
test "$(id -u)" = 0
test "$(tail -n 1 admin-password-control-test.log)" = PASS
test "$(tail -n 1 admin-password-cli-test.log)" = 'PASS migration CLI checks completed; isolated schema removed'
chmod 0755 bin/panel.admin-password
stage=$(mktemp -d /opt/hosting-native/admin-password-web.XXXXXXXX)
tar -xzf web-admin-password.tar.gz -C "$stage"
test -f "$stage/index.html"
test -d "$stage/assets"
backup="/opt/hosting-native/backups/admin-password-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$backup"
cp -p bin/panel "$backup/panel"
cp -p web/index.html "$backup/index.html"
umask 077
dsn='postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel'
recover() {
 trap - ERR
 set +e
 systemctl stop hosting-panel
 # A failed CLI may have committed. Inspect the database before choosing a binary.
 version=$(runuser -u hostingpanel -- psql -XqAt -v ON_ERROR_STOP=1 -d hosting_panel -c 'SELECT max(version) FROM schema_migrations')
 if [ "$version" = 1 ]; then
  install -m 0755 "$backup/panel" bin/panel.recover
  mv -f bin/panel.recover bin/panel
  install -m 0644 "$backup/index.html" web/index.html.recover
  mv -f web/index.html.recover web/index.html
  systemctl start hosting-panel
  printf '\nFAILED before migration 2 committed; restored prior service.\n' >&2
 elif [ "$version" = 2 ]; then
  install -m 0755 bin/panel.admin-password bin/panel.recover
  mv -f bin/panel.recover bin/panel
  systemctl start hosting-panel
  printf '\nFAILED after migration 2 committed; retained compatible binary for forward repair. Never run the v1 binary against schema 2.\n' >&2
 else
  printf '\nFAILED with unknown database state; service stopped for inspection.\n' >&2
 fi
 exit 1
}
cp -a "$stage/assets/." web/assets/
trap recover ERR
systemctl stop hosting-panel
runuser -u hostingpanel -- pg_dump -Fc --no-owner -d hosting_panel > "$backup/control-before.dump"
python3 deploy/verify-migrations-dev.py snapshot "$backup/application-rows.json"
runuser -u hostingpanel -- env "DATABASE_URL=$dsn" bin/panel.admin-password --migrate
runuser -u hostingpanel -- env "DATABASE_URL=$dsn" bin/panel.admin-password --schema-status > "$backup/schema-status.json"
# New identity table is empty; all pre-existing application rows must be unchanged.
python3 - "$backup/application-rows.json" <<'PY'
import importlib.util,json,sys
spec=importlib.util.spec_from_file_location('checks','deploy/verify-migrations-dev.py')
m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
before=json.load(open(sys.argv[1]));after=m.snapshot()
assert all(after.get(k)==v for k,v in before.items()),'migration changed existing application rows'
assert m.query('hosting_panel','SELECT count(*) FROM admin_users')=='0'
print('PASS migration 2 preserved existing application rows')
PY
install -m 0755 bin/panel.admin-password bin/panel.next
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
printf '\nPASS admin password schema/binary/frontend deployed; root-only backup: %s\n' "$backup"
