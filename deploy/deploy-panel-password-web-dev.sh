#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
test "$(id -u)" = 0
stage=$(mktemp -d /opt/hosting-native/web-panel-password.XXXXXXXX)
tar -xzf web-panel-password.tar.gz -C "$stage"
test -f "$stage/index.html"
test -f "$stage/assets/index-CpdpXvzw.js"
test -d web/assets
test ! -L web
test ! -L web/assets
backup="/opt/hosting-native/backups/web-panel-password-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$backup"
cp -p web/index.html "$backup/index.html"
# Keep old hashed assets for pages opened before this index switch.
cp -a "$stage/assets/." web/assets/
install -m 0644 "$stage/index.html" web/index.html.next
mv -f web/index.html.next web/index.html
printf 'PASS frontend deployed; prior index: %s/index.html\n' "$backup"
