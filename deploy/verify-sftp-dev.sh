#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
systemctl is-active hosting-agent hosting-panel nginx
mountpoint -q /srv/hosting-native/accounts
chmod 0755 bin/control.sftp.test bin/node.sftp.test
runuser -u hostingpanel -- env 'TEST_DATABASE_URL=postgresql:///hosting_panel_test?host=/var/run/postgresql&user=hostingpanel' bin/control.sftp.test -test.v > control-sftp-tests.log 2>&1
bin/node.sftp.test -test.v > node-sftp-tests.log 2>&1
sleep 60
python3 deploy/smoke-sftp-linux.py > sftp-smoke.log 2>&1
