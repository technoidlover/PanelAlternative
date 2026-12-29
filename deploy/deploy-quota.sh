#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
mountpoint -q /srv/hosting-native/accounts
test -f /srv/hosting-native/accounts/.hosting-native-quota-volume
for binary in panel.quota hosting-agent.quota; do
  test -s "bin/$binary"
  chmod 0755 "bin/$binary"
done
runuser -u hostingpanel -- env 'DATABASE_URL=postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel' bin/panel.quota --migrate
systemctl stop hosting-panel hosting-agent
install -m 0755 bin/panel.quota bin/panel
install -m 0755 bin/hosting-agent.quota bin/hosting-agent
install -m 0644 deploy/hosting-agent.service /etc/systemd/system/hosting-agent.service
systemctl daemon-reload
systemctl start hosting-agent hosting-panel
systemctl is-active hosting-agent hosting-panel
curl --fail --silent --show-error --retry 8 --retry-connrefused --retry-delay 1 --cacert /etc/hosting-native/tls/cert.pem https://127.0.0.1:2087/healthz
curl --fail --silent --show-error --unix-socket /run/hosting-native/agent.sock http://agent/healthz
