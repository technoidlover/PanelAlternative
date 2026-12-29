#!/usr/bin/env python3
"""Dev-only outage check; refuses to stop the tenant cluster with other active accounts."""
import pathlib
import subprocess
import time

helpers = pathlib.Path(__file__).with_name('smoke-databases-linux.py').read_text().split('def run_smoke():')[0]
exec(compile(helpers, 'database-smoke-helpers', 'exec'))
account_id = None
cluster_stopped = False

try:
    username = 'dbf' + secrets.token_hex(4)
    result = mutate('/api/v1/hosting-accounts', {'username': username, 'email': 'db-outage@example.test',
        'hostname': username + '.example.test', 'plan_name': 'basic'})
    account_id = result['account_id']
    base = '/api/v1/hosting-accounts/' + account_id
    mutate(base + '/databases', {'engine': 'postgresql', 'name': 'app'})
    mutate(base + '/databases', {'engine': 'mariadb', 'name': 'app'})
    mutate(base + '/runtime', {'runtime': 'node'})
    accounts = request('GET', '/api/v1/hosting-accounts')['data']
    assert len(accounts) < 200, 'cannot safely inspect all accounts'
    assert [a['id'] for a in accounts if a['lifecycle'] != 'deleted'] == [account_id], 'other active hosting exists; no outage authorized'
    assert pathlib.Path('/etc/postgresql/16/hosting/.hosting-native-tenant-cluster').is_file()
    cluster_stopped = True
    subprocess.run(['pg_ctlcluster', '16', 'hosting', 'stop'], check=True, timeout=20)
    try:
        accepted = request('POST', base + '/suspend', {'reason': 'billing_suspended'},
            idem=secrets.token_hex(12), expected=202)
        deadline = time.monotonic() + 20
        while True:
            job = request('GET', '/api/v1/jobs/' + accepted['job_id'])
            code, _ = website(username + '.example.test')
            inactive = subprocess.run(['systemctl', 'is-active', '--quiet', 'hosting-native-app-' + username + '.service']).returncode != 0
            maria_blocked = run_mariadb('hp_' + username, 'hn_' + username + '_app', 'SELECT 1', check_ok=False).returncode != 0
            if job['attempts'] >= 1 and code == 503 and inactive and maria_blocked:
                break
            assert time.monotonic() < deadline, 'website/app not blocked during database outage'
            time.sleep(0.5)
        assert job['status'] != 'succeeded', 'database outage must not report full suspension success'
        assert request('GET', '/healthz', token=None)['status'] == 'ok', 'control plane must survive tenant cluster outage'
        print('PASS PostgreSQL outage leaves website 503, app stopped and MariaDB identity locked while control plane stays healthy', flush=True)
    finally:
        subprocess.run(['pg_ctlcluster', '16', 'hosting', 'start'], check=True, timeout=20)
        cluster_stopped = False
    wait_job(accepted['job_id'])
    mutate(base + '/unsuspend', {'reason': 'billing_suspended'})
    assert website(username + '.example.test')[0] == 200
    print('PASS retry completes DB suspension after recovery and unsuspend restores Node', flush=True)
finally:
    if cluster_stopped:
        subprocess.run(['pg_ctlcluster', '16', 'hosting', 'start'], check=True, timeout=20)
    if account_id:
        deadline = time.monotonic() + 180
        while any(j['status'] in ('queued', 'running') for j in request('GET', '/api/v1/jobs?account_id=' + account_id)['data']):
            assert time.monotonic() < deadline, 'cleanup waiting for active job'
            time.sleep(1.5)
        if request('GET', '/api/v1/hosting-accounts/' + account_id)['lifecycle'] != 'deleted':
            mutate('/api/v1/hosting-accounts/' + account_id, method='DELETE')
        print('PASS outage fixture and all owned database resources cleaned', flush=True)
