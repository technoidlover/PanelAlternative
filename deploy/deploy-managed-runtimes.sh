#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
mountpoint -q /srv/hosting-native/accounts
test -f /srv/hosting-native/accounts/.hosting-native-quota-volume
test -x /usr/lib/jvm/java-21-openjdk-amd64/bin/java
/usr/bin/dotnet --list-runtimes | grep -qE '^Microsoft.AspNetCore.App 10\.0\.'
for binary in panel.managed hosting-agent.managed; do
  test -s "bin/$binary"
  chmod 0755 "bin/$binary"
done
runuser -u hostingpanel -- env 'DATABASE_URL=postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel' bin/panel.managed --migrate
systemctl stop hosting-panel hosting-agent
install -m 0755 bin/panel.managed bin/panel
install -m 0755 bin/hosting-agent.managed bin/hosting-agent
systemctl start hosting-agent hosting-panel
systemctl is-active hosting-agent hosting-panel
curl --fail --silent --show-error --retry 8 --retry-connrefused --retry-delay 1 --cacert /etc/hosting-native/tls/cert.pem https://127.0.0.1:2087/healthz
curl --fail --silent --show-error --unix-socket /run/hosting-native/agent.sock http://agent/v1/runtimes
