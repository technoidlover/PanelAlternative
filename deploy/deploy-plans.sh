#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
test -s bin/panel.plans
chmod 0755 bin/panel.plans
systemctl stop hosting-panel
if ! runuser -u hostingpanel -- env 'DATABASE_URL=postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel' bin/panel.plans --migrate; then
  systemctl start hosting-panel
  exit 1
fi
install -m 0755 bin/panel.plans bin/panel
systemctl start hosting-panel
systemctl is-active hosting-panel hosting-agent
curl --fail --silent --show-error --retry 8 --retry-connrefused --retry-delay 1 --cacert /etc/hosting-native/tls/cert.pem https://127.0.0.1:2087/healthz
