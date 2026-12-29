#!/usr/bin/env bash
set -euo pipefail
umask 077
cd /opt/hosting-native
test "$(id -u)" = 0
test "$(sha256sum bin/panel | cut -d' ' -f1)" = 55c4a62228894bff1708ac92fdd67b7c462f1408deab3a12365a0778382644fd
test "$(sha256sum bin/hosting-agent | cut -d' ' -f1)" = dd28aa073ab33de0276a99d06e5c8f67c5cd18ffb2112fcfc81bae9c86d58910
test "$(tail -n 1 admin-batch-03-control-test.log)" = PASS
python3 -c 'import json;assert json.load(open(".local/admin-batch-03-rollout-result.json"))["pass"]'
chmod 0755 bin/panel.admin-batch-03
stage=$(mktemp -d /opt/hosting-native/admin-batch-03-web.XXXXXXXX)
tar -xzf web-admin-batch-03.tar.gz -C "$stage"
test -s "$stage/index.html"
test -s "$stage/assets/code-editor-LICENSE-21475ef96f05.txt"
db='postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel'
runuser -u hostingpanel -- env "DATABASE_URL=$db" bin/panel --schema-status > "$stage/schema-before.json"
python3 -c 'import json,sys;d=json.load(open(sys.argv[1]));assert d["current_version"]==3 and d["compatible"]' "$stage/schema-before.json"
backup="/opt/hosting-native/backups/admin-batch-03-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$backup"
cp -p web/index.html "$backup/index.html"
cp -p bin/panel "$backup/panel"
rollback() {
 trap - ERR
 set +e
 systemctl stop hosting-panel
 version=$(runuser -u hostingpanel -- psql -X -qAt -h /var/run/postgresql -d hosting_panel -c 'SELECT max(version) FROM schema_migrations')
 if [[ "$version" = 4 ]]; then
  if ! runuser -u hostingpanel -- psql -X -q -v ON_ERROR_STOP=1 -h /var/run/postgresql -d hosting_panel -f /opt/hosting-native/rollback-account-quota-v4.sql; then
   printf '\nRollback refused to preserve customized quotas. Kept schema and new binary for forward recovery. Backup: %s\n' "$backup" >&2
   systemctl start hosting-panel
   exit 1
  fi
 elif [[ "$version" != 3 ]]; then
  printf '\nUnexpected schema version; refusing destructive rollback. Backup: %s\n' "$backup" >&2
  systemctl start hosting-panel
  exit 1
 fi
 install -m 0755 "$backup/panel" bin/panel.rollback
 mv -f bin/panel.rollback bin/panel
 install -m 0644 "$backup/index.html" web/index.html.rollback
 mv -f web/index.html.rollback web/index.html
 systemctl start hosting-panel
 exit 1
}
trap rollback ERR
systemctl stop hosting-panel
runuser -u postgres -- pg_dump -Fc hosting_panel > "$backup/control-before-v4.dump"
pg_restore --list "$backup/control-before-v4.dump" > "$backup/control-backup-inventory.txt"
runuser -u hostingpanel -- env "DATABASE_URL=$db" bin/panel.admin-batch-03 --migrate
runuser -u hostingpanel -- env "DATABASE_URL=$db" bin/panel.admin-batch-03 --schema-status > "$backup/schema-after.json"
python3 -c 'import json,sys;d=json.load(open(sys.argv[1]));assert d["current_version"]==4 and d["compatible"]' "$backup/schema-after.json"
cp -a "$stage/assets/." web/assets/
install -m 0755 bin/panel.admin-batch-03 bin/panel.next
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
printf '\nPASS admin batch03 schema4 deployed; protected panel/index/DB backup: %s\n' "$backup"
