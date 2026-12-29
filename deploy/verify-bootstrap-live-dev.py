#!/usr/bin/env python3
"""Rotate the development node's bootstrap once and verify real HTTPS revocation without emitting credentials."""
import http.client
import http.cookies
import importlib.util
import json
import pathlib
import secrets
import ssl

spec = importlib.util.spec_from_file_location('operator_rotation', pathlib.Path(__file__).with_name('rotate-bootstrap-dev.py'))
rotation = importlib.util.module_from_spec(spec)
spec.loader.exec_module(rotation)
tls = ssl.create_default_context(cafile=rotation.CA_FILE)


def request(method, path, expected=200, key=None, cookie=None, csrf=None, body=None):
    connection = http.client.HTTPSConnection('127.0.0.1', 2087, context=tls, timeout=15)
    headers = {'Content-Type': 'application/json', 'Origin': 'https://127.0.0.1:2087'}
    if key:
        headers['Authorization'] = 'Bearer ' + key
    if cookie:
        headers['Cookie'] = cookie
    if csrf:
        headers['X-CSRF-Token'] = csrf
    try:
        connection.request(method, path, body=None if body is None else json.dumps(body), headers=headers)
        response = connection.getresponse()
        raw = response.read()
        assert response.status == expected, 'unexpected bootstrap verification HTTP status'
        return (json.loads(raw) if raw else None), response.getheader('Set-Cookie')
    finally:
        connection.close()


def login(key):
    result, raw_cookie = request('POST', '/api/v1/browser/login', body={'api_key': key})
    cookie = http.cookies.SimpleCookie(raw_cookie)['__Host-hn_admin']
    return cookie.OutputString().split(';', 1)[0], result['csrf_token']


def run():
    assert rotation.os.geteuid() == 0
    old = rotation.settings(rotation.ENV_PATH.read_bytes())['BOOTSTRAP_API_KEY']
    independent = None
    cookie = csrf = None
    try:
        independent, _ = request('POST', '/api/v1/api-keys', 201, key=old,
                                 body={'name': 'bootstrap-regression-' + secrets.token_hex(6),
                                       'scopes': ['hosting.read', 'panel.login'], 'cidrs': ['127.0.0.1/32']})
        cookie, csrf = login(independent['secret'])
        old_cookie, _ = login(old)
        old_link, _ = request('POST', '/api/v1/admin/login-links', 201, key=old, body={})
        request('GET', '/api/v1/browser/session', cookie=old_cookie)
        result = rotation.rotate()
        new = rotation.settings(rotation.ENV_PATH.read_bytes())['BOOTSTRAP_API_KEY']
        assert new != old and result['key_id'].startswith('boot_') and not result['replayed']
        request('GET', '/api/v1/me', 401, key=old)
        request('GET', '/api/v1/me', key=new)
        request('GET', '/api/v1/browser/session', 401, cookie=old_cookie)
        request('POST', '/api/v1/browser/exchange', 401, body={'token': old_link['login_token']})
        print('PASS live bootstrap old key/cookie/link revoked; new key authenticated', flush=True)
        request('GET', '/api/v1/me', key=independent['secret'])
        request('GET', '/api/v1/browser/session', cookie=cookie)
        print('PASS unrelated API key and browser session preserved', flush=True)
        assert not (rotation.STATE_DIR / 'pending.json').exists()
        assert rotation.panel(rotation.settings(rotation.ENV_PATH.read_bytes())['DATABASE_URL'], '--bootstrap-status')['key_id'] == result['key_id']
        print('PASS live configuration/status agree; private journal removed', flush=True)
    finally:
        if independent:
            if cookie:
                request('DELETE', '/api/v1/session', 204, cookie=cookie, csrf=csrf)
            current = rotation.settings(rotation.ENV_PATH.read_bytes())['BOOTSTRAP_API_KEY']
            request('DELETE', '/api/v1/api-keys/' + independent['id'], 204, key=current)
            request('GET', '/api/v1/me', 401, key=independent['secret'])
            print('PASS independent verification key/session cleaned up', flush=True)
    print('PASS live bootstrap rotation completed', flush=True)


if __name__ == '__main__':
    try:
        run()
    except BaseException:
        print('ERROR live bootstrap verification failed; inspect root-only rotation journal', file=rotation.sys.stderr)
        rotation.sys.exit(1)
