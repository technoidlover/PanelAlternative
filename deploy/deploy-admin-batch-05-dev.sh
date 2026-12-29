#!/usr/bin/env bash
set -euo pipefail
umask 077
cd /opt/hosting-native
test "$(id -u)" = 0
test "$(sha256sum bin/panel | cut -d' ' -f1)" = f12d03157a1729642004f097cfaf386bfe0a52fa98b1f86fe5262881a13856a3
test "$(sha256sum bin/hosting-agent | cut -d' ' -f1)" = 5128885978978414d44629b448f92c74df2cb727656ad4ce318e9bccdcdd283c
test "$(tail -n 1 admin-batch-05-control-test.log)" = PASS
test "$(tail -n 1 admin-batch-05-node-root-test.log)" = PASS
test "$(tail -n 1 admin-batch-05-service-native-test.log)" = PASS
python3 -c 'import json;assert json.load(open(".local/admin-batch-05-rollout-result.json"))["pass"]'
stage=$(mktemp -d /opt/hosting-native/admin-batch-05-web.XXXXXXXX)
tar -xzf web-admin-batch-05.tar.gz -C "$stage"
test -s "$stage/index.html"
db='postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel'
runuser -u hostingpanel -- env "DATABASE_URL=$db" bin/panel --schema-status > "$stage/schema-before.json"
python3 -c 'import json,sys;d=json.load(open(sys.argv[1]));assert d["current_version"]==5 and d["compatible"]' "$stage/schema-before.json"
backup="/opt/hosting-native/backups/admin-batch-05-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$backup"
cp -p web/index.html "$backup/index.html"
cp -p bin/panel "$backup/panel"
cp -p bin/hosting-agent "$backup/hosting-agent"
failure() {
 trap - ERR
 set +e
 # Version 6 can contain Unlimited quotas and live feature policy. Keep the
 # compatible new binaries for forward recovery; never drop that state.
 printf '\nDeployment requires forward recovery. Protected backup: %s\n' "$backup" >&2
 version=$(runuser -u hostingpanel -- psql -X -qAt -h /var/run/postgresql -d hosting_panel -c 'SELECT max(version) FROM schema_migrations')
 if [[ "$version" = 6 ]]; then
  install -m 0755 bin/panel.admin-batch-05 bin/panel.recovery
  mv -f bin/panel.recovery bin/panel
  install -m 0755 bin/hosting-agent.admin-batch-05 bin/hosting-agent.recovery
  mv -f bin/hosting-agent.recovery bin/hosting-agent
 fi
 systemctl start hosting-agent hosting-panel
 exit 1
}
trap failure ERR
systemctl stop hosting-panel
runuser -u postgres -- pg_dump -Fc hosting_panel > "$backup/control-before-v6.dump"
pg_restore --list "$backup/control-before-v6.dump" > "$backup/control-backup-inventory.txt"
runuser -u hostingpanel -- env "DATABASE_URL=$db" bin/panel.admin-batch-05 --migrate
runuser -u hostingpanel -- env "DATABASE_URL=$db" bin/panel.admin-batch-05 --schema-status > "$backup/schema-after.json"
python3 -c 'import json,sys;d=json.load(open(sys.argv[1]));assert d["current_version"]==6 and d["compatible"]' "$backup/schema-after.json"
cp -a "$stage/assets/." web/assets/
install -m 0755 bin/panel.admin-batch-05 bin/panel.next
mv -f bin/panel.next bin/panel
install -m 0755 bin/hosting-agent.admin-batch-05 bin/hosting-agent.next
mv -f bin/hosting-agent.next bin/hosting-agent
install -m 0644 "$stage/index.html" web/index.html.next
mv -f web/index.html.next web/index.html
systemctl restart hosting-agent
install -d -m 0755 LICENSES
install -m 0644 miekg-dns-LICENSE.txt LICENSES/miekg-dns-LICENSE.txt
systemctl start hosting-panel
for port in 2083 2087; do
 curl --fail --silent --show-error --retry 8 --retry-connrefused --retry-delay 1 "https://hostingmail.minhtech.com.vn:$port/healthz"
done
systemctl is-active hosting-panel hosting-agent
sha256sum bin/panel bin/hosting-agent
trap - ERR
printf '\nPASS admin batch05 schema6 deployed. Protected backup: %s\n' "$backup"
