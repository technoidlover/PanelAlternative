#!/usr/bin/env bash
set -Eeuo pipefail
umask 077
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
[[ $EUID == 0 ]] || { echo 'Run as root on the authorized Ubuntu host.' >&2; exit 1; }
[[ $# == 0 ]] || { echo 'No arguments supported; host and paths are pinned.' >&2; exit 1; }
SCRIPT_DIR=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
exec python3 - "$SCRIPT_DIR" <<'PY'
import fcntl
import grp
import hashlib
import json
import os
from pathlib import Path
import pwd
import re
import shutil
import signal
import smtplib
import socket
import stat
import subprocess
import sys
import tempfile
import time

HOST = 'hostingmail.minhtech.com.vn'
IP = '150.95.105.71'
STATE = Path('/var/lib/hosting-native-smtp-routing')
BOOT = Path('/var/lib/hosting-native-mail-transport')
OWNER = f'hosting-native-smtp-routing-v1:{HOST}:{IP}\n'
SOURCE = Path(sys.argv[1])
MAIN = Path('/etc/postfix/main.cf')
MASTER = Path('/etc/postfix/master.cf')
ENV = Path('/etc/hosting-native/mail-router.env')
UNITDIR = Path('/etc/systemd/system')
UNITS = ('hosting-mail-router.service', 'hosting-mail-router.socket',
         'hosting-mail-policy.service', 'hosting-mail-policy.socket')
SOCKET_UNITS = tuple(u for u in UNITS if u.endswith('.socket'))
SERVICE_UNITS = tuple(u for u in UNITS if u.endswith('.service'))
SOCKDIR = Path('/run/hosting-native-smtp')
SOCKET = SOCKDIR / 'socketmap'
POLICY_SOCKET = SOCKDIR / 'policy'
ENABLEMENTS = {UNITDIR / 'sockets.target.wants' / u: '../' + u for u in SOCKET_UNITS}
BINARY = Path('/opt/hosting-native/bin/hosting-mail-router')
POLICY_BINARY = Path('/opt/hosting-native/bin/hosting-mail-policy')
BINARY_PATHS = (BINARY, POLICY_BINARY)
TARGETS = (MAIN, MASTER, ENV, *(UNITDIR / n for n in UNITS))
LEGACY_TARGETS = TARGETS[:5]
POLICY_CONTEXT = 'hosting-native-staged-eod-v1'
POLICY_DEFER = '451 4.3.0 Recipient authorization unavailable; retry later'
POLICY_ENDPOINT = f'check_policy_service unix:{POLICY_SOCKET}'
STAGED = {
    'smtpd_relay_restrictions': 'reject_unauth_destination',
    'smtpd_recipient_restrictions': 'reject_non_fqdn_recipient,reject_unlisted_recipient,' + POLICY_ENDPOINT,
    'smtpd_end_of_data_restrictions': POLICY_ENDPOINT,
    'smtpd_policy_service_policy_context': POLICY_CONTEXT,
    'smtpd_policy_service_timeout': '5s',
    'smtpd_policy_service_try_limit': '1',
    'smtpd_policy_service_default_action': POLICY_DEFER,
    'smtpd_policy_service_max_idle': '60s',
    'smtpd_policy_service_max_ttl': '120s',
    'smtpd_policy_service_request_limit': '0',
    'smtpd_recipient_limit': '50',
    'smtpd_discard_ehlo_keywords': 'chunking',
    'smtpd_milters': '',
    'smtpd_reject_unlisted_recipient': 'yes',
    'smtpd_sasl_auth_enable': 'no',
    'smtpd_authorized_xforward_hosts': '',
    'smtpd_authorized_xclient_hosts': '',
    'message_size_limit': '1048576',
}

def die(message):
    raise RuntimeError(message)

def run(*args, timeout=30):
    return subprocess.run(args, check=True, text=True, stdout=subprocess.PIPE,
                          stderr=subprocess.PIPE, timeout=timeout).stdout.strip()

def active(unit):
    return subprocess.run(['systemctl', 'is-active', '--quiet', unit], timeout=15).returncode == 0

def safe(path):
    path = Path(path)
    if not path.is_absolute():
        die(f'Expected absolute path: {path}')
    for p in (*reversed(path.parents), path):
        if not os.path.lexists(p):
            continue
        s = p.lstat()
        if (s.st_uid != 0 or s.st_mode & 0o022 or stat.S_ISLNK(s.st_mode)
                or not (stat.S_ISREG(s.st_mode) or stat.S_ISDIR(s.st_mode))
                or (p != path and not stat.S_ISDIR(s.st_mode))
                or (stat.S_ISREG(s.st_mode) and s.st_nlink != 1)):
            die(f'Unsafe privileged path: {p}')

def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()

def snapshot(path):
    safe(path)
    if not path.exists():
        return None
    s = path.stat()
    if not stat.S_ISREG(s.st_mode):
        die(f'Expected regular file: {path}')
    return {'sha256': digest(path), 'mode': stat.S_IMODE(s.st_mode),
            'uid': s.st_uid, 'gid': s.st_gid}

def replace(path, data, mode=0o644):
    safe(path)
    fd, name = tempfile.mkstemp(prefix='.smtp-routing-', dir=path.parent)
    try:
        with os.fdopen(fd, 'wb') as out:
            out.write(data)
            out.flush()
            os.fsync(out.fileno())
            os.fchmod(out.fileno(), mode)
        os.replace(name, path)
    finally:
        if os.path.exists(name):
            os.unlink(name)

def config(name):
    return run('postconf', '-h', name)

def enablement(path, target):
    if (not path.is_symlink() or os.readlink(path) != target
            or path.lstat().st_uid != 0):
        die(f'Socket enablement drift; refusing overwrite: {path}')

def check_staged():
    overrides = {}
    for line in run('postconf', '-P').splitlines():
        key, sep, value = line.partition('=')
        prefix = '127.0.0.1:2525/inet/'
        if sep and key.strip().startswith(prefix):
            overrides[key.strip()[len(prefix):]] = value.strip()
    if overrides != STAGED:
        die('Staged SMTP overrides differ from exact EOD policy contract')
    for key, value in {
        'default_transport': 'retry:4.3.0 Outbound disabled',
        'relay_transport': 'retry:4.3.0 Outbound disabled',
        'virtual_transport': 'error:5.1.1 Unknown native mailbox',
    }.items():
        if config(key) != value:
            die(f'Unexpected routing fallback: {key}')

def check_policy():
    expected = {'myhostname': HOST, 'smtpd_relay_restrictions': 'reject',
                'smtpd_recipient_restrictions': 'reject', 'smtpd_sasl_auth_enable': 'no',
                'smtp_sasl_auth_enable': 'no', 'authorized_submit_users': 'root'}
    expected['smtpd_milters'] = ''
    for key, value in expected.items():
        if config(key) != value:
            die(f'Unexpected public policy: {key}')
    for key in ('mynetworks', 'mydestination', 'relay_domains', 'virtual_alias_domains',
                'virtual_alias_maps', 'alias_maps', 'alias_database', 'local_recipient_maps'):
        if config(key):
            die(f'Unexpected acceptance or rewriting: {key}')

def listeners():
    result = []
    for line in run('ss', '-H', '-lnt').splitlines():
        fields = line.split()
        if len(fields) > 3 and fields[3].rsplit(':', 1)[-1] == '2525':
            result.append(fields[3])
    return result

def verify_live():
    check_policy()
    check_staged()
    if listeners() != ['127.0.0.1:2525']:
        die('TCP2525 must listen exclusively on 127.0.0.1')
    safe(SOCKDIR)
    if stat.S_IMODE(SOCKDIR.stat().st_mode) != 0o755 or SOCKDIR.stat().st_gid != 0:
        die('Socket directory must be root:root 0755')
    for path in (SOCKET, POLICY_SOCKET):
        s = path.lstat()
        if (not stat.S_ISSOCK(s.st_mode) or s.st_uid != 0
                or s.st_gid != grp.getgrnam('postfix').gr_gid or stat.S_IMODE(s.st_mode) != 0o660):
            die(f'Socket must be root:postfix 0660: {path}')
    # An unknown RCPT never reaches the policy endpoint; probe it directly as root.
    with socket.socket(socket.AF_UNIX) as client:
        client.settimeout(8)
        client.connect(str(POLICY_SOCKET))
        probes = (b'request=unknown\n\n',
                  ('request=smtpd_access_policy\nprotocol_state=RCPT\n'
                   f'policy_context={POLICY_CONTEXT}\nsender=\n\n').encode(),
                  ('request=smtpd_access_policy\n'
                   f'policy_context={POLICY_CONTEXT}\n'
                   'protocol_state=END-OF-MESSAGE\ninstance=probe.1\nsender=\n'
                   'recipient=\nrecipient_count=1\nsize=1\n\n').encode())
        for probe in probes:
            client.sendall(probe)
            reply = b''
            while not reply.endswith(b'\n\n'):
                chunk = client.recv(1)
                if not chunk or len(reply) + len(chunk) >= 16384:
                    die('Truncated or oversized policy response')
                reply += chunk
            if reply != f'action={POLICY_DEFER}\n\n'.encode():
                die('Unknown/missing-instance/missing-RCPT-state policy request must return the constant 451 frame')
    # Unknown lookups exercise activation and framing without creating mail.
    with socket.socket(socket.AF_UNIX) as client:
        client.settimeout(8)
        client.connect(str(SOCKET))
        for query in (b'domains absent-routing-probe.invalid',
                      b'recipients nobody@absent-routing-probe.invalid',
                      b'transport absent-routing-probe.invalid'):
            client.sendall(str(len(query)).encode() + b':' + query + b',')
            header = b''
            while True:
                c = client.recv(1)
                if c == b':':
                    break
                if not c or not c.isdigit() or len(header) >= 4:
                    die('Invalid socketmap netstring header')
                header += c
            size = int(header)
            if size > 512:
                die('Oversized socketmap reply')
            data = b''
            while len(data) < size + 1:
                chunk = client.recv(size + 1 - len(data))
                if not chunk:
                    die('Truncated socketmap reply')
                data += chunk
            if data[-1:] != b',' or data[:-1].strip() != b'NOTFOUND':
                die(f'Unknown socketmap lookup failed: {data!r}')
    for unit in UNITS:
        if not active(unit):
            die(f'Unit did not remain active after socket activation: {unit}')
    for port in (25, 2525):
        with smtplib.SMTP('127.0.0.1', port, timeout=12) as smtp:
            code, _ = smtp.ehlo('routing-probe.smoke.test')
            if code != 250 or smtp.has_extn('auth'):
                die(f'Unexpected EHLO/AUTH on port {port}')
            if smtp.mail('')[0] != 250:
                die(f'MAIL probe failed on port {port}')
            code, _ = smtp.rcpt('nobody@absent-routing-probe.invalid')
            if not 500 <= code < 600:
                die(f'Unknown recipient not rejected on port {port}: {code}')
            smtp.rset()

def main():
    release = dict(line.split('=', 1) for line in Path('/etc/os-release').read_text().splitlines() if '=' in line)
    if release.get('ID', '').strip('"') != 'ubuntu' or release.get('VERSION_ID', '').strip('"') != '24.04':
        die('Ubuntu 24.04 required')
    for cmd in ('systemctl', 'systemd-analyze', 'postfix', 'postconf', 'ss', 'ip'):
        if not shutil.which(cmd):
            die(f'Missing prerequisite: {cmd}')
    if IP not in [line.split()[3].split('/')[0] for line in run('ip', '-4', '-o', 'addr', 'show').splitlines()]:
        die(f'Host must own {IP}')
    for path in (*TARGETS, STATE, STATE / 'owner', STATE / 'lock', STATE / 'current-hashes.json',
                 BOOT / 'owner', BOOT / 'main.cf', BOOT / 'master.cf', *BINARY_PATHS,
                 *(SOURCE / n for n in UNITS), SOCKDIR,
                 *(p.parent for p in ENABLEMENTS)):
        safe(path)
    if (BOOT / 'owner').read_text() != f'hosting-native-staged-smtp-v1:{HOST}:{IP}\n':
        die('Owned staged Postfix bootstrap required; refusing unmanaged takeover')
    for path in BINARY_PATHS:
        if not path.is_file():
            die(f'Parent must stage binary at {path}')
    pwd.getpwnam('hostingpanel')
    grp.getgrnam('hosting-panel')
    grp.getgrnam('postfix')
    if 'socketmap' not in run('postconf', '-m').splitlines():
        die('Postfix socketmap support required')
    if not active('postfix@-.service'):
        die('Existing managed Postfix instance must be active')
    for unit in UNITS:
        for base in (Path('/run/systemd/system'), UNITDIR, Path('/usr/lib/systemd/system'), Path('/lib/systemd/system')):
            if os.path.lexists(base / (unit + '.d')):
                die(f'Unmanaged unit drop-in: {base / (unit + ".d")}')
            if base != UNITDIR and os.path.lexists(base / unit):
                die(f'Competing unit definition: {base / unit}')
    check_policy()
    first = not STATE.exists()
    if first:
        if any(os.path.lexists(p) for p in (*TARGETS[2:], SOCKDIR, *ENABLEMENTS)):
            die('Unmanaged router paths exist; refusing takeover')
        STATE.mkdir(mode=0o700)
        replace(STATE / 'owner', OWNER.encode(), 0o600)
    if STATE.stat().st_gid != 0 or stat.S_IMODE(STATE.stat().st_mode) != 0o700:
        die('State directory must be root:root 0700')
    if (STATE / 'owner').read_text() != OWNER or stat.S_IMODE((STATE / 'owner').stat().st_mode) != 0o600:
        die('Unknown or unsafe routing ownership marker')
    with (STATE / 'lock').open('a') as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        install_stage()

def install_stage():
    hashes = STATE / 'current-hashes.json'
    if hashes.exists():
        saved = json.loads(hashes.read_text())
        legacy = set(saved) == {str(p) for p in LEGACY_TARGETS}
        if not legacy and set(saved) != {str(p) for p in TARGETS}:
            die('Unexpected managed hash manifest')
        owned = LEGACY_TARGETS if legacy else TARGETS
        for path in owned:
            if snapshot(path) != saved[str(path)]:
                die(f'Manual drift; refusing overwrite: {path}')
        for path, target in ENABLEMENTS.items():
            if legacy and path.name == 'hosting-mail-policy.socket':
                if any(os.path.lexists(p) for p in (*TARGETS[5:], path, POLICY_SOCKET)):
                    die('Unmanaged policy paths exist; refusing upgrade takeover')
            else:
                enablement(path, target)
    else:
        if any(os.path.lexists(p) for p in (*TARGETS[2:], *ENABLEMENTS, SOCKDIR)):
            die('Uncommitted router paths exist; inspect interrupted install')
        for path in (MAIN, MASTER):
            if path.read_bytes() != (BOOT / path.name).read_bytes():
                die(f'Postfix differs from exact owned bootstrap: {path}')
        for key in ('virtual_mailbox_domains', 'virtual_mailbox_maps', 'transport_maps'):
            if config(key):
                die(f'Initial {key} must be empty')
    if not hashes.exists() and listeners():
        die('Unmanaged TCP2525 listener exists')
    # Preserve all existing directives, including TLS and root-only local submission.
    settings = {
        'virtual_mailbox_domains': f'socketmap:unix:{SOCKET}:domains',
        'virtual_mailbox_maps': f'socketmap:unix:{SOCKET}:recipients',
        'transport_maps': f'socketmap:unix:{SOCKET}:transport',
        'virtual_transport': 'error:5.1.1 Unknown native mailbox',
        'default_transport': 'retry:4.3.0 Outbound disabled',
        'relay_transport': 'retry:4.3.0 Outbound disabled',
        'recipient_delimiter': '', 'smtputf8_enable': 'no',
        'smtpd_authorized_xforward_hosts': '', 'smtpd_authorized_xclient_hosts': '',
        'lmtp_destination_recipient_limit': '1',
        'lmtp_connection_cache_on_demand': 'no', 'lmtp_connection_cache_destinations': '',
        'maximal_queue_lifetime': '1h', 'bounce_queue_lifetime': '1h',
        'delay_warning_time': '0h', 'minimal_backoff_time': '60s',
        'maximal_backoff_time': '300s', 'queue_run_delay': '60s',
        'queue_minfree': '268435456',
    }
    main = MAIN.read_text().replace('# hosting-native staged SMTP routing v1\n', '')
    for key, value in settings.items():
        pattern = rf'(?m)^{re.escape(key)}\s*=.*(?:\n[ \t]+[^\n]*)*'
        main = re.sub(pattern, '', main)
    main = main.rstrip() + '\n\n# hosting-native staged SMTP routing v1\n'
    main += ''.join(f'{key} = {value}\n' for key, value in settings.items())
    master = MASTER.read_text().split('# hosting-native staged SMTP routing v1\n')[0].rstrip() + '\n'
    # Remove network SMTP delivery daemons as a second outbound guard.
    master = '\n'.join(line for line in master.splitlines()
                       if not re.match(r'^(smtp|relay)\s+unix\s', line)) + '\n'
    master += '''# hosting-native staged SMTP routing v1
lmtp unix - - n - - lmtp
127.0.0.1:2525 inet n - n - 10 smtpd
'''
    # Braces preserve spaces in policy actions and endpoint restrictions in master.cf.
    master += ''.join(f'  -o {{{key}={value}}}\n' for key, value in STAGED.items())
    candidates = {MAIN: main.encode(), MASTER: master.encode(),
                  ENV: b'DATABASE_URL=postgres:///hosting_panel?host=/var/run/postgresql&user=hostingpanel\n'}
    candidates.update({UNITDIR / name: (SOURCE / name).read_bytes() for name in UNITS})
    backup = Path(tempfile.mkdtemp(prefix='backup-', dir=STATE))
    before = {p: snapshot(p) for p in TARGETS}
    for i, path in enumerate(TARGETS):
        if before[path] is not None:
            shutil.copy2(path, backup / str(i))
    replace(backup / 'manifest.json', json.dumps({str(p): v for p, v in before.items()}, indent=2).encode(), 0o600)
    old_active = {u: active(u) for u in UNITS}
    enabled_before = {p: os.path.lexists(p) for p in ENABLEMENTS}
    created_links = []
    created_dirs = []
    changed = []
    installed = {}
    binary_modes = {p: stat.S_IMODE(p.stat().st_mode) for p in BINARY_PATHS}
    committed = False
    try:
        for directory in (ENV.parent, SOCKDIR, UNITDIR / 'sockets.target.wants'):
            if not directory.exists():
                directory.mkdir(mode=0o755)
                directory.chmod(0o755)
                created_dirs.append(directory)
        if stat.S_IMODE(SOCKDIR.stat().st_mode) != 0o755 or SOCKDIR.stat().st_gid != 0:
            die('Socket directory must be root:root 0755')
        for path in BINARY_PATHS:
            os.chmod(path, 0o755)
        for path, data in candidates.items():
            if snapshot(path) != before[path]:
                die(f'File changed concurrently: {path}')
            mode = 0o600 if path == ENV else 0o644
            if path.exists() and path.read_bytes() == data and before[path]['mode'] == mode:
                continue
            replace(path, data, mode)
            changed.append(path)
            installed[path] = snapshot(path)
            if before[path] is not None:
                os.chown(path, before[path]['uid'], before[path]['gid'])
                installed[path] = snapshot(path)
        run('systemd-analyze', 'verify', *(str(UNITDIR / n) for n in UNITS))
        run('postfix', 'check')
        check_policy()
        check_staged()
        for key, value in settings.items():
            if config(key) != value:
                die(f'Postfix candidate mismatch: {key}')
        services = run('postconf', '-M')
        if re.search(r'^(pickup\s|(?:submission|submissions|smtps)\s)', services, re.M):
            die('Unexpected pickup or submission service')
        if re.search(r'^(smtp|relay)\s+unix\s', services, re.M):
            die('Network delivery transport remains enabled')
        run('systemctl', 'daemon-reload')
        run('systemctl', 'stop', *SOCKET_UNITS, *SERVICE_UNITS)
        for path, target in ENABLEMENTS.items():
            if enabled_before[path]:
                enablement(path, target)
            else:
                os.symlink(target, path)
                created_links.append(path)
        run('systemctl', 'start', *SOCKET_UNITS)
        # No reload occurs until syntax and public policy have passed.
        run('postfix', 'reload')
        for _ in range(30):
            if listeners() == ['127.0.0.1:2525']:
                break
            time.sleep(0.2)
        verify_live()
        replace(hashes, (json.dumps({str(p): snapshot(p) for p in TARGETS}, indent=2) + '\n').encode(), 0o600)
        committed = True
        print(f'Staged routing ready on 127.0.0.1:2525; public TCP25 remains reject-all. Backup: {backup}')
        print('No DATA or external messages sent. Run parent EOD, native delivery and stopped-service smoke tests next.')
    finally:
        if not committed:
            print(f'Activation failed; restoring only this transaction. Backup: {backup}', file=sys.stderr)
            subprocess.run(['systemctl', 'stop', *SOCKET_UNITS, *SERVICE_UNITS], timeout=30, check=False)
            conflict = False
            for path in reversed(changed):
                if snapshot(path) != installed[path]:
                    print(f'Concurrent change preserved: {path}', file=sys.stderr)
                    conflict = True
                    continue
                old = before[path]
                if old is None:
                    path.unlink()
                else:
                    replace(path, (backup / str(TARGETS.index(path))).read_bytes(), old['mode'])
                    os.chown(path, old['uid'], old['gid'])
            for path in reversed(created_links):
                if (path.is_symlink() and os.readlink(path) == ENABLEMENTS[path]
                        and path.lstat().st_uid == 0):
                    path.unlink()
                else:
                    conflict = True
                    print(f'Concurrent enablement change preserved: {path}', file=sys.stderr)
            for path, mode in binary_modes.items():
                os.chmod(path, mode)
            subprocess.run(['systemctl', 'daemon-reload'], timeout=30, check=False)
            for unit in (*SOCKET_UNITS, *SERVICE_UNITS):
                if old_active[unit]:
                    subprocess.run(['systemctl', 'start', unit], timeout=30, check=False)
            for directory in reversed(created_dirs):
                try:
                    directory.rmdir()
                except OSError:
                    pass
            if conflict:
                subprocess.run(['postfix', 'stop'], timeout=30, check=False)
                print('Postfix stopped: reconcile concurrent configuration changes before restarting.', file=sys.stderr)
            else:
                try:
                    run('postfix', 'check')
                    run('postfix', 'reload')
                except Exception:
                    subprocess.run(['postfix', 'stop'], timeout=30, check=False)
                    print('Rollback reload failed; Postfix stopped for inspection.', file=sys.stderr)

def interrupted(signum, frame):
    raise RuntimeError(f'Interrupted by signal {signum}')

signal.signal(signal.SIGTERM, interrupted)
signal.signal(signal.SIGINT, interrupted)
try:
    main()
except Exception as error:
    print(f'ERROR: {error}', file=sys.stderr)
    sys.exit(1)
PY
