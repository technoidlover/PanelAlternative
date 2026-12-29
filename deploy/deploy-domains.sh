#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
mountpoint -q /srv/hosting-native/accounts
test -f /srv/hosting-native/accounts/.hosting-native-quota-volume
for binary in panel.domains hosting-agent.domains; do
  test -s "bin/$binary"
  chmod 0755 "bin/$binary"
done
# Stop the old API before backfill so it cannot create unreserved primary names.
systemctl stop hosting-panel hosting-agent
if ! runuser -u hostingpanel -- env 'DATABASE_URL=postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel' bin/panel.domains --migrate; then
  systemctl start hosting-agent hosting-panel
  exit 1
fi
install -m 0755 bin/panel.domains bin/panel
install -m 0755 bin/hosting-agent.domains bin/hosting-agent
systemctl start hosting-agent hosting-panel
systemctl is-active hosting-agent hosting-panel
curl --fail --silent --show-error --retry 8 --retry-connrefused --retry-delay 1 --cacert /etc/hosting-native/tls/cert.pem https://127.0.0.1:2087/healthz
curl --fail --silent --show-error --unix-socket /run/hosting-native/agent.sock http://agent/healthz
