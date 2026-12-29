#!/usr/bin/env bash
set -Eeuo pipefail
umask 077
export PATH=/usr/sbin:/usr/bin:/sbin:/bin

HOST=hostingmail.minhtech.com.vn
IP=150.95.105.71
STATE=/var/lib/hosting-native-mailboxes-bootstrap
ACCOUNTS=/srv/hosting-native/accounts
LINEAGE=/etc/letsencrypt/live/$HOST
POLICY=/usr/sbin/policy-rc.d
HOOK=/etc/letsencrypt/renewal-hooks/deploy/hosting-native-mail-instances
OWNER="hosting-native-mailboxes-bootstrap-v1:$HOST:$IP"
UNITS=(dovecot.service dovecot.socket)
PACKAGES=(dovecot-core dovecot-imapd dovecot-lmtpd)

die() { echo "ERROR: $*" >&2; exit 1; }
[[ $EUID == 0 ]] || die 'Run as root on the authorized Ubuntu host.'
[[ $# == 0 ]] || die 'No arguments supported; host and paths are pinned.'
source /etc/os-release
[[ $ID == ubuntu && $VERSION_ID == 24.04 ]] || die 'Ubuntu 24.04 required.'
for cmd in python3 systemctl flock openssl apt-get dpkg-query postconf ip ss getent sha256sum; do
  command -v "$cmd" >/dev/null || die "Missing prerequisite: $cmd"
done
ip -4 -o addr show | awk '{split($4, a, "/"); print a[1]}' | grep -Fxq "$IP" || die "This host does not own IPv4 $IP."

safe_path() {
  python3 - "$1" <<'PY'
import os, pathlib, stat, sys
p = pathlib.Path(sys.argv[1])
if not p.is_absolute():
    raise SystemExit('Expected absolute path')
for part in [*reversed(p.parents), p]:
    if not os.path.lexists(part):
        continue
    s = part.lstat()
    if stat.S_ISLNK(s.st_mode) or s.st_uid != 0 or s.st_mode & 0o022:
        raise SystemExit(f'Unsafe privileged path: {part}')
    if not (stat.S_ISDIR(s.st_mode) or stat.S_ISREG(s.st_mode)):
        raise SystemExit(f'Unexpected privileged path type: {part}')
    if part != p and not stat.S_ISDIR(s.st_mode):
        raise SystemExit(f'Non-directory ancestor: {part}')
    if stat.S_ISREG(s.st_mode) and s.st_nlink != 1:
        raise SystemExit(f'Hard-linked privileged file: {part}')
PY
}

for path in "$STATE" "$STATE/owner" "$STATE/lock" "$STATE/policy-template" "$POLICY" \
  "$HOOK" "$STATE/renewal-hook-candidate" "$STATE/renewal-hook-installed" \
  /etc/systemd/system /run/systemd/system /etc/postfix/main.cf /etc/postfix/master.cf \
  /var/lib/hosting-native-mail-transport/owner; do
  safe_path "$path"
done
[[ ! -e $POLICY && ! -L $POLICY ]] || die 'Existing policy-rc.d preserved. Reconcile it manually before running.'
[[ $(cat /var/lib/hosting-native-mail-transport/owner) == "hosting-native-staged-smtp-v1:$HOST:$IP" ]] || die 'Existing staged transport ownership marker required.'

check_postfix() {
  [[ $(postconf -h myhostname) == "$HOST" ]] || die 'Unexpected Postfix identity.'
  [[ $(postconf -h smtpd_relay_restrictions) == reject ]] || die 'Postfix must retain reject-all relay policy.'
  [[ $(postconf -h smtpd_recipient_restrictions) == reject ]] || die 'Postfix must retain reject-all recipient policy.'
  [[ $(postconf -h smtpd_sasl_auth_enable) == no ]] || die 'Postfix AUTH must remain disabled.'
  for parameter in mynetworks mydestination relay_domains virtual_alias_domains virtual_alias_maps virtual_mailbox_domains virtual_mailbox_maps transport_maps; do
    [[ -z $(postconf -h "$parameter") ]] || die "Unexpected Postfix acceptance/routing setting: $parameter"
  done
}
check_postfix
POSTFIX_BEFORE=$(sha256sum /etc/postfix/main.cf /etc/postfix/master.cf)

# Read the existing mount and kernel quota state; never mount, format or enable quotas here.
python3 - "$ACCOUNTS" <<'PY'
import ctypes, os, pathlib, re, stat, sys
root = pathlib.Path(sys.argv[1])
for p in [*reversed(root.parents), root]:
    s = p.lstat()
    if not stat.S_ISDIR(s.st_mode) or s.st_uid != 0 or s.st_mode & 0o022:
        raise SystemExit(f'Unsafe accounts ancestor: {p}')
def unescape(value):
    return re.sub(r'\\([0-7]{3})', lambda m: chr(int(m[1], 8)), value)
mounts = []
for line in pathlib.Path('/proc/self/mountinfo').read_text().splitlines():
    left, right = line.split(' - ', 1)
    a, b = left.split(), right.split()
    if unescape(a[4]) == str(root):
        mounts.append((a, b))
if len(mounts) != 1:
    raise SystemExit('Expected exactly one existing accounts mount')
a, b = mounts[0]
if a[3] != '/' or b[0] != 'ext4' or 'rw' not in a[5].split(','):
    raise SystemExit('Expected writable whole ext4 accounts filesystem')
device = pathlib.Path(unescape(b[1]))
if not device.is_absolute():
    raise SystemExit('Expected absolute quota block device')
ds, rs = device.stat(), root.stat()
numbers = tuple(map(int, a[2].split(':')))
if not stat.S_ISBLK(ds.st_mode) or (os.major(ds.st_rdev), os.minor(ds.st_rdev)) != numbers or (os.major(rs.st_dev), os.minor(rs.st_dev)) != numbers or rs.st_gid != 0:
    raise SystemExit('Accounts mount device identity mismatch')
marker = root / '.hosting-native-quota-volume'
s = marker.lstat()
if not stat.S_ISREG(s.st_mode) or stat.S_IMODE(s.st_mode) != 0o600 or (s.st_uid, s.st_gid, s.st_nlink, s.st_dev) != (0, 0, 1, rs.st_dev):
    raise SystemExit('Unsafe or missing accounts quota marker')
if marker.read_text() != 'hosting-native quota account volume v1\n':
    raise SystemExit('Unknown accounts quota marker')
class Dqinfo(ctypes.Structure):
    _fields_ = [('block_grace', ctypes.c_uint64), ('inode_grace', ctypes.c_uint64),
                ('flags', ctypes.c_uint32), ('valid', ctypes.c_uint32)]
libc = ctypes.CDLL(None, use_errno=True)
libc.quotactl.argtypes = [ctypes.c_int, ctypes.c_char_p, ctypes.c_int, ctypes.c_void_p]
libc.quotactl.restype = ctypes.c_int
fmt, info = ctypes.c_uint32(), Dqinfo()
for command, data in ((0x800004 << 8, fmt), (0x800005 << 8, info)):
    if libc.quotactl(ctypes.c_int(command), os.fsencode(device), 0, ctypes.byref(data)) != 0:
        raise SystemExit(f'Existing native user quota unavailable (errno {ctypes.get_errno()})')
if fmt.value != 4 or not info.flags & (1 << 16):
    raise SystemExit('Expected active ext4 internal user quotas')
print('Existing accounts filesystem and native user quota verified')
PY

# Certbot live leaves are intentional symlinks; all resolved archive paths must be safe.
python3 - "$HOST" <<'PY'
import os, pathlib, re, ssl, stat, sys
host = sys.argv[1]
live = pathlib.Path('/etc/letsencrypt/live') / host
archive = pathlib.Path('/etc/letsencrypt/archive') / host
def safe(p, private=False):
    for part in [*reversed(p.parents), p]:
        s = part.lstat()
        if stat.S_ISLNK(s.st_mode) or s.st_uid != 0 or s.st_mode & 0o022:
            raise SystemExit(f'Unsafe TLS path: {part}')
        if part != p and not stat.S_ISDIR(s.st_mode):
            raise SystemExit(f'Non-directory TLS ancestor: {part}')
    if private and (not stat.S_ISREG(s.st_mode) or s.st_gid != 0 or s.st_mode & 0o077 or s.st_nlink != 1):
        raise SystemExit('Private key must be a root-only regular file')
safe(live)
safe(archive)
versions = set()
for name in ('cert', 'chain', 'fullchain', 'privkey'):
    p = live / (name + '.pem')
    s = p.lstat()
    if not stat.S_ISLNK(s.st_mode) or s.st_uid != 0:
        raise SystemExit(f'Expected root-owned Certbot live symlink: {p}')
    target = p.resolve(strict=True)
    match = re.fullmatch(re.escape(name) + r'([1-9][0-9]*)\.pem', target.name)
    if target.parent != archive or not match:
        raise SystemExit(f'Certificate escapes pinned lineage: {p}')
    safe(target, private=name == 'privkey')
    if not target.is_file():
        raise SystemExit(f'Not a regular certificate file: {target}')
    versions.add(match[1])
if len(versions) != 1:
    raise SystemExit('Certificate/key lineage generations differ')
ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
ctx.load_cert_chain(str(live / 'fullchain.pem'), str(live / 'privkey.pem'))
print('Pinned root-owned TLS lineage and matching private key load verified')
PY
openssl x509 -in "$LINEAGE/fullchain.pem" -noout -checkhost "$HOST"
openssl x509 -in "$LINEAGE/fullchain.pem" -noout -checkend 86400
openssl verify -purpose sslserver -verify_hostname "$HOST" -CApath /etc/ssl/certs \
  -untrusted "$LINEAGE/chain.pem" "$LINEAGE/cert.pem"

owned=0
if [[ -e $STATE ]]; then
  [[ -d $STATE && $(stat -c '%a:%u:%g' "$STATE") == 700:0:0 ]] || die 'Bootstrap directory must be root:root 0700.'
  [[ -f $STATE/owner && $(stat -c '%a:%u:%g' "$STATE/owner") == 600:0:0 ]] || die 'Unsafe ownership marker.'
  [[ $(cat "$STATE/owner") == "$OWNER" ]] || die 'Unknown bootstrap ownership marker.'
  owned=1
else
  python3 - <<'PY'
import os, pathlib, subprocess
result = subprocess.run(['dpkg-query', '-W', '-f=${db:Status-Status} ${binary:Package}\n', 'dovecot*'], capture_output=True, text=True)
if result.returncode not in (0, 1):
    raise SystemExit('Cannot inspect existing Dovecot packages')
if any(line.split()[0] != 'not-installed' for line in result.stdout.splitlines() if line.strip()):
    raise SystemExit('Unmanaged Dovecot package state exists; refusing takeover')
for name in ('/etc/dovecot', '/var/lib/dovecot', '/run/dovecot', '/usr/sbin/dovecot',
             '/usr/bin/doveadm', '/usr/lib/dovecot', '/usr/share/dovecot',
             '/usr/local/etc/dovecot', '/usr/local/sbin/dovecot', '/usr/local/bin/doveadm',
             '/usr/local/lib/dovecot', '/lib/systemd/system/dovecot.service',
             '/lib/systemd/system/dovecot.socket', '/usr/lib/systemd/system/dovecot.service',
             '/usr/lib/systemd/system/dovecot.socket'):
    if os.path.lexists(name):
        raise SystemExit(f'Unmanaged Dovecot artifact exists: {name}')
for database in ('passwd', 'group'):
    for name in ('dovecot', 'dovenull'):
        result = subprocess.run(['getent', database, name], stdout=subprocess.DEVNULL)
        if result.returncode != 2:
            raise SystemExit(f'Preexisting or unverifiable native {database} entry: {name}')
PY
fi

check_hook_ownership() {
  safe_path "$HOOK"
  if [[ -e $HOOK ]]; then
    (( owned )) || die 'Unmanaged native mail renewal hook exists; preserved.'
    [[ -f $HOOK ]] || die 'Renewal hook is not a regular file.'
    if ! cmp -s "$HOOK" "$STATE/renewal-hook-installed" && ! cmp -s "$HOOK" "$STATE/renewal-hook-candidate"; then
      die 'Renewal hook differs from owned installed/candidate copy; preserved for review.'
    fi
  fi
}
check_hook_ownership
[[ -d ${HOOK%/*} ]] || die 'Existing Certbot deploy-hook directory required.'

check_global_units() {
  local unit path state
  for unit in "${UNITS[@]}"; do
    state=$(systemctl show "$unit" --property=ActiveState --value) || die "Cannot inspect $unit"
    [[ $state == inactive || $state == failed ]] || die "Global $unit must already be inactive; no automatic stop."
    for path in "/etc/systemd/system/$unit.d" "/run/systemd/system/$unit.d" "/run/systemd/system/$unit"; do
      [[ ! -e $path && ! -L $path ]] || die "Unmanaged systemd override preserved: $path"
    done
    path=/etc/systemd/system/$unit
    if [[ -L $path ]]; then
      (( owned )) || die "Unmanaged global unit mask/alias: $path"
      [[ $(readlink "$path") == /dev/null ]] || die "Unmanaged unit alias: $path"
      safe_path "$STATE/mask-$unit"
      [[ -f $STATE/mask-$unit && $(cat "$STATE/mask-$unit") == "$OWNER:$unit" ]] || die "Mask has no matching ownership record: $unit"
      [[ $(stat -c %u "$path") == 0 ]] || die "Unsafe mask owner: $path"
    else
      [[ ! -e $path ]] || die "Unmanaged systemd unit preserved: $path"
    fi
  done
}
check_global_units
if ss -lntH | awk '{print $4}' | grep -Eq ':(110|143|993|995)$'; then
  die 'An IMAP/POP listener already exists; reconcile it manually.'
fi

if (( ! owned )); then
  mkdir -m 0700 "$STATE"
  chown root:root "$STATE"
  (set -o noclobber; printf '%s\n' "$OWNER" > "$STATE/owner")
  chown root:root "$STATE/owner"
  owned=1
fi
exec 9>"$STATE/lock"
flock -n 9 || die 'Another mailbox bootstrap installer is running.'
check_global_units
success=0
policy_created=0
policy_identity=''
cleanup() {
  local rc=$?
  trap - EXIT
  if (( policy_created )); then
    if [[ -f $POLICY && ! -L $POLICY && $(stat -c '%d:%i' "$POLICY") == "$policy_identity" ]] && cmp -s "$POLICY" "$STATE/policy-template"; then
      rm -- "$POLICY" || rc=1
    else
      echo 'Temporary policy changed; preserved for administrator review.' >&2
      rc=1
    fi
  fi
  if (( ! success )); then
    echo 'Bootstrap incomplete. This installer never removes owned global Dovecot masks. Verify them, review and rerun; never unmask the global service.' >&2
  fi
  exit "$rc"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# Write intent before creating each persistent mask so interrupted runs can resume.
for unit in "${UNITS[@]}"; do
  path=/etc/systemd/system/$unit
  record=$STATE/mask-$unit
  safe_path "$record"
  if [[ -e $record ]]; then
    [[ -f $record && $(cat "$record") == "$OWNER:$unit" ]] || die "Unknown mask ownership record: $unit"
  else
    (set -o noclobber; printf '%s\n' "$OWNER:$unit" > "$record")
  fi
  if [[ ! -e $path && ! -L $path ]]; then
    ln -s /dev/null "$path"
  fi
done
systemctl daemon-reload
check_global_units
python3 - "$STATE" <<'PY'
import os, pathlib, sys
state = pathlib.Path(sys.argv[1])
for p in (state / 'owner', state / 'mask-dovecot.service', state / 'mask-dovecot.socket',
          state, state.parent, pathlib.Path('/etc/systemd/system')):
    fd = os.open(p, os.O_RDONLY | os.O_NOFOLLOW)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)
PY

printf '#!/bin/sh\n# Temporary hosting-native-mailboxes-bootstrap-v1 package guard.\nexit 101\n' > "$STATE/policy-template"
(set -o noclobber; cat "$STATE/policy-template" > "$POLICY") || die 'policy-rc.d appeared concurrently; preserved.'
policy_created=1
policy_identity=$(stat -c '%d:%i' "$POLICY")
chmod 0755 "$POLICY"
export DEBIAN_FRONTEND=noninteractive
apt-get update
apt-get -s --no-remove --no-upgrade install --no-install-recommends "${PACKAGES[@]}" > "$STATE/apt-plan.txt"
if grep -Eq '^(Inst|Conf|Remv) postfix([ :]|$)' "$STATE/apt-plan.txt"; then
  die 'Package plan would alter Postfix; administrator review required.'
fi
apt-get -y --no-remove --no-upgrade -o Dpkg::Options::=--force-confold \
  install --no-install-recommends "${PACKAGES[@]}"

[[ $(dovecot --version) =~ ^2\.3\.[0-9]+([[:space:]]|$) ]] || die 'Dovecot 2.3.x required; no activation performed.'
doveadm -O pw -l > "$STATE/password-schemes.txt"
python3 - "$STATE/password-schemes.txt" <<'PY'
import grp, pathlib, pwd, sys
if 'ARGON2ID' not in pathlib.Path(sys.argv[1]).read_text().split():
    raise SystemExit('ARGON2ID unavailable; a Dovecot build with libsodium support is required')
users = [pwd.getpwnam(name) for name in ('dovecot', 'dovenull')]
for u in users:
    if u.pw_uid <= 0 or u.pw_gid <= 0 or grp.getgrgid(u.pw_gid).gr_name != u.pw_name or u.pw_shell not in ('/usr/sbin/nologin', '/sbin/nologin', '/bin/false'):
        raise SystemExit(f'Unexpected native Dovecot system identity: {u.pw_name}')
if users[0].pw_uid == users[1].pw_uid:
    raise SystemExit('dovecot and dovenull must have distinct native UIDs')
print('ARGON2ID capability and package-created native service identities verified')
PY
check_global_units
for unit in "${UNITS[@]}"; do
  [[ $(systemctl is-enabled "$unit" 2>/dev/null || true) == masked ]] || die "Persistent mask not effective: $unit"
done
check_postfix
[[ $(sha256sum /etc/postfix/main.cf /etc/postfix/master.cf) == "$POSTFIX_BEFORE" ]] || die 'Postfix configuration changed during bootstrap; inspect concurrent package/operator actions.'
if ss -lntH | awk '{print $4}' | grep -Eq ':(110|143|993|995)$'; then
  die 'Unexpected IMAP/POP listener after package installation.'
fi

# Retain both copies so a crash before/after atomic replacement is safely retryable.
check_hook_ownership
cat > "$STATE/renewal-hook-candidate" <<'MAIL_RENEWAL'
#!/usr/bin/python3 -I
# hosting-native-mailboxes-renewal-v1 hostingmail.minhtech.com.vn
import os
import pathlib
import re
import stat
import subprocess
import sys

LINEAGE = '/etc/letsencrypt/live/hostingmail.minhtech.com.vn'
CONFIG = pathlib.Path('/etc/hosting-native-mail')
AGENT = pathlib.Path('/opt/hosting-native/bin/hosting-agent')
SYSTEMD = pathlib.Path('/etc/systemd/system')
ENV = {'PATH': '/usr/sbin:/usr/bin:/sbin:/bin', 'LANG': 'C'}


def safe(path, directory=False, mode=None):
    for part in [*reversed(path.parents), path]:
        s = part.lstat()
        if stat.S_ISLNK(s.st_mode) or s.st_uid != 0 or s.st_gid != 0 or s.st_mode & 0o022:
            raise ValueError('unsafe ownership/path')
        if part != path and not stat.S_ISDIR(s.st_mode):
            raise ValueError('non-directory ancestor')
    if directory:
        if not stat.S_ISDIR(s.st_mode):
            raise ValueError('not a directory')
    elif not stat.S_ISREG(s.st_mode) or s.st_nlink != 1:
        raise ValueError('not a single-link regular file')
    if mode is not None and stat.S_IMODE(s.st_mode) != mode:
        raise ValueError('unexpected permissions')


def run(args):
    return subprocess.run(args, env=ENV, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                          stderr=subprocess.DEVNULL, text=True, timeout=20, check=False)


def active(unit, path, username):
    props = 'Id,LoadState,ActiveState,SubState,FragmentPath,DropInPaths,NeedDaemonReload,CanReload,Slice'
    result = run(['/usr/bin/systemctl', '--no-pager', '--no-ask-password', 'show', unit, '--property=' + props])
    values = dict(line.split('=', 1) for line in result.stdout.splitlines() if '=' in line)
    # Removed units may report not-found with a nonzero status but explicit inactive state.
    if values.get('ActiveState') in ('inactive', 'failed'):
        return False
    if result.returncode:
        raise ValueError('unit state unavailable')
    if values.get('ActiveState') != 'active':
        return False
    expected = {'Id': unit, 'LoadState': 'loaded', 'SubState': 'running',
                'FragmentPath': str(path), 'DropInPaths': '', 'NeedDaemonReload': 'no',
                'CanReload': 'yes', 'Slice': 'hosting-native-' + username + '.slice'}
    if any(values.get(key) != value for key, value in expected.items()):
        raise ValueError('unit is not the expected reloadable managed instance')
    return True


def refresh(username):
    config = CONFIG / username
    unit = 'hosting-native-mail-' + username + '.service'
    path = SYSTEMD / unit
    # Normal deletion retains state.json but removes the unit and Dovecot config.
    # Read-only unit discovery must precede checks of files needed only by running instances.
    if not active(unit, path, username):
        return
    safe(config, directory=True, mode=0o700)
    for file, mode in ((path, 0o644), (config / 'dovecot.conf', 0o600), (config / 'state.json', 0o600)):
        safe(file, mode=mode)
    marker = '# hosting-native-mail-v1 ' + username + '\n'
    contents = path.read_text()
    conf = (config / 'dovecot.conf').read_text()
    if not contents.startswith(marker) or not conf.startswith(marker):
        raise ValueError('missing managed marker')
    for directive in ('ExecCondition=+' + str(AGENT) + ' --mail-guard ' + username,
                      'ExecReload=/bin/kill -HUP $MAINPID',
                      'ExecStart=/usr/sbin/dovecot -F -c ' + str(config / 'dovecot.conf')):
        if directive not in contents.splitlines():
            raise ValueError('missing guarded reload contract')
    for directive in ('ssl_cert = <' + LINEAGE + '/fullchain.pem', 'ssl_key = <' + LINEAGE + '/privkey.pem'):
        if directive not in conf.splitlines():
            raise ValueError('unexpected certificate lineage')
    safe(AGENT)
    if not os.access(AGENT, os.X_OK):
        raise ValueError('guard executable unavailable')
    if run([str(AGENT), '--mail-guard', username]).returncode:
        print('Native mail renewal: guard denied ' + username + '; no refresh attempted', file=sys.stderr)
        return
    # Never replace a queued stop, or refresh a service that became inactive during guard evaluation.
    if not active(unit, path, username):
        return
    result = run(['/usr/bin/systemctl', '--no-ask-password', '--job-mode=fail',
                  'try-reload-or-restart', unit])
    if result.returncode:
        raise ValueError('refresh failed or conflicted with lifecycle job')


def main():
    if os.environ.get('RENEWED_LINEAGE') != LINEAGE:
        return 0
    if os.geteuid() != 0:
        raise ValueError('root required')
    if not os.path.lexists(CONFIG):
        return 0
    safe(CONFIG, directory=True)
    failed = False
    for entry in sorted(CONFIG.iterdir(), key=lambda p: p.name):
        if not re.fullmatch(r'[a-z][a-z0-9]{2,23}', entry.name):
            continue
        try:
            refresh(entry.name)
        except (OSError, ValueError, subprocess.SubprocessError):
            print('Native mail renewal: unsafe or failed instance ' + entry.name + '; operator review required', file=sys.stderr)
            failed = True
    return int(failed)


if __name__ == '__main__':
    try:
        sys.exit(main())
    except (OSError, ValueError, subprocess.SubprocessError):
        sys.exit('Native mail renewal prerequisites failed; no global service action attempted')
MAIL_RENEWAL
python3 - "$STATE" "$HOOK" <<'PY'
import os, pathlib, tempfile, sys
state, hook = map(pathlib.Path, sys.argv[1:])
with (state / 'renewal-hook-candidate').open('rb') as f:
    candidate = f.read()
    os.fsync(f.fileno())
directory = os.open(state, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
try:
    os.fsync(directory)
finally:
    os.close(directory)
compile(candidate, str(hook), 'exec')
for target, mode in ((hook, 0o750), (state / 'renewal-hook-installed', 0o600)):
    fd, temp = tempfile.mkstemp(prefix='.native-mail-renewal-', dir=target.parent)
    try:
        with os.fdopen(fd, 'wb') as f:
            f.write(candidate)
            f.flush()
            os.fchmod(f.fileno(), mode)
            os.fchown(f.fileno(), 0, 0)
            os.fsync(f.fileno())
        os.replace(temp, target)
        directory = os.open(target.parent, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
        try:
            os.fsync(directory)
        finally:
            os.close(directory)
    finally:
        if os.path.lexists(temp):
            os.unlink(temp)
PY
success=1
echo "Mailbox prerequisites installed for $HOST. Global dovecot.service and dovecot.socket remain masked and inactive."
echo "Owned certificate deploy hook installed at $HOOK; no renewal or instance refresh invoked by this installer."
echo 'No account configuration, instance activation, Postfix change, firewall change, certificate issuance or email delivery performed.'
