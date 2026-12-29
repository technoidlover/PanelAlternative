#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
chmod 0755 bin/control.test bin/node.test
systemctl is-active hosting-agent hosting-panel
if ! runuser -u postgres -- psql -tAc "SELECT 1 FROM pg_database WHERE datname='hosting_panel_test'" | grep -q 1; then
 runuser -u postgres -- createdb -O hostingpanel hosting_panel_test
fi
runuser -u hostingpanel -- env 'TEST_DATABASE_URL=postgresql:///hosting_panel_test?host=/var/run/postgresql&user=hostingpanel' /opt/hosting-native/bin/control.test -test.v
/opt/hosting-native/bin/node.test -test.v
python3 deploy/smoke-linux.py
systemctl is-active nginx postgresql hosting-agent hosting-panel
