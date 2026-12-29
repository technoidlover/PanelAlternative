#!/usr/bin/env python3
"""Root-only resumable bootstrap rotation. Secrets stay in stdin and a temporary private journal."""
import base64
import fcntl
import http.client
import json
import os
import pathlib
import secrets
import ssl
import stat
import subprocess
import sys
import tempfile
import time

ENV_PATH = pathlib.Path('/etc/hosting-native/panel.env')
STATE_DIR = pathlib.Path('/var/lib/hosting-native-bootstrap')
BINARY = '/opt/hosting-native/bin/panel'
CA_FILE = '/etc/hosting-native/tls/cert.pem'
ADMIN_PORT = 2087


def secure_parents(path):
    for parent in reversed(path.parents):
        info = parent.lstat()
        assert stat.S_ISDIR(info.st_mode) and info.st_uid == 0 and info.st_mode & 0o022 == 0, 'untrusted parent directory'


def secure_file(path, modes):
    secure_parents(path)
    info = path.lstat()
    assert stat.S_ISREG(info.st_mode) and info.st_uid == 0 and stat.S_IMODE(info.st_mode) in modes, 'untrusted credential file'
    return info


def fsync_directory(path):
    fd = os.open(path, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


def atomic_write(path, content, mode=0o600, gid=0):
    secure_parents(path)
    fd, temporary = tempfile.mkstemp(prefix='.bootstrap-', dir=path.parent)
    try:
        os.fchown(fd, 0, gid)
        os.fchmod(fd, mode)
        with os.fdopen(fd, 'wb') as stream:
            stream.write(content)
            stream.flush()
            os.fsync(stream.fileno())
        os.replace(temporary, path)
        fsync_directory(path.parent)
    finally:
        if os.path.exists(temporary):
            os.unlink(temporary)


def settings(raw):
    values = {}
    for line in raw.decode('utf-8').splitlines():
        if not line or line.lstrip().startswith('#') or '=' not in line:
            continue
        name, value = line.split('=', 1)
        if name in ('DATABASE_URL', 'BOOTSTRAP_API_KEY'):
            assert name not in values and value and value == value.strip() and not value.startswith(('"', "'")), 'unsupported environment format'
            values[name] = value
    assert set(values) == {'DATABASE_URL', 'BOOTSTRAP_API_KEY'}, 'missing operator settings'
    return values


def replacement(raw, key):
    lines = raw.splitlines(keepends=True)
    return b''.join((b'BOOTSTRAP_API_KEY=' + key.encode() + b'\n') if line.startswith(b'BOOTSTRAP_API_KEY=') else line for line in lines)


def panel(dsn, operation, payload=None):
    result = subprocess.run(['/usr/sbin/runuser', '-u', 'hostingpanel', '--', BINARY, operation],
                            input=None if payload is None else json.dumps(payload), capture_output=True, text=True,
                            env={'PATH': '/usr/sbin:/usr/bin:/sbin:/bin', 'LANG': 'C.UTF-8', 'DATABASE_URL': dsn}, timeout=45)
    assert result.returncode == 0, 'operator CLI did not confirm success'
    return json.loads(result.stdout)


def service(action):
    subprocess.run(['systemctl', action, 'hosting-panel'], check=True, capture_output=True, timeout=45)


def verify(old, new):
    tls = ssl.create_default_context(cafile=CA_FILE)
    def request(path, key=None):
        connection = http.client.HTTPSConnection('127.0.0.1', ADMIN_PORT, context=tls, timeout=10)
        try:
            connection.request('GET', path, headers={} if key is None else {'Authorization': 'Bearer ' + key})
            response = connection.getresponse()
            response.read()
            return response.status
        finally:
            connection.close()
    for attempt in range(20):
        try:
            if request('/healthz') == 200:
                break
        except OSError:
            pass
        if attempt == 19:
            raise RuntimeError('panel did not become healthy')
        time.sleep(0.25)
    assert request('/api/v1/me', old) == 401 and request('/api/v1/me', new) == 200, 'credential verification failed'


def checkpoint(phase):
    """Test harness replaces this function to interrupt individual crash windows."""


def rotate():
    assert os.geteuid() == 0, 'root required'
    secure_parents(STATE_DIR)
    if not STATE_DIR.exists():
        STATE_DIR.mkdir(mode=0o700)
        fsync_directory(STATE_DIR.parent)
    info = STATE_DIR.lstat()
    assert stat.S_ISDIR(info.st_mode) and info.st_uid == 0 and stat.S_IMODE(info.st_mode) == 0o700, 'untrusted rotation directory'
    lock_path = STATE_DIR / 'rotation.lock'
    lock = os.open(lock_path, os.O_CREAT | os.O_RDWR | os.O_NOFOLLOW, 0o600)
    try:
        secure_file(lock_path, {0o600})
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        journal = STATE_DIR / 'pending.json'
        env_info = secure_file(ENV_PATH, {0o600, 0o640})
        current_env = ENV_PATH.read_bytes()
        if journal.exists() or journal.is_symlink():
            secure_file(journal, {0o600})
            pending = json.loads(journal.read_bytes())
            assert pending['version'] == 1 and pending['env_path'] == str(ENV_PATH), 'journal target mismatch'
            original = base64.b64decode(pending['original_env'], validate=True)
            assert pending['env_mode'] == stat.S_IMODE(env_info.st_mode) and pending['env_gid'] == env_info.st_gid, 'environment permissions changed'
        else:
            original = current_env
            values = settings(original)
            status = panel(values['DATABASE_URL'], '--bootstrap-status')
            assert status['initialized'], 'bootstrap must already be initialized'
            pending = {'version': 1, 'env_path': str(ENV_PATH), 'original_env': base64.b64encode(original).decode(),
                       'new_key': secrets.token_hex(32), 'previous_key_id': status['key_id'],
                       'env_mode': stat.S_IMODE(env_info.st_mode), 'env_gid': env_info.st_gid}
            atomic_write(journal, json.dumps(pending).encode())
        values = settings(original)
        next_env = replacement(original, pending['new_key'])
        assert current_env in (original, next_env), 'environment changed outside rotation'
        checkpoint('journal')
        service('stop')
        result = panel(values['DATABASE_URL'], '--rotate-bootstrap', {'current_key': values['BOOTSTRAP_API_KEY'], 'new_key': pending['new_key']})
        assert result['previous_key_id'] == pending['previous_key_id'], 'rotation identity mismatch'
        checkpoint('database')
        assert ENV_PATH.read_bytes() in (original, next_env), 'environment changed while rotating'
        atomic_write(ENV_PATH, next_env, pending['env_mode'], pending['env_gid'])
        checkpoint('environment')
        service('start')
        verify(values['BOOTSTRAP_API_KEY'], pending['new_key'])
        checkpoint('verified')
        journal.unlink()
        fsync_directory(STATE_DIR)
        return result
    finally:
        os.close(lock)


if __name__ == '__main__':
    try:
        print(json.dumps(rotate()))
    except Exception:
        print('Bootstrap rotation not confirmed. Keep the root-only journal and resume this same command; do not restore an old key.', file=sys.stderr)
        sys.exit(1)
