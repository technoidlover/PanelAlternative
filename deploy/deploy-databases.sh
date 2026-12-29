#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
for binary in panel.database hosting-agent.database; do
  test -s "bin/$binary"
  chmod 0755 "bin/$binary"
done
runuser -u hostingpanel -- env 'DATABASE_URL=postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel' bin/panel.database --migrate
systemctl stop hosting-panel hosting-agent
install -m 0755 bin/panel.database bin/panel
install -m 0755 bin/hosting-agent.database bin/hosting-agent
systemctl start hosting-agent hosting-panel
systemctl is-active hosting-agent hosting-panel
curl --fail --silent --show-error --retry 8 --retry-connrefused --retry-delay 1 --cacert /etc/hosting-native/tls/cert.pem https://127.0.0.1:2087/healthz
