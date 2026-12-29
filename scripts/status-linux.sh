#!/usr/bin/env bash
set -euo pipefail
systemctl is-active hosting-agent hosting-panel nginx postgresql
printf '\nManaged accounts remaining:\n'
find /srv/hosting-native/accounts -mindepth 1 -maxdepth 1 -type d
printf '\nTemporary integration schemas remaining:\n'
runuser -u hostingpanel -- psql -d hosting_panel_test -tAc "SELECT count(*) FROM information_schema.schemata WHERE schema_name LIKE 'control_it_%'"
printf '\nPanel listeners:\n'
ss -lntp | grep -E '2083|2087'
printf '\nFirewall:\n'
ufw status
