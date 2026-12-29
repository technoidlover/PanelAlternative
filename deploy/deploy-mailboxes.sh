#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
mountpoint -q /srv/hosting-native/accounts
test -f /srv/hosting-native/accounts/.hosting-native-quota-volume
test "$(systemctl is-enabled dovecot.service)" = masked
test "$(systemctl is-enabled dovecot.socket)" = masked
doveadm -O pw -l | tr ' ' '\n' | grep -Fx ARGON2ID >/dev/null
for binary in panel.mailboxes hosting-agent.mailboxes; do
  test -s "bin/$binary"
  chmod 0755 "bin/$binary"
done
systemctl stop hosting-panel hosting-agent
if ! runuser -u hostingpanel -- env 'DATABASE_URL=postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel' bin/panel.mailboxes --migrate; then
  systemctl start hosting-agent hosting-panel
  exit 1
fi
install -m 0755 bin/panel.mailboxes bin/panel
install -m 0755 bin/hosting-agent.mailboxes bin/hosting-agent
systemctl start hosting-agent hosting-panel
systemctl is-active hosting-agent hosting-panel postfix@-.service
curl --fail --silent --show-error --retry 8 --retry-connrefused --retry-delay 1 --cacert /etc/hosting-native/tls/cert.pem https://127.0.0.1:2087/healthz
