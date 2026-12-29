#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
mountpoint -q /srv/hosting-native/accounts
test -f /srv/hosting-native/accounts/.hosting-native-quota-volume
test -x /usr/sbin/sshd
test -x /usr/bin/ssh-keygen
for binary in panel.sftp hosting-agent.sftp; do
  test -s "bin/$binary"
  chmod 0755 "bin/$binary"
done
systemctl stop hosting-panel hosting-agent
if ! runuser -u hostingpanel -- env 'DATABASE_URL=postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel' bin/panel.sftp --migrate; then
  systemctl start hosting-agent hosting-panel
  exit 1
fi
install -m 0755 bin/panel.sftp bin/panel
install -m 0755 bin/hosting-agent.sftp bin/hosting-agent
systemctl start hosting-agent hosting-panel
systemctl is-active hosting-agent hosting-panel
curl --fail --silent --show-error --retry 8 --retry-connrefused --retry-delay 1 --cacert /etc/hosting-native/tls/cert.pem https://127.0.0.1:2087/healthz
