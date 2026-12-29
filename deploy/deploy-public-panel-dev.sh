#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
test "$(id -u)" = 0
test "$(tail -n 1 public-panel-control-test.log)" = PASS
test "$(tail -n 1 public-panel-tls-test.log)" = PASS
chmod 0755 bin/panel.public
python3 deploy/refresh-panel-public-tls.py
backup="/opt/hosting-native/backups/public-panel-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$backup"
cp -p bin/panel "$backup/panel"
profile=/etc/systemd/system/hosting-panel.service.d/30-public-panel.conf
hook=/etc/letsencrypt/renewal-hooks/deploy/hosting-native-panel-public
test ! -e "$profile"
test ! -L "$profile"
test ! -e "$hook"
test ! -L "$hook"
rollback() {
 systemctl stop hosting-panel || true
 install -m 0755 "$backup/panel" bin/panel.rollback
 mv -f bin/panel.rollback bin/panel
 rm -f -- "$profile" "$hook"
 systemctl daemon-reload
 systemctl start hosting-panel
}
trap rollback ERR
cat > "$profile" <<'EOF'
# hosting-native public panel listeners; local operator TLS remains available
[Service]
ExecStart=
ExecStart=/opt/hosting-native/bin/panel --admin-listen 0.0.0.0:2087 --user-listen 0.0.0.0:2083 --tls-cert /etc/hosting-native/tls/cert.pem --tls-key /etc/hosting-native/tls/key.pem --public-tls-cert /etc/hosting-native/public-tls/current/fullchain.pem --public-tls-key /etc/hosting-native/public-tls/current/privkey.pem --admin-url https://hostingmail.minhtech.com.vn:2087 --user-url https://hostingmail.minhtech.com.vn:2083 --web-dir /opt/hosting-native/web
EOF
chmod 0644 "$profile"
cat > "$hook" <<'EOF'
#!/usr/bin/env sh
exec /usr/bin/python3 /opt/hosting-native/deploy/refresh-panel-public-tls.py --renewal-hook
EOF
chmod 0750 "$hook"
systemctl stop hosting-panel
install -m 0755 bin/panel.public bin/panel.next
mv -f bin/panel.next bin/panel
systemctl daemon-reload
systemctl start hosting-panel
for port in 2083 2087; do
 curl --fail --silent --show-error --retry 8 --retry-connrefused --retry-delay 1 --cacert /etc/hosting-native/tls/cert.pem "https://127.0.0.1:$port/healthz"
 curl --fail --silent --show-error "https://hostingmail.minhtech.com.vn:$port/healthz"
done
systemctl is-active hosting-panel hosting-agent
trap - ERR
printf '\nPASS public panel TLS/listeners deployed\n'
