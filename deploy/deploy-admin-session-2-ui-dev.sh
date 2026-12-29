#!/usr/bin/env bash
set -euo pipefail
umask 077
cd /opt/hosting-native
test "$(id -u)" = 0
test "$(sha256sum bin/panel | cut -d' ' -f1)" = 26bf966959d1058f1b73925e21e5bacdc98496d8d6f18a1a7a28cd40c953c10d
stage=$(mktemp -d /opt/hosting-native/admin-session-2-ui.XXXXXXXX)
tar -xzf web-admin-session-2.tar.gz -C "$stage"
test -s "$stage/index.html"
backup="/opt/hosting-native/backups/admin-session-2-ui-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$backup"
cp -p web/index.html "$backup/index.html"
cp -a "$stage/assets/." web/assets/
install -m 0644 "$stage/index.html" web/index.html.next
mv -f web/index.html.next web/index.html
curl --fail --silent --show-error https://hostingmail.minhtech.com.vn:2087/healthz
printf '\nPASS phase2 UI deployed. Backup: %s\n' "$backup"
