#!/usr/bin/env python3
"""Verify secret-free deletion fences and installer drift refusal on the dev node."""
import http.client
import json
import os
import pathlib
import socket
import subprocess

assert os.geteuid() == 0
root = pathlib.Path('/srv/hosting-native/.database-state')


def native(path, value):
    connection = http.client.HTTPConnection('localhost', timeout=15)
    connection.sock = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    connection.sock.connect('/run/hosting-native/agent.sock')
    try:
        connection.request('POST', path, json.dumps(value), {'Content-Type': 'application/json'})
        response = connection.getresponse()
        response.read()
        return response.status
    finally:
        connection.close()


checked = 0
for path in root.glob('dbu*.json'):
    raw = path.read_bytes()
    manifest = json.loads(raw)
    # Only smoke fixtures from the companion verifier, never active accounts.
    name = manifest.get('username', '')
    if not manifest.get('deleted') or not name.startswith(('dbu', 'myu')) or len(name) != 11:
        continue
    assert 'password' not in raw.decode().lower() and b'SCRAM-SHA-256$' not in raw
    assert not manifest.get('credentials') and not manifest.get('databases') and not manifest.get('desired')
    home = pathlib.Path('/srv/hosting-native/accounts') / name
    assert not home.exists()
    value = dict(username=name, account_id=manifest['account_id'], generation=manifest['generation']-1,
                 hostname=name+'.example.com', cpu_percent=100, memory_bytes=268435456,
                 tasks_max=64, disk_bytes=134217728, inodes=8192)
    assert native('/v1/accounts/apply', value) == 409, 'stale apply was not fenced'
    assert native('/v1/accounts/delete', dict(username=name, account_id=manifest['account_id'], generation=value['generation'])) == 409
    assert path.read_bytes() == raw and not home.exists(), 'stale request mutated deleted account'
    checked += 1
assert checked, 'run credential smoke test before fence verification'
print('PASS secret-free deleted manifests reject stale apply/delete before account recreation')

hba = pathlib.Path('/etc/postgresql/16/hosting/pg_hba.conf')
before = hba.read_bytes()
drifted = before+b'\n# temporary installer drift verification\n'
installer = ['/bin/bash','/opt/hosting-native/deploy/install-database-users-dev.sh']
try:
    hba.write_bytes(drifted)
    output = subprocess.run(installer, capture_output=True, timeout=30)
    assert output.returncode != 0 and b'manual HBA drift' in output.stderr, 'installer did not refuse manual drift'
    assert hba.read_bytes() == drifted, 'installer overwrote drifted HBA'
finally:
    if hba.read_bytes() == drifted:
        hba.write_bytes(before)
assert hba.read_bytes() == before
subprocess.run(installer, check=True, timeout=30)
print('PASS installer refuses manual drift and remains idempotent after original config restored')
