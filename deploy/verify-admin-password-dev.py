#!/usr/bin/env python3
"""Run locally as root on the development VPS after deployment.

No SSH, deployment, hosting mutations, or credential files are created. HTTPS
password requests are seven seconds apart (ten per minute); other HTTPS
requests are paced independently below the general API limit.
Cleanup disables the fixture admin and retires its plan through supported
interfaces; immutable plan history, audit, and idempotency evidence remain.
"""

import http.client
import json
import os
import pathlib
import re
import secrets
import ssl
import subprocess
import sys
import time
from http.cookies import SimpleCookie
from email.utils import parsedate_to_datetime
from urllib.parse import urlsplit, parse_qs, unquote


ENV_PATH = pathlib.Path('/etc/hosting-native/panel.env')
BINARY = '/opt/hosting-native/bin/panel'
CA_FILE = '/etc/hosting-native/tls/cert.pem'
RUNUSER = ['/usr/sbin/runuser', '-u', 'hostingpanel', '--']


class SmokeFailure(Exception):
    pass


def require(condition, label):
    if not condition:
        raise SmokeFailure(label)


def passed(label):
    print('PASS ' + label, flush=True)


def read_settings():
    # Match rotate-bootstrap-dev.py: plain systemd EnvironmentFile assignments.
    values = {}
    for line in ENV_PATH.read_text(encoding='utf-8').splitlines():
        if not line or line.lstrip().startswith('#') or '=' not in line:
            continue
        name, value = line.split('=', 1)
        if name in ('DATABASE_URL', 'BOOTSTRAP_API_KEY'):
            require(name not in values and value and value == value.strip()
                    and not value.startswith(('"', "'")), 'unsupported operator settings')
            values[name] = value
    require(set(values) == {'DATABASE_URL', 'BOOTSTRAP_API_KEY'}, 'missing operator settings')
    return values


def metadata(value, username, revision=None, enabled=None):
    require(isinstance(value, dict) and set(value) == {
        'username', 'enabled', 'revision', 'updated_at'}, 'invalid admin metadata fields')
    require(value['username'] == username and type(value['enabled']) is bool
            and type(value['revision']) is int and 1 <= value['revision'] <= 2147483646
            and isinstance(value['updated_at'], str) and value['updated_at'], 'invalid admin metadata')
    if revision is not None:
        require(value['revision'] == revision, 'unexpected admin revision')
    if enabled is not None:
        require(value['enabled'] is enabled, 'unexpected admin enabled state')
    return value


class Verifier:
    def __init__(self):
        require(hasattr(os, 'geteuid') and os.geteuid() == 0, 'run locally as root on development VPS')
        self.settings = read_settings()
        self.tls = ssl.create_default_context(cafile=CA_FILE)
        suffix = secrets.token_hex(8)
        self.username = 'smokeadm_' + suffix
        self.plan = 'smokeadm_' + suffix
        self.passwords = ['Smoke!' + secrets.token_hex(24) for _ in range(4)]
        self.last_request = None
        self.last_password = None
        self.admin_attempted = False
        self.plan_attempted = False
        self.root_cookie = None
        self.root_csrf = None
        self.admin_id = self.source_id = None
        self.owned_tokens = set()
        # Neither the root key nor DATABASE_URL is put in process arguments.
        self.environment = {'PATH': '/usr/sbin:/usr/bin:/sbin:/bin', 'LANG': 'C.UTF-8',
                            'DATABASE_URL': self.settings['DATABASE_URL']}

    def cli(self, payload=None, raw=None, success=True):
        result = subprocess.run(RUNUSER + [BINARY, '--admin-user'],
                                input=json.dumps(payload) if raw is None else raw,
                                capture_output=True, text=True, env=self.environment, timeout=45)
        self.no_secrets(result.stdout + result.stderr)
        require((result.returncode == 0) is success, 'unexpected admin CLI outcome')
        if not success:
            require(not result.stdout.strip(), 'rejected CLI input emitted metadata')
            return None
        return metadata(json.loads(result.stdout), self.username)

    def no_secrets(self, output):
        sensitive = self.passwords + list(self.settings.values()) + list(self.owned_tokens)
        require(not any(value and value in output for value in sensitive)
                and 'argon2' not in output.lower(), 'credential disclosure detected')

    def sql(self, query):
        # libpq does not expand a URI supplied through PGDATABASE.
        uri = urlsplit(self.settings['DATABASE_URL'])
        params = parse_qs(uri.query)
        require(uri.scheme in ('postgres','postgresql') and not uri.netloc
                and set(params) == {'host','user'}, 'unsupported local evidence DSN')
        env = dict(self.environment, PGDATABASE=unquote(uri.path.lstrip('/')),
                   PGHOST=params['host'][0], PGUSER=params['user'][0])
        result = subprocess.run(RUNUSER + ['/usr/bin/psql', '-XqAt', '-v', 'ON_ERROR_STOP=1'],
                                input='BEGIN READ ONLY;\n' + query + ';\nCOMMIT;\n',
                                text=True, capture_output=True, env=env, timeout=20)
        require(result.returncode == 0, 'read-only database evidence failed')
        return json.loads(result.stdout)

    def request(self, method, path, body=None, cookie=None, csrf=None, bearer=None,
                port=2087, expected=200, idem=None, origin=None):
        if self.last_request is not None:
            time.sleep(max(0, .65 - (time.monotonic() - self.last_request)))
        password_request = method == 'POST' and path in (
            '/api/v1/browser/admin-password-login', '/api/v1/browser/admin-password')
        if password_request and self.last_password is not None:
            time.sleep(max(0, 7.0 - (time.monotonic() - self.last_password)))
        if password_request:
            self.last_password = time.monotonic()
        self.last_request = time.monotonic()
        headers = {'Content-Type': 'application/json',
                   'Origin': origin if origin is not None else 'https://127.0.0.1:' + str(port)}
        if cookie:
            headers['Cookie'] = cookie
        if csrf:
            headers['X-CSRF-Token'] = csrf
        if bearer:
            headers['Authorization'] = 'Bearer ' + bearer
        if method not in ('GET', 'HEAD'):
            headers['Idempotency-Key'] = idem or secrets.token_hex(16)
        connection = http.client.HTTPSConnection('127.0.0.1', port, context=self.tls, timeout=45)
        try:
            connection.request(method, path, body=None if body is None else json.dumps(body).encode(),
                               headers=headers)
            response = connection.getresponse()
            raw = response.read(1024 * 1024 + 1)
            status = response.status
            cookies = [value for name, value in response.getheaders() if name.lower() == 'set-cookie']
        finally:
            connection.close()
        require(len(raw) <= 1024 * 1024, 'oversized API response')
        require(status == expected, 'unexpected HTTPS status')
        self.no_secrets(raw.decode('utf-8'))
        require(not raw if expected == 204 else True, 'unexpected response body')
        return (json.loads(raw) if raw else None), cookies

    def root(self, method, path, body=None, expected=200, idem=None):
        return self.request(method, path, body, bearer=self.settings['BOOTSTRAP_API_KEY'],
                            expected=expected, idem=idem)[0]

    def cookie(self, cookies, role, clear=False):
        require(len(cookies) == 1, 'missing role cookie')
        parsed = SimpleCookie()
        parsed.load(cookies[0])
        name = '__Host-hn_' + role
        require(set(parsed) == {name}, 'incorrect cookie role')
        value = parsed[name]
        require(value['secure'] and value['httponly'] and value['samesite'].lower() == 'strict'
                and value['path'] == '/' and not value['domain'], 'unsafe cookie attributes')
        if clear:
            # Go serializes Cookie.MaxAge < 0 as the wire attribute Max-Age=0.
            require(not value.value and int(value['max-age']) <= 0
                    and parsedate_to_datetime(value['expires']).timestamp() < time.time(),
                    'password change did not clear cookie')
        else:
            require(re.fullmatch('[a-f0-9]{64}', value.value) and value['max-age'] == '1800',
                    'invalid cookie lifetime or value')
            self.owned_tokens.add(value.value)
        return name + '=' + value.value

    def login(self, password, expected=200):
        data, cookies = self.request('POST', '/api/v1/browser/admin-password-login',
                                     {'username': self.username, 'password': password}, expected=expected)
        if expected != 200:
            require(not cookies, 'failed login set cookie')
            return None
        require(set(data) == {'role', 'scopes', 'csrf_token', 'admin'}
                and data['role'] == 'admin' and data['admin'] == {'username': self.username}
                and data['scopes'] == ['*'] and re.fullmatch('[a-f0-9]{64}', data['csrf_token']),
                'invalid password login payload')
        return self.cookie(cookies, 'admin'), data['csrf_token']

    def status(self):
        return self.cli({'operation': 'status', 'username': self.username})

    def set_password(self, password, revision, success=True):
        return self.cli({'operation': 'set', 'username': self.username,
                         'password': password, 'expected_revision': revision}, success=success)

    def mint(self, cookie, csrf, role):
        path = '/api/v1/admin/login-links' if role == 'admin' else self.host_path + '/login-links'
        data, _ = self.request('POST', path, {}, cookie, csrf, expected=201)
        token = data['login_token']
        require(re.fullmatch('[a-f0-9]{64}', token), 'invalid login link token')
        self.owned_tokens.add(token)
        return token

    def exchange(self, token, role, browser=True, expected=None):
        path = '/api/v1/browser/exchange' if browser else '/api/v1/sessions/exchange'
        status = expected if expected is not None else (200 if browser else 201)
        data, cookies = self.request('POST', path, {'token': token}, port=2087 if role == 'admin' else 2083,
                                     expected=status)
        if status == 401:
            require(not cookies, 'rejected link set cookie')
            return None
        if browser:
            require(data['role'] == role and len(data['csrf_token']) == 64, 'invalid exchanged browser session')
            return self.cookie(cookies, role)
        token = data['access_token']
        require(data['token_type'] == 'Bearer' and re.fullmatch('[a-f0-9]{64}', token), 'invalid bearer exchange')
        self.owned_tokens.add(token)
        return token

    def lineage(self, cookie, csrf):
        derived_admin = self.exchange(self.mint(cookie, csrf, 'admin'), 'admin')
        self.request('GET', '/api/v1/browser/session', cookie=derived_admin)
        derived_user = self.exchange(self.mint(cookie, csrf, 'user'), 'user')
        self.request('GET', '/api/v1/browser/session', cookie=derived_user, port=2083)
        derived_bearer = self.exchange(self.mint(cookie, csrf, 'user'), 'user', False)
        self.request('GET', '/api/v1/me', bearer=derived_bearer, port=2083)
        pending = [(self.mint(cookie, csrf, role), role, browser)
                   for role, browser in [('admin', True), ('user', True), ('user', False)]]
        evidence = self.sql("SELECT json_build_object('sessions',(SELECT count(*) FROM sessions "
                            "WHERE admin_user_id='" + self.admin_id + "'), 'pending',(SELECT count(*) "
                            "FROM login_tokens WHERE admin_user_id='" + self.admin_id + "' "
                            "AND consumed_at IS NULL AND expires_at>clock_timestamp()+interval '30 seconds'))")
        require(evidence['sessions'] >= 4 and evidence['pending'] == 3, 'live derived lineage missing')
        return cookie, derived_admin, derived_user, derived_bearer, pending

    def revoked(self, lineage):
        cookie, admin, user, bearer, pending = lineage
        evidence = self.sql("SELECT json_build_array((SELECT count(*) FROM sessions WHERE admin_user_id='"
                            + self.admin_id + "'),(SELECT count(*) FROM login_tokens WHERE admin_user_id='"
                            + self.admin_id + "'))")
        require(evidence == [0, 0], 'admin mutation retained sessions or login tokens')
        # Try pending links first, while their original 60-second TTL is live.
        for token, role, browser in pending:
            self.exchange(token, role, browser, 401)
        for old in (cookie, admin):
            self.request('GET', '/api/v1/browser/session', cookie=old, expected=401)
        self.request('GET', '/api/v1/browser/session', cookie=user, port=2083, expected=401)
        self.request('GET', '/api/v1/me', bearer=bearer, port=2083, expected=401)
        self.request('GET', '/api/v1/browser/session', cookie=self.root_cookie)
        self.root('GET', self.host_path)

    def malformed_cli(self):
        baseline = self.status()
        valid = {'operation': 'set', 'username': self.username,
                 'password': self.passwords[3], 'expected_revision': 1}
        for raw in ('{', json.dumps(valid) + '{}', json.dumps(valid) + ' trailing',
                    json.dumps(dict(valid, extra='unsupported')),
                    json.dumps(dict(valid, expected_revision='1')),
                    json.dumps(dict(valid, operation='unknown')), json.dumps(valid) + ' ' * 8193):
            self.cli(raw=raw, success=False)
            require(self.status() == baseline, 'malformed CLI input mutated identity')
        self.set_password(self.passwords[3], 0, success=False)
        require(self.status() == baseline, 'stale CLI set mutated identity')
        passed('CLI malformed, trailing, unknown, oversized and stale inputs reject without mutation or disclosure')

    def plan_mutation(self, cookie, csrf):
        body = {'name': self.plan, 'cpu_percent': 100, 'memory_bytes': 67108864,
                'tasks_max': 32, 'disk_bytes': 8388608, 'inodes': 128}
        self.plan_attempted = True
        key = secrets.token_hex(16)
        first, _ = self.request('POST', '/api/v1/plans', body, cookie, csrf, expected=201, idem=key)
        replay, _ = self.request('POST', '/api/v1/plans', body, cookie, csrf, expected=201, idem=key)
        require(first == replay and first['plan']['name'] == self.plan
                and first['plan']['version'] == 1, 'plan idempotency replay changed result')
        evidence = self.sql("SELECT json_build_object('ledger',(SELECT count(*) FROM plan_idempotency i "
                            "JOIN api_keys k ON k.id=i.key_id JOIN admin_users a ON a.source_key_id=k.id "
                            "WHERE a.id='" + self.admin_id + "' AND i.request_key='" + key + "'),"
                            "'versions',(SELECT count(*) FROM plan_versions WHERE name='" + self.plan + "'))")
        require(evidence == {'ledger': 1, 'versions': 1}, 'plan mutation did not use backing-key FK')
        passed('real temporary plan mutation and replay use associated API-key idempotency FK')

    def run(self):
        # Preflight before creating any fixture; do not alter the selected hosting.
        hosts = self.root('GET', '/api/v1/hosting-accounts')['data']
        host = next((item for item in hosts if item['username'] == 'usertest'
                     and item['lifecycle'] == 'ready'), None)
        require(host is not None, 'a ready existing usertest hosting is required')
        require(re.fullmatch('[a-zA-Z0-9_-]+', host['id']), 'invalid hosting identity')
        self.host_path = '/api/v1/hosting-accounts/' + host['id']
        self.host_before = self.root('GET', self.host_path)
        self.sql('SELECT to_json(true)')
        data, cookies = self.request('POST', '/api/v1/browser/login',
                                     {'api_key': self.settings['BOOTSTRAP_API_KEY']})
        self.root_cookie = self.cookie(cookies, 'admin')
        self.root_csrf = data['csrf_token']
        self.admin_attempted = True
        metadata(self.set_password(self.passwords[0], 0), self.username, 1, True)
        evidence = self.sql("SELECT json_build_object('id',id,'source',source_key_id) FROM admin_users "
                            "WHERE username='" + self.username + "'")
        self.admin_id, self.source_id = evidence['id'], evidence['source']
        require(re.fullmatch('adm_[a-f0-9]{24}', self.admin_id)
                and re.fullmatch('admkey_[a-f0-9]{24}', self.source_id), 'invalid admin backing identity')
        self.malformed_cli()
        cookie, csrf = self.login(self.passwords[0])
        view, _ = self.request('GET', '/api/v1/browser/admin-password', cookie=cookie)
        metadata(view, self.username, 1, True)
        self.request('GET', '/api/v1/browser/admin-password', bearer=self.settings['BOOTSTRAP_API_KEY'], expected=403)
        self.request('GET', '/api/v1/browser/session', cookie=cookie.replace('__Host-hn_admin=', '__Host-hn_user='),
                     port=2083, expected=401)
        self.request('GET', '/api/v1/browser/session', bearer=cookie.split('=', 1)[1], expected=401)
        change = {'current_password': self.passwords[0], 'new_password': self.passwords[1]}
        self.request('POST', '/api/v1/browser/admin-password', change, cookie, 'invalid', expected=403)
        self.request('POST', '/api/v1/browser/admin-password', change, cookie, csrf,
                     origin='https://127.0.0.1:2083', expected=403)
        self.request('POST', '/api/v1/browser/admin-password', {'new_password': self.passwords[1]},
                     cookie, csrf, expected=401)
        passed('secure admin cookie, own metadata, role/Bearer boundaries and CSRF/origin enforcement')
        self.plan_mutation(cookie, csrf)
        lineage = self.lineage(cookie, csrf)
        _, cleared = self.request('POST', '/api/v1/browser/admin-password', change, cookie, csrf, expected=204)
        self.cookie(cleared, 'admin', clear=True)
        metadata(self.status(), self.username, 2, True)
        self.revoked(lineage)
        self.login(self.passwords[0], 401)
        passed('CSRF self-change returns 204, clears cookie and revokes every derived session and pending link')
        cookie, csrf = self.login(self.passwords[1])
        lineage = self.lineage(cookie, csrf)
        metadata(self.set_password(self.passwords[2], 2), self.username, 3, True)
        self.revoked(lineage)
        self.login(self.passwords[1], 401)
        passed('operator exact-revision reset revokes admin and user browser/Bearer lineage')
        cookie, csrf = self.login(self.passwords[2])
        lineage = self.lineage(cookie, csrf)
        stale = {'operation': 'disable', 'username': self.username, 'expected_revision': 2}
        self.cli(stale, success=False)
        metadata(self.status(), self.username, 3, True)
        metadata(self.cli(dict(stale, expected_revision=3)), self.username, 4, False)
        self.revoked(lineage)
        self.login(self.passwords[2], 401)
        source = self.sql("SELECT to_json(count(*)=1) FROM api_keys WHERE id='" + self.source_id
                          + "' AND revoked_at IS NULL AND account_id IS NULL")
        require(source is True, 'disable revoked backing API key')
        require(self.root('GET', self.host_path) == self.host_before, 'selected hosting changed during smoke')
        passed('disable enforces revision, revokes lineage and preserves root access, backing key and existing hosting')

    def cleanup(self):
        failures = []
        if self.plan_attempted:
            try:
                plans = self.root('GET', '/api/v1/plans')['data']
                own = next((plan for plan in plans if plan['name'] == self.plan), None)
                if own and own['active']:
                    self.root('PATCH', '/api/v1/plans/' + self.plan,
                              {'expected_version': own['version'], 'active': False})
                plans = self.root('GET', '/api/v1/plans')['data']
                require(not any(plan['name'] == self.plan and plan['active'] for plan in plans),
                        'fixture plan remains active')
            except (Exception, KeyboardInterrupt):
                failures.append('plan')
        if self.admin_attempted:
            try:
                current = self.status()
                if current['enabled']:
                    self.cli({'operation': 'disable', 'username': self.username,
                              'expected_revision': current['revision']})
                require(self.status()['enabled'] is False, 'fixture admin remains enabled')
            except (Exception, KeyboardInterrupt):
                failures.append('admin')
        if self.root_cookie:
            try:
                self.request('DELETE', '/api/v1/session', cookie=self.root_cookie,
                             csrf=self.root_csrf, expected=204)
            except (Exception, KeyboardInterrupt):
                failures.append('root session')
        require(not failures, 'fixture cleanup failed')
        if self.admin_attempted:
            passed('cleanup disabled fixture admin, retired own plan and removed root smoke session; immutable history retained')


def main():
    verifier = None
    failed = False
    try:
        verifier = Verifier()
        verifier.run()
    except SmokeFailure as error:
        # SmokeFailure labels are fixed strings owned by this script.
        print('FAIL ' + str(error), file=sys.stderr)
        failed = True
    except (Exception, KeyboardInterrupt) as error:
        # Never print exception strings, responses, subprocess output, or tracebacks.
        print('FAIL internal check type: ' + type(error).__name__, file=sys.stderr)
        failed = True
    finally:
        if verifier is not None:
            try:
                verifier.cleanup()
            except (Exception, KeyboardInterrupt):
                failed = True
    if failed:
        print('FAIL admin password smoke or fixture cleanup failed; credentials and diagnostics suppressed', file=sys.stderr)
        return 1
    passed('admin password native HTTPS smoke completed')
    return 0


if __name__ == '__main__':
    sys.exit(main())
