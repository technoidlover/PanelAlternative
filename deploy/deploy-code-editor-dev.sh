#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
test "$(id -u)" = 0
# Add a per-document stylesheet nonce; keep agent and schema unchanged.
test "$(sha256sum bin/panel | cut -d' ' -f1)" = 01f3325976a1b63d492054dd0447f65a07257f68ef37b90cea15da5e63adc830
test "$(sha256sum bin/hosting-agent | cut -d' ' -f1)" = 04ad3fe0701560c6f7c1d49c07c624ed370e67ddf3a14149e5659ff03fce5ff0
test "$(tail -n 1 code-editor-control-test.log)" = PASS
chmod 0755 bin/panel.code-editor
runuser -u hostingpanel -- env 'DATABASE_URL=postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel' bin/panel.code-editor --schema-status
stage=$(mktemp -d /opt/hosting-native/code-editor-web.XXXXXXXX)
tar -xzf web-code-editor.tar.gz -C "$stage"
test -s "$stage/index.html"
test -s "$stage/assets/code-editor-LICENSE-21475ef96f05.txt"
backup="/opt/hosting-native/backups/code-editor-$(date -u +%Y%m%dT%H%M%SZ)"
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
install -m 0755 bin/panel.code-editor bin/panel.next
mv -f bin/panel.next bin/panel
install -m 0644 "$stage/index.html" web/index.html.next
mv -f web/index.html.next web/index.html
systemctl start hosting-panel
for port in 2083 2087; do
 curl --fail --silent --show-error --retry 8 --retry-connrefused --retry-delay 1 "https://hostingmail.minhtech.com.vn:$port/healthz"
 curl --fail --silent --show-error "https://hostingmail.minhtech.com.vn:$port/assets/code-editor-LICENSE-21475ef96f05.txt" -o /dev/null
done
systemctl is-active hosting-panel hosting-agent
trap - ERR
printf '\nPASS CodeMirror/CSP deployed; matching panel/index backup: %s\n' "$backup"
