#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
test "$(id -u)" = 0
# Deploy DNS lookup and Go dependency refresh; schema unchanged.
test "$(sha256sum bin/panel | cut -d' ' -f1)" = c9316693f6556bdeb73647cf68ada1db1511c539eb0507e6858ecfaa867ace52
test "$(sha256sum bin/hosting-agent | cut -d' ' -f1)" = 04ad3fe0701560c6f7c1d49c07c624ed370e67ddf3a14149e5659ff03fce5ff0
test "$(tail -n 1 dns-control-test.log)" = PASS
test "$(tail -n 1 dns-node-test.log)" = PASS
chmod 0755 bin/panel.dns bin/hosting-agent.dns
runuser -u hostingpanel -- env 'DATABASE_URL=postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel' bin/panel.dns --schema-status
stage=$(mktemp -d /opt/hosting-native/dns-web.XXXXXXXX)
tar -xzf web-dns.tar.gz -C "$stage"
test -s "$stage/index.html"
test -s "$stage/assets/miekg-dns-LICENSE-v1.1.74.txt"
backup="/opt/hosting-native/backups/dns-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$backup"
cp -p web/index.html "$backup/index.html"
cp -p bin/panel "$backup/panel"
cp -p bin/hosting-agent "$backup/hosting-agent"
rollback() {
 trap - ERR
 systemctl stop hosting-panel hosting-agent || true
 install -m 0755 "$backup/panel" bin/panel.rollback
 mv -f bin/panel.rollback bin/panel
 install -m 0755 "$backup/hosting-agent" bin/hosting-agent.rollback
 mv -f bin/hosting-agent.rollback bin/hosting-agent
 install -m 0644 "$backup/index.html" web/index.html.rollback
 mv -f web/index.html.rollback web/index.html
 systemctl start hosting-agent hosting-panel
 exit 1
}
trap rollback ERR
cp -a "$stage/assets/." web/assets/
systemctl stop hosting-panel hosting-agent
install -m 0755 bin/panel.dns bin/panel.next
mv -f bin/panel.next bin/panel
install -m 0755 bin/hosting-agent.dns bin/hosting-agent.next
mv -f bin/hosting-agent.next bin/hosting-agent
install -m 0644 "$stage/index.html" web/index.html.next
mv -f web/index.html.next web/index.html
systemctl start hosting-agent hosting-panel
for port in 2083 2087; do
 curl --fail --silent --show-error --retry 8 --retry-connrefused --retry-delay 1 "https://hostingmail.minhtech.com.vn:$port/healthz"
 curl --fail --silent --show-error "https://hostingmail.minhtech.com.vn:$port/assets/miekg-dns-LICENSE-v1.1.74.txt" -o /dev/null
done
systemctl is-active hosting-panel hosting-agent
trap - ERR
printf '\nPASS DNS lookup deployed; matching panel/agent/index backup: %s\n' "$backup"
