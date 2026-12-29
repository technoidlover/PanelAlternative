#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
test "$(sha256sum bin/panel | cut -d' ' -f1)" = b42c7a45cee00fbf34e3b12ff59f4ce81a45202cf8fc4808076b987b3bc3eff9
stage=$(mktemp -d /opt/hosting-native/admin-batch-03-final.XXXXXXXX)
tar -xzf web-admin-batch-03-final.tar.gz -C "$stage"
test -s "$stage/index.html"
backup="/opt/hosting-native/backups/admin-batch-03-ui-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$backup"
cp -p web/index.html "$backup/index.html"
cp -p bin/panel "$backup/panel"
cp -a "$stage/assets/." web/assets/
trap 'install -m 0644 "$backup/index.html" web/index.html; exit 1' ERR
install -m 0644 "$stage/index.html" web/index.html.next
mv -f web/index.html.next web/index.html
for port in 2083 2087; do
 curl --fail --silent --show-error "https://hostingmail.minhtech.com.vn:$port/healthz"
done
trap - ERR
printf '\nPASS admin batch03 navigation guard frontend deployed: %s\n' "$backup"
