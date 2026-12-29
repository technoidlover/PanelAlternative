#!/usr/bin/env python3
"""Compare the public diagnostics to OS counters; read-only and secret-free."""
import importlib.util
import json
import os
import pathlib
import subprocess

spec = importlib.util.spec_from_file_location('helpers', pathlib.Path(__file__).with_name('verify-database-users-dev.py'))
h = importlib.util.module_from_spec(spec)
spec.loader.exec_module(h)
services = h.api('GET', '/api/v1/admin/diagnostics/services')['data']
mem = dict(line.split(':', 1) for line in pathlib.Path('/proc/meminfo').read_text().splitlines())
swap = services['swap']
assert swap['status'] == 'available'
assert swap['value'] == {'total_bytes': int(mem['SwapTotal'].split()[0])*1024, 'free_bytes': int(mem['SwapFree'].split()[0])*1024}
panel = next(s for s in services['services'] if s['unit'] == 'hosting-panel.service')
pid = int(subprocess.check_output(['systemctl', 'show', 'hosting-panel', '--property=MainPID', '--value'], text=True).strip())
assert panel['main_pid'] == pid and panel['active'] == 'active'
disks = h.api('GET', '/api/v1/admin/diagnostics/disks')['data']
root = next(m for m in disks['mounts'] if m['path'] == '/')
stats = os.statvfs('/')
assert root['status'] == 'available' and root['source'] and root['total_bytes'] == stats.f_blocks*stats.f_frsize
assert 0 <= root['available_bytes'] <= root['free_bytes'] <= root['total_bytes']
result = {'pass': True, 'checks': ['swap equals /proc/meminfo', 'panel PID equals systemctl MainPID', 'root capacity equals statvfs; mount source present'], 'mutations': False}
pathlib.Path('/opt/hosting-native/.local/admin-batch-01-metrics-native-result.json').write_text(json.dumps(result, indent=2)+'\n')
print(json.dumps(result))
