#!/usr/bin/env bash
set -euo pipefail
cd /opt/hosting-native
test "$(id -u)" = 0
test "$(tail -n 1 /opt/hosting-native/panel-password-control-test.log)" = PASS
chmod 0755 bin/panel.panel-password
runuser -u hostingpanel -- env 'DATABASE_URL=postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel' bin/panel.panel-password --migrate
backup="/opt/hosting-native/backups/panel-password-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$backup"
cp -p bin/panel "$backup/panel"
profile=/etc/systemd/system/hosting-panel.service.d/20-panel-password-memory.conf
python3 - <<'PY'
import pathlib,os,stat
p=pathlib.Path('/etc/systemd/system/hosting-panel.service.d/20-panel-password-memory.conf')
for directory in reversed(p.parents):
 if not directory.exists(): continue
 s=directory.lstat()
 assert stat.S_ISDIR(s.st_mode) and s.st_uid==0 and s.st_mode&0o022==0, 'untrusted service configuration path'
if p.exists() or p.is_symlink():
 s=p.lstat()
 assert stat.S_ISREG(s.st_mode) and s.st_uid==0 and s.st_mode&0o022==0, 'untrusted memory profile'
 assert p.read_bytes()==b'# hosting-native panel password memory budget\n[Service]\nEnvironment=GOMEMLIMIT=160MiB\n', 'unmanaged memory profile drift'
PY
if test -f "$profile"; then cp -p "$profile" "$backup/memory.before"; else touch "$backup/memory.absent"; fi
rollback() {
 systemctl stop hosting-panel || true
 install -m 0755 "$backup/panel" bin/panel
 if test -f "$backup/memory.before"; then
  install -m 0644 "$backup/memory.before" "$profile"
 elif test -f "$backup/memory.absent"; then
  rm -f -- "$profile"
 fi
 systemctl daemon-reload
 systemctl start hosting-panel
}
trap rollback ERR
install -d -m 0755 /etc/systemd/system/hosting-panel.service.d
python3 - <<'PY'
from pathlib import Path
import os,tempfile
p=Path('/etc/systemd/system/hosting-panel.service.d/20-panel-password-memory.conf')
fd,name=tempfile.mkstemp(prefix='.password-memory-',dir=p.parent)
try:
 os.fchmod(fd,0o644)
 with os.fdopen(fd,'wb') as f:
  f.write(b'# hosting-native panel password memory budget\n[Service]\nEnvironment=GOMEMLIMIT=160MiB\n');f.flush();os.fsync(f.fileno())
 os.replace(name,p)
 directory=os.open(p.parent,os.O_DIRECTORY)
 try: os.fsync(directory)
 finally: os.close(directory)
finally:
 if os.path.exists(name): os.unlink(name)
PY
systemctl stop hosting-panel
install -m 0755 bin/panel.panel-password bin/panel
systemctl daemon-reload
systemctl start hosting-panel
systemctl is-active hosting-panel hosting-agent
curl --fail --silent --show-error --retry 8 --retry-connrefused --retry-delay 1 --cacert /etc/hosting-native/tls/cert.pem https://127.0.0.1:2083/healthz
trap - ERR
