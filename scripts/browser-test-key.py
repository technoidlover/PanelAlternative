#!/usr/bin/env python3
"""Issue/revoke a short-lived loopback-only browser test key without printing secrets."""
import json
import pathlib
import ssl
import sys
import urllib.request
from datetime import datetime, timedelta, timezone

path = pathlib.Path('/opt/hosting-native/browser-test-key.json')
env = dict(line.split('=', 1) for line in pathlib.Path('/etc/hosting-native/panel.env').read_text().splitlines() if '=' in line)
tls = ssl.create_default_context(cafile='/etc/hosting-native/tls/cert.pem')

def call(method, endpoint, body=None):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request('https://127.0.0.1:2087' + endpoint, method=method, data=data,
        headers={'Authorization': 'Bearer ' + env['BOOTSTRAP_API_KEY'], 'Content-Type': 'application/json'})
    with urllib.request.urlopen(req, context=tls, timeout=10) as res:
        raw = res.read()
        return json.loads(raw) if raw else None

if len(sys.argv) > 1 and sys.argv[1] == 'revoke':
    if path.exists():
        data = json.loads(path.read_text())
        call('DELETE', '/api/v1/api-keys/' + data['id'])
        path.unlink()
        print('Browser test key revoked')
else:
    if path.exists():
        raise SystemExit('Existing test key file present; revoke it before issuing another')
    result = call('POST', '/api/v1/api-keys', {
        'name': 'browser-verification-temporary',
        'scopes': ['panel.login', 'admin.autologin', 'plans.read', 'hosting.read', 'hosting.create',
                   'hosting.change_plan', 'hosting.runtime', 'hosting.databases', 'hosting.domains', 'hosting.sftp', 'hosting.files.read', 'hosting.files.write', 'hosting.suspend', 'hosting.admin_suspend', 'hosting.delete', 'hosting.autologin'],
        'cidrs': ['127.0.0.0/8', '::1/128'],
        'expires_at': (datetime.now(timezone.utc) + timedelta(hours=1)).isoformat(),
    })
    with path.open('x') as handle:
        path.chmod(0o600)
        json.dump(result, handle)
    print('Browser test key issued; secret stored in root-only temporary file')
