#!/usr/bin/env python3
"""Native Linux CLI/TLS recovery checks confined to a disposable test schema."""
import fcntl
import http.client
import http.cookies
import importlib.util
import json
import os
import pathlib
import secrets
import shutil
import signal
import socket
import ssl
import stat
import subprocess
import sys
import tempfile
import time

BINARY = '/opt/hosting-native/bin/panel.bootstrap'
FIXTURE_PARENT = pathlib.Path('/opt/hosting-native/fixtures')
CERT = '/etc/hosting-native/tls/cert.pem'
KEY = '/etc/hosting-native/tls/key.pem'
RUNUSER = ['/usr/sbin/runuser', '-u', 'hostingpanel', '--']


def require(condition):
    if not condition:
        raise AssertionError('bootstrap fixture check failed')


class Fixture:
    def __init__(self):
        self.root = None
        self.process = None
        self.schema_created = False
        self.schema = 'bootstrap_cli_' + secrets.token_hex(12)
        self.dsn = ('postgresql:///hosting_panel_test?host=/var/run/postgresql'
                    '&user=hostingpanel&search_path=' + self.schema)
        self.known_secrets = set()

    def query(self, sql):
        result = subprocess.run(
            RUNUSER + ['psql', '-XqAt', '-v', 'ON_ERROR_STOP=1',
                       '-d', 'hosting_panel_test'],
            input="SET statement_timeout='15s'; SET lock_timeout='5s';\n" + sql,
            text=True, capture_output=True, timeout=25)
        require(result.returncode == 0)
        return result.stdout.strip()

    def environment(self):
        return {'PATH': '/usr/sbin:/usr/bin:/sbin:/bin', 'LANG': 'C.UTF-8',
                **self.helper.settings(self.env_path.read_bytes())}

    def no_secrets(self, output):
        require(all(secret not in output for secret in self.known_secrets))

    def cli(self, operation, payload=None):
        result = subprocess.run(RUNUSER + [BINARY, operation], input=payload,
                                env=self.environment(), capture_output=True,
                                text=True, timeout=90)
        self.no_secrets(result.stdout + result.stderr)
        return result

    def status(self):
        result = self.cli('--bootstrap-status')
        require(result.returncode == 0)
        return json.loads(result.stdout)

    def request(self, path, method='GET', headers=None, payload=None):
        connection = http.client.HTTPSConnection(
            '127.0.0.1', self.admin_port, context=self.tls, timeout=2)
        try:
            connection.request(method, path, body=payload, headers=headers or {})
            response = connection.getresponse()
            body = response.read()
            return response.status, response.getheaders(), body
        finally:
            connection.close()

    def start(self):
        require(self.process is None)
        self.process = subprocess.Popen(
            RUNUSER + [BINARY, '--admin-listen', '127.0.0.1:' + str(self.admin_port),
                       '--user-listen', '127.0.0.1:' + str(self.user_port),
                       '--tls-cert', CERT, '--tls-key', KEY,
                       '--agent-socket', '/run/hosting-native/fixture-no-agent.sock'],
            env=self.environment(), stdin=subprocess.DEVNULL,
            stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
            start_new_session=True)
        deadline = time.monotonic() + 20
        while time.monotonic() < deadline:
            require(self.process.poll() is None)
            try:
                if self.request('/healthz')[0] == 200:
                    return
            except OSError:
                pass
            time.sleep(0.1)
        raise RuntimeError('fixture startup timed out')

    def stop(self):
        process = self.process
        if process is None:
            return
        # Only the session created for this fixture is ever signalled.
        if process.poll() is None:
            try:
                os.killpg(process.pid, signal.SIGTERM)
            except ProcessLookupError:
                pass
            try:
                process.wait(timeout=20)
            except subprocess.TimeoutExpired:
                try:
                    os.killpg(process.pid, signal.SIGKILL)
                except ProcessLookupError:
                    pass
                process.wait(timeout=5)
        self.process = None

    def service(self, action):
        require(action in ('start', 'stop'))
        getattr(self, action)()

    def setup(self):
        require(sys.platform.startswith('linux') and os.geteuid() == 0)
        require(not FIXTURE_PARENT.is_symlink())
        FIXTURE_PARENT.mkdir(mode=0o755, exist_ok=True)
        spec = importlib.util.spec_from_file_location(
            'bootstrap_rotation_fixture', pathlib.Path(__file__).with_name('rotate-bootstrap-dev.py'))
        self.helper = importlib.util.module_from_spec(spec)
        previous_bytecode = sys.dont_write_bytecode
        try:
            sys.dont_write_bytecode = True
            spec.loader.exec_module(self.helper)
        finally:
            sys.dont_write_bytecode = previous_bytecode
        self.helper.secure_parents(FIXTURE_PARENT / 'fixture')
        self.root = pathlib.Path(tempfile.mkdtemp(prefix='bootstrap-cli-', dir=FIXTURE_PARENT))
        os.chmod(self.root, 0o700)
        self.env_path = self.root / 'panel.env'
        self.state_dir = self.root / 'state'
        initial = secrets.token_hex(32)
        self.known_secrets.add(initial)
        self.helper.atomic_write(self.env_path,
                                 ('DATABASE_URL=' + self.dsn + '\nBOOTSTRAP_API_KEY=' + initial + '\n').encode(),
                                 mode=0o640)
        with socket.socket() as admin, socket.socket() as user:
            admin.bind(('127.0.0.1', 0))
            user.bind(('127.0.0.1', 0))
            self.admin_port = admin.getsockname()[1]
            self.user_port = user.getsockname()[1]
        self.helper.ENV_PATH = self.env_path
        self.helper.STATE_DIR = self.state_dir
        self.helper.BINARY = BINARY
        self.helper.ADMIN_PORT = self.admin_port
        self.helper.service = self.service
        self.tls = ssl.create_default_context(cafile=CERT)
        self.query('CREATE SCHEMA ' + self.schema)
        self.schema_created = True
        require(self.query("SELECT count(*) FROM pg_class WHERE relnamespace='" + self.schema + "'::regnamespace") == '0')
        require(self.cli('--migrate').returncode == 0)
        require(self.status()['initialized'] is False)
        self.start()
        require(self.status()['initialized'] is True)
        require(self.request('/api/v1/me', headers={'Authorization': 'Bearer ' + initial})[0] == 200)
        self.private_modes()
        print('PASS isolated CLI migration and first-start bootstrap over TLS', flush=True)

    def private_modes(self):
        for path in [self.root, *self.root.rglob('*')]:
            info = path.lstat()
            require(info.st_uid == 0 and not stat.S_ISLNK(info.st_mode))
            expected = 0o700 if path.is_dir() else (0o640 if path == self.env_path else 0o600)
            require(stat.S_IMODE(info.st_mode) == expected)

    def key(self):
        return self.helper.settings(self.env_path.read_bytes())['BOOTSTRAP_API_KEY']

    def interrupt(self, phase):
        original = self.env_path.read_bytes()
        def checkpoint(actual):
            if actual == phase:
                raise SystemExit(71)
        self.helper.checkpoint = checkpoint
        try:
            self.helper.rotate()
        except SystemExit as error:
            require(error.code == 71)
        else:
            raise AssertionError('checkpoint was not reached')
        finally:
            self.helper.checkpoint = lambda phase: None
        pending_path = self.state_dir / 'pending.json'
        require(pending_path.exists())
        pending = json.loads(pending_path.read_bytes())
        self.known_secrets.add(pending['new_key'])
        expected_env = (original if phase in ('journal', 'database') else
                        self.helper.replacement(original, pending['new_key']))
        require(self.env_path.read_bytes() == expected_env)
        require((self.status()['key_id'] == pending['previous_key_id']) == (phase == 'journal'))
        require((self.process is not None) == (phase in ('journal', 'verified')))
        self.private_modes()
        return pending_path.read_bytes(), pending

    def resume(self, original, pending):
        result = self.helper.rotate()
        self.no_secrets(json.dumps(result))
        require(result['previous_key_id'] == pending['previous_key_id'])
        require(result['key_id'] == self.status()['key_id'])
        require(self.key() == pending['new_key'] and self.key() != original)
        require(not (self.state_dir / 'pending.json').exists())
        self.helper.verify(original, self.key())
        self.private_modes()
        return result

    def login(self):
        status, headers, body = self.request(
            '/api/v1/browser/login', 'POST',
            {'Origin': 'https://127.0.0.1:' + str(self.admin_port),
             'Content-Type': 'application/json'}, json.dumps({'api_key': self.key()}))
        require(status == 200)
        self.no_secrets(body.decode())
        cookies = http.cookies.SimpleCookie()
        for name, value in headers:
            if name.lower() == 'set-cookie':
                cookies.load(value)
        token = cookies['__Host-hn_admin'].value
        require(len(token) == 64)
        self.known_secrets.add(token)
        return '__Host-hn_admin=' + token

    def recovery_checks(self):
        for phase in ('journal', 'database', 'environment', 'verified'):
            original = self.key()
            journal, pending = self.interrupt(phase)
            cookie = self.login() if phase == 'verified' else None
            require((self.state_dir / 'pending.json').read_bytes() == journal)
            if cookie:
                require(self.request('/api/v1/browser/session', headers={'Cookie': cookie})[0] == 200)
            result = self.resume(original, pending)
            require(result['replayed'] == (phase != 'journal'))
            if cookie:
                require(self.request('/api/v1/browser/session', headers={'Cookie': cookie})[0] == 200)
            print('PASS crash recovery at ' + phase, flush=True)
        print('PASS verified replay preserves new browser session', flush=True)

    def refused(self, exception):
        try:
            self.helper.rotate()
        except exception:
            return
        raise AssertionError('unsafe rotation was accepted')

    def rejection_checks(self):
        original = self.env_path.read_bytes()
        try:
            os.chmod(self.env_path, 0o644)
            self.refused(AssertionError)
            require(self.env_path.read_bytes() == original)
        finally:
            os.chmod(self.env_path, 0o640)
        target = self.root / 'env-target'
        self.env_path.rename(target)
        try:
            self.env_path.symlink_to(target)
            self.refused(AssertionError)
            require(target.read_bytes() == original)
        finally:
            self.env_path.unlink(missing_ok=True)
            target.rename(self.env_path)
        require(not (self.state_dir / 'pending.json').exists())
        print('PASS unsafe environment mode and symlink refused', flush=True)

        lock = os.open(self.state_dir / 'rotation.lock', os.O_RDWR | os.O_NOFOLLOW)
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            self.refused(BlockingIOError)
            require(self.env_path.read_bytes() == original)
            require(not (self.state_dir / 'pending.json').exists())
        finally:
            os.close(lock)
        print('PASS busy rotation flock refused', flush=True)

        journal, pending = self.interrupt('journal')
        external = original + b'# external fixture edit\n'
        self.helper.atomic_write(self.env_path, external, mode=0o640)
        self.refused(AssertionError)
        require(self.env_path.read_bytes() == external)
        require((self.state_dir / 'pending.json').read_bytes() == journal)
        self.helper.atomic_write(self.env_path, original, mode=0o640)
        self.resume(self.helper.settings(original)['BOOTSTRAP_API_KEY'], pending)
        print('PASS external pending environment edit preserved', flush=True)

        current = self.key()
        next_key = secrets.token_hex(32)
        self.known_secrets.add(next_key)
        valid = json.dumps({'current_key': current, 'new_key': next_key})
        before = self.status()
        for payload in (valid[:-1], valid + '\n{}',
                        json.dumps({'current_key': current, 'new_key': next_key, 'unknown': current}),
                        valid + ' ' * 8193):
            require(self.cli('--rotate-bootstrap', payload).returncode != 0)
            require(self.status() == before)
            require(self.key() == current)
        require(self.request('/api/v1/me', headers={'Authorization': 'Bearer ' + current})[0] == 200)
        require(self.request('/api/v1/me', headers={'Authorization': 'Bearer ' + next_key})[0] == 401)
        self.private_modes()
        print('PASS malformed and oversized CLI JSON refused without secret echo', flush=True)

    def cleanup(self):
        # Keep later cleanup attempts independent if an earlier operation fails.
        failed = False
        try:
            self.stop()
        except Exception:
            failed = True
        if self.schema_created:
            try:
                require(self.schema.startswith('bootstrap_cli_') and
                        len(self.schema) == 38 and
                        all(char in '0123456789abcdef' for char in self.schema[14:]))
                self.query('DROP SCHEMA ' + self.schema + ' CASCADE')
                self.schema_created = False
            except Exception:
                failed = True
        if self.root is not None:
            try:
                parent = FIXTURE_PARENT.resolve(strict=True)
                target = self.root.resolve(strict=True)
                require(self.root.is_absolute() and not self.root.is_symlink() and
                        target != parent and target.parent == parent and
                        target.name.startswith('bootstrap-cli-'))
                shutil.rmtree(target)
                require(not target.exists())
            except Exception:
                failed = True
        require(not failed)


def main():
    fixture = Fixture()
    previous_umask = os.umask(0o077)
    try:
        fixture.setup()
        fixture.recovery_checks()
        fixture.rejection_checks()
    finally:
        try:
            fixture.cleanup()
        finally:
            os.umask(previous_umask)
    print('PASS bootstrap CLI/recovery checks completed; isolated fixtures removed', flush=True)


if __name__ == '__main__':
    try:
        main()
    except BaseException:
        print('ERROR bootstrap CLI/recovery checks failed', file=sys.stderr)
        sys.exit(1)
