#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
systemctl is-active hosting-agent hosting-panel nginx
mountpoint -q /srv/hosting-native/accounts
test -f /srv/hosting-native/accounts/.hosting-native-quota-volume
chmod 0755 bin/control.domains.test bin/node.domains.test
runuser -u hostingpanel -- env 'TEST_DATABASE_URL=postgresql:///hosting_panel_test?host=/var/run/postgresql&user=hostingpanel' bin/control.domains.test -test.v > control-domains-tests.log 2>&1
bin/node.domains.test -test.v > node-domains-tests.log 2>&1
for suite in domains-linux runtimes-linux quota-linux; do
  # Test suites share the loopback IP/key rate budget.
  sleep 60
  python3 "deploy/smoke-$suite.py" > "domains-regression-$suite.log" 2>&1
  printf 'PASS %s\n' "$suite"
done
