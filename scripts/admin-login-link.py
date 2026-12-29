#!/usr/bin/env python3
"""Operator-only helper: emit a 60-second admin link without exposing the bootstrap API key."""
import json
import pathlib
import ssl
import urllib.request

env = dict(line.split('=', 1) for line in pathlib.Path('/etc/hosting-native/panel.env').read_text().splitlines() if '=' in line)
request = urllib.request.Request('https://127.0.0.1:2087/api/v1/admin/login-links', method='POST', data=b'{}',
    headers={'Authorization': 'Bearer ' + env['BOOTSTRAP_API_KEY'], 'Content-Type': 'application/json'})
tls = ssl.create_default_context(cafile='/etc/hosting-native/tls/cert.pem')
with urllib.request.urlopen(request, context=tls, timeout=10) as response:
    print(json.load(response)['login_url'])
