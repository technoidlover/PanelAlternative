#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
test "$(sha256sum bin/panel | cut -d' ' -f1)" = 55c4a62228894bff1708ac92fdd67b7c462f1408deab3a12365a0778382644fd
stage=$(mktemp -d /opt/hosting-native/admin-batch-02-final.XXXXXXXX)
tar -xzf web-admin-batch-02-final.tar.gz -C "$stage"
test -s "$stage/index.html"
backup="/opt/hosting-native/backups/admin-batch-02-final-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$backup"
cp -p web/index.html "$backup/index.html"
cp -p bin/panel "$backup/panel"
cp -a "$stage/assets/." web/assets/
install -m 0644 "$stage/index.html" web/index.html.next
mv -f web/index.html.next web/index.html
curl --fail --silent --show-error https://hostingmail.minhtech.com.vn:2087/healthz
printf '\nPASS package workflow guard fixes deployed: %s\n' "$backup"
