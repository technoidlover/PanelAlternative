#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
systemctl is-active hosting-agent hosting-panel nginx
mountpoint -q /srv/hosting-native/accounts
test -f /srv/hosting-native/accounts/.hosting-native-quota-volume
chmod 0755 bin/control.managed.test bin/node.managed.test
runuser -u hostingpanel -- env 'TEST_DATABASE_URL=postgresql:///hosting_panel_test?host=/var/run/postgresql&user=hostingpanel' bin/control.managed.test -test.v > control-managed-tests.log 2>&1
bin/node.managed.test -test.v > node-managed-tests.log 2>&1
for suite in runtimes-linux quota-linux managed-runtimes-linux; do
  # Keep the shared IP/key rate window independent between smoke suites.
  sleep 60
  python3 "deploy/smoke-$suite.py" > "managed-regression-$suite.log" 2>&1
  printf 'PASS %s\n' "$suite"
done
