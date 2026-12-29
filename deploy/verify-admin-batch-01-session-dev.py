#!/usr/bin/env python3
"""Verify live source-token ACLs and revocation on one real cookie session.

Run as root on the development VPS after verify-admin-batch-01-dev.py. Reuses
that verifier's h.api/TLS/pacing, random-prefix discovery and finally cleanup.
Only a new API token is mutated; no existing account/config/service changes.
Cookies, CSRF, API credentials and HTTP bodies are never printed or persisted.
"""
import datetime as dt
import http.cookiejar
import importlib.util
import json
import os
import pathlib
import re
import secrets
import sys
import time
import urllib.error
import urllib.request


support_path = pathlib.Path(__file__).resolve().with_name('verify-admin-batch-01-dev.py')
spec = importlib.util.spec_from_file_location('admin_batch_session_support', support_path)
support = importlib.util.module_from_spec(spec)
spec.loader.exec_module(support)
require = support.require
ORIGIN = 'https://127.0.0.1:2087'


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        raise support.VerificationFailure('unexpected redirect in local browser verification')


class SessionVerifier(support.Verifier):
    def __init__(self, helper):
        super().__init__(helper)
        self.prefix = 'admin-batch-01-session-' + secrets.token_hex(12)
        self.jar = http.cookiejar.CookieJar()
        self.opener = urllib.request.build_opener(
            urllib.request.ProxyHandler({}), NoRedirect(),
            urllib.request.HTTPSHandler(context=helper.tls),
            urllib.request.HTTPCookieProcessor(self.jar))
        self.opener.addheaders = []
        self.csrf = None
        self.session_cookie = None

    def create_token(self):
        name = self.prefix + '-fixture'
        self.attempted_names.add(name)  # recover an ambiguous successful create
        previous = self.h.key
        try:
            self.h.key = self.root
            value = self.h.api('POST', '/api/v1/api-keys', {
                # /me requires hosting.read as well as the two login/admin scopes.
                'name': name, 'scopes': ['panel.login', 'server.read', 'hosting.read'],
                'cidrs': ['127.0.0.1/32'], 'expires_at': None}, 201)
        finally:
            self.h.key = previous
        if isinstance(value, dict) and isinstance(value.get('id'), str) and value['id'].startswith('key_'):
            self.owned_ids.add(value['id'])
        require(isinstance(value, dict) and set(value) == {'id', 'secret'}
                and value['id'] in self.owned_ids and isinstance(value['secret'], str)
                and re.fullmatch('[a-f0-9]{64}', value['secret']), 'invalid session fixture creation')
        self.sensitive.append(value['secret'])
        return value['id'], value['secret']

    def browser(self, method, path, body=None, expected=200):
        require(path.startswith('/api/v1/') and not path.startswith('//'), 'invalid browser request path')
        require((method == 'POST' and path == '/api/v1/browser/login') or method == 'GET',
                'unexpected browser mutation')
        time.sleep(max(0, .65 - (time.monotonic() - self.h.last)))
        self.h.last = time.monotonic()
        request = urllib.request.Request(ORIGIN + path, method=method,
            headers={'Content-Type': 'application/json', 'Origin': ORIGIN, 'Sec-Fetch-Site': 'same-origin'},
            data=None if body is None else json.dumps(body).encode('utf-8'))
        # Materialize cookies before the transport so a 401 cannot accidentally
        # pass because no session was attached. Never copy cookies manually.
        self.jar.add_cookie_header(request)
        require(not request.has_header('Authorization'), 'browser request contains bearer authorization')
        if path != '/api/v1/browser/login':
            require(request.has_header('Cookie') and self.session_cookie is not None
                    and '__Host-hn_admin=' + self.session_cookie in request.get_header('Cookie'),
                    'derived session cookie missing from request')
        try:
            with self.opener.open(request, timeout=50) as response:
                code, raw = response.status, response.read(1024 * 1024 + 1)
        except urllib.error.HTTPError as error:
            code, raw = error.code, error.read(16384)
        require(code == expected, 'unexpected cookie-only HTTP status')
        require(len(raw) <= 1024 * 1024, 'browser response too large')
        try:
            value = json.loads(raw)
        except (ValueError, UnicodeError):
            raise support.VerificationFailure('browser response is not JSON') from None
        return self.safe_json(value)

    def same_cookie(self):
        cookies = list(self.jar)
        require(len(cookies) == 1 and cookies[0].name == '__Host-hn_admin'
                and cookies[0].value == self.session_cookie, 'browser session cookie unexpectedly changed')

    def run(self):
        self.stage = 'create source token and browser login'
        kid, token = self.create_token()
        key = self.read_token(kid)
        payload = self.browser('POST', '/api/v1/browser/login', {'api_key': token})
        require(isinstance(payload, dict) and set(payload) == {'role', 'scopes', 'csrf_token'}
                and payload['role'] == 'admin' and set(payload['scopes']) == set(key['scopes'])
                and isinstance(payload['csrf_token'], str)
                and re.fullmatch('[a-f0-9]{64}', payload['csrf_token']), 'invalid derived browser login payload')
        cookies = list(self.jar)
        require(len(cookies) == 1, 'expected exactly one admin session cookie')
        cookie = cookies[0]
        require(cookie.name == '__Host-hn_admin' and cookie.secure and cookie.path == '/'
                and not cookie.domain_specified and cookie.has_nonstandard_attr('HttpOnly')
                and cookie.get_nonstandard_attr('SameSite') == 'Strict'
                and isinstance(cookie.value, str) and re.fullmatch('[a-f0-9]{64}', cookie.value)
                and cookie.value not in (token, self.root) and cookie.expires is not None
                and time.time() < cookie.expires <= time.time() + 1900,
                'admin cookie security attributes or expiry mismatch')
        self.session_cookie = cookie.value
        self.sensitive.append(cookie.value)
        self.csrf = payload['csrf_token']  # memory only; never serialized
        self.browser('GET', '/api/v1/me')
        self.browser('GET', '/api/v1/admin/jobs?per_page=1')
        self.same_cookie()
        self.passed('real CookieJar login returns secure admin cookie and CSRF; cookie-only requests succeed')

        self.stage = 'live scope reduction on existing session'
        key = self.update(key, scopes=['panel.login', 'hosting.read'])
        self.browser('GET', '/api/v1/admin/jobs?per_page=1', expected=403)
        me = self.browser('GET', '/api/v1/me')
        require(me.get('role') == 'admin' and set(me.get('scopes', [])) == {'panel.login', 'hosting.read'},
                'derived session did not intersect live token scopes')
        session = self.browser('GET', '/api/v1/browser/session')
        require(session.get('csrf_token') == self.csrf and 'server.read' not in session.get('scopes', []),
                'session ACL or CSRF unexpectedly changed')
        key = self.update(key, scopes=['panel.login', 'server.read', 'hosting.read'])
        self.browser('GET', '/api/v1/admin/jobs?per_page=1')
        self.same_cookie()
        self.passed('same session loses server.read immediately with 403 and regains it after restoration')

        self.stage = 'live CIDR denial on existing session'
        key = self.update(key, cidrs=['192.0.2.0/24'])
        self.browser('GET', '/api/v1/me', expected=403)
        self.browser('GET', '/api/v1/browser/session', expected=403)
        key = self.update(key, cidrs=['127.0.0.1/32'])
        self.browser('GET', '/api/v1/me')
        self.same_cookie()
        self.passed('same session receives CIDR 403; restoring loopback ACL restores access')

        self.stage = 'source token revoke invalidates existing session'
        self.raw('DELETE', '/api/v1/api-keys/' + kid, 204)
        require(self.read_token(kid)['status'] == 'revoked', 'source revoke metadata readback failed')
        self.browser('GET', '/api/v1/me', expected=401)
        self.browser('GET', '/api/v1/browser/session', expected=401)
        self.browser('GET', '/api/v1/admin/jobs?per_page=1', expected=401)
        self.same_cookie()
        self.summary['same_cookie_throughout'] = True
        self.summary['cookie_requests_without_bearer'] = True
        self.summary['revoked_source_session_http_status'] = 401
        self.passed('revoked source token invalidates its existing cookie session with 401 on all protected checks')


def main():
    output = pathlib.Path('/opt/hosting-native/.local/admin-batch-01-session-native-result.json')
    evidence = {'success': False, 'checks': [], 'summary': {}, 'failure_stage': None}
    verifier = None
    failed = False
    try:
        verifier = SessionVerifier(support.load_helper())
        try:
            verifier.run()
        except BaseException:
            failed = True
            evidence['failure_stage'] = verifier.stage
        finally:
            verifier.cleanup()
            verifier.jar.clear()
            verifier.csrf = verifier.session_cookie = None
        evidence.update(checks=verifier.checks, summary=verifier.summary)
        failed = failed or verifier.cleanup_errors > 0
        if verifier.cleanup_errors and evidence['failure_stage'] is None:
            evidence['failure_stage'] = 'fixture token cleanup'
        evidence['success'] = not failed
    except BaseException:
        failed = True
        evidence['failure_stage'] = evidence['failure_stage'] or 'helper initialization or cleanup'
    evidence['completed_at'] = dt.datetime.now(dt.timezone.utc).isoformat()
    try:
        output.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
        fd = os.open(output, os.O_WRONLY | os.O_CREAT | os.O_TRUNC | getattr(os, 'O_NOFOLLOW', 0), 0o600)
        with os.fdopen(fd, 'w', encoding='utf-8') as stream:
            os.fchmod(stream.fileno(), 0o600)
            json.dump(evidence, stream, indent=2)
            stream.write('\n')
    except Exception:
        print('FAIL could not write private session evidence', flush=True)
        return 1
    print(('FAIL' if failed else 'PASS') + ' admin derived-session verifier; evidence: ' + str(output), flush=True)
    return 1 if failed else 0


if __name__ == '__main__':
    sys.exit(main())
