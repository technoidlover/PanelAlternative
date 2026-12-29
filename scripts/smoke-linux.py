#!/usr/bin/env python3
"""Exercise only generated smoke accounts on the development server; never print secrets."""
import concurrent.futures
import json
import os
import pathlib
import pwd
import secrets
import ssl
import subprocess
import time
import urllib.error
import urllib.request

ROOT = pathlib.Path('/srv/hosting-native/accounts')
env = dict(line.split('=', 1) for line in pathlib.Path('/etc/hosting-native/panel.env').read_text().splitlines() if '=' in line)
KEY = env['BOOTSTRAP_API_KEY']
TLS = ssl.create_default_context(cafile='/etc/hosting-native/tls/cert.pem')
checks = []
created = []


def request(method, path, body=None, token=KEY, port=2087, idem=None, expected=200):
    headers = {'Content-Type': 'application/json'}
    if token:
        headers['Authorization'] = 'Bearer ' + token
    if idem:
        headers['Idempotency-Key'] = idem
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(f'https://127.0.0.1:{port}' + path, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, context=TLS, timeout=40) as res:
            status, raw = res.status, res.read()
    except urllib.error.HTTPError as err:
        status, raw = err.code, err.read()
    assert status == expected, f'{method} {path}: HTTP {status}, expected {expected}: {raw[:400]!r}'
    return json.loads(raw) if raw else None


def wait_job(job):
    deadline = time.monotonic() + 90
    while time.monotonic() < deadline:
        result = request('GET', '/api/v1/jobs/' + job)
        if result['status'] == 'succeeded':
            return result
        assert result['status'] != 'failed', result
        time.sleep(1)
    raise AssertionError('job timeout: ' + job)


def mutation(path, body=None, method='POST'):
    result = request(method, path, body, idem=secrets.token_hex(12), expected=202)
    wait_job(result['job_id'])
    return result


def website(host):
    req = urllib.request.Request('http://127.0.0.1/', headers={'Host': host})
    try:
        with urllib.request.urlopen(req, timeout=5) as res:
            return res.status, res.read().decode()
    except urllib.error.HTTPError as err:
        return err.code, err.read().decode()


def check(name):
    checks.append(name)
    print('PASS ' + name, flush=True)


try:
    assert request('GET', '/healthz', token=None)['role'] == 'admin'
    assert request('GET', '/healthz', token=None, port=2083)['role'] == 'user'
    request('GET', '/api/v1/plans', token=None, expected=401)
    check('TLS listeners and authentication')
    for suffix in ('a', 'b'):
        username = 'smoke' + secrets.token_hex(4) + suffix
        body = {'username': username, 'email': 'smoke@example.test', 'plan_name': 'basic', 'hostname': username + '.example.test'}
        idem = secrets.token_hex(12)
        result = request('POST', '/api/v1/hosting-accounts', body, idem=idem, expected=202)
        created.append((result['account_id'], username, body['hostname']))
        replay = request('POST', '/api/v1/hosting-accounts', body, idem=idem, expected=202)
        assert replay['job_id'] == result['job_id']
        changed = dict(body, email='different@example.test')
        request('POST', '/api/v1/hosting-accounts', changed, idem=idem, expected=409)
        wait_job(result['job_id'])
        account = request('GET', '/api/v1/hosting-accounts/' + result['account_id'])
        assert account['lifecycle'] == 'ready'
        linux_user = pwd.getpwnam('hp_' + username)
        assert linux_user.pw_uid >= 1000 and linux_user.pw_dir == str(ROOT / username)
        document = ROOT / username / 'public_html' / 'index.html'
        document.write_text('hosting-native-smoke-' + username)
        document.chmod(0o644)
        os.chown(document, linux_user.pw_uid, linux_user.pw_gid)
        status, text = website(body['hostname'])
        assert status == 200 and username in text, (status, text[:100])
        marker = ROOT / username / '.hosting-native-owner'
        assert marker.stat().st_uid == 0
    check('real provisioning, shared contact email, idempotency and HTTP vhosts')

    aid, username, hostname = created[0]
    account_path = '/api/v1/hosting-accounts/' + aid
    target = ROOT / username / 'public_html' / 'forbidden-link'
    target.symlink_to('/etc/passwd')
    try:
        req = urllib.request.Request('http://127.0.0.1/forbidden-link', headers={'Host': hostname})
        try:
            with urllib.request.urlopen(req, timeout=5) as res:
                code = res.status
        except urllib.error.HTTPError as err:
            code = err.code
        assert code in (403, 404), 'Nginx must refuse symlink reads'
    finally:
        target.unlink(missing_ok=True)
    check('Nginx refuses symlink escape')

    mutation(account_path + '/change-plan', {'plan_name': 'business'})
    memory = subprocess.check_output(['systemctl', 'show', 'hosting-native-' + username + '.slice', '-p', 'MemoryMax', '--value'], text=True).strip()
    assert memory == '536870912', memory
    check('plan change applies actual systemd memory limit')

    mutation(account_path + '/suspend', {'reason': 'admin_suspended'})
    mutation(account_path + '/suspend', {'reason': 'billing_suspended'})
    assert website(hostname)[0] == 503
    mutation(account_path + '/unsuspend', {'reason': 'billing_suspended'})
    assert website(hostname)[0] == 503
    a = request('GET', account_path)
    assert a['restrictions'] == ['admin_suspended']
    mutation(account_path + '/unsuspend', {'reason': 'admin_suspended'})
    assert website(hostname)[0] == 200
    check('independent suspension reasons and actual HTTP recovery')

    login = request('POST', account_path + '/login-links', {}, expected=201)
    def exchange():
        try:
            return request('POST', '/api/v1/sessions/exchange', {'token': login['login_token']}, token=None, port=2083, expected=201)
        except AssertionError as err:
            assert 'HTTP 401' in str(err), str(err)
            return None
    with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
        sessions = list(pool.map(lambda _: exchange(), range(2)))
    winners = [s for s in sessions if s]
    assert len(winners) == 1, 'exactly one exchange must succeed'
    user_token = winners[0]['access_token']
    assert request('GET', '/api/v1/me', token=user_token, port=2083)['hosting']['id'] == aid
    request('GET', '/api/v1/hosting-accounts/' + created[1][0], token=user_token, port=2083, expected=404)
    request('GET', '/api/v1/plans', token=KEY, port=2083, expected=403)
    check('one-time token race, role separation and tenant isolation')

    denied = request('POST', '/api/v1/api-keys', {'name': 'smoke-denied', 'scopes': ['plans.read'], 'cidrs': ['192.0.2.0/24']}, expected=201)
    request('GET', '/api/v1/plans', token=denied['secret'], expected=403)
    request('DELETE', '/api/v1/api-keys/' + denied['id'], expected=204)
    readonly = request('POST', '/api/v1/api-keys', {'name': 'smoke-read', 'scopes': ['plans.read'], 'cidrs': ['127.0.0.1/32']}, expected=201)
    request('GET', '/api/v1/plans', token=readonly['secret'])
    request('GET', '/api/v1/hosting-accounts', token=readonly['secret'], expected=403)
    request('DELETE', '/api/v1/api-keys/' + readonly['id'], expected=204)
    request('GET', '/api/v1/plans', token=readonly['secret'], expected=401)
    check('API key scopes, CIDR enforcement and revocation')

    mutation(account_path, method='DELETE')
    assert not (ROOT / username).exists()
    try:
        pwd.getpwnam('hp_' + username)
        raise AssertionError('Linux user remains after deletion')
    except KeyError:
        pass
    request('GET', '/api/v1/me', token=user_token, port=2083, expected=401)
    assert website(created[1][2])[0] == 200
    check('deletion removes owned resources and sessions without affecting other hosting')

    other_id, other_user, other_host = created[1]
    other_dir = ROOT / other_user
    other_marker = other_dir / '.hosting-native-owner'
    claim = ROOT / ('.hosting-native-delete-' + other_user + '.json')
    claim.write_bytes(other_marker.read_bytes())
    claim.chmod(0o600)
    os.chown(claim, 0, 0)
    other_marker.unlink()
    pathlib.Path('/etc/nginx/conf.d/hosting-native-' + other_user + '.conf').unlink()
    assert website(other_host)[0] == 200, 'expected old Nginx configuration before deletion retry'
    mutation('/api/v1/hosting-accounts/' + other_id, method='DELETE')
    assert not other_dir.exists() and not claim.exists()
    check('interrupted deletion recovers missing vhost and ownership marker from durable journal')
finally:
    for aid, username, hostname in created:
        state = request('GET', '/api/v1/hosting-accounts/' + aid)
        if state['lifecycle'] != 'deleted':
            mutation('/api/v1/hosting-accounts/' + aid, method='DELETE')

print(json.dumps({'status': 'passed', 'checks': checks, 'test_accounts_cleaned': len(created)}, indent=2))
