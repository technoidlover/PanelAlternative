#!/usr/bin/env python3
"""Live Linux end-to-end smoke test for the HostingPlatformNative File Manager."""
import base64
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
MAX_FILE_BYTES = 8 * 1024 * 1024
MAX_ACCOUNT_BYTES = 32 * 1024 * 1024
RATE_INTERVAL = 0.6

env = {}
for line in pathlib.Path('/etc/hosting-native/panel.env').read_text().splitlines():
    if '=' in line and not line.lstrip().startswith('#'):
        k, v = line.split('=', 1)
        env[k.strip()] = v.strip()

KEY = env['BOOTSTRAP_API_KEY']
TLS = ssl.create_default_context(cafile='/etc/hosting-native/tls/cert.pem')

created = []
created_keys = []
checks = []
last_request_at = 0.0


def _pace():
    global last_request_at
    now = time.monotonic()
    wait = RATE_INTERVAL - (now - last_request_at)
    if wait > 0:
        time.sleep(wait)
    last_request_at = time.monotonic()


def _http_call(
    method,
    path,
    port=2087,
    body=None,
    token=KEY,
    idem=None,
    expected=200,
    headers=None,
    host_header=None,
):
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
    if host_header:
        hdrs['Host'] = host_header
    if headers:
        hdrs.update(headers)

    conn = http.client.HTTPSConnection('127.0.0.1', port, timeout=40, context=TLS)
    try:
        conn.putrequest(method, path, skip_host=bool(host_header))
        for hk, hv in hdrs.items():
            conn.putheader(hk, hv)
        if raw_body is not None:
            conn.putheader('Content-Length', str(len(raw_body)))
        conn.endheaders()
        if raw_body is not None:
            conn.send(raw_body)
        resp = conn.getresponse()
        raw = resp.read().decode('utf-8', 'replace')
        status = resp.status
        resp_headers = resp.headers
    finally:
        conn.close()

    allowed = expected if isinstance(expected, tuple) else (expected,)
    assert status in allowed, (
        f'{method} :{port}{path} -> {status} (expected {allowed})'
    )
    payload = json.loads(raw) if raw.strip() else {}
    return status, payload, resp_headers


def request(method, path, body=None, token=KEY, port=2087, idem=None, expected=200):
    _status, payload, _hdrs = _http_call(
        method,
        path,
        port=port,
        body=body,
        token=token,
        idem=idem,
        expected=expected,
    )
    return payload


def request_status(method, path, body=None, token=KEY, port=2087, idem=None, expected=200):
    status, payload, _hdrs = _http_call(
        method,
        path,
        port=port,
        body=body,
        token=token,
        idem=idem,
        expected=expected,
    )
    return status, payload


def browser_call(
    method,
    path,
    origin,
    port=2087,
    cookie_pair=None,
    csrf=None,
    body=None,
    idem=None,
    expected=200,
    omit_csrf=False,
    host_header=None,
):
    parsed = urllib.parse.urlparse(origin) if origin else None
    host_hdr = host_header or (parsed.netloc if parsed and parsed.netloc else f'127.0.0.1:{port}')
    hdrs = {}
    if origin is not None:
        hdrs['Origin'] = origin
    if cookie_pair is not None:
        hdrs['Cookie'] = f'{cookie_pair[0]}={cookie_pair[1]}'
    if csrf is not None and not omit_csrf:
        hdrs['X-CSRF-Token'] = csrf
    return _http_call(
        method,
        path,
        port=port,
        body=body,
        token=None,
        idem=idem,
        expected=expected,
        headers=hdrs,
        host_header=host_hdr,
    )


def parse_set_cookie(resp_headers, expected_name):
    cookies = resp_headers.get_all('Set-Cookie') or []
    assert len(cookies) == 1, f'expected 1 Set-Cookie, got {len(cookies)}'
    parts = [p.strip() for p in cookies[0].split(';')]
    name, value = parts[0].split('=', 1)
    assert name == expected_name, f'unexpected cookie name {name!r}'
    attrs = {p.lower().split('=', 1)[0]: p for p in parts[1:]}
    assert 'httponly' in attrs and 'secure' in attrs, 'cookie missing HttpOnly/Secure'
    assert attrs.get('samesite', '').lower() == 'samesite=strict', 'cookie missing SameSite=Strict'
    return name, value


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
        return resp.status, body, dict(resp.getheaders())
    finally:
        conn.close()


def wait_http(hostname, path, expected_status, needle=None, timeout=15):
    deadline = time.monotonic() + timeout
    last = None
    while time.monotonic() < deadline:
        try:
            st, body, hdrs = website(hostname, path)
            last = (st, body[:200], hdrs)
            if st == expected_status and (needle is None or needle in body):
                return st, body, hdrs
        except Exception as err:
            last = str(err)
        time.sleep(0.25)
    raise AssertionError(f'website {hostname}{path} failed: {last}')


def create_key(name, scopes, account_id=''):
    body = {
        'name': name,
        'scopes': scopes,
        'cidrs': ['127.0.0.1/32'],
    }
    if account_id:
        body['account_id'] = account_id
    res = request('POST', '/api/v1/api-keys', body, expected=201)
    created_keys.append(res['id'])
    return res


def revoke_key(key_id):
    request('DELETE', '/api/v1/api-keys/' + key_id, expected=(204, 404))
    if key_id in created_keys:
        created_keys.remove(key_id)


def file_list(aid, area='public_html', path='', token=KEY, port=2087, expected=200):
    q = urllib.parse.urlencode({'area': area, 'path': path})
    return request_status('GET', f'/api/v1/hosting-accounts/{aid}/files?{q}', token=token, port=port, expected=expected)


def file_read(aid, area, path, token=KEY, port=2087, expected=200):
    q = urllib.parse.urlencode({'area': area, 'path': path})
    return request_status('GET', f'/api/v1/hosting-accounts/{aid}/files/content?{q}', token=token, port=port, expected=expected)


def file_write(aid, area, path, raw_bytes, expected_sha256='', token=KEY, port=2087, expected=200):
    body = {
        'area': area,
        'path': path,
        'content_base64': base64.b64encode(raw_bytes).decode('ascii'),
        'expected_sha256': expected_sha256,
    }
    return request_status('PUT', f'/api/v1/hosting-accounts/{aid}/files/content', body=body, token=token, port=port, expected=expected)


def file_mkdir(aid, area, path, token=KEY, port=2087, expected=200):
    body = {'area': area, 'path': path}
    return request_status('POST', f'/api/v1/hosting-accounts/{aid}/files/directories', body=body, token=token, port=port, expected=expected)


def file_delete(aid, area, path, expected_sha256='', token=KEY, port=2087, expected=200):
    params = {'area': area, 'path': path}
    if expected_sha256:
        params['expected_sha256'] = expected_sha256
    q = urllib.parse.urlencode(params)
    return request_status('DELETE', f'/api/v1/hosting-accounts/{aid}/files?{q}', token=token, port=port, expected=expected)


def run_as_user(linux_user, script, *args):
    res = subprocess.run(
        ['/usr/sbin/runuser', '-u', linux_user, '--', sys.executable, '-c', script, *args],
        capture_output=True,
        text=True,
    )
    assert res.returncode == 0, f'runuser failed for {linux_user}: {res.stderr.strip()}'
    return res


def check(name):
    checks.append(name)
    print('PASS ' + name, flush=True)


def run_smoke():
    # 1. Health, runtimes catalog, and auth baseline
    request('GET', '/healthz', token=None, expected=200)
    runtimes = {r['id']: r for r in request('GET', '/api/v1/runtimes').get('data', [])}
    plans = [p['name'] for p in request('GET', '/api/v1/plans').get('data', [])]
    assert plans, 'no hosting plans returned'
    default_plan = 'basic' if 'basic' in plans else plans[0]
    other_plan = next((p for p in plans if p != default_plan), default_plan)

    admin_link = request('POST', '/api/v1/admin/login-links', expected=201)
    admin_url_parts = urllib.parse.urlparse(admin_link['login_url'])
    admin_origin = f'{admin_url_parts.scheme}://{admin_url_parts.netloc}'

    shared_email = 'files-smoke@example.test'
    for suffix in ('a', 'b'):
        username = 'fsmk' + secrets.token_hex(4) + suffix
        body = {
            'username': username,
            'email': shared_email,
            'hostname': username + '.example.test',
            'plan_name': default_plan,
        }
        res = mutate('/api/v1/hosting-accounts', body)
        created.append((res['account_id'], username, body['hostname']))

    aid_a, user_a, host_a = created[0]
    aid_b, user_b, _host_b = created[1]
    linux_a = 'hp_' + user_a
    pw_a = pwd.getpwnam(linux_a)

    user_link_parts = urllib.parse.urlparse(
        request('POST', f'/api/v1/hosting-accounts/{aid_a}/login-links', {}, expected=201)['login_url']
    )
    user_origin = f'{user_link_parts.scheme}://{user_link_parts.netloc}'

    request('GET', f'/api/v1/hosting-accounts/{aid_a}/files?area=public_html', token=None, expected=401)
    marker_stat = os.lstat(ROOT / user_a / '.hosting-native-owner')
    assert marker_stat.st_uid == 0, f'ownership marker uid={marker_stat.st_uid} expected 0'
    check('health, provisioning, ownership marker root uid, and unauthenticated denial')

    # 2. Area listing, limits, ownership/mode verification, and static HTTP serving
    _st, listing = file_list(aid_a, 'public_html', '')
    assert listing['area'] == 'public_html' and listing['path'] == ''
    limits = listing['limits']
    assert limits['max_file_bytes'] == MAX_FILE_BYTES, limits
    assert limits['max_edit_bytes'] == 262144, limits
    assert limits['max_account_bytes'] == MAX_ACCOUNT_BYTES, limits
    assert limits['max_entries'] == 4000, limits
    for area in ('public_html', 'app', 'private'):
        _s, area_list = file_list(aid_a, area, '')
        names = {e['name'] for e in area_list.get('data', [])}
        assert '.hosting-native-owner' not in names, f'marker exposed in {area}'
    file_list(aid_a, 'etc', '', expected=(400, 422))

    file_mkdir(aid_a, 'public_html', 'assets', expected=200)
    assets_stat = os.lstat(ROOT / user_a / 'public_html' / 'assets')
    assert assets_stat.st_uid == pw_a.pw_uid and assets_stat.st_gid == pw_a.pw_gid
    assert stat.S_IMODE(assets_stat.st_mode) == 0o755, oct(assets_stat.st_mode)

    file_mkdir(aid_a, 'private', 'vault', expected=200)
    vault_stat = os.lstat(ROOT / user_a / 'private' / 'vault')
    assert vault_stat.st_uid == pw_a.pw_uid and vault_stat.st_gid == pw_a.pw_gid
    assert stat.S_IMODE(vault_stat.st_mode) == 0o700, oct(vault_stat.st_mode)

    file_write(aid_a, 'private', 'secret.txt', b'private-secret', expected_sha256='', expected=200)
    priv_file_stat = os.lstat(ROOT / user_a / 'private' / 'secret.txt')
    assert priv_file_stat.st_uid == pw_a.pw_uid and priv_file_stat.st_gid == pw_a.pw_gid
    assert stat.S_IMODE(priv_file_stat.st_mode) == 0o600, oct(priv_file_stat.st_mode)

    hello_html = b'<!doctype html><html><body>HELLO_ASSET_OK</body></html>'
    file_write(aid_a, 'public_html', 'assets/hello.html', hello_html, expected_sha256='', expected=200)
    pub_file_stat = os.lstat(ROOT / user_a / 'public_html' / 'assets' / 'hello.html')
    assert pub_file_stat.st_uid == pw_a.pw_uid and pub_file_stat.st_gid == pw_a.pw_gid
    assert stat.S_IMODE(pub_file_stat.st_mode) == 0o644, oct(pub_file_stat.st_mode)

    idx_st, idx_cur = file_read(aid_a, 'public_html', 'index.html', expected=(200, 404))
    idx_sha = idx_cur['sha256'] if idx_st == 200 else ''
    static_marker = f'STATIC_FILES_OK_{user_a}'
    file_write(aid_a, 'public_html', 'index.html', static_marker.encode('utf-8'), expected_sha256=idx_sha, expected=200)
    wait_http(host_a, '/', 200, static_marker)
    wait_http(host_a, '/assets/hello.html', 200, 'HELLO_ASSET_OK')
    check('file areas, disk UID/GID/mode enforcement, and static HTTP serving')

    # 3. Binary round-trip, optimistic sha256 conflicts, exclusive create, delete rules
    bin_payload = bytes(range(256)) + secrets.token_bytes(64)
    bin_sha = hashlib.sha256(bin_payload).hexdigest()
    _st, wr = file_write(aid_a, 'public_html', 'assets/bin.dat', bin_payload, expected_sha256='', expected=200)
    assert wr['sha256'] == bin_sha and wr['size'] == len(bin_payload), wr

    _st, rd = file_read(aid_a, 'public_html', 'assets/bin.dat', expected=200)
    assert rd['sha256'] == bin_sha and base64.b64decode(rd['content_base64']) == bin_payload

    # Exclusive no-overwrite & stale expected_sha256 conflicts
    file_write(aid_a, 'public_html', 'assets/bin.dat', b'clobber', expected_sha256='', expected=409)
    file_write(aid_a, 'public_html', 'assets/bin.dat', b'clobber', expected_sha256='0' * 64, expected=409)
    file_write(aid_a, 'public_html', 'assets/missing_new.dat', b'new', expected_sha256='1' * 64, expected=(404, 409))

    bin_v2 = b'\x00\xffupdated-binary\x7f'
    _st, wr2 = file_write(aid_a, 'public_html', 'assets/bin.dat', bin_v2, expected_sha256=bin_sha, expected=200)
    bin_v2_sha = hashlib.sha256(bin_v2).hexdigest()
    assert wr2['sha256'] == bin_v2_sha

    # Delete guards: wrong hash, non-empty folder, area root
    file_delete(aid_a, 'public_html', 'assets/bin.dat', expected_sha256='0' * 64, expected=409)
    file_delete(aid_a, 'public_html', 'assets', expected=(400, 409))
    file_delete(aid_a, 'public_html', '', expected=(400, 409, 422))

    # Delete files then empty folder
    _st, hello_cur = file_read(aid_a, 'public_html', 'assets/hello.html', expected=200)
    file_delete(aid_a, 'public_html', 'assets/bin.dat', expected_sha256=bin_v2_sha, expected=200)
    file_delete(aid_a, 'public_html', 'assets/hello.html', expected_sha256=hello_cur['sha256'], expected=200)
    file_delete(aid_a, 'public_html', 'assets', expected=200)
    check('binary round-trip, optimistic sha256 conflicts, no-overwrite, and delete guards')

    # 4. Path validation, symlinks, hardlinks, FIFOs, and marker protection
    bad_paths = [
        '../etc/passwd',
        './index.html',
        '/etc/passwd',
        'a\\b',
        'a//b',
        'a/',
        '.',
        '..',
        '../.hosting-native-owner',
        'a' * 256,
        '/'.join(['d'] * 34),
        '/'.join(['p'] * 40) + '/' + 'x' * 950,
    ]
    for bp in bad_paths:
        file_list(aid_a, 'public_html', bp, expected=(400, 403, 404, 422))
        file_read(aid_a, 'public_html', bp, expected=(400, 403, 404, 422))
        file_write(aid_a, 'public_html', bp, b'bad', expected_sha256='', expected=(400, 403, 404, 422))
        file_mkdir(aid_a, 'public_html', bp, expected=(400, 403, 404, 422))
        file_delete(aid_a, 'public_html', bp, expected=(400, 403, 404, 422))
    # Explicit NUL byte in JSON path
    file_write(aid_a, 'public_html', 'nul\x00file.txt', b'bad', expected_sha256='', expected=(400, 422))

    pub_a = str(ROOT / user_a / 'public_html')
    pub_b_idx = str(ROOT / user_b / 'public_html' / 'index.html')
    priv_a = str(ROOT / user_a / 'private')
    plant_script = """
import os, pathlib, sys
pub_a, pub_b_idx, priv_a = sys.argv[1:4]
p = pathlib.Path(pub_a)
os.symlink('/etc/passwd', p / 'sym_passwd')
os.symlink(pub_b_idx, p / 'sym_other')
os.symlink(priv_a, p / 'sym_private')
os.symlink('/etc', p / 'sym_dir')
os.symlink('/nonexistent_target_smoke', p / 'sym_dangling')
os.mkfifo(p / 'pipe_fifo', 0o600)
hl = p / 'hl_one'
hl.write_bytes(b'hardlink-payload')
os.link(hl, p / 'hl_two')
"""
    cleanup_hostile_script = """
import pathlib, sys
p = pathlib.Path(sys.argv[1])
for name in ('sym_passwd', 'sym_other', 'sym_private', 'sym_dir', 'sym_dangling', 'pipe_fifo', 'hl_one', 'hl_two'):
    t = p / name
    if t.is_symlink() or t.exists():
        t.unlink()
"""
    run_as_user(linux_a, plant_script, pub_a, pub_b_idx, priv_a)
    try:
        _st, hostile_listing = file_list(aid_a, 'public_html', '', expected=200)
        by_name = {e['name']: e for e in hostile_listing.get('data', [])}
        for hname in ('sym_passwd', 'sym_other', 'sym_private', 'sym_dir', 'sym_dangling', 'pipe_fifo', 'hl_one', 'hl_two'):
            assert hname in by_name, f'missing entry {hname}'
            assert by_name[hname]['type'] == 'blocked', f'{hname} not marked blocked: {by_name[hname]}'

        hl_sha = hashlib.sha256(b'hardlink-payload').hexdigest()
        for target in ('sym_passwd', 'sym_other', 'sym_dangling', 'sym_private/secret.txt', 'sym_dir/passwd', 'pipe_fifo', 'hl_one'):
            file_read(aid_a, 'public_html', target, expected=(400, 403, 404, 409))
            file_write(aid_a, 'public_html', target, b'hacked', expected_sha256='', expected=(400, 403, 404, 409))
            if '/' not in target:
                file_delete(aid_a, 'public_html', target, expected_sha256=hl_sha, expected=(400, 403, 404, 409))
                file_mkdir(aid_a, 'public_html', target, expected=(400, 403, 404, 409))
            else:
                file_mkdir(aid_a, 'public_html', target + '_dir', expected=(400, 403, 404, 409))

        assert pathlib.Path('/etc/passwd').exists()
        assert pathlib.Path(ROOT / user_a / 'private' / 'secret.txt').read_bytes() == b'private-secret'
    finally:
        run_as_user(linux_a, cleanup_hostile_script, pub_a)
    check('unsafe path, symlink, hardlink, FIFO, and ownership marker protections')

    # 5. API key scopes, cross-tenant denial, user session snapshot, live revocation
    k_no_files = create_key('fsmoke-nofiles-' + secrets.token_hex(3), ['hosting.read'])
    file_list(aid_a, 'public_html', '', token=k_no_files['secret'], expected=403)
    file_write(aid_a, 'public_html', 'denied.txt', b'no', token=k_no_files['secret'], expected=403)
    revoke_key(k_no_files['id'])

    k_ro = create_key('fsmoke-ro-' + secrets.token_hex(3), ['hosting.read', 'hosting.files.read'])
    file_list(aid_a, 'public_html', '', token=k_ro['secret'], expected=200)
    file_read(aid_a, 'public_html', 'index.html', token=k_ro['secret'], expected=200)
    file_write(aid_a, 'public_html', 'denied.txt', b'no', token=k_ro['secret'], expected=403)
    file_mkdir(aid_a, 'public_html', 'denied_dir', token=k_ro['secret'], expected=403)
    file_delete(aid_a, 'public_html', 'index.html', token=k_ro['secret'], expected=403)
    revoke_key(k_ro['id'])

    k_bound_b = create_key(
        'fsmoke-boundb-' + secrets.token_hex(3),
        ['hosting.read', 'hosting.files.read', 'hosting.files.write'],
        account_id=aid_b,
    )
    file_list(aid_b, 'public_html', '', token=k_bound_b['secret'], expected=200)
    file_write(aid_b, 'private', 'b_only.txt', b'ok-b', expected_sha256='', token=k_bound_b['secret'], expected=200)
    file_list(aid_a, 'public_html', '', token=k_bound_b['secret'], expected=404)
    file_read(aid_a, 'public_html', 'index.html', token=k_bound_b['secret'], expected=404)
    file_write(aid_a, 'public_html', 'cross.txt', b'x', expected_sha256='', token=k_bound_b['secret'], expected=404)
    file_mkdir(aid_a, 'public_html', 'cross_dir', token=k_bound_b['secret'], expected=404)
    file_delete(aid_a, 'public_html', 'index.html', token=k_bound_b['secret'], expected=404)
    revoke_key(k_bound_b['id'])

    # User login-link scope snapshot & revocation
    k_auto_none = create_key('fsmoke-autonone-' + secrets.token_hex(3), ['hosting.read', 'hosting.autologin'])
    link_none = request('POST', f'/api/v1/hosting-accounts/{aid_a}/login-links', {}, token=k_auto_none['secret'], expected=201)
    # Requesting extra scopes beyond issuer capability must fail or remain stripped
    st_escalate, maybe_escalate = request_status(
        'POST',
        f'/api/v1/hosting-accounts/{aid_a}/login-links',
        {'scopes': ['hosting.read', 'hosting.files.write']},
        token=k_auto_none['secret'],
        expected=(201, 403, 400),
    )
    sess_none = request('POST', '/api/v1/sessions/exchange', {'token': link_none['login_token']}, token=None, port=2083, expected=201)
    assert 'hosting.files.read' not in sess_none.get('scopes', [])
    assert 'hosting.files.write' not in sess_none.get('scopes', [])
    file_list(aid_a, 'public_html', '', token=sess_none['access_token'], port=2083, expected=403)
    file_write(aid_a, 'public_html', 'u_denied.txt', b'x', token=sess_none['access_token'], port=2083, expected=403)
    if st_escalate == 201:
        sess_esc = request('POST', '/api/v1/sessions/exchange', {'token': maybe_escalate['login_token']}, token=None, port=2083, expected=201)
        assert 'hosting.files.write' not in sess_esc.get('scopes', [])
        file_write(aid_a, 'public_html', 'u_denied2.txt', b'x', token=sess_esc['access_token'], port=2083, expected=403)
    revoke_key(k_auto_none['id'])

    k_auto_rw = create_key(
        'fsmoke-autorw-' + secrets.token_hex(3),
        ['hosting.read', 'hosting.autologin', 'hosting.files.read', 'hosting.files.write'],
    )
    link_rw = request(
        'POST',
        f'/api/v1/hosting-accounts/{aid_a}/login-links',
        {'scopes': ['hosting.read', 'hosting.files.read', 'hosting.files.write']},
        token=k_auto_rw['secret'],
        expected=201,
    )
    sess_rw = request('POST', '/api/v1/sessions/exchange', {'token': link_rw['login_token']}, token=None, port=2083, expected=201)
    user_tok = sess_rw['access_token']
    file_list(aid_a, 'public_html', '', token=user_tok, port=2083, expected=200)
    file_list(aid_b, 'public_html', '', token=user_tok, port=2083, expected=404)
    _st, uwr = file_write(aid_a, 'private', 'user_ok.txt', b'user-rw', expected_sha256='', token=user_tok, port=2083, expected=200)
    file_delete(aid_a, 'private', 'user_ok.txt', expected_sha256=uwr['sha256'], token=user_tok, port=2083, expected=200)

    # Live revocation of issuer key must immediately strip user session access
    revoke_key(k_auto_rw['id'])
    file_list(aid_a, 'public_html', '', token=user_tok, port=2083, expected=(401, 403))
    file_write(aid_a, 'private', 'user_after_revoke.txt', b'nope', expected_sha256='', token=user_tok, port=2083, expected=(401, 403))
    check('scope enforcement, tenant isolation, user scope snapshot, and live issuer revocation')

    # 6. Browser Cookie + Origin + CSRF protection (:2087 admin and :2083 user)
    _st, adm_login_json, adm_hdrs = browser_call(
        'POST',
        '/api/v1/browser/login',
        origin=admin_origin,
        port=2087,
        body={'api_key': KEY},
        expected=200,
    )
    adm_cookie = parse_set_cookie(adm_hdrs, '__Host-hn_admin')
    adm_csrf = adm_login_json['csrf_token']
    assert len(adm_csrf) == 64 and KEY not in json.dumps(adm_login_json) and adm_cookie[1] not in json.dumps(adm_login_json)

    csrf_payload = {
        'area': 'private',
        'path': 'csrf_test.txt',
        'content_base64': base64.b64encode(b'csrf-ok').decode('ascii'),
        'expected_sha256': '',
    }
    browser_call(
        'PUT',
        f'/api/v1/hosting-accounts/{aid_a}/files/content',
        origin=admin_origin,
        port=2087,
        cookie_pair=adm_cookie,
        csrf=None,
        body=csrf_payload,
        expected=403,
    )
    browser_call(
        'PUT',
        f'/api/v1/hosting-accounts/{aid_a}/files/content',
        origin='https://evil.example',
        port=2087,
        cookie_pair=adm_cookie,
        csrf=adm_csrf,
        body=csrf_payload,
        expected=403,
        host_header=admin_url_parts.netloc,
    )
    _st, adm_wr, _ = browser_call(
        'PUT',
        f'/api/v1/hosting-accounts/{aid_a}/files/content',
        origin=admin_origin,
        port=2087,
        cookie_pair=adm_cookie,
        csrf=adm_csrf,
        body=csrf_payload,
        expected=200,
    )
    browser_call(
        'DELETE',
        '/api/v1/session',
        origin=admin_origin,
        port=2087,
        cookie_pair=adm_cookie,
        csrf=adm_csrf,
        expected=204,
    )
    browser_call(
        'GET',
        f'/api/v1/hosting-accounts/{aid_a}/files?area=private',
        origin=admin_origin,
        port=2087,
        cookie_pair=adm_cookie,
        expected=401,
    )
    file_delete(aid_a, 'private', 'csrf_test.txt', expected_sha256=adm_wr['sha256'], expected=200)

    # User browser cookie exchange + CSRF
    k_browser_rw = create_key(
        'fsmoke-brw-' + secrets.token_hex(3),
        ['hosting.read', 'hosting.autologin', 'hosting.files.read', 'hosting.files.write'],
    )
    blink_rw = request(
        'POST',
        f'/api/v1/hosting-accounts/{aid_a}/login-links',
        {'scopes': ['hosting.read', 'hosting.files.read', 'hosting.files.write']},
        token=k_browser_rw['secret'],
        expected=201,
    )
    _st, usr_ex_json, usr_hdrs = browser_call(
        'POST',
        '/api/v1/browser/exchange',
        origin=user_origin,
        port=2083,
        body={'token': blink_rw['login_token']},
        expected=200,
    )
    usr_cookie = parse_set_cookie(usr_hdrs, '__Host-hn_user')
    usr_csrf = usr_ex_json['csrf_token']
    browser_call(
        'PUT',
        f'/api/v1/hosting-accounts/{aid_a}/files/content',
        origin=user_origin,
        port=2083,
        cookie_pair=usr_cookie,
        csrf=None,
        body=csrf_payload,
        expected=403,
    )
    _st, usr_wr, _ = browser_call(
        'PUT',
        f'/api/v1/hosting-accounts/{aid_a}/files/content',
        origin=user_origin,
        port=2083,
        cookie_pair=usr_cookie,
        csrf=usr_csrf,
        body=csrf_payload,
        expected=200,
    )
    browser_call(
        'DELETE',
        '/api/v1/session',
        origin=user_origin,
        port=2083,
        cookie_pair=usr_cookie,
        csrf=usr_csrf,
        expected=204,
    )
    revoke_key(k_browser_rw['id'])
    file_delete(aid_a, 'private', 'csrf_test.txt', expected_sha256=usr_wr['sha256'], expected=200)
    check('browser cookie, Origin, and X-CSRF-Token enforcement on admin and user panels')

    # 7. Upload cap (8 MiB + 1) and account total budget (32 MiB)
    file_write(aid_a, 'private', 'too_big.bin', b'a' * (MAX_FILE_BYTES + 1), expected_sha256='', expected=(400, 413))

    # Create 4 x 8 MiB sparse regular files as hp_<user_a> in private/ totaling 32 MiB
    sparse_script = """
import os, pathlib, sys
priv = pathlib.Path(sys.argv[1])
size = int(sys.argv[2])
for i in range(4):
    p = priv / f'budget_{i}.bin'
    fd = os.open(p, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    try:
        os.ftruncate(fd, size)
    finally:
        os.close(fd)
"""
    run_as_user(linux_a, sparse_script, priv_a, str(MAX_FILE_BYTES))
    zero_8m_sha = hashlib.sha256(b'\x00' * MAX_FILE_BYTES).hexdigest()
    # Over budget blocks writes while reads and deletes still work
    file_write(aid_a, 'public_html', 'over_budget.txt', b'over-budget', expected_sha256='', expected=(409, 413))
    file_list(aid_a, 'private', '', expected=200)
    file_read(aid_a, 'private', 'secret.txt', expected=200)
    for i in range(4):
        file_delete(aid_a, 'private', f'budget_{i}.bin', expected_sha256=zero_8m_sha, expected=200)
    _st, rec_wr = file_write(aid_a, 'public_html', 'recovered.txt', b'budget-recovered', expected_sha256='', expected=200)
    file_delete(aid_a, 'public_html', 'recovered.txt', expected_sha256=rec_wr['sha256'], expected=200)
    check('per-file 8 MiB cap and 32 MiB account write budget recovery')

    # 8. PHP & Node runtime uploads + live HTTP execution + apply jobs
    if runtimes.get('php', {}).get('installed'):
        php_src = (
            '<?php\n'
            '$uid = function_exists("posix_geteuid") ? posix_geteuid() : getmyuid();\n'
            'echo "PHP_FILES_OK:" . $uid;\n'
        ).encode('utf-8')
        file_write(aid_a, 'public_html', 'probe.php', php_src, expected_sha256='', expected=200)
        mutate(f'/api/v1/hosting-accounts/{aid_a}/runtime', {'runtime': 'php'})
        _st, body, _hdrs = wait_http(host_a, '/probe.php', 200, f'PHP_FILES_OK:{pw_a.pw_uid}')
        assert '<?php' not in body
        check('PHP upload executed by per-user PHP-FPM over HTTP')

    if runtimes.get('node', {}).get('installed'):
        node_v1 = (
            "const http = require('node:http');\n"
            "const port = Number(process.env.PORT || 3000);\n"
            "const host = process.env.HOST || '127.0.0.1';\n"
            "const server = http.createServer((req, res) => {\n"
            "  res.writeHead(200, {'Content-Type': 'text/plain'});\n"
            "  res.end('NODE_FILES_V1:' + process.getuid());\n"
            "});\n"
            "server.listen(port, host);\n"
        ).encode('utf-8')
        srv_st, srv_cur = file_read(aid_a, 'app', 'server.js', expected=(200, 404))
        srv_sha = srv_cur['sha256'] if srv_st == 200 else ''
        _st, node_wr = file_write(aid_a, 'app', 'server.js', node_v1, expected_sha256=srv_sha, expected=200)
        mutate(f'/api/v1/hosting-accounts/{aid_a}/runtime', {'runtime': 'node'})
        _st, _body, nhdrs = wait_http(host_a, '/', 200, f'NODE_FILES_V1:{pw_a.pw_uid}')
        assert nhdrs.get('X-Hosting-Native-Runtime') == 'node', nhdrs

        node_v2 = node_v1.replace(b'NODE_FILES_V1:', b'NODE_FILES_V2:')
        file_write(aid_a, 'app', 'server.js', node_v2, expected_sha256=node_wr['sha256'], expected=200)
        mutate(f'/api/v1/hosting-accounts/{aid_a}/reconcile')
        wait_http(host_a, '/', 200, f'NODE_FILES_V2:{pw_a.pw_uid}')
        check('Node upload updated and served via Nginx proxy and reconcile')
    else:
        mutate(f'/api/v1/hosting-accounts/{aid_a}/reconcile')
        check('reconcile apply job succeeded alongside file operations')

    if other_plan != default_plan:
        mutate(f'/api/v1/hosting-accounts/{aid_a}/change-plan', {'plan_name': other_plan})
        mutate(f'/api/v1/hosting-accounts/{aid_a}/change-plan', {'plan_name': default_plan})
        check('change-plan apply jobs continue to succeed')

    # 9. Suspended account file editing allowed while website returns 503
    mutate(f'/api/v1/hosting-accounts/{aid_a}/suspend', {'reason': 'billing_suspended'})
    wait_http(host_a, '/', 503)
    file_list(aid_a, 'private', '', expected=200)
    _st, sus_wr = file_write(aid_a, 'private', 'while_suspended.txt', b'suspended-edit-ok', expected_sha256='', expected=200)
    _st, sus_rd = file_read(aid_a, 'private', 'while_suspended.txt', expected=200)
    assert base64.b64decode(sus_rd['content_base64']) == b'suspended-edit-ok'
    file_delete(aid_a, 'private', 'while_suspended.txt', expected_sha256=sus_wr['sha256'], expected=200)
    file_write(aid_a, 'private', 'keep_suspended.txt', b'persist-after-unsuspend', expected_sha256='', expected=200)
    mutate(f'/api/v1/hosting-accounts/{aid_a}/unsuspend', {'reason': 'billing_suspended'})
    wait_http(host_a, '/', 200)
    _st, keep_rd = file_read(aid_a, 'private', 'keep_suspended.txt', expected=200)
    assert base64.b64decode(keep_rd['content_base64']) == b'persist-after-unsuspend'
    check('suspended account allows file operations while website stays 503 until unsuspend')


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
            deadline = time.monotonic() + 180
            while True:
                jobs = request('GET', '/api/v1/jobs?account_id=' + aid, expected=(200, 404))
                if not any(j['status'] in ('queued', 'running') for j in jobs.get('data', [])):
                    break
                assert time.monotonic() < deadline, 'active job did not finish before cleanup'
                time.sleep(1.5)
            state = request('GET', '/api/v1/hosting-accounts/' + aid, expected=(200, 404))
            if state and state.get('lifecycle') != 'deleted':
                mutate('/api/v1/hosting-accounts/' + aid, method='DELETE')
        except Exception as err:
            errors.append(aid)
            print(f'WARN account cleanup failed for {aid}: {err}', file=sys.stderr)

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
