#!/usr/bin/env python3
"""Dev fixture: immutable plan revisions, real quota downgrade and recovery."""
import importlib.util
import pathlib
import pwd
import secrets
import time
import urllib.parse

spec = importlib.util.spec_from_file_location('quota_helpers', pathlib.Path(__file__).with_name('smoke-quota-linux.py'))
q = importlib.util.module_from_spec(spec)
spec.loader.exec_module(q)
request = q.request
suffix = secrets.token_hex(4)
plan = 'verifyplans_' + suffix
accounts = []
plan_created = False
MIB = 1024 * 1024

def mutate(aid, action, body=None, method='POST'):
    q.wait_account_idle(aid)
    return q.mutate('/api/v1/hosting-accounts/' + aid + action, body, method)

def create(label):
    username = 'vp' + suffix + label
    result = request('POST', '/api/v1/hosting-accounts', {
        'username': username, 'hostname': username + '.example.test',
        'email': 'plans-verification@example.test', 'plan_name': plan,
    }, idem=secrets.token_hex(12), expected=202)
    accounts.append((result['account_id'], username))
    q.wait_job(result['job_id'])
    q.file_write(result['account_id'], 'public_html', 'index.html', b'plan revision smoke', expected=200)
    return result['account_id'], username

def plan_edit(method, path, body, status=201, idem=None):
    return request(method, '/api/v1/plans' + path, body,
                   idem=idem or secrets.token_hex(12), expected=status)

def account(aid):
    return request('GET', '/api/v1/hosting-accounts/' + aid)

def kernel(username):
    _, device = q.find_mount_source(str(q.ROOT))
    return q.get_kernel_uid_quota(device, pwd.getpwnam('hp_' + username).pw_uid)

try:
    values = {'cpu_percent': 100, 'memory_bytes': 256*MIB, 'tasks_max': 64,
              'disk_bytes': 128*MIB, 'inodes': 8192}
    key = secrets.token_hex(12)
    body = dict(values, name=plan)
    first = plan_edit('POST', '', body, idem=key)
    plan_created = True
    assert first == plan_edit('POST', '', body, idem=key)
    aid, username = create('a')
    assert account(aid)['plan_version'] == 1
    assert kernel(username)['bhard'] == 128*MIB//1024
    q.run_as_user('hp_' + username,
        'import pathlib,sys; pathlib.Path(sys.argv[1]).write_bytes(b"p"*(12*1024*1024))',
        str(q.ROOT/username/'app'/'plans-large.bin'))
    values['disk_bytes'] = 8*MIB
    second = plan_edit('POST', '/' + plan + '/versions', dict(values, expected_version=1))
    assert second['plan']['version'] == 2
    mutate(aid, '/reconcile')
    old = account(aid)
    usage = request('GET', '/api/v1/hosting-accounts/' + aid + '/usage')
    assert old['plan_version'] == 1 and old['plan']['disk_bytes'] == 128*MIB
    assert usage['plan_disk_limit_bytes'] == 128*MIB and not usage['over_limit']
    assert kernel(username)['bhard'] == 128*MIB//1024
    print('PASS published v2 leaves v1 hosting/worker/kernel quota unchanged', flush=True)
    other, othername = create('b')
    assert account(other)['plan_version'] == 2
    assert kernel(othername)['bhard'] == 8*MIB//1024
    print('PASS new hosting pins latest version and real quota', flush=True)
    mutate(aid, '/change-plan', {'plan_name': plan})
    changed = account(aid)
    assert changed['plan_version'] == 2 and 'disk_over_limit' in changed['restrictions']
    q.wait_http(username + '.example.test', '/', 503)
    items = request('GET', '/api/v1/hosting-accounts/' + aid + '/files?area=app')['data']
    entry = next(row for row in items if row['name'] == 'plans-large.bin')
    query = urllib.parse.urlencode({'area': 'app', 'path': entry['name'], 'expected_version': entry['version']})
    request('DELETE', '/api/v1/hosting-accounts/' + aid + '/files?' + query)
    deadline = time.monotonic() + 80
    while True:
        state = account(aid)
        if state['lifecycle'] == 'ready' and not state['restrictions']:
            break
        assert time.monotonic() < deadline, 'quota recovery timed out'
        time.sleep(2)
    q.wait_http(username + '.example.test', '/', 200)
    assert kernel(username)['bhard'] == 8*MIB//1024
    print('PASS same-name downgrade stops website; metadata delete resumes pinned v2', flush=True)
    plan_edit('PATCH', '/' + plan, {'expected_version': 2, 'active': False}, 200)
    request('POST', '/api/v1/hosting-accounts', {
        'username': 'vp' + suffix + 'c', 'email': 'plans-verification@example.test',
        'hostname': 'vp' + suffix + 'c.example.test', 'plan_name': plan,
    }, idem=secrets.token_hex(12), expected=409)
    mutate(aid, '/reconcile')
    assert account(aid)['plan_version'] == 2
    history = request('GET', '/api/v1/plans/' + plan + '/versions?limit=1')
    assert history['data'][0]['version'] == 2 and history['next_cursor'] == '2'
    assert request('GET', '/api/v1/plans/' + plan + '/versions?limit=1&before_version=2')['data'][0]['version'] == 1
    print('PASS retired catalog denies new assignments; existing reconcile and revision history work', flush=True)
finally:
    failures = []
    for aid, username in reversed(accounts):
        try:
            if account(aid)['lifecycle'] != 'deleted':
                mutate(aid, '', method='DELETE')
            assert not (q.ROOT/username).exists()
            try:
                pwd.getpwnam('hp_' + username)
                raise AssertionError('fixture UID still exists')
            except KeyError:
                pass
        except Exception as error:
            failures.append(str(error))
    if plan_created:
        try:
            current = next(row for row in request('GET', '/api/v1/plans')['data'] if row['name'] == plan)
            plan_edit('PATCH', '/' + plan, {'expected_version': current['version'], 'active': False}, 200)
        except Exception as error:
            failures.append(str(error))
    assert not failures, 'fixture cleanup failed: ' + '; '.join(failures)
    print('PASS fixture hosting/resources removed; retired revision records retained for audit', flush=True)
