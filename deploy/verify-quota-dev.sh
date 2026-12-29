#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
systemctl is-active hosting-agent hosting-panel nginx
mountpoint -q /srv/hosting-native/accounts
test -f /srv/hosting-native/accounts/.hosting-native-quota-volume
chmod 0755 bin/control.quota.test bin/node.quota.test
runuser -u hostingpanel -- env 'TEST_DATABASE_URL=postgresql:///hosting_panel_test?host=/var/run/postgresql&user=hostingpanel' bin/control.quota.test -test.v > control-quota-tests.log 2>&1
bin/node.quota.test -test.v > node-quota-tests.log 2>&1
for suite in linux runtimes-linux databases-linux files-linux quota-linux; do
  # Suites share the loopback IP/key rate budget; retain production rate limits.
  sleep 60
  python3 "deploy/smoke-$suite.py" > "regression-$suite.log" 2>&1
  printf 'PASS %s\n' "$suite"
done
