#!/usr/bin/env bash
set -euo pipefail
umask 077
cd /opt/hosting-native
test "$(id -u)" = 0
test "$(sha256sum bin/panel | cut -d' ' -f1)" = 88c5611bf03544a4e9a4ba063e631bdfe2a60eef9d59de53d3e3a1bb1ac5b62b
stage=$(mktemp -d /opt/hosting-native/admin-batch-06-ui.XXXXXXXX)
tar -xzf web-admin-batch-06.tar.gz -C "$stage"
test -s "$stage/index.html"
backup="/opt/hosting-native/backups/admin-batch-06-ui-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$backup"
cp -p web/index.html "$backup/index.html"
cp -a "$stage/assets/." web/assets/
install -m 0644 "$stage/index.html" web/index.html.next
mv -f web/index.html.next web/index.html
for port in 2083 2087; do
 curl --fail --silent --show-error "https://hostingmail.minhtech.com.vn:$port/healthz"
done
printf '\nPASS admin batch06 UI deployed. Index backup: %s\n' "$backup"
