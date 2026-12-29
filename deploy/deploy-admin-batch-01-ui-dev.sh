#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
test "$(sha256sum bin/panel | cut -d' ' -f1)" = 75b2a884c36aa4a1cdf1ae543354d00763a63e72577db8077ec4e8c076f990bc
stage=$(mktemp -d /opt/hosting-native/admin-batch-01-clockfix.XXXXXXXX)
tar -xzf web-admin-batch-01-clockfix.tar.gz -C "$stage"
test -s "$stage/index.html"
backup="/opt/hosting-native/backups/admin-batch-01-clockfix-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$backup"
cp -p web/index.html "$backup/index.html"
cp -p bin/panel "$backup/panel"
cp -a "$stage/assets/." web/assets/
install -m 0644 "$stage/index.html" web/index.html.next
mv -f web/index.html.next web/index.html
curl --fail --silent --show-error https://hostingmail.minhtech.com.vn:2087/healthz
printf '\nPASS token expiry snapshot table pagination deployed: %s\n' "$backup"
