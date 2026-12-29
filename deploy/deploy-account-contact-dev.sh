#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
test "$(id -u)" = 0
test "$(tail -n 1 account-contact-control-test.log)" = PASS
chmod 0755 bin/panel.account-contact
runuser -u hostingpanel -- env 'DATABASE_URL=postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel' bin/panel.account-contact --schema-status
stage=$(mktemp -d /opt/hosting-native/account-contact-web.XXXXXXXX)
tar -xzf web-account-contact.tar.gz -C "$stage"
test -f "$stage/index.html"
test -d "$stage/assets"
backup="/opt/hosting-native/backups/account-contact-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$backup"
cp -p bin/panel "$backup/panel"
cp -p web/index.html "$backup/index.html"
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
install -m 0755 bin/panel.account-contact bin/panel.next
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
printf '\nPASS Account contact deployed on schema 2; compatible binary/index backup: %s\n' "$backup"

