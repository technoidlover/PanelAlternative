#!/usr/bin/env bash
set -euo pipefail
if [[ $(id -u) -ne 0 ]]; then echo 'Run as root' >&2; exit 1; fi
if [[ ! -x /opt/hosting-native/bin/panel || ! -x /opt/hosting-native/bin/hosting-agent ]]; then echo 'Upload the two Linux binaries first' >&2; exit 1; fi
export DEBIAN_FRONTEND=noninteractive
export NEEDRESTART_MODE=l
apt-get update -qq
apt-get install -y --no-install-recommends postgresql nginx ca-certificates openssl
getent group hosting-panel >/dev/null || groupadd --system hosting-panel
id hostingpanel >/dev/null 2>&1 || useradd --system --gid hosting-panel --home-dir /var/lib/hosting-native --no-create-home --shell /usr/sbin/nologin hostingpanel
install -d -m 0750 -o root -g hosting-panel /etc/hosting-native /etc/hosting-native/tls
install -d -m 0711 /srv/hosting-native /srv/hosting-native/accounts
systemctl enable --now postgresql nginx
if ! runuser -u postgres -- psql -tAc "SELECT 1 FROM pg_roles WHERE rolname='hostingpanel'" | grep -q 1; then
 runuser -u postgres -- createuser --no-superuser --no-createdb --no-createrole hostingpanel
fi
if ! runuser -u postgres -- psql -tAc "SELECT 1 FROM pg_database WHERE datname='hosting_panel'" | grep -q 1; then
 runuser -u postgres -- createdb -O hostingpanel hosting_panel
fi
if [[ ! -e /etc/hosting-native/panel.env ]]; then
 umask 077
 {
  printf 'DATABASE_URL=postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel\n'
  printf 'BOOTSTRAP_API_KEY=%s\n' "$(openssl rand -hex 32)"
 } > /etc/hosting-native/panel.env
fi
chown root:hosting-panel /etc/hosting-native/panel.env
chmod 0640 /etc/hosting-native/panel.env
if [[ ! -e /etc/hosting-native/tls/key.pem ]]; then
 openssl req -x509 -newkey rsa:3072 -sha256 -nodes -days 30 \
  -subj '/CN=hosting-native-development' \
  -addext 'subjectAltName=IP:127.0.0.1,IP:150.95.105.71,DNS:localhost' \
  -keyout /etc/hosting-native/tls/key.pem -out /etc/hosting-native/tls/cert.pem 2>/dev/null
fi
chown root:hosting-panel /etc/hosting-native/tls/*.pem
chmod 0640 /etc/hosting-native/tls/*.pem
runuser -u hostingpanel -- env 'DATABASE_URL=postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel' /opt/hosting-native/bin/panel --migrate
install -m 0644 /opt/hosting-native/deploy/hosting-panel.service /etc/systemd/system/hosting-panel.service
install -m 0644 /opt/hosting-native/deploy/hosting-agent.service /etc/systemd/system/hosting-agent.service
systemctl daemon-reload
systemctl enable hosting-agent hosting-panel
systemctl restart hosting-agent hosting-panel
systemctl is-active hosting-agent hosting-panel
printf 'Development services installed. Panel binds loopback only; use an SSH tunnel. No firewall changes made.\n'
