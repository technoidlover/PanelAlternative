#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
test "$(id -u)" = 0
# Frontend-only visibility preference; backend and schema unchanged.
test "$(sha256sum bin/panel | cut -d' ' -f1)" = d422d07793c4a62c3b2db7c42440ccf124ee5f54086b0bc979c9709b8e093686
test "$(sha256sum bin/hosting-agent | cut -d' ' -f1)" = dd28aa073ab33de0276a99d06e5c8f67c5cd18ffb2112fcfc81bae9c86d58910
stage=$(mktemp -d /opt/hosting-native/directory-create-web.XXXXXXXX)
tar -xzf web-directory-create.tar.gz -C "$stage"
test -s "$stage/index.html"
test -s "$stage/assets/miekg-dns-LICENSE-v1.1.74.txt"
backup="/opt/hosting-native/backups/directory-create-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$backup"
cp -p web/index.html "$backup/index.html"
rollback() {
 trap - ERR
 install -m 0644 "$backup/index.html" web/index.html.rollback
 mv -f web/index.html.rollback web/index.html
 exit 1
}
trap rollback ERR
cp -a "$stage/assets/." web/assets/
install -m 0644 "$stage/index.html" web/index.html.next
mv -f web/index.html.next web/index.html
for port in 2083 2087; do
 curl --fail --silent --show-error --retry 8 --retry-connrefused --retry-delay 1 "https://hostingmail.minhtech.com.vn:$port/healthz"
 curl --fail --silent --show-error "https://hostingmail.minhtech.com.vn:$port/assets/miekg-dns-LICENSE-v1.1.74.txt" -o /dev/null
done
systemctl is-active hosting-panel hosting-agent
trap - ERR
printf '\nPASS Create Directory UI deployed; index backup: %s\n' "$backup"
