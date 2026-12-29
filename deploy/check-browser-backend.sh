#!/usr/bin/env bash
set -euo pipefail
chmod 0755 /opt/hosting-native/bin/panel.browser /opt/hosting-native/bin/control.browser.test
runuser -u hostingpanel -- env 'DATABASE_URL=postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel' /opt/hosting-native/bin/panel.browser --migrate
runuser -u hostingpanel -- env 'TEST_DATABASE_URL=postgresql:///hosting_panel_test?host=/var/run/postgresql&user=hostingpanel' /opt/hosting-native/bin/control.browser.test -test.v
