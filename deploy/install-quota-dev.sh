#!/usr/bin/env bash
set -euo pipefail
[[ $EUID -eq 0 ]] || { echo 'Run as root' >&2; exit 1; }
volume_dir=/var/lib/hosting-native
volume_image=/var/lib/hosting-native/accounts.ext4
volume_claim=/var/lib/hosting-native/.accounts-volume-owned
accounts_mount=/srv/hosting-native/accounts
[[ $(realpath -m "$volume_dir") == "$volume_dir" && $(realpath -m "$accounts_mount") == "$accounts_mount" ]] || { echo 'Refusing symlink storage paths' >&2; exit 1; }
install -d -m 0700 "$volume_dir"
[[ $(stat -c %u "$volume_dir") == 0 ]] || { echo 'Storage directory must be root owned' >&2; exit 1; }
test -d "$accounts_mount"
if mountpoint -q "$accounts_mount"; then
  test -f "$volume_claim" && test -f "$accounts_mount/.hosting-native-quota-volume" || { echo 'Refusing unmanaged existing mount' >&2; exit 1; }
  [[ $(findmnt -n -o FSTYPE -M "$accounts_mount") == ext4 ]] || exit 1
else
  [[ -z $(find "$accounts_mount" -mindepth 1 -maxdepth 1 -print -quit) ]] || { echo 'Accounts directory must be empty; no automatic migration' >&2; exit 1; }
  if [[ -e "$volume_image" || -L "$volume_image" ]]; then
    test -f "$volume_claim" && test ! -L "$volume_image" && [[ $(stat -c %u "$volume_image") == 0 ]] || { echo 'Refusing unmanaged existing image' >&2; exit 1; }
    [[ $(blkid -p -s TYPE -o value "$volume_image") == ext4 ]] || { echo 'Existing image is not the expected filesystem' >&2; exit 1; }
  else
    [[ $(df --output=avail -B1 /var/lib | tail -n 1) -gt 10737418240 ]] || { echo 'Need at least 10 GiB free before creating dev volume' >&2; exit 1; }
    (set -o noclobber; printf '%s\n' 'hosting-native accounts quota development image' > "$volume_claim")
    chmod 0600 "$volume_claim"
    (set -o noclobber; : > "$volume_image")
    chmod 0600 "$volume_image"
    truncate -s 8G "$volume_image"
    # Only this newly created, fixed, root-owned regular file is formatted.
    mkfs.ext4 -q -F -L hosting-accounts -O quota -E quotatype=usrquota "$volume_image"
  fi
  mount -t ext4 -o loop,usrquota,nodev,nosuid "$volume_image" "$accounts_mount"
  chmod 0711 "$accounts_mount"
  printf '%s\n' 'hosting-native quota account volume v1' > "$accounts_mount/.hosting-native-quota-volume"
  chmod 0600 "$accounts_mount/.hosting-native-quota-volume"
  chown root:root "$accounts_mount/.hosting-native-quota-volume"
fi
quotaon -p -u "$accounts_mount" || true
repquota -u -n -O csv "$accounts_mount"
python3 - <<'PY'
import os, pathlib, tempfile
fstab = pathlib.Path('/etc/fstab')
line = '/var/lib/hosting-native/accounts.ext4 /srv/hosting-native/accounts ext4 loop,usrquota,nodev,nosuid,nofail 0 2 # hosting-native-quota-volume\n'
current = fstab.read_text()
matches = [row for row in current.splitlines() if row.strip() and not row.lstrip().startswith('#') and len(row.split()) > 1 and row.split()[1] == '/srv/hosting-native/accounts']
if matches and matches != [line.rstrip('\n')]:
    raise SystemExit('Refusing conflicting fstab mount entry')
if not matches:
    backup = pathlib.Path('/etc/fstab.hosting-native-pre-quota')
    if not backup.exists():
        with backup.open('xb') as handle:
            handle.write(current.encode())
        backup.chmod(0o600)
    fd, tmp = tempfile.mkstemp(prefix='.fstab-hosting-', dir='/etc')
    try:
        with os.fdopen(fd, 'w') as handle:
            handle.write(current.rstrip('\n')+'\n'+line)
            handle.flush(); os.fsync(handle.fileno())
        os.chmod(tmp, 0o644); os.chown(tmp, 0, 0)
        os.replace(tmp, fstab)
    finally:
        if os.path.exists(tmp): os.unlink(tmp)
PY
systemctl daemon-reload
findmnt -M "$accounts_mount"
