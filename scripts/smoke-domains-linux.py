#!/usr/bin/env python3
"""Native Linux domain E2E. Run locally as root on an already deployed node.

Uses HTTPS panel loopback and HTTP :80 with Host headers; proves no public
DNS, ownership verification, or website TLS. Creates only two accounts,
one quota plan, and scoped keys. Permanent hostname tombstones are retained.
No SSH, installation, deployment, compilation, or large-file quota fill.
"""
import base64
import datetime
import http.client
import json
import os
import pathlib
import pwd
import re
import secrets
import ssl
import stat
import subprocess
import sys
import time
import urllib.parse


ROOT = pathlib.Path('/srv/hosting-native/accounts')
NGINX = pathlib.Path('/etc/nginx/conf.d')
NODE = pathlib.Path('/opt/hosting-native/runtimes/node24/bin/node')
RATE_INTERVAL = 0.6
PREFIX = '/api/v1/hosting-accounts'
KEY = None
TLS = None
created = []
created_keys = []
created_plans = []
checks = []
last_request_at = 0.0


def pace():
    global last_request_at
    delay = RATE_INTERVAL - (time.monotonic() - last_request_at)
    if delay > 0:
        time.sleep(delay)
    last_request_at = time.monotonic()


def request(method, path, body=None, token=None, port=2087, idem=None,
            expected=200, authenticated=True, _busy_deadline=None):
    pace()
    headers = {}
    if authenticated:
        headers['Authorization'] = 'Bearer ' + (KEY if token is None else token)
    if idem is not None:
        headers['Idempotency-Key'] = idem
    raw = None
    if body is not None:
        raw = json.dumps(body).encode('utf-8')
        headers['Content-Type'] = 'application/json'
    conn = http.client.HTTPSConnection('127.0.0.1', port, context=TLS, timeout=40)
    try:
        conn.request(method, path, raw, headers)
        response = conn.getresponse()
        status, data = response.status, response.read()
    finally:
        conn.close()
    allowed = expected if isinstance(expected, tuple) else (expected,)
    if status == 409 and 409 not in allowed:
        try:
            failure = json.loads(data)
        except (ValueError, UnicodeError):
            failure = {}
        if failure.get('error') == 'account has an active job or invalid lifecycle':
            deadline = _busy_deadline or time.monotonic() + 45
            if time.monotonic() < deadline:
                time.sleep(0.5)
                return request(method, path, body, token=token, port=port, idem=idem,
                               expected=expected, authenticated=authenticated, _busy_deadline=deadline)
    # Never include response bodies: login links and key creation contain secrets.
    assert status in allowed, f'{method} :{port}{path}: HTTP {status}, expected {allowed}'
    try:
        return json.loads(data) if data.strip() else {}
    except (ValueError, UnicodeError):
        if status in (404, 405):
            return {}
        raise AssertionError(f'{method} :{port}{path}: expected JSON') from None


def wait_idle(aid, timeout=180):
    deadline = time.monotonic() + timeout
    while True:
        jobs = request('GET', '/api/v1/jobs?account_id=' + aid)['data']
        if not any(j['status'] in ('queued', 'running') for j in jobs):
            return
        assert time.monotonic() < deadline, 'account remained busy: ' + aid
        time.sleep(1)


def wait_job(jid, timeout=180):
    deadline = time.monotonic() + timeout
    while True:
        job = request('GET', '/api/v1/jobs/' + jid)
        if job['status'] == 'succeeded':
            return
        assert job['status'] != 'failed', 'job failed: ' + jid
        assert time.monotonic() < deadline, 'job timed out: ' + jid
        time.sleep(1)


def mutate(path, body=None, method='POST', token=None):
    parts = path.split('/')
    if len(parts) > 4 and parts[3] == 'hosting-accounts':
        wait_idle(parts[4])
    result = request(method, path, body, token=token, idem=secrets.token_hex(12), expected=202)
    assert result['status'] == 'accepted' and result['job_id'] and result['account_id']
    wait_job(result['job_id'])
    return result


def command(*args):
    result = subprocess.run(args, capture_output=True, text=True, timeout=180)
    assert result.returncode == 0, 'local command failed: ' + args[0]
    return result.stdout.strip()


def psql(sql):
    return command('/usr/sbin/runuser', '-u', 'hostingpanel', '--',
                   '/usr/bin/psql', '-X', '-h', '/var/run/postgresql', '-p', '5432',
                   '-U', 'hostingpanel', '-d', 'hosting_panel',
                   '-v', 'ON_ERROR_STOP=1', '-At', '-c', sql)


def as_user(user, script, *args):
    assert any(u == user for _aid, u, _host in created), 'nonfixture UID operation'
    return command('/usr/sbin/runuser', '-u', 'hp_' + user, '--',
                   sys.executable, '-c', script, *map(str, args))


def website(host, path='/'):
    pace()
    conn = http.client.HTTPConnection('127.0.0.1', 80, timeout=10)
    try:
        conn.putrequest('GET', path, skip_host=True)
        conn.putheader('Host', host)
        conn.endheaders()
        response = conn.getresponse()
        return response.status, response.read(), {k.lower(): v for k, v in response.getheaders()}
    finally:
        conn.close()


def wait_http(host, path, status, needle=None, timeout=30):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        try:
            result = website(host, path)
            if result[0] == status and (needle is None or needle.encode() in result[1]):
                return result
        except (OSError, http.client.HTTPException):
            pass
        time.sleep(0.25)
    raise AssertionError(f'loopback Host {host}{path} did not reach HTTP {status}')


def same_site(user, hosts, runtime, needle=None, path='/', suspended=False):
    baseline = None
    for host in hosts:
        status, body, headers = wait_http(host, path, 503 if suspended else 200, needle)
        for name, value in (('account', user), ('runtime', runtime),
                            ('state', 'suspended' if suspended else 'active')):
            assert headers.get('x-hosting-native-' + name) == value, f'{host}: {name} header'
        stable = {name: headers.get(name) for name in (
            'content-type', 'x-hosting-native-account', 'x-hosting-native-runtime',
            'x-hosting-native-state', 'x-domain-proof')}
        current = status, body, stable
        if baseline is None:
            baseline = current
        assert current == baseline, 'primary/alias content or stable headers differ'
    if suspended and runtime == 'node':
        state = subprocess.run(['/usr/bin/systemctl', 'is-active', '--quiet',
                                'hosting-native-app-' + user + '.service'],
                               capture_output=True, timeout=15)
        assert state.returncode in (3, 4), 'suspended Node service remains active or systemctl failed'


def unrouted(host, users, needles):
    # The default server may close with nginx 444 rather than return HTTP 404.
    for _attempt in range(2):
        try:
            _status, body, headers = website(host, '/domain-proof.txt')
        except http.client.RemoteDisconnected:
            continue
        assert 'x-hosting-native-account' not in headers, 'removed hostname still routes to a tenant'
        assert all(n.encode() not in body for n in needles), 'removed hostname leaks tenant content'


def vhost(user, primary, aliases, suspended=False):
    path = NGINX / ('hosting-native-' + user + '.conf')
    info = path.lstat()
    assert stat.S_ISREG(info.st_mode) and info.st_uid == 0, 'vhost must be root-owned regular file'
    text = path.read_text()
    names = re.findall(r'^\s*server_name\s+([^;]+);', text, re.MULTILINE)
    assert len(names) == 1 and names[0].split() == [primary] + sorted(aliases), 'vhost names/order differ'
    assert len(re.findall(r'^server\s*\{', text, re.MULTILINE)) == 1, 'expected single owned vhost'
    assert ('return 503;' in text) == suspended, 'incorrect suspension vhost'
    for other in NGINX.glob('*.conf'):
        if other == path:
            continue
        other_names = re.findall(r'^\s*server_name\s+([^;]+);', other.read_text(), re.MULTILINE)
        assert not set([primary] + aliases).intersection(' '.join(other_names).split()), 'separate alias vhost'
    command('/usr/sbin/nginx', '-t')


def domains(aid, **kwargs):
    result = request('GET', PREFIX + '/' + aid + '/domains', **kwargs)
    assert result['limits'] == {'max_aliases': 20, 'max_records': 40}, 'domain technical limits'
    assert result['capabilities'] == {
        'dns_management': False, 'website_tls': False, 'ownership_verification': False}, 'domain capabilities'
    rows = result['data']
    assert len({r['id'] for r in rows}) == len(rows), 'duplicate domain IDs'
    assert len({r['hostname'] for r in rows}) == len(rows), 'duplicate domain names'
    for row in rows:
        assert set(row) == {'id', 'hostname', 'kind', 'state', 'created_at'}, 'domain read schema'
        assert isinstance(row['id'], str) and row['id'], 'missing domain ID'
        assert row['hostname'].isascii() and row['hostname'] == row['hostname'].lower(), 'noncanonical name'
        assert row['kind'] in ('primary', 'alias') and row['state'] in ('present', 'absent'), 'domain state'
        datetime.datetime.fromisoformat(row['created_at'].replace('Z', '+00:00'))
    return rows


def primary_row(aid, host, **kwargs):
    rows = [r for r in domains(aid, **kwargs) if r['kind'] == 'primary']
    assert len(rows) == 1 and rows[0]['hostname'] == host and rows[0]['state'] == 'present', 'primary reservation'
    return rows[0]


def alias_row(aid, host, state='present'):
    rows = [r for r in domains(aid) if r['hostname'] == host]
    assert len(rows) == 1 and rows[0]['kind'] == 'alias' and rows[0]['state'] == state, 'alias reservation'
    return rows[0]


def add(aid, host):
    mutate(PREFIX + '/' + aid + '/domains', {'hostname': host})
    return alias_row(aid, host.lower())


def key(scopes, aid=None):
    body = {'name': 'domains-smoke-' + secrets.token_hex(6), 'scopes': scopes, 'cidrs': ['127.0.0.1/32']}
    if aid:
        body['account_id'] = aid
    result = request('POST', '/api/v1/api-keys', body, expected=201)
    created_keys.append(result['id'])
    return result['secret']


def write_file(aid, area, path, data):
    query = urllib.parse.urlencode({'area': area, 'path': path})
    old = request('GET', PREFIX + '/' + aid + '/files/content?' + query, expected=(200, 404))
    return request('PUT', PREFIX + '/' + aid + '/files/content', {
        'area': area, 'path': path, 'content_base64': base64.b64encode(data.encode()).decode(),
        'expected_sha256': old.get('sha256', '')})


def reject(aid, body, expected=400, **kwargs):
    wait_idle(aid)
    return request('POST', PREFIX + '/' + aid + '/domains', body,
                   idem=secrets.token_hex(12), expected=expected, **kwargs)


def collision(aid, host, owners):
    response = reject(aid, {'hostname': host}, expected=409)
    assert set(response) == {'code', 'error'} and response['code'] == 'conflict', 'nongeneric collision'
    text = json.dumps(response)
    assert not any(value in text for value in owners + [host]), 'collision leaks tenant identity'
    return response


def inode_dir(user):
    return ROOT / user / 'private' / 'domains_inode_fill'


def clear_inodes(user):
    if not inode_dir(user).exists():
        return
    as_user(user, """
import pathlib, sys
d = pathlib.Path(sys.argv[1])
if d.exists():
    assert not d.is_symlink()
    for p in d.iterdir():
        assert p.name.startswith('ino_') and p.name[4:].isdigit() and not p.is_symlink()
        p.unlink()
    d.rmdir()
""", inode_dir(user))


def fill_inodes(user, count, exhaust=False):
    output = as_user(user, """
import errno, os, pathlib, sys
d = pathlib.Path(sys.argv[1])
d.mkdir(mode=0o700)
hit = False
count = 0
for i in range(int(sys.argv[2])):
    try:
        fd = os.open(d / ('ino_' + str(i)), os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        os.close(fd)
        count += 1
    except OSError as e:
        if e.errno == errno.EDQUOT:
            hit = True
            break
        raise
print(count, int(hit))
""", inode_dir(user), count)
    made, hit = map(int, output.split())
    assert made > 0 and bool(hit) == exhaust, 'per-UID inode fill did not match expected EDQUOT'


def restrictions(aid, expected, timeout=180):
    deadline = time.monotonic() + timeout
    while True:
        account = request('GET', PREFIX + '/' + aid)
        if account['lifecycle'] == 'ready' and set(account['restrictions']) == set(expected):
            wait_idle(aid)
            return
        assert time.monotonic() < deadline, 'restrictions did not settle: ' + aid
        time.sleep(2)


def check(name):
    checks.append(name)
    print('PASS ' + name, flush=True)


def run_smoke():
    assert sys.platform.startswith('linux') and os.geteuid() == 0, 'requires Linux root on deployed node'
    assert NODE.is_file() and os.access(NODE, os.X_OK), 'Node 24 binary missing'
    request('GET', '/healthz', authenticated=False)
    catalog = {r['id']: r for r in request('GET', '/api/v1/runtimes')['data']}
    assert {'static', 'php', 'node', 'java', 'dotnet'} <= catalog.keys(), 'five-runtime catalog missing'
    assert all(catalog[r]['installed'] for r in ('static', 'php', 'node')), 'required runtime unavailable'
    plans = {p['name']: p for p in request('GET', '/api/v1/plans')['data']}
    assert plans['basic']['inodes'] == 8192, 'expected basic inode budget 8192'
    existing = request('GET', PREFIX)['data']
    backfill = [a for a in existing if a['lifecycle'] not in ('deleted', 'deleting')]
    for account in backfill:
        primary_row(account['id'], account['hostname'])
    check(f'five-runtime catalog and existing primary reservations ({len(backfill)} accounts)')

    suffix = secrets.token_hex(5)
    for label in ('a', 'b'):
        user = 'dsmk' + suffix + label
        host = user + '.example.test'
        response = request('POST', PREFIX, {
            'username': user, 'email': user + '@example.test', 'hostname': host, 'plan_name': 'basic'},
            idem=secrets.token_hex(12), expected=202)
        created.append((response['account_id'], user, host))
        wait_job(response['job_id'])
    aid, user, host = created[0]
    bid, other_user, other_host = created[1]
    endpoint, other_endpoint = PREFIX + '/' + aid, PREFIX + '/' + bid
    dp = endpoint + '/domains'
    owners = [aid, bid, user, other_user, host, other_host]
    primary = primary_row(aid, host)
    primary_row(bid, other_host)
    request('GET', dp, authenticated=False, expected=401)
    reader = key(['hosting.read'])
    writer = key(['hosting.domains'])
    bound = key(['hosting.read'], aid)
    request('GET', dp, token=writer, expected=403)
    primary_row(aid, host, token=reader)
    reject(aid, {'hostname': 'denied-' + suffix + '.example.test'}, expected=403, token=reader)
    request('DELETE', dp + '/' + primary['id'], token=reader, idem=secrets.token_hex(12), expected=403)
    request('GET', other_endpoint + '/domains', token=bound, expected=404)
    primary_row(aid, host, token=bound, port=2083)
    reject(aid, {'hostname': 'denied-' + suffix + '.example.test'}, expected=403, token=bound)
    reject(bid, {'hostname': 'denied-' + suffix + '.example.test'}, expected=403, token=bound)
    link = request('POST', endpoint + '/login-links', {}, expected=201)
    session = request('POST', '/api/v1/sessions/exchange', {'token': link['login_token']},
                      authenticated=False, port=2083, expected=201)['access_token']
    primary_row(aid, host, token=session, port=2083)
    request('GET', other_endpoint + '/domains', token=session, port=2083, expected=404)
    request('POST', dp, {'hostname': 'denied-' + suffix + '.example.test'}, token=session,
            port=2083, idem=secrets.token_hex(12), expected=(404, 405))
    request('DELETE', dp + '/' + primary['id'], token=session, port=2083,
            idem=secrets.token_hex(12), expected=(404, 405))
    request('DELETE', dp + '/' + primary['id'], idem=secrets.token_hex(12), expected=400)
    check('domains schema, primary protection, scopes, user read-only and tenant 404 boundaries')

    before = domains(aid)
    bad = ['', '*.example.test', '127.0.0.1', '[::1]', 'a.123', 'https://x.example.test',
           'x.example.test:80', ' x.example.test', 'x.example.test ', 'x.example.test.',
           'x_y.example.test', 'x;return.example', 'x\n.example', 'x\r.example', 'x\t.example',
           'x\\.example', 'x/../example.test', 'x%0a.example', 'x\x00.example',
           '$(id).example', '`id`.example', '-x.example', 'x-.example', 'x..example',
           'bücher.example', 'K.example', 'a' * 64 + '.example', '.'.join(['a' * 63] * 4)]
    for name in bad:
        reject(aid, {'hostname': name})
    for body in ({}, {'hostname': 123}, {'hostname': ['x.example']},
                 {'hostname': 'x.example', 'docroot': '/etc'}, {'hostname': 'x.example', 'aliases': []}):
        reject(aid, body)
    for idem in (None, 'short', 'x' * 129):
        request('POST', dp, {'hostname': 'unused-' + suffix + '.example.test'}, idem=idem, expected=400)
    assert domains(aid) == before, 'invalid requests changed reservations'
    first = 'www-' + suffix + '.example.test'
    idem = secrets.token_hex(12)
    body = {'hostname': first.upper()}
    response = request('POST', dp, body, token=writer, idem=idem, expected=202)
    assert response['account_id'] == aid and response['status'] == 'accepted', 'domain create acceptance'
    replay = request('POST', dp, body, token=writer, idem=idem, expected=202)
    assert replay['job_id'] == response['job_id'], 'create replay duplicated job'
    wait_job(response['job_id'])
    replay = request('POST', dp, body, token=writer, idem=idem, expected=202)
    assert replay['job_id'] == response['job_id'], 'completed create replay duplicated job'
    request('POST', dp, {'hostname': 'different-' + suffix + '.example.test'}, token=writer,
            idem=idem, expected=409)
    first_row = alias_row(aid, first)
    second = 'xn--bcher-kva-' + suffix + '.example.test'
    add(aid, second)
    assert domains(aid, token=session, port=2083) == domains(aid), 'user alias listing differs'
    check('unsafe input/schema rejection, lowercase canonicalization, punycode and create idempotency')

    baseline_conflict = collision(bid, first, owners)
    for target_aid, name in ((aid, first.upper()), (aid, host), (aid, other_host), (bid, host)):
        assert collision(target_aid, name, owners) == baseline_conflict, 'collision discloses reservation type'
    request('DELETE', other_endpoint + '/domains/' + first_row['id'], idem=secrets.token_hex(12), expected=404)
    request('DELETE', other_endpoint + '/domains/' + first_row['id'], token=bound,
            idem=secrets.token_hex(12), expected=403)
    # A rejected account create must roll back its account row with the reservation.
    def primary_collision(name):
        response = request('POST', PREFIX, {'username': other_user + 'x', 'email': 'collision@example.test',
                           'hostname': name, 'plan_name': 'basic'}, idem=secrets.token_hex(12), expected=409)
        assert response == baseline_conflict, 'new primary collision is not generic'
        assert psql("SELECT count(*) FROM accounts WHERE username='" + other_user + "x';") == '0', 'partial account insertion'
    primary_collision(first)
    primary_collision(host)
    check('alias/alias, alias/primary, new-account collisions are generic and transactional')

    marker, other_marker = 'DOMAIN_A_' + suffix, 'DOMAIN_B_' + suffix
    write_file(aid, 'public_html', 'index.html', marker)
    write_file(aid, 'public_html', 'domain-proof.txt', marker)
    write_file(bid, 'public_html', 'index.html', other_marker)
    write_file(bid, 'public_html', 'domain-proof.txt', other_marker)
    hosts = [host, first, second]
    same_site(user, hosts, 'static', marker)
    same_site(user, hosts, 'static', marker, path='/domain-proof.txt')
    vhost(user, host, [first, second])
    write_file(aid, 'public_html', 'index.php', '<?php header("Content-Type: text/plain"); '
               'header("X-Domain-Proof: php"); echo "' + marker + '_PHP";')
    mutate(endpoint + '/runtime', {'runtime': 'php'})
    same_site(user, hosts, 'php', marker + '_PHP')
    same_site(user, hosts, 'php', marker, path='/domain-proof.txt')
    vhost(user, host, [first, second])
    node_source = ("const http = require('node:http');\n"
                   "http.createServer((req, res) => {res.writeHead(200, {'Content-Type': 'text/plain', "
                   "'X-Domain-Proof': 'node'}); res.end(" + json.dumps(marker + '_NODE') + ");})"
                   ".listen(Number(process.env.PORT), process.env.HOST || '127.0.0.1');\n")
    write_file(aid, 'app', 'server.js', node_source)
    mutate(endpoint + '/runtime', {'runtime': 'node'})
    same_site(user, hosts, 'node', marker + '_NODE')
    vhost(user, host, [first, second])
    unit = command('/usr/bin/systemctl', 'show', 'hosting-native-app-' + user + '.service', '-p', 'ExecStart', '--value')
    assert str(NODE) in unit, 'Node service uses unexpected binary'
    same_site(other_user, [other_host], 'static', other_marker)
    check('static/PHP/Node share primary and alias content/headers; single root-owned Nginx config and nginx -t')

    for reason in ('billing_suspended', 'admin_suspended'):
        mutate(endpoint + '/suspend', {'reason': reason})
        same_site(user, hosts, 'node', suspended=True)
        vhost(user, host, [first, second], suspended=True)
        reject(aid, {'hostname': 'locked-' + suffix + '.example.test'}, expected=409)
    mutate(endpoint + '/unsuspend', {'reason': 'billing_suspended'})
    same_site(user, hosts, 'node', suspended=True)
    mutate(endpoint + '/unsuspend', {'reason': 'admin_suspended'})
    same_site(user, hosts, 'node', marker + '_NODE')
    check('independent external suspension and unsuspension barriers include every alias')

    usage = request('GET', endpoint + '/usage')
    assert usage['filesystem_quota'] and usage['inodes_limit'] == 8192, 'native 8192-inode quota required'
    try:
        fill_inodes(user, 8192 + 32, exhaust=True)
        assert request('GET', endpoint + '/usage')['over_limit'], 'inode exhaustion not reported'
        mutate(endpoint + '/reconcile', {})
        restrictions(aid, ['disk_over_limit'])
        same_site(user, hosts, 'node', suspended=True)
        vhost(user, host, [first, second], suspended=True)
        reject(aid, {'hostname': 'quota-' + suffix + '.example.test'}, expected=409)
        request('POST', endpoint + '/unsuspend', {'reason': 'disk_over_limit'},
                idem=secrets.token_hex(12), expected=400)
        mutate(endpoint + '/suspend', {'reason': 'billing_suspended'})
    finally:
        clear_inodes(user)
    mutate(endpoint + '/reconcile', {})
    restrictions(aid, ['billing_suspended'])
    same_site(user, hosts, 'node', suspended=True)
    mutate(endpoint + '/unsuspend', {'reason': 'billing_suspended'})
    same_site(user, hosts, 'node', marker + '_NODE')
    check('native per-UID inode EDQUOT suspends aliases and recovery preserves independent billing lock')

    plan = 'dplan_' + suffix
    created_plans.append(plan)
    psql(f"INSERT INTO plans(name,cpu_percent,memory_bytes,tasks_max,disk_bytes,inodes) "
         f"VALUES('{plan}',100,268435456,64,{plans['basic']['disk_bytes']},128);")
    assert any(p['name'] == plan for p in request('GET', '/api/v1/plans')['data']), 'fixture plan unavailable'
    try:
        fill_inodes(user, 160)
        mutate(endpoint + '/change-plan', {'plan_name': plan})
        restrictions(aid, ['disk_over_limit'])
        same_site(user, hosts, 'node', suspended=True)
        vhost(user, host, [first, second], suspended=True)
        reject(aid, {'hostname': 'downgrade-' + suffix + '.example.test'}, expected=409)
        mutate(endpoint + '/suspend', {'reason': 'admin_suspended'})
    finally:
        clear_inodes(user)
    mutate(endpoint + '/reconcile', {})
    restrictions(aid, ['admin_suspended'])
    same_site(user, hosts, 'node', suspended=True)
    mutate(endpoint + '/unsuspend', {'reason': 'admin_suspended'})
    same_site(user, hosts, 'node', marker + '_NODE')
    mutate(endpoint + '/change-plan', {'plan_name': 'basic'})
    check('inode-only quota downgrade blocks aliases and recovery preserves external admin suspension')

    mutate(endpoint + '/suspend', {'reason': 'billing_suspended'})
    delete_idem = secrets.token_hex(12)
    delete_path = dp + '/' + first_row['id']
    response = request('DELETE', delete_path, idem=delete_idem, expected=202)
    replay = request('DELETE', delete_path, idem=delete_idem, expected=202)
    assert replay['job_id'] == response['job_id'], 'delete replay duplicated job'
    wait_job(response['job_id'])
    alias_row(aid, first, state='absent')
    vhost(user, host, [second], suspended=True)
    unrouted(first, [user, other_user], [marker, other_marker])
    same_site(user, [host, second], 'node', suspended=True)
    mutate(endpoint + '/unsuspend', {'reason': 'billing_suspended'})
    same_site(user, [host, second], 'node', marker + '_NODE')
    same_site(other_user, [other_host], 'static', other_marker)
    for target in (aid, bid):
        assert collision(target, first, owners) == baseline_conflict, 'tombstone collision differs'
    primary_collision(first)
    check('suspended alias removal, delete replay, tombstone no-reuse and unaffected primary/other tenant')

    # Check reservation conflicts before capacity can mask the namespace conflict.
    deletion = request('DELETE', endpoint, idem=secrets.token_hex(12), expected=202)
    pending = request('GET', dp, expected=(409, 404))
    assert pending['code'] in ('conflict', 'not_found'), 'deleting account domains boundary'
    wait_job(deletion['job_id'])
    request('GET', dp, expected=404)
    request('GET', dp, token=bound, port=2083, expected=401)
    request('GET', dp, token=session, port=2083, expected=401)
    for name in (host, first, second):
        assert collision(bid, name, owners) == baseline_conflict, 'deleted-account reservation differs'
        primary_collision(name)
        unrouted(name, [user, other_user], [marker, other_marker])
    verify_deleted(aid, user)
    same_site(other_user, [other_host], 'static', other_marker)
    check('account deletion removes live alias routing and retains generic global reservations')

    # Exercise both technical limits through real jobs on the surviving fixture.
    live = []
    for batch in range(2):
        for i in range(20):
            name = f'cap-{suffix}-{batch}-{i}.example.test'
            live.append(add(bid, name))
        rows = domains(bid)
        assert sum(r['kind'] == 'alias' for r in rows) == 20 * (batch + 1)
        response = reject(bid, {'hostname': f'extra-{suffix}-{batch}.example.test'}, expected=409)
        assert response['code'] == 'capacity_exhausted', 'present alias capacity not enforced'
        vhost(other_user, other_host, [r['hostname'] for r in live])
        if batch == 0:
            for row in live:
                mutate(other_endpoint + '/domains/' + row['id'], method='DELETE')
            live = []
    # Removing a present alias frees present capacity, but cannot free the 40-row history budget.
    mutate(other_endpoint + '/domains/' + live[0]['id'], method='DELETE')
    live = live[1:]
    response = reject(bid, {'hostname': 'history-' + suffix + '.example.test'}, expected=409)
    assert response['code'] == 'capacity_exhausted', 'tombstone history capacity not enforced'
    same_site(other_user, [other_host, live[0]['hostname']], 'static', other_marker)
    check('20 present aliases and 40 historical aliases exclude primary and include tombstones')

    for fixture_id in (aid, bid):
        for action in ('domain.create', 'domain.delete'):
            assert int(psql(f"SELECT count(*) FROM audit WHERE account_id='{fixture_id}' "
                            f"AND action='{action}';")) > 0, 'domain mutation audit missing'
    mutate(other_endpoint, method='DELETE')
    request('GET', other_endpoint + '/domains', expected=404)
    verify_deleted(bid, other_user)
    for name in [other_host] + [r['hostname'] for r in live]:
        unrouted(name, [user, other_user], [marker, other_marker])
    command('/usr/sbin/nginx', '-t')
    check('full account deletion removes live alias routing/vhosts/users and retains absent global reservations')


def verify_deleted(aid, user):
    assert not (ROOT / user).exists(), 'account directory survived deletion'
    assert not (NGINX / ('hosting-native-' + user + '.conf')).exists(), 'vhost survived deletion'
    assert not pathlib.Path('/etc/systemd/system/hosting-native-app-' + user + '.service').exists(), 'runtime unit survived'
    assert not pathlib.Path('/etc/hosting-native-runtime/' + user).exists(), 'runtime config survived'
    try:
        pwd.getpwnam('hp_' + user)
    except KeyError:
        pass
    else:
        raise AssertionError('fixture Linux user survived deletion')
    assert psql(f"SELECT count(*) FROM hosting_domains WHERE account_id='{aid}' AND state<>'absent';") == '0', 'present domains survived deletion'
    assert int(psql(f"SELECT count(*) FROM hosting_domains WHERE account_id='{aid}';")) > 0, 'reservations were released'


def cleanup():
    errors = []
    for aid, user, _host in created:
        try:
            wait_idle(aid)
            account = request('GET', PREFIX + '/' + aid, expected=(200, 404))
            if account and account.get('lifecycle') != 'deleted':
                clear_inodes(user)
                if account.get('plan_name') in created_plans:
                    mutate(PREFIX + '/' + aid + '/change-plan', {'plan_name': 'basic'})
                mutate(PREFIX + '/' + aid, method='DELETE')
            verify_deleted(aid, user)
        except Exception:
            errors.append('account:' + aid)
    for kid in list(created_keys):
        try:
            request('DELETE', '/api/v1/api-keys/' + kid, expected=(204, 404))
            created_keys.remove(kid)
        except Exception:
            errors.append('key:' + kid)
    for plan in list(created_plans):
        try:
            assert re.fullmatch(r'dplan_[0-9a-f]{10}', plan), 'unsafe fixture plan name'
            psql(f"DELETE FROM plans WHERE name='{plan}' AND NOT EXISTS "
                 f"(SELECT 1 FROM accounts WHERE plan_name='{plan}');")
            assert psql(f"SELECT count(*) FROM plans WHERE name='{plan}';") == '0'
            created_plans.remove(plan)
        except Exception:
            errors.append('plan:' + plan)
    if errors:
        raise AssertionError('generated fixture cleanup incomplete: ' + ', '.join(errors))


def main():
    global KEY, TLS
    env = {}
    for line in pathlib.Path('/etc/hosting-native/panel.env').read_text().splitlines():
        if '=' in line and not line.lstrip().startswith('#'):
            k, v = line.split('=', 1)
            env[k.strip()] = v.strip()
    KEY = env['BOOTSTRAP_API_KEY']
    TLS = ssl.create_default_context(cafile='/etc/hosting-native/tls/cert.pem')
    failed = False
    try:
        run_smoke()
    except Exception as error:
        failed = True
        print('FAIL ' + str(error), file=sys.stderr, flush=True)
    finally:
        try:
            cleanup()
        except Exception as error:
            failed = True
            print('FAIL ' + str(error), file=sys.stderr, flush=True)
    if failed:
        return 1
    print(json.dumps({'status': 'passed', 'checks': checks, 'test_accounts_cleaned': len(created),
                      'transport': 'HTTP loopback Host only; public DNS and website TLS untested'}, indent=2))
    return 0


if __name__ == '__main__':
    sys.exit(main())
