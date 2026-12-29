#!/usr/bin/env bash
set -euo pipefail
umask 077
cd /opt/hosting-native
test "$(sha256sum bin/panel | cut -d' ' -f1)" = 516df87793bb6bfb40cbca501d40ad0d5b4cc633d8a86ad10faa3db57d557fd6
stage=$(mktemp -d /opt/hosting-native/admin-parallel-ui.XXXXXXXX)
tar -xzf web-admin-parallel.tar.gz -C "$stage"
test -s "$stage/index.html"
backup="/opt/hosting-native/backups/admin-parallel-ui-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$backup"
cp -p web/index.html "$backup/index.html"
cp -a "$stage/assets/." web/assets/
install -m 0644 "$stage/index.html" web/index.html.next
mv -f web/index.html.next web/index.html
curl --fail --silent https://hostingmail.minhtech.com.vn:2087/healthz
printf '\nUI installed; previous index: %s\n' "$backup"
