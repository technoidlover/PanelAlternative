#!/usr/bin/env python3
"""Read-only acceptance of accelerated admin system inspection."""
import datetime
import importlib.util
import json
import os
import pathlib
import socket
import subprocess

assert os.geteuid() == 0
base = pathlib.Path('/opt/hosting-native')
spec = importlib.util.spec_from_file_location('admin_s1_helpers', base/'verify-database-users-dev.py')
h = importlib.util.module_from_spec(spec)
spec.loader.exec_module(h)
checks = []
results = {}

def check(ok, label):
    assert ok, label
    checks.append(label)

for kind in ['network', 'time', 'software', 'security', 'certificates']:
    data = h.api('GET', '/api/v1/admin/system/'+kind)
    check(data['kind'] == kind and 0 < len(data['sections']) <= 12, kind+' native response is bounded and identity-bound')
    for section in data['sections']:
        assert section['status'] in ['ok', 'partial', 'unavailable']
        assert len(section['rows']) <= 64 and 0 < len(section['columns']) <= 8
        assert all(len(row) == len(section['columns']) for row in section['rows'])
        assert all(len(cell.encode()) <= 2048 for row in section['rows'] for cell in row)
    text = json.dumps(data)
    check('-----BEGIN' not in text and 'PRIVATE KEY-----' not in text, kind+' returns display metadata without PEM material')
    results[kind] = data

interfaces = next(s for s in results['network']['sections'] if s['id'] == 'interfaces')
names = {name for _, name in socket.if_nameindex()}
check(bool(interfaces['rows']) and all(row[0] in names for row in interfaces['rows']), 'network rows match real native interfaces')
clock = next(s for s in results['time']['sections'] if s['id'] == 'clock')
now = datetime.datetime.now(datetime.timezone.utc)
utc = datetime.datetime.fromisoformat(next(row[1] for row in clock['rows'] if row[0] == 'UTC').replace('Z','+00:00'))
check(abs((now-utc).total_seconds()) < 30, 'server time snapshot agrees with native clock')
version = subprocess.run(['/usr/bin/dpkg-query', '--show', '--showformat=${Version}', 'nginx'], capture_output=True, text=True, check=True).stdout
rows = results['software']['sections'][0]['rows']
check(any(row[0] == 'nginx' and row[1] == version and row[2] == 'installed' for row in rows), 'software nginx version agrees with the native package database')
cert = subprocess.run(['/usr/bin/openssl', 'x509', '-in', '/etc/hosting-native/public-tls/current/fullchain.pem', '-noout', '-fingerprint', '-sha256'], capture_output=True, text=True, check=True).stdout.strip().split('=',1)[1].replace(':','').lower()
rows = results['certificates']['sections'][0]['rows']
check(any(row[1] == 'SHA256' and row[2] == cert for row in rows), 'public TLS certificate fingerprint agrees with OpenSSL')
for path in ['/api/v1/admin/system/time?path=/etc/shadow', '/api/v1/admin/system/security?command=whoami', '/api/v1/admin/system/unknown']:
    h.api('GET', path, expected=400)
check(True, 'arbitrary paths commands and unknown inspections are rejected')
result = {'pass': True, 'checks': checks, 'section_statuses': {kind: {s['id']: s['status'] for s in value['sections']} for kind, value in results.items()}}
dest = base/'.local/admin-session-1-native-result.json'
dest.write_text(json.dumps(result, indent=2)+'\n')
os.chmod(dest, 0o600)
print(json.dumps(result))
