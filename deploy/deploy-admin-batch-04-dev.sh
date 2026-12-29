#!/usr/bin/env bash
set -euo pipefail
umask 077
cd /opt/hosting-native
test "$(id -u)" = 0
test "$(sha256sum bin/panel | cut -d' ' -f1)" = b42c7a45cee00fbf34e3b12ff59f4ce81a45202cf8fc4808076b987b3bc3eff9
test "$(sha256sum bin/hosting-agent | cut -d' ' -f1)" = dd28aa073ab33de0276a99d06e5c8f67c5cd18ffb2112fcfc81bae9c86d58910
test "$(tail -n 1 admin-batch-04-control-test.log)" = PASS
test "$(tail -n 1 admin-batch-04-node-root-test.log)" = PASS
test "$(tail -n 1 admin-batch-04-service-native-test.log)" = PASS
python3 -c 'import json;assert json.load(open(".local/admin-batch-04-rollout-result.json"))["pass"]'
stage=$(mktemp -d /opt/hosting-native/admin-batch-04-web.XXXXXXXX)
tar -xzf web-admin-batch-04.tar.gz -C "$stage"
test -s "$stage/index.html"
db='postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel'
runuser -u hostingpanel -- env "DATABASE_URL=$db" bin/panel --schema-status > "$stage/schema-before.json"
python3 -c 'import json,sys;d=json.load(open(sys.argv[1]));assert d["current_version"]==4 and d["compatible"]' "$stage/schema-before.json"
backup="/opt/hosting-native/backups/admin-batch-04-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$backup"
cp -p web/index.html "$backup/index.html"
cp -p bin/panel "$backup/panel"
cp -p bin/hosting-agent "$backup/hosting-agent"
failure() {
 trap - ERR
 set +e
 # Version 5 can contain Unlimited quotas and live feature policy. Keep the
 # compatible new binaries for forward recovery; never drop that state.
 printf '\nDeployment requires forward recovery. Protected backup: %s\n' "$backup" >&2
 version=$(runuser -u hostingpanel -- psql -X -qAt -h /var/run/postgresql -d hosting_panel -c 'SELECT max(version) FROM schema_migrations')
 if [[ "$version" = 5 ]]; then
  install -m 0755 bin/panel.admin-batch-04 bin/panel.recovery
  mv -f bin/panel.recovery bin/panel
  install -m 0755 bin/hosting-agent.admin-batch-04 bin/hosting-agent.recovery
  mv -f bin/hosting-agent.recovery bin/hosting-agent
 fi
 systemctl start hosting-agent hosting-panel
 exit 1
}
trap failure ERR
systemctl stop hosting-panel
runuser -u postgres -- pg_dump -Fc hosting_panel > "$backup/control-before-v5.dump"
pg_restore --list "$backup/control-before-v5.dump" > "$backup/control-backup-inventory.txt"
runuser -u hostingpanel -- env "DATABASE_URL=$db" bin/panel.admin-batch-04 --migrate
runuser -u hostingpanel -- env "DATABASE_URL=$db" bin/panel.admin-batch-04 --schema-status > "$backup/schema-after.json"
python3 -c 'import json,sys;d=json.load(open(sys.argv[1]));assert d["current_version"]==5 and d["compatible"]' "$backup/schema-after.json"
cp -a "$stage/assets/." web/assets/
install -m 0755 bin/panel.admin-batch-04 bin/panel.next
mv -f bin/panel.next bin/panel
install -m 0755 bin/hosting-agent.admin-batch-04 bin/hosting-agent.next
mv -f bin/hosting-agent.next bin/hosting-agent
install -m 0644 "$stage/index.html" web/index.html.next
mv -f web/index.html.next web/index.html
systemctl restart hosting-agent
systemctl start hosting-panel
for port in 2083 2087; do
 curl --fail --silent --show-error --retry 8 --retry-connrefused --retry-delay 1 "https://hostingmail.minhtech.com.vn:$port/healthz"
done
systemctl is-active hosting-panel hosting-agent
sha256sum bin/panel bin/hosting-agent
trap - ERR
printf '\nPASS admin batch04 schema5 deployed. Protected backup: %s\n' "$backup"
