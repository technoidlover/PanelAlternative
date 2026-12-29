#!/usr/bin/env python3
"""Live Linux end-to-end smoke test for HostingPlatformNative kernel quotas & over-limit policy."""
import base64
import ctypes
import errno
import hashlib
import http.client
import json
import os
import pathlib
import pwd
import secrets
import ssl
import stat
import subprocess
import sys
import time
import urllib.parse

ROOT = pathlib.Path('/srv/hosting-native/accounts')
QUOTA_MARKER = ROOT / '.hosting-native-quota-volume'
RATE_INTERVAL = 0.6
MIB = 1024 * 1024

env = {}
for line in pathlib.Path('/etc/hosting-native/panel.env').read_text().splitlines():
    if '=' in line and not line.lstrip().startswith('#'):
        k, v = line.split('=', 1)
        env[k.strip()] = v.strip()

KEY = env['BOOTSTRAP_API_KEY']
TLS = ssl.create_default_context(cafile='/etc/hosting-native/tls/cert.pem')

SENSITIVE_PATH_PREFIXES = (
    '/api/v1/api-keys',
    '/api/v1/sessions/exchange',
    '/api/v1/browser/login',
    '/api/v1/browser/exchange',
    '/api/v1/admin/login-links',
)

created = []       # list of (account_id, username, hostname)
created_plans = [] # list of fixture plan names
created_keys = []  # list of API key IDs
checks = []
last_request_at = 0.0


def _pace():
    global last_request_at
    now = time.monotonic()
    wait = RATE_INTERVAL - (now - last_request_at)
    if wait > 0:
        time.sleep(wait)
    last_request_at = time.monotonic()


def _is_sensitive_path(path):
    return path.startswith(SENSITIVE_PATH_PREFIXES) or '/login-links' in path


def request(method, path, body=None, token=KEY, port=2087, idem=None, expected=200, _busy_deadline=None):
    _pace()
    hdrs = {}
    raw_body = None
    if body is not None:
        raw_body = json.dumps(body).encode('utf-8')
        hdrs['Content-Type'] = 'application/json'
    if token:
        hdrs['Authorization'] = f'Bearer {token}'
    if idem:
        hdrs['Idempotency-Key'] = idem

    conn = http.client.HTTPSConnection('127.0.0.1', port, timeout=40, context=TLS)
    try:
        conn.request(method, path, body=raw_body, headers=hdrs)
        resp = conn.getresponse()
        raw = resp.read().decode('utf-8', 'replace')
        status = resp.status
    finally:
        conn.close()

    allowed = expected if isinstance(expected, tuple) else (expected,)
    if status == 409 and 409 not in allowed:
        try:
            failure = json.loads(raw)
        except json.JSONDecodeError:
            failure = {}
        if failure.get('error') in ('hosting not ready for file mutation', 'account has an active job or invalid lifecycle'):
            deadline = _busy_deadline or time.monotonic() + 45
            if time.monotonic() < deadline:
                time.sleep(0.5)
                return request(method, path, body, token, port, idem, expected, deadline)
    if status not in allowed:
        detail = '[redacted]' if _is_sensitive_path(path) else raw[:300]
        raise AssertionError(f'{method} :{port}{path} -> {status} (expected {allowed}): {detail}')
    return json.loads(raw) if raw.strip() else {}


def wait_job(job_id, timeout=180):
    deadline = time.monotonic() + timeout
    while True:
        j = request('GET', '/api/v1/jobs/' + job_id)
        if j['status'] == 'succeeded':
            return j
        assert j['status'] != 'failed', f"job {job_id} failed: {j.get('error_message')}"
        assert time.monotonic() < deadline, f'job {job_id} timed out'
        time.sleep(0.5)


def mutate(path, body=None, method='POST', token=KEY):
    res = request(method, path, body, token=token, idem=secrets.token_hex(12), expected=202)
    wait_job(res['job_id'])
    return res


def website(hostname, path='/'):
    conn = http.client.HTTPConnection('127.0.0.1', 80, timeout=10)
    try:
        conn.putrequest('GET', path, skip_host=True)
        conn.putheader('Host', hostname)
        conn.endheaders()
        resp = conn.getresponse()
        body = resp.read().decode('utf-8', 'replace')
        return resp.status, body
    finally:
        conn.close()


def wait_http(hostname, path, expected_status, needle=None, timeout=20):
    deadline = time.monotonic() + timeout
    last = None
    while time.monotonic() < deadline:
        try:
            st, body = website(hostname, path)
            last = (st, body[:200])
            if st == expected_status and (needle is None or needle in body):
                return st, body
        except Exception as err:
            last = str(err)
        time.sleep(0.25)
    raise AssertionError(f'website {hostname}{path} did not reach HTTP {expected_status}: {last}')


def run_control_psql(sql):
    res = subprocess.run(
        [
            '/usr/sbin/runuser', '-u', 'hostingpanel', '--',
            '/usr/bin/psql', '-X', '-h', '/var/run/postgresql', '-p', '5432',
            '-U', 'hostingpanel', '-d', 'hosting_panel',
            '-v', 'ON_ERROR_STOP=1', '-At', '-c', sql,
        ],
        capture_output=True,
        text=True,
    )
    assert res.returncode == 0, f'control psql failed: {res.stderr.strip()}'
    return res.stdout.strip()


def run_as_user(linux_user, script, *args):
    res = subprocess.run(
        ['/usr/sbin/runuser', '-u', linux_user, '--', sys.executable, '-c', script, *args],
        capture_output=True,
        text=True,
    )
    assert res.returncode == 0, f'runuser failed for {linux_user}: {res.stderr.strip()}'
    return res


def run_tenant_psql(linux_user, pg_sock, pg_port, db_name, sql, check_ok=True):
    res = subprocess.run(
        [
            '/usr/sbin/runuser', '-u', linux_user, '--',
            '/usr/bin/psql', '-X', '-h', pg_sock, '-p', str(pg_port),
            '-U', linux_user, '-d', db_name, '-v', 'ON_ERROR_STOP=1', '-At', '-c', sql,
        ],
        capture_output=True,
        text=True,
    )
    if check_ok:
        assert res.returncode == 0, f'tenant psql failed ({linux_user}/{db_name}): {res.stderr.strip()}'
    return res


def run_tenant_mariadb(linux_user, mdb_sock, db_name, sql, check_ok=True):
    res = subprocess.run(
        [
            '/usr/sbin/runuser', '-u', linux_user, '--',
            '/usr/bin/mariadb', '--no-defaults', '--protocol=socket',
            f'--socket={mdb_sock}', '-u', linux_user, '-D', db_name,
            '--batch', '--skip-column-names', '--execute', sql,
        ],
        capture_output=True,
        text=True,
    )
    if check_ok:
        assert res.returncode == 0, f'tenant mariadb failed ({linux_user}/{db_name}): {res.stderr.strip()}'
    return res


def file_list(aid, area, path='', token=KEY, port=2087, expected=200):
    q = urllib.parse.urlencode({'area': area, 'path': path})
    return request('GET', f'/api/v1/hosting-accounts/{aid}/files?{q}', token=token, port=port, expected=expected)


def file_read(aid, area, path, token=KEY, port=2087, expected=200):
    q = urllib.parse.urlencode({'area': area, 'path': path})
    return request('GET', f'/api/v1/hosting-accounts/{aid}/files/content?{q}', token=token, port=port, expected=expected)


def file_write(aid, area, path, raw_bytes, expected_sha256='', token=KEY, port=2087, expected=200):
    body = {
        'area': area,
        'path': path,
        'content_base64': base64.b64encode(raw_bytes).decode('ascii'),
        'expected_sha256': expected_sha256,
    }
    return request('PUT', f'/api/v1/hosting-accounts/{aid}/files/content', body=body, token=token, port=port, expected=expected)


def file_delete(aid, area, path, expected_sha256='', token=KEY, port=2087, expected=200):
    params = {'area': area, 'path': path}
    if expected_sha256:
        params['expected_sha256'] = expected_sha256
    q = urllib.parse.urlencode(params)
    return request('DELETE', f'/api/v1/hosting-accounts/{aid}/files?{q}', token=token, port=port, expected=expected)


def get_usage(aid, token=KEY, port=2087, expected=200):
    return request('GET', f'/api/v1/hosting-accounts/{aid}/usage', token=token, port=port, expected=expected)


def find_mount_source(mount_point):
    target = str(mount_point)
    for raw_line in pathlib.Path('/proc/self/mountinfo').read_text().splitlines():
        parts = raw_line.split(' - ', 1)
        if len(parts) != 2:
            continue
        left = parts[0].split(' ')
        right = parts[1].split(' ')
        if len(left) >= 5 and len(right) >= 2 and left[4] == target:
            return right[0], right[1]
    raise AssertionError(f'mount point not found in mountinfo: {target}')


def get_kernel_uid_quota(device_path, uid):
    class IfDqblk(ctypes.Structure):
        _fields_ = [
            ('dqb_bhardlimit', ctypes.c_uint64),
            ('dqb_bsoftlimit', ctypes.c_uint64),
            ('dqb_curspace', ctypes.c_uint64),
            ('dqb_ihardlimit', ctypes.c_uint64),
            ('dqb_isoftlimit', ctypes.c_uint64),
            ('dqb_curinodes', ctypes.c_uint64),
            ('dqb_btime', ctypes.c_uint64),
            ('dqb_itime', ctypes.c_uint64),
            ('dqb_valid', ctypes.c_uint32),
        ]

    libc = ctypes.CDLL('libc.so.6', use_errno=True)
    libc.quotactl.argtypes = [ctypes.c_int, ctypes.c_char_p, ctypes.c_int, ctypes.c_void_p]
    libc.quotactl.restype = ctypes.c_int
    # Linux QCMD(Q_GETQUOTA=0x800007, USRQUOTA=0) = (0x800007 << 8)
    cmd = ctypes.c_int(0x800007 << 8).value
    buf = IfDqblk()
    rc = libc.quotactl(cmd, device_path.encode('utf-8'), int(uid), ctypes.byref(buf))
    if rc != 0:
        err = ctypes.get_errno()
        if err == errno.ESRCH:
            return {'bhard': 0, 'bsoft': 0, 'curspace': 0, 'ihard': 0, 'isoft': 0, 'curinodes': 0}
        raise OSError(err, os.strerror(err))
    return {
        'bhard': buf.dqb_bhardlimit,
        'bsoft': buf.dqb_bsoftlimit,
        'curspace': buf.dqb_curspace,
        'ihard': buf.dqb_ihardlimit,
        'isoft': buf.dqb_isoftlimit,
        'curinodes': buf.dqb_curinodes,
    }


def revoke_key(kid):
    request('DELETE', '/api/v1/api-keys/' + kid, expected=(204, 404))
    if kid in created_keys:
        created_keys.remove(kid)


def wait_account_idle(aid, timeout=180):
    deadline = time.monotonic() + timeout
    while True:
        jobs = request('GET', '/api/v1/jobs?account_id=' + aid, expected=(200, 404))
        if not any(j['status'] in ('queued', 'running') for j in jobs.get('data', [])):
            return
        assert time.monotonic() < deadline, f'active job did not finish for {aid}'
        time.sleep(1.0)


def check(name):
    checks.append(name)
    print('PASS ' + name, flush=True)


def run_smoke():
    # 1. Verify mounted quota volume marker, health, plans API, and create generated fixture plans
    assert QUOTA_MARKER.is_file() and not QUOTA_MARKER.is_symlink(), f'missing quota marker {QUOTA_MARKER}'
    mstat = QUOTA_MARKER.lstat()
    assert mstat.st_uid == 0 and mstat.st_gid == 0 and stat.S_IMODE(mstat.st_mode) == 0o600
    fstype, mount_dev = find_mount_source(ROOT)
    assert fstype == 'ext4', f'unexpected fstype {fstype!r}'

    health = request('GET', '/healthz', token=None, expected=200)
    assert health.get('status') == 'ok', health

    plans_resp = request('GET', '/api/v1/plans')
    plans = {p['name']: p for p in plans_resp.get('data', [])}
    assert plans['basic']['disk_bytes'] == 128 * MIB and plans['basic']['inodes'] == 8192, plans['basic']
    assert plans['business']['disk_bytes'] == 512 * MIB and plans['business']['inodes'] == 32768, plans['business']

    suffix = secrets.token_hex(4)
    plan_small = f'qplan_{suffix}_small'
    plan_med = f'qplan_{suffix}_med'
    created_plans.extend([plan_small, plan_med])
    run_control_psql(
        f"INSERT INTO plans(name, cpu_percent, memory_bytes, tasks_max, disk_bytes, inodes) VALUES "
        f"('{plan_small}', 100, 268435456, 64, {8 * MIB}, 128), "
        f"('{plan_med}', 100, 268435456, 64, {32 * MIB}, 1024);"
    )
    plans_after = {p['name']: p for p in request('GET', '/api/v1/plans').get('data', [])}
    assert plans_after[plan_small]['disk_bytes'] == 8 * MIB and plans_after[plan_small]['inodes'] == 128
    assert plans_after[plan_med]['disk_bytes'] == 32 * MIB and plans_after[plan_med]['inodes'] == 1024
    check('quota volume marker, mountinfo ext4, default plans, and generated PostgreSQL fixture plans')

    # 2. Provision two generated test accounts A (32 MiB/1024) and B (8 MiB/128) + verify usage & scopes
    for label, plan_name in (('a', plan_med), ('b', plan_small)):
        username = 'qsmk' + suffix + label
        body = {
            'username': username,
            'email': 'quota-smoke@example.test',
            'hostname': f'{username}.example.test',
            'plan_name': plan_name,
        }
        res = mutate('/api/v1/hosting-accounts', body)
        created.append((res['account_id'], username, body['hostname']))
        file_write(res['account_id'], 'public_html', 'index.html', b'quota smoke static site', expected_sha256='', expected=200)

    aid_a, user_a, host_a = created[0]
    aid_b, user_b, host_b = created[1]
    linux_a = 'hp_' + user_a
    linux_b = 'hp_' + user_b
    pw_a = pwd.getpwnam(linux_a)
    pw_b = pwd.getpwnam(linux_b)

    request('GET', f'/api/v1/hosting-accounts/{aid_a}/usage', token=None, expected=401)
    usage_a0 = get_usage(aid_a)
    assert usage_a0['filesystem_quota'] is True
    assert usage_a0['db_accounting'] is False
    assert usage_a0['mail_accounting'] is False
    assert usage_a0['disk_limit_bytes'] == 32 * MIB
    assert usage_a0['plan_disk_limit_bytes'] == 32 * MIB
    assert usage_a0['inodes_limit'] == 1024
    assert usage_a0['plan_inodes_limit'] == 1024
    assert usage_a0['over_limit'] is False
    assert usage_a0['disk_used_bytes'] < usage_a0['disk_limit_bytes']
    assert usage_a0['inodes_used'] < usage_a0['inodes_limit']
    assert isinstance(usage_a0.get('sampled_at'), str) and usage_a0['sampled_at']

    # User portal usage read + cross-tenant 404 (status 201 + access_token)
    login_a = request('POST', f'/api/v1/hosting-accounts/{aid_a}/login-links', {}, expected=201)
    sess_a = request('POST', '/api/v1/sessions/exchange', {'token': login_a['login_token']}, token=None, port=2083, expected=201)
    user_tok_a = sess_a['access_token']
    u_usage_a = get_usage(aid_a, token=user_tok_a, port=2083, expected=200)
    assert u_usage_a['disk_limit_bytes'] == 32 * MIB
    get_usage(aid_b, token=user_tok_a, port=2083, expected=404)
    check('provisioned accounts, verified kernel usage API shape, and cross-tenant isolation')

    # 3. Native hp_<user_b> UID disk fill -> real kernel EDQUOT, per-UID isolation, API read/delete recovery
    fill_script = """
import errno, hashlib, os, pathlib, sys
target = pathlib.Path(sys.argv[1])
chunk = os.urandom(65536)
hasher = hashlib.sha256()
hit_edquot = False
written = 0
fd = os.open(target, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
try:
    for i in range(300):
        try:
            n = os.write(fd, chunk)
            if i % 4 == 0:
                os.fsync(fd)
            hasher.update(chunk[:n])
            written += n
        except OSError as err:
            if err.errno in (errno.EDQUOT, errno.ENOSPC):
                hit_edquot = True
                break
            raise
    if not hit_edquot:
        try:
            os.fsync(fd)
        except OSError as err:
            if err.errno in (errno.EDQUOT, errno.ENOSPC):
                hit_edquot = True
            else:
                raise
finally:
    os.close(fd)
assert hit_edquot, f'expected EDQUOT filling 8 MiB quota, wrote {written} bytes'
# Compute exact hash of on-disk content in case partial write occurred
disk_bytes = target.read_bytes()
print(len(disk_bytes), hashlib.sha256(disk_bytes).hexdigest())
"""
    fill_path_b = ROOT / user_b / 'private' / 'quota_fill.bin'
    fill_out = run_as_user(linux_b, fill_script, str(fill_path_b)).stdout.strip().split()
    fill_size, fill_sha = int(fill_out[0]), fill_out[1]
    assert 0 < fill_size <= 8 * MIB, fill_size

    # API write on B must reject due to EDQUOT (413), while A stays completely unaffected
    file_write(aid_b, 'public_html', 'over_quota.txt', b'x' * 131072, expected_sha256='', expected=413)
    file_write(aid_a, 'private', 'a_isolated.txt', b'tenant-a-ok', expected_sha256='', expected=200)
    wait_http(host_a, '/', 200)

    usage_b_full = get_usage(aid_b)
    assert usage_b_full['disk_used_bytes'] >= fill_size

    # File API list/read/delete still succeed on B and recover free blocks
    file_list(aid_b, 'private', '')
    file_read(aid_b, 'private', 'quota_fill.bin')
    file_delete(aid_b, 'private', 'quota_fill.bin', expected_sha256=fill_sha, expected=200)
    recovered_b = file_write(aid_b, 'public_html', 'after_disk_clear.txt', b'ok-again', expected_sha256='', expected=200)
    usage_b_after_del = get_usage(aid_b)
    assert usage_b_after_del['disk_used_bytes'] < 2 * MIB, usage_b_after_del
    file_delete(aid_b, 'public_html', 'after_disk_clear.txt', expected_sha256=recovered_b['sha256'], expected=200)
    check('native hp_UID disk fill hits kernel EDQUOT with per-UID isolation and File API recovery')

    # 4. Native hp_<user_b> inode fill -> real kernel EDQUOT on 128-inode limit & File API recovery
    inode_fill_script = """
import errno, os, pathlib, sys
d = pathlib.Path(sys.argv[1])
d.mkdir(mode=0o700, exist_ok=True)
created_names = []
hit_edquot = False
for i in range(256):
    p = d / f'ino_{i}'
    try:
        fd = os.open(p, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        os.close(fd)
        created_names.append(p.name)
    except OSError as err:
        if err.errno in (errno.EDQUOT, errno.ENOSPC):
            hit_edquot = True
            break
        raise
assert hit_edquot, f'expected EDQUOT at 128 inodes, created {len(created_names)}'
print(len(created_names), created_names[0], created_names[1])
"""
    inode_dir_b = ROOT / user_b / 'private' / 'inodes_dir'
    ino_out = run_as_user(linux_b, inode_fill_script, str(inode_dir_b)).stdout.strip().split()
    ino_count, first_ino, second_ino = int(ino_out[0]), ino_out[1], ino_out[2]
    assert 1 <= ino_count <= 128, ino_count

    usage_b_ino = get_usage(aid_b)
    assert usage_b_ino['inodes_used'] >= 120 and usage_b_ino['inodes_limit'] == 128, usage_b_ino
    assert usage_b_ino['over_limit'] is True, usage_b_ino

    # New file creation via API fails cleanly, while File API listing and deletions still succeed
    file_write(aid_b, 'public_html', 'no_inode.txt', b'blocked', expected_sha256='', expected=413)
    file_list(aid_b, 'private', 'inodes_dir', expected=200)
    empty_sha = hashlib.sha256(b'').hexdigest()
    file_delete(aid_b, 'private', f'inodes_dir/{first_ino}', expected_sha256=empty_sha, expected=200)
    file_delete(aid_b, 'private', f'inodes_dir/{second_ino}', expected_sha256=empty_sha, expected=200)
    run_as_user(
        linux_b,
        "import pathlib, shutil, sys; shutil.rmtree(pathlib.Path(sys.argv[1]))",
        str(inode_dir_b),
    )
    usage_b_ino_clear = get_usage(aid_b)
    assert usage_b_ino_clear['inodes_used'] < 32 and usage_b_ino_clear['over_limit'] is False, usage_b_ino_clear
    check('native hp_UID inode exhaustion hits kernel EDQUOT and recovers via deletion')

    # 5. Node /tmp & /var/tmp bind mounts count toward quota + fourth file area `tmp`
    runtimes = {r['id']: r for r in request('GET', '/api/v1/runtimes').get('data', [])}
    assert runtimes.get('node', {}).get('installed') is True, f'node runtime required: {runtimes}'

    acc_dir_a = ROOT / user_a
    acc_stat_a = acc_dir_a.lstat()
    assert acc_stat_a.st_uid == 0 and stat.S_IMODE(acc_stat_a.st_mode) == 0o751, oct(acc_stat_a.st_mode)
    tmp_dir_a = acc_dir_a / 'tmp'
    tmp_stat_a = tmp_dir_a.lstat()
    assert tmp_stat_a.st_uid == pw_a.pw_uid and stat.S_IMODE(tmp_stat_a.st_mode) == 0o700, oct(tmp_stat_a.st_mode)

    node_srv = (
        "const fs = require('node:fs');\n"
        "const http = require('node:http');\n"
        "const url = require('node:url');\n"
        "const port = Number(process.env.PORT || 3000);\n"
        "const host = process.env.HOST || '127.0.0.1';\n"
        "const server = http.createServer((req, res) => {\n"
        "  const u = url.parse(req.url, true);\n"
        "  if (u.pathname === '/write-tmp') {\n"
        "    const mb = Number(u.query.mb || 4);\n"
        "    const buf = Buffer.alloc(mb * 1024 * 1024, 0x41);\n"
        "    const p = '/tmp/node_quota_tmp.bin';\n"
        "    const fd = fs.openSync(p, 'w', 0o600);\n"
        "    fs.writeSync(fd, buf, 0, buf.length, 0);\n"
        "    fs.fsyncSync(fd);\n"
        "    fs.closeSync(fd);\n"
        "    const s1 = fs.statSync(p);\n"
        "    const s2 = fs.statSync('/var/tmp/node_quota_tmp.bin');\n"
        "    res.writeHead(200, {'Content-Type': 'application/json'});\n"
        "    res.end(JSON.stringify({uid: process.getuid(), size: s1.size, ino_match: s1.ino === s2.ino}));\n"
        "    return;\n"
        "  }\n"
        "  res.writeHead(200, {'Content-Type': 'text/plain'});\n"
        "  res.end('NODE_QUOTA_OK:' + process.getuid());\n"
        "});\n"
        "server.listen(port, host);\n"
    ).encode('utf-8')
    try:
        cur_srv = file_read(aid_a, 'app', 'server.js', expected=200)
        srv_sha = cur_srv['sha256']
    except AssertionError:
        srv_sha = ''
    file_write(aid_a, 'app', 'server.js', node_srv, expected_sha256=srv_sha, expected=200)
    mutate(f'/api/v1/hosting-accounts/{aid_a}/runtime', {'runtime': 'node'})
    wait_http(host_a, '/', 200, f'NODE_QUOTA_OK:{pw_a.pw_uid}')

    before_tmp_usage = get_usage(aid_a)['disk_used_bytes']
    st_tmp, body_tmp = wait_http(host_a, '/write-tmp?mb=4', 200)
    tmp_res = json.loads(body_tmp)
    assert tmp_res['uid'] == pw_a.pw_uid and tmp_res['ino_match'] is True and tmp_res['size'] == 4 * MIB, tmp_res

    host_tmp_file = tmp_dir_a / 'node_quota_tmp.bin'
    assert host_tmp_file.is_file() and host_tmp_file.stat().st_size == 4 * MIB
    assert host_tmp_file.stat().st_uid == pw_a.pw_uid
    tmp_listing = file_list(aid_a, 'tmp', '', expected=200)
    assert any(e['name'] == 'node_quota_tmp.bin' for e in tmp_listing.get('data', [])), tmp_listing

    after_tmp_usage = get_usage(aid_a)['disk_used_bytes']
    assert after_tmp_usage - before_tmp_usage >= 4 * MIB - 65536, (before_tmp_usage, after_tmp_usage)
    check('Node runtime /tmp and /var/tmp bind mounts to accountDir/tmp count toward kernel quota and tmp file area')

    # 6. Prepare DB on A (if engines installed), exceed 8 MiB with 6 MiB upload (total ~10 MiB), downgrade -> auto over_limit suspend
    engines = {e['id']: e['installed'] for e in request('GET', '/api/v1/database-engines').get('data', [])}
    db_pg = None
    db_mdb = None
    dbs_conn = request('GET', f'/api/v1/hosting-accounts/{aid_a}/databases')['connection']
    if engines.get('postgresql'):
        mutate(f'/api/v1/hosting-accounts/{aid_a}/databases', {'engine': 'postgresql', 'name': 'qdb_pg'})
    if engines.get('mariadb'):
        mutate(f'/api/v1/hosting-accounts/{aid_a}/databases', {'engine': 'mariadb', 'name': 'qdb_mdb'})
    dbs_a = {d['engine']: d for d in request('GET', f'/api/v1/hosting-accounts/{aid_a}/databases').get('data', [])}
    db_pg = dbs_a.get('postgresql')
    db_mdb = dbs_a.get('mariadb')
    if db_pg:
        assert run_tenant_psql(linux_a, dbs_conn['postgresql_socket'], dbs_conn['postgresql_port'], db_pg['database_name'], 'SELECT 1;').stdout.strip() == '1'
    if db_mdb:
        assert run_tenant_mariadb(linux_a, dbs_conn['mariadb_socket'], db_mdb['database_name'], 'SELECT 1;').stdout.strip() == '1'

    heavy_bytes = os.urandom(6 * MIB)
    heavy_sha = hashlib.sha256(heavy_bytes).hexdigest()
    file_write(aid_a, 'private', 'heavy_6m.bin', heavy_bytes, expected_sha256='', expected=200)
    usage_pre_down = get_usage(aid_a)
    assert usage_pre_down['disk_used_bytes'] >= 10 * MIB and usage_pre_down['over_limit'] is False, usage_pre_down

    mutate(f'/api/v1/hosting-accounts/{aid_a}/change-plan', {'plan_name': plan_small})
    acct_over = request('GET', f'/api/v1/hosting-accounts/{aid_a}')
    assert 'disk_over_limit' in acct_over.get('restrictions', []), acct_over

    usage_over = get_usage(aid_a)
    assert usage_over['disk_limit_bytes'] == 8 * MIB and usage_over['plan_disk_limit_bytes'] == 8 * MIB
    assert usage_over['disk_used_bytes'] >= 10 * MIB and usage_over['over_limit'] is True, usage_over

    # Websites 503, Node unit inactive, DB identities locked, file write blocked while read/delete work
    wait_http(host_a, '/', 503)
    node_state = subprocess.run(
        ['systemctl', 'is-active', f'hosting-native-node-{user_a}.service'],
        capture_output=True,
        text=True,
    ).stdout.strip()
    assert node_state != 'active', f'node service still {node_state!r} after over-limit downgrade'
    if db_pg:
        assert run_tenant_psql(linux_a, dbs_conn['postgresql_socket'], dbs_conn['postgresql_port'], db_pg['database_name'], 'SELECT 1;', check_ok=False).returncode != 0
    if db_mdb:
        assert run_tenant_mariadb(linux_a, dbs_conn['mariadb_socket'], db_mdb['database_name'], 'SELECT 1;', check_ok=False).returncode != 0

    file_write(aid_a, 'public_html', 'blocked_downgrade.txt', b'x' * 65536, expected_sha256='', expected=413)
    file_list(aid_a, 'private', '', expected=200)
    file_read(aid_a, 'private', 'a_isolated.txt', expected=200)
    check('downgrade with used > new limit enforces disk_over_limit: web 503, Node inactive, DB locked, files kept')

    # 7. Independent billing/admin locks, manual disk_over_limit unsuspend denied, API delete -> auto-resume
    mutate(f'/api/v1/hosting-accounts/{aid_a}/suspend', {'reason': 'billing_suspended'})
    mutate(f'/api/v1/hosting-accounts/{aid_a}/suspend', {'reason': 'admin_suspended'})
    acct_all_locks = request('GET', f'/api/v1/hosting-accounts/{aid_a}')
    assert set(acct_all_locks.get('restrictions', [])) == {'disk_over_limit', 'billing_suspended', 'admin_suspended'}, acct_all_locks

    request(
        'POST',
        f'/api/v1/hosting-accounts/{aid_a}/unsuspend',
        {'reason': 'disk_over_limit'},
        idem=secrets.token_hex(12),
        expected=400,
    )

    # Delete heavy_6m.bin and tmp binary via File Manager API (usage drops well below 8 MiB)
    tmp_sha = hashlib.sha256(b'\x41' * (4 * MIB)).hexdigest()
    file_delete(aid_a, 'private', 'heavy_6m.bin', expected_sha256=heavy_sha, expected=200)
    file_delete(aid_a, 'tmp', 'node_quota_tmp.bin', expected_sha256=tmp_sha, expected=200)

    # Wait for periodic quota monitor to clear disk_over_limit while preserving external locks
    deadline = time.monotonic() + 150
    while True:
        acct_mon = request('GET', f'/api/v1/hosting-accounts/{aid_a}')
        restr = acct_mon.get('restrictions', [])
        if 'disk_over_limit' not in restr and acct_mon.get('lifecycle') == 'ready':
            assert set(restr) == {'billing_suspended', 'admin_suspended'}, acct_mon
            break
        assert time.monotonic() < deadline, f'quota monitor did not clear disk_over_limit automatically: {acct_mon}'
        time.sleep(2.5)

    wait_http(host_a, '/', 503)
    if db_pg:
        assert run_tenant_psql(linux_a, dbs_conn['postgresql_socket'], dbs_conn['postgresql_port'], db_pg['database_name'], 'SELECT 1;', check_ok=False).returncode != 0
    if db_mdb:
        assert run_tenant_mariadb(linux_a, dbs_conn['mariadb_socket'], db_mdb['database_name'], 'SELECT 1;', check_ok=False).returncode != 0

    # Clear billing_suspended -> admin_suspended still keeps web 503
    mutate(f'/api/v1/hosting-accounts/{aid_a}/unsuspend', {'reason': 'billing_suspended'})
    acct_adm_only = request('GET', f'/api/v1/hosting-accounts/{aid_a}')
    assert acct_adm_only.get('restrictions') == ['admin_suspended'], acct_adm_only
    wait_http(host_a, '/', 503)

    # Clear admin_suspended -> web, Node service, and DB access restored cleanly
    mutate(f'/api/v1/hosting-accounts/{aid_a}/unsuspend', {'reason': 'admin_suspended'})
    acct_clean = request('GET', f'/api/v1/hosting-accounts/{aid_a}')
    assert acct_clean.get('restrictions') == [], acct_clean
    wait_http(host_a, '/', 200, f'NODE_QUOTA_OK:{pw_a.pw_uid}')
    if db_pg:
        assert run_tenant_psql(linux_a, dbs_conn['postgresql_socket'], dbs_conn['postgresql_port'], db_pg['database_name'], 'SELECT 1;').stdout.strip() == '1'
    if db_mdb:
        assert run_tenant_mariadb(linux_a, dbs_conn['mariadb_socket'], db_mdb['database_name'], 'SELECT 1;').stdout.strip() == '1'
    check('quota monitor auto-clears disk_over_limit independently of billing/admin locks and restores services')

    # 8. Account deletion zeroes kernel UID quota BEFORE Linux user removal (B and A) + clean plans
    uid_b = pw_b.pw_uid
    uid_a = pw_a.pw_uid
    mutate(f'/api/v1/hosting-accounts/{aid_b}/change-plan', {'plan_name': 'basic'})
    mutate(f'/api/v1/hosting-accounts/{aid_b}', method='DELETE')
    try:
        pwd.getpwnam(linux_b)
        raise AssertionError(f'Linux user {linux_b} still exists after deletion')
    except KeyError:
        pass
    assert not (ROOT / user_b).exists()
    q_b = get_kernel_uid_quota(mount_dev, uid_b)
    assert q_b['bhard'] == 0 and q_b['bsoft'] == 0 and q_b['ihard'] == 0 and q_b['isoft'] == 0, (uid_b, q_b)
    get_usage(aid_b, expected=404)

    mutate(f'/api/v1/hosting-accounts/{aid_a}/change-plan', {'plan_name': 'basic'})
    mutate(f'/api/v1/hosting-accounts/{aid_a}', method='DELETE')
    q_a = get_kernel_uid_quota(mount_dev, uid_a)
    assert q_a['bhard'] == 0 and q_a['bsoft'] == 0 and q_a['ihard'] == 0 and q_a['isoft'] == 0, (uid_a, q_a)
    check('account deletion clears kernel UID quota before Linux user removal')


def cleanup(raise_on_error=True):
    errors = []
    for kid in list(created_keys):
        try:
            revoke_key(kid)
        except Exception as err:
            errors.append(f'key:{kid}')
            print(f'WARN key cleanup failed for {kid}: {err}', file=sys.stderr)

    for aid, _user, _host in created:
        try:
            wait_account_idle(aid)
            state = request('GET', '/api/v1/hosting-accounts/' + aid, expected=(200, 404))
            if state and state.get('lifecycle') != 'deleted':
                # Switch away from generated fixture plans BEFORE account deletion because soft-deleted accounts retain plan_name FK.
                if state.get('plan_name') != 'basic':
                    mutate('/api/v1/hosting-accounts/' + aid + '/change-plan', {'plan_name': 'basic'})
                    wait_account_idle(aid)
                mutate('/api/v1/hosting-accounts/' + aid, method='DELETE')
        except Exception as err:
            errors.append(f'account:{aid}')
            print(f'WARN account cleanup failed for {aid}: {err}', file=sys.stderr)

    for pname in list(created_plans):
        try:
            run_control_psql(
                f"DELETE FROM plans WHERE name = '{pname}' "
                f"AND NOT EXISTS (SELECT 1 FROM accounts WHERE plan_name = '{pname}');"
            )
            remaining = run_control_psql(f"SELECT count(*) FROM plans WHERE name = '{pname}';")
            assert remaining == '0', f'fixture plan {pname} still present (FK refs remain)'
            created_plans.remove(pname)
        except Exception as err:
            errors.append(f'plan:{pname}')
            print(f'WARN plan cleanup failed for {pname}: {err}', file=sys.stderr)

    if raise_on_error and errors:
        raise AssertionError('test cleanup incomplete: ' + ', '.join(errors))


if __name__ == '__main__':
    test_err = None
    try:
        run_smoke()
    except Exception as err:
        test_err = err
        raise
    finally:
        cleanup(raise_on_error=(test_err is None))
    print(json.dumps({'status': 'passed', 'checks': checks, 'test_accounts_cleaned': len(created)}, indent=2))
