#!/usr/bin/env python3
"""End-to-end Linux native database smoke suite for PostgreSQL and MariaDB.

Exercises only randomly generated smoke accounts via the control-plane HTTPS API
and native psql/mariadb CLIs via runuser. Never prints credentials or secrets.
"""
import json
import os
import pathlib
import pwd
import secrets
import ssl
import subprocess
import sys
import time
import urllib.error
import urllib.request

ROOT = pathlib.Path('/srv/hosting-native/accounts')
DB_STATE_DIR = pathlib.Path('/srv/hosting-native/.database-state')
PG_SOCKET = '/var/run/postgresql'
PG_PORT = '5433'
MARIADB_SOCKET = '/run/mysqld/mysqld.sock'

env = dict(
    line.split('=', 1)
    for line in pathlib.Path('/etc/hosting-native/panel.env').read_text().splitlines()
    if '=' in line and not line.lstrip().startswith('#')
)
KEY = env['BOOTSTRAP_API_KEY']
TLS = ssl.create_default_context(cafile='/etc/hosting-native/tls/cert.pem')

checks = []
created = []  # list of (account_id, username, hostname)
last_request_at = 0.0


def request(method, path, body=None, token=KEY, port=2087, idem=None, expected=200):
    global last_request_at
    delay = 0.6 - (time.monotonic() - last_request_at)
    if delay > 0:
        time.sleep(delay)
    last_request_at = time.monotonic()
    headers = {'Content-Type': 'application/json'}
    if token:
        headers['Authorization'] = 'Bearer ' + token
    if idem:
        headers['Idempotency-Key'] = idem
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(
        f'https://127.0.0.1:{port}{path}',
        data=data,
        headers=headers,
        method=method,
    )
    try:
        with urllib.request.urlopen(req, context=TLS, timeout=40) as res:
            status, raw = res.status, res.read()
    except urllib.error.HTTPError as err:
        status, raw = err.code, err.read()
    if isinstance(expected, (tuple, list, set)):
        ok = status in expected
    else:
        ok = status == expected
    assert ok, f'{method} {path}: HTTP {status}, expected {expected}: {raw[:400]!r}'
    if not raw:
        return None
    try:
        return json.loads(raw)
    except json.JSONDecodeError:
        assert status >= 400, 'successful API response must be JSON'
        return {'error': raw.decode(errors='replace')}


def wait_job(job_id):
    deadline = time.monotonic() + 180
    while time.monotonic() < deadline:
        job = request('GET', '/api/v1/jobs/' + job_id)
        if job['status'] == 'succeeded':
            return job
        assert job['status'] != 'failed', f'job {job_id} failed: {job}'
        time.sleep(1.5)
    raise AssertionError('job timeout: ' + job_id)


def mutate(path, body=None, method='POST'):
    accepted = request(method, path, body, idem=secrets.token_hex(12), expected=202)
    wait_job(accepted['job_id'])
    return accepted


def website(hostname, path='/'):
    req = urllib.request.Request('http://127.0.0.1' + path, headers={'Host': hostname})
    try:
        with urllib.request.urlopen(req, timeout=8) as res:
            return res.status, res.read().decode()
    except urllib.error.HTTPError as err:
        return err.code, err.read().decode()


def owned_write(username, relative, content, mode=0o644):
    account = pwd.getpwnam('hp_' + username)
    target = ROOT / username / relative
    assert str(target.resolve()).startswith(str(ROOT / username) + '/')
    assert not target.is_symlink()
    target.write_text(content)
    target.chmod(mode)
    os.chown(target, account.pw_uid, account.pw_gid)


def run_psql(linux_user, db_name, sql, port=PG_PORT, check_ok=True):
    cmd = [
        '/usr/sbin/runuser', '-u', linux_user, '--',
        '/usr/bin/psql', '-X', '-h', PG_SOCKET, '-p', str(port),
        '-U', linux_user, '-d', db_name, '-v', 'ON_ERROR_STOP=1', '-At', '-c', sql,
    ]
    res = subprocess.run(cmd, capture_output=True, text=True, timeout=15)
    if check_ok:
        assert res.returncode == 0, f'psql failed ({linux_user}/{db_name}): {res.stderr.strip()}'
    return res


def run_mariadb(linux_user, db_name, sql, check_ok=True):
    cmd = [
        '/usr/sbin/runuser', '-u', linux_user, '--',
        '/usr/bin/mariadb', '--no-defaults', '--protocol=socket',
        f'--socket={MARIADB_SOCKET}', '-u', linux_user, '-D', db_name,
        '--batch', '--skip-column-names', '--execute', sql,
    ]
    res = subprocess.run(cmd, capture_output=True, text=True, timeout=15)
    if check_ok:
        assert res.returncode == 0, f'mariadb failed ({linux_user}/{db_name}): {res.stderr.strip()}'
    return res


def check(name):
    checks.append(name)
    print('PASS ' + name, flush=True)


def run_smoke():
    # 1. Engine catalog & auth checks
    request('GET', '/api/v1/database-engines', token=None, expected=401)
    engines = request('GET', '/api/v1/database-engines')['data']
    by_id = {e['id']: e for e in engines}
    assert set(by_id.keys()) == {'postgresql', 'mariadb'}, engines
    assert by_id['postgresql']['installed'] is True, engines
    assert by_id['mariadb']['installed'] is True, engines
    check('database-engines catalog reports postgresql and mariadb installed')

    # 2. Provision two random test accounts with shared contact email
    shared_email = 'db-smoke@example.test'
    for suffix in ('a', 'b'):
        username = 'dbs' + secrets.token_hex(4) + suffix
        body = {
            'username': username,
            'email': shared_email,
            'hostname': username + '.example.test',
            'plan_name': 'basic',
        }
        res = mutate('/api/v1/hosting-accounts', body)
        created.append((res['account_id'], username, body['hostname']))

    aid_a, user_a, host_a = created[0]
    aid_b, user_b, _ = created[1]
    linux_a = 'hp_' + user_a
    linux_b = 'hp_' + user_b
    dbs_path_a = f'/api/v1/hosting-accounts/{aid_a}/databases'
    dbs_path_b = f'/api/v1/hosting-accounts/{aid_b}/databases'
    check('provisioned two test accounts with shared email')

    # 3. Scope, validation, and idempotency checks
    readonly_key = request(
        'POST',
        '/api/v1/api-keys',
        {
            'name': 'db-smoke-noscope-' + secrets.token_hex(3),
            'scopes': ['hosting.read'],
            'cidrs': ['127.0.0.1/32'],
        },
        expected=201,
    )
    try:
        request('GET', dbs_path_a, token=readonly_key['secret'], expected=200)
        request(
            'POST',
            dbs_path_a,
            {'engine': 'postgresql', 'name': 'denied_db'},
            token=readonly_key['secret'],
            expected=403,
        )
    finally:
        request('DELETE', '/api/v1/api-keys/' + readonly_key['id'], expected=204)

    for bad_body in (
        {'engine': 'sqlite', 'name': 'okname'},
        {'engine': 'postgresql', 'name': 'BAD_UPPER'},
        {'engine': 'postgresql', 'name': '1startsdigit'},
        {'engine': 'postgresql', 'name': '../escape'},
        {'engine': 'mariadb', 'name': 'a;drop'},
        {'engine': 'mariadb', 'name': 'a' * 25},
        {'engine': 'postgresql', 'name': 'okname', 'extra': 'rejected'},
    ):
        request('POST', dbs_path_a, bad_body, idem=secrets.token_hex(12), expected=400)
    check('scope enforcement and unsafe database input validation')

    # 4. Create PG + MariaDB on A (same label allowed across engines) with idempotency check
    idem = secrets.token_hex(12)
    pg_create_body = {'engine': 'postgresql', 'name': 'app_main'}
    pg_accepted = request('POST', dbs_path_a, pg_create_body, idem=idem, expected=202)
    pg_replay = request('POST', dbs_path_a, pg_create_body, idem=idem, expected=202)
    assert pg_replay['job_id'] == pg_accepted['job_id']
    request(
        'POST',
        dbs_path_a,
        {'engine': 'postgresql', 'name': 'app_other'},
        idem=idem,
        expected=409,
    )
    wait_job(pg_accepted['job_id'])

    # Duplicate same engine + label must fail
    request(
        'POST',
        dbs_path_a,
        pg_create_body,
        idem=secrets.token_hex(12),
        expected=(400, 409),
    )

    mutate(dbs_path_a, {'engine': 'mariadb', 'name': 'app_main'})
    mutate(dbs_path_b, {'engine': 'postgresql', 'name': 'tenant_b_pg'})
    mutate(dbs_path_b, {'engine': 'mariadb', 'name': 'tenant_b_mdb'})

    list_a = request('GET', dbs_path_a)
    assert list_a['connection']['authentication'] == 'unix_socket', list_a['connection']
    assert list_a['connection']['postgresql_socket'] == PG_SOCKET
    assert list_a['connection']['postgresql_port'] == 5433
    assert list_a['connection']['mariadb_socket'] == MARIADB_SOCKET
    assert list_a['limits']['per_tenant_database_cgroup'] is False
    assert list_a['limits']['password_auth'] is False

    dbs_a = {(d['engine'], d['name']): d for d in list_a['data']}
    db_a_pg = dbs_a[('postgresql', 'app_main')]
    db_a_mdb = dbs_a[('mariadb', 'app_main')]
    for rec in (db_a_pg, db_a_mdb):
        assert rec['id'].startswith('db_')
        assert rec['db_user'] == linux_a
        assert rec['database_name'] == f'hn_{user_a}_app_main'
        assert len(rec['database_name']) <= 52
        assert rec['state'] == 'present'

    dbs_b = {(d['engine'], d['name']): d for d in request('GET', dbs_path_b)['data']}
    db_b_pg = dbs_b[('postgresql', 'tenant_b_pg')]
    db_b_mdb = dbs_b[('mariadb', 'tenant_b_mdb')]

    # Cross-tenant delete must 404
    request('DELETE', f'{dbs_path_a}/{db_b_pg["id"]}', idem=secrets.token_hex(12), expected=404)

    # Durable external manifest permissions
    manifest = DB_STATE_DIR / f'{user_a}.json'
    assert DB_STATE_DIR.is_dir() and (DB_STATE_DIR.stat().st_mode & 0o777) == 0o700
    assert manifest.is_file() and (manifest.stat().st_mode & 0o777) == 0o600
    assert manifest.stat().st_uid == 0 and DB_STATE_DIR.stat().st_uid == 0
    check('DB creation, idempotency, metadata, cross-tenant API 404, and root manifest')

    # 5. User portal read-only DB list & mutation denial
    login = request('POST', f'/api/v1/hosting-accounts/{aid_a}/login-links', {}, expected=201)
    sess = request(
        'POST',
        '/api/v1/sessions/exchange',
        {'token': login['login_token']},
        token=None,
        port=2083,
        expected=201,
    )
    user_token = sess['access_token']
    user_dbs = request('GET', dbs_path_a, token=user_token, port=2083)
    assert len(user_dbs['data']) == 2
    request('GET', dbs_path_b, token=user_token, port=2083, expected=404)
    request(
        'POST',
        dbs_path_a,
        {'engine': 'postgresql', 'name': 'user_forbidden'},
        token=user_token,
        port=2083,
        expected=(403, 404, 405),
    )
    check('user portal read-only database view and tenant isolation')

    # 6. Native CLI CRUD via runuser + cross-tenant denial + panel cluster isolation
    pg_sql = (
        "CREATE TABLE items(id int primary key, note text);"
        "INSERT INTO items VALUES (1, 'pg_alpha');"
        "SELECT note FROM items WHERE id = 1;"
    )
    pg_out = run_psql(linux_a, db_a_pg['database_name'], pg_sql).stdout.strip().splitlines()[-1]
    assert pg_out == 'pg_alpha', pg_out

    mdb_sql = (
        "CREATE TABLE items(id INT PRIMARY KEY, note VARCHAR(64));"
        "INSERT INTO items VALUES (1, 'mdb_alpha');"
        "SELECT note FROM items WHERE id = 1;"
    )
    mdb_out = run_mariadb(linux_a, db_a_mdb['database_name'], mdb_sql).stdout.strip()
    assert mdb_out == 'mdb_alpha', mdb_out

    # Seed data on B so we also prove A deletion leaves B intact
    run_psql(linux_b, db_b_pg['database_name'], "CREATE TABLE keep_b(v text); INSERT INTO keep_b VALUES ('b_pg_ok');")
    run_mariadb(linux_b, db_b_mdb['database_name'], "CREATE TABLE keep_b(v VARCHAR(32)); INSERT INTO keep_b VALUES ('b_mdb_ok');")

    # Cross-tenant DB access and control-plane PG port 5432 access must fail
    assert run_psql(linux_a, db_b_pg['database_name'], 'SELECT 1;', check_ok=False).returncode != 0
    assert run_psql(linux_a, 'postgres', 'SELECT 1;', port='5432', check_ok=False).returncode != 0
    assert run_mariadb(linux_a, db_b_mdb['database_name'], 'SELECT 1;', check_ok=False).returncode != 0
    check('native psql/mariadb CRUD and cross-tenant/panel-cluster denial')

    # 7. PHP PDO through actual FPM sandbox (when PHP runtime and PDO modules are installed)
    runtimes = {r['id']: r['installed'] for r in request('GET', '/api/v1/runtimes')['data']}
    if runtimes.get('php'):
        mutate(f'/api/v1/hosting-accounts/{aid_a}/runtime', {'runtime': 'php'})
        php_probe = """<?php
header('Content-Type: application/json');
$hasPg = extension_loaded('pdo_pgsql');
$hasMy = extension_loaded('pdo_mysql');
if (!$hasPg || !$hasMy) {
    echo json_encode(['skipped' => true, 'pdo_pgsql' => $hasPg, 'pdo_mysql' => $hasMy]);
    exit(0);
}
$pg = new PDO('pgsql:host=' . PG_SOCK . ';port=5433;dbname=' . PG_DB);
$pg->setAttribute(PDO::ATTR_ERRMODE, PDO::ERRMODE_EXCEPTION);
$pg->exec("INSERT INTO items VALUES (2, 'php_pg_ok') ON CONFLICT (id) DO NOTHING");
$pgRow = $pg->query("SELECT note FROM items WHERE id = 2")->fetchColumn();

$my = new PDO('mysql:unix_socket=' . MY_SOCK . ';dbname=' . MY_DB, DB_USER, '');
$my->setAttribute(PDO::ATTR_ERRMODE, PDO::ERRMODE_EXCEPTION);
$my->exec("INSERT IGNORE INTO items VALUES (2, 'php_mdb_ok')");
$myRow = $my->query("SELECT note FROM items WHERE id = 2")->fetchColumn();

$crossPgDenied = false;
try { new PDO('pgsql:host=' . PG_SOCK . ';port=5433;dbname=' . OTHER_PG); } catch (Throwable $e) { $crossPgDenied = true; }
$crossMyDenied = false;
try { new PDO('mysql:unix_socket=' . MY_SOCK . ';dbname=' . OTHER_MY, DB_USER, ''); } catch (Throwable $e) { $crossMyDenied = true; }

echo json_encode([
    'skipped' => false,
    'pg' => $pgRow,
    'my' => $myRow,
    'cross_pg_denied' => $crossPgDenied,
    'cross_my_denied' => $crossMyDenied,
]);
"""
        php_probe = (
            php_probe
            .replace('PG_SOCK', json.dumps(PG_SOCKET))
            .replace('PG_DB', json.dumps(db_a_pg['database_name']))
            .replace('MY_SOCK', json.dumps(MARIADB_SOCKET))
            .replace('MY_DB', json.dumps(db_a_mdb['database_name']))
            .replace('DB_USER', json.dumps(linux_a))
            .replace('OTHER_PG', json.dumps(db_b_pg['database_name']))
            .replace('OTHER_MY', json.dumps(db_b_mdb['database_name']))
        )
        owned_write(user_a, 'public_html/db_smoke.php', php_probe)
        status, body = website(host_a, '/db_smoke.php')
        assert status == 200, (status, body[:200])
        pdo_res = json.loads(body)
        if pdo_res.get('skipped'):
            check(f"PHP PDO probe skipped (modules missing: pgsql={pdo_res['pdo_pgsql']}, mysql={pdo_res['pdo_mysql']})")
        else:
            assert pdo_res['pg'] == 'php_pg_ok', pdo_res
            assert pdo_res['my'] == 'php_mdb_ok', pdo_res
            assert pdo_res['cross_pg_denied'] is True, pdo_res
            assert pdo_res['cross_my_denied'] is True, pdo_res
            check('PHP PDO pgsql/mysql CRUD and cross-tenant denial through FPM sandbox')
    else:
        check('PHP PDO probe skipped (PHP runtime not installed)')

    # 8. Suspend blocks existing & new DB sessions; delete DB while suspended; unsuspend preserves data
    pg_sleep_proc = subprocess.Popen(
        [
            '/usr/sbin/runuser', '-u', linux_a, '--',
            '/usr/bin/psql', '-X', '-h', PG_SOCKET, '-p', PG_PORT,
            '-U', linux_a, '-d', db_a_pg['database_name'], '-At', '-c', 'SELECT pg_sleep(30);',
        ],
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True,
    )
    mdb_sleep_proc = subprocess.Popen(
        [
            '/usr/sbin/runuser', '-u', linux_a, '--',
            '/usr/bin/mariadb', '--no-defaults', '--protocol=socket',
            f'--socket={MARIADB_SOCKET}', '-u', linux_a, '-D', db_a_mdb['database_name'],
            '--batch', '--skip-column-names', '--execute', 'SELECT SLEEP(30);',
        ],
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True,
    )
    time.sleep(0.6)
    try:
        mutate(f'/api/v1/hosting-accounts/{aid_a}/suspend', {'reason': 'billing_suspended'})
        # Existing sessions must be terminated promptly
        pg_rc = pg_sleep_proc.wait(timeout=10)
        mdb_rc = mdb_sleep_proc.wait(timeout=10)
        assert pg_rc != 0, 'existing PG session should be terminated on suspend'
        assert mdb_rc != 0, 'existing MariaDB session should be terminated on suspend'

        # New sessions must be refused while suspended
        assert run_psql(linux_a, db_a_pg['database_name'], 'SELECT 1;', check_ok=False).returncode != 0
        assert run_mariadb(linux_a, db_a_mdb['database_name'], 'SELECT 1;', check_ok=False).returncode != 0

        # Creating a DB while suspended must be refused
        request(
            'POST',
            dbs_path_a,
            {'engine': 'postgresql', 'name': 'while_susp'},
            idem=secrets.token_hex(12),
            expected=(400, 409),
        )

        # Individual DB delete IS permitted while suspended for recovery
        mutate(f'{dbs_path_a}/{db_a_pg["id"]}', method='DELETE')
        after_del = request('GET', dbs_path_a)['data']
        after_map = {d['id']: d for d in after_del}
        assert after_map[db_a_pg['id']]['state'] == 'absent', after_map
        assert after_map[db_a_mdb['id']]['state'] == 'present', after_map

        check('suspend terminates existing sessions, blocks new sessions, and allows recovery delete')
    finally:
        for p in (pg_sleep_proc, mdb_sleep_proc):
            if p.poll() is None:
                p.kill()
                p.wait(timeout=5)

    # Unsuspend preserves surviving MariaDB rows, keeps deleted PG DB absent, and blocks tombstone reuse
    mutate(f'/api/v1/hosting-accounts/{aid_a}/unsuspend', {'reason': 'billing_suspended'})
    assert run_psql(linux_a, db_a_pg['database_name'], 'SELECT 1;', check_ok=False).returncode != 0
    mdb_after = run_mariadb(linux_a, db_a_mdb['database_name'], 'SELECT note FROM items WHERE id = 1;').stdout.strip()
    assert mdb_after == 'mdb_alpha', mdb_after
    request('POST', dbs_path_a, pg_create_body, idem=secrets.token_hex(12), expected=(400, 409))
    check('unsuspend preserves surviving DB rows and enforces tombstone non-reuse')

    # 9. Account deletion removes remaining DBs/users/manifest while leaving account B untouched
    mutate(f'/api/v1/hosting-accounts/{aid_a}', method='DELETE')
    assert not manifest.exists(), 'database ownership manifest should be removed after account deletion'

    pg_db_check = subprocess.check_output(
        [
            '/usr/sbin/runuser', '-u', 'postgres', '--',
            '/usr/bin/psql', '-X', '-h', PG_SOCKET, '-p', PG_PORT,
            '-U', 'postgres', '-d', 'postgres', '-v', 'ON_ERROR_STOP=1', '-At', '-c',
            f"SELECT count(*) FROM pg_database WHERE datname IN ('{db_a_pg['database_name']}');"
        ],
        text=True,
    ).strip()
    pg_role_check = subprocess.check_output(
        [
            '/usr/sbin/runuser', '-u', 'postgres', '--',
            '/usr/bin/psql', '-X', '-h', PG_SOCKET, '-p', PG_PORT,
            '-U', 'postgres', '-d', 'postgres', '-v', 'ON_ERROR_STOP=1', '-At', '-c',
            f"SELECT count(*) FROM pg_roles WHERE rolname = '{linux_a}';"
        ],
        text=True,
    ).strip()
    assert pg_db_check == '0' and pg_role_check == '0', (pg_db_check, pg_role_check)

    mdb_db_check = subprocess.check_output(
        [
            '/usr/bin/mariadb', '--no-defaults', '--protocol=socket',
            f'--socket={MARIADB_SOCKET}', '--user=root', '--batch', '--skip-column-names',
            '--execute', f"SELECT COUNT(*) FROM information_schema.SCHEMATA WHERE SCHEMA_NAME = '{db_a_mdb['database_name']}';"
        ],
        text=True,
    ).strip()
    mdb_user_check = subprocess.check_output(
        [
            '/usr/bin/mariadb', '--no-defaults', '--protocol=socket',
            f'--socket={MARIADB_SOCKET}', '--user=root', '--batch', '--skip-column-names',
            '--execute', f"SELECT COUNT(*) FROM mysql.user WHERE User = '{linux_a}' AND Host = 'localhost';"
        ],
        text=True,
    ).strip()
    assert mdb_db_check == '0' and mdb_user_check == '0', (mdb_db_check, mdb_user_check)

    assert run_mariadb(linux_b, db_b_mdb['database_name'], 'SELECT v FROM keep_b;').stdout.strip() == 'b_mdb_ok'
    assert run_psql(linux_b, db_b_pg['database_name'], 'SELECT v FROM keep_b;').stdout.strip() == 'b_pg_ok'
    check('account deletion cleans owned DBs/users/manifest without affecting tenant B')

    # Reproduce an interrupted deletion after the account marker disappeared.
    marker_b = ROOT / user_b / '.hosting-native-owner'
    claim_b = ROOT / ('.hosting-native-delete-' + user_b + '.json')
    assert not claim_b.exists() and not claim_b.is_symlink()
    with claim_b.open('xb') as handle:
        handle.write(marker_b.read_bytes())
        handle.flush()
        os.fsync(handle.fileno())
    claim_b.chmod(0o600)
    os.chown(claim_b, 0, 0)
    marker_b.unlink()
    mutate(f'/api/v1/hosting-accounts/{aid_b}', method='DELETE')
    assert not claim_b.exists() and not (ROOT / user_b).exists()
    assert not (DB_STATE_DIR / (user_b + '.json')).exists()
    assert run_psql('postgres', 'postgres', f"SELECT count(*) FROM pg_database WHERE datname='{db_b_pg['database_name']}';").stdout.strip() == '0'
    assert run_mariadb('root', 'mysql', f"SELECT count(*) FROM information_schema.SCHEMATA WHERE SCHEMA_NAME='{db_b_mdb['database_name']}';").stdout.strip() == '0'
    check('durable database manifest completes account deletion after missing ownership marker')


def cleanup():
    errors = []
    for aid, _user, _host in created:
        try:
            deadline = time.monotonic() + 180
            while True:
                jobs = request('GET', '/api/v1/jobs?account_id=' + aid)
                if not any(j['status'] in ('queued', 'running') for j in jobs.get('data', [])):
                    break
                assert time.monotonic() < deadline, 'active job did not finish before cleanup'
                time.sleep(1.5)
            state = request('GET', '/api/v1/hosting-accounts/' + aid, expected=(200, 404))
            if state and state.get('lifecycle') != 'deleted':
                mutate('/api/v1/hosting-accounts/' + aid, method='DELETE')
        except Exception as err:
            errors.append(aid)
            print(f'WARN cleanup failed for {aid}: {err}', file=sys.stderr)
    assert not errors, 'test account cleanup incomplete: ' + ', '.join(errors)


if __name__ == '__main__':
    try:
        run_smoke()
    finally:
        cleanup()
    print(json.dumps({'status': 'passed', 'checks': checks, 'test_accounts_cleaned': len(created)}, indent=2))
