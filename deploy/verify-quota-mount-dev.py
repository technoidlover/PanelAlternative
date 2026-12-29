#!/usr/bin/env python3
"""Validate the owned development mount from fstab while no hosting exists."""
import json
import pathlib
import re
import subprocess

root = pathlib.Path('/srv/hosting-native/accounts')
assert (root / '.hosting-native-quota-volume').is_file()
assert not [p for p in root.iterdir() if re.fullmatch(r'[a-z][a-z0-9]{2,23}', p.name)]
subprocess.run(['systemctl', 'stop', 'hosting-panel', 'hosting-agent'], check=True)
try:
    subprocess.run(['umount', str(root)], check=True, timeout=20)
    subprocess.run(['mount', str(root)], check=True, timeout=20)
    marker = root / '.hosting-native-quota-volume'
    assert marker.is_file() and marker.stat().st_uid == 0 and marker.stat().st_mode & 0o777 == 0o600
finally:
    if subprocess.run(['mountpoint', '-q', str(root)]).returncode:
        subprocess.run(['mount', str(root)], check=True, timeout=20)
    subprocess.run(['systemctl', 'start', 'hosting-agent', 'hosting-panel'], check=True)
health = subprocess.check_output(['curl', '-fsS', '--unix-socket', '/run/hosting-native/agent.sock', 'http://agent/healthz'], text=True)
assert json.loads(health)['capabilities']['disk_quota_enforced'] is True
unit = subprocess.check_output(['systemd-escape', '--path', '--suffix=mount', str(root)], text=True).strip()
subprocess.run(['systemctl', 'show', unit, '-p', 'ActiveState', '-p', 'FragmentPath', '-p', 'What', '-p', 'Where'], check=True)
print('PASS owned quota volume remounts from fstab and agent confirms kernel enforcement')
