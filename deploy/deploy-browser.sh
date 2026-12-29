#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
if [[ ! -f web-upload/index.html || ! -d web-upload/assets ]]; then echo 'Upload built web assets to web-upload first' >&2; exit 1; fi
install -d -m 0755 web web/assets
cp -a web-upload/assets/. web/assets/
install -m 0644 web-upload/index.html web/index.next.html
mv -f web/index.next.html web/index.html
runuser -u hostingpanel -- env 'DATABASE_URL=postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel' bin/panel.browser --migrate
systemctl stop hosting-panel
install -m 0755 bin/panel.browser bin/panel
install -m 0644 deploy/hosting-panel.service /etc/systemd/system/hosting-panel.service
systemctl daemon-reload
systemctl start hosting-panel
systemctl is-active hosting-panel hosting-agent
curl --fail --silent --show-error --retry 8 --retry-connrefused --retry-delay 1 --cacert /etc/hosting-native/tls/cert.pem https://127.0.0.1:2087/healthz
