#!/usr/bin/env bash
set -euo pipefail
umask 077
cd /opt/hosting-native
test "$(id -u)" = 0
stage=$(mktemp -d /opt/hosting-native/admin-batch-05-ui.XXXXXXXX)
tar -xzf web-admin-batch-05-ui.tar.gz -C "$stage"
test -s "$stage/index.html"
test -s "$stage/assets/code-editor-LICENSE-21475ef96f05.txt"
backup="/opt/hosting-native/backups/admin-batch-05-ui-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$backup"
cp -p web/index.html "$backup/index.html"
cp -a "$stage/assets/." web/assets/
install -m 0644 "$stage/index.html" web/index.html.next
mv -f web/index.html.next web/index.html
for port in 2083 2087; do
 curl --fail --silent --show-error "https://hostingmail.minhtech.com.vn:$port/healthz"
done
printf '\nPASS batch05 UI deployed; index backup: %s\n' "$backup"
