#!/usr/bin/env python3
"""Private PostgreSQL credential smoke test; creates and removes its own accounts."""
import json
import os
import pathlib
import secrets
import ssl
import subprocess
import time
import urllib.error
import urllib.request

assert os.geteuid() == 0, 'run as root on the development node'
settings = dict(line.split('=', 1) for line in pathlib.Path('/etc/hosting-native/panel.env').read_text().splitlines()
                if '=' in line and not line.lstrip().startswith('#'))
key = settings['BOOTSTRAP_API_KEY']
tls = ssl.create_default_context(cafile='/etc/hosting-native/tls/cert.pem')
created = []
roles = []
checks = []
last = 0.0


def api(method, path, body=None, expected=200, idem=None):
    global last
    time.sleep(max(0, .65 - (time.monotonic() - last)))
    last = time.monotonic()
    headers = {'Authorization': 'Bearer ' + key, 'Content-Type': 'application/json'}
    if method != 'GET':
        headers['Idempotency-Key'] = idem or secrets.token_hex(12)
    req = urllib.request.Request('https://127.0.0.1:2087' + path, method=method, headers=headers,
                                 data=None if body is None else json.dumps(body).encode())
    try:
        with urllib.request.urlopen(req, context=tls, timeout=50) as response:
            code, raw = response.status, response.read()
    except urllib.error.HTTPError as error:
        code, raw = error.code, error.read()
    assert code == expected, f'API {method} returned {code}, expected {expected}'
    return json.loads(raw)


def wait(job):
    end = time.monotonic() + 180
    while time.monotonic() < end:
        current = api('GET', '/api/v1/jobs/' + job)
        if current['status'] == 'succeeded':
            return
        assert current['status'] != 'failed', 'native job failed; inspect private service logs'
        time.sleep(1)
    raise AssertionError('native job timeout')


def mutate(path, body=None, method='POST'):
    out = api(method, path, body, 202)
    wait(out['job_id'])
    return out


def psql(database, query, owner='postgres'):
    out = subprocess.run(['/usr/sbin/runuser', '-u', owner, '--', '/usr/bin/psql', '-X', '-qAt',
                          '-h', '/var/run/postgresql', '-p', '5433', '-U', owner, '-d', database,
                          '-v', 'ON_ERROR_STOP=1'], input=query, text=True, capture_output=True, timeout=15)
    assert out.returncode == 0, 'private native SQL check failed'
    return out.stdout.strip()


PHP = r'''$v=json_decode(stream_get_contents(STDIN),true,512,JSON_THROW_ON_ERROR);
try {$d=new PDO('pgsql:host=/var/run/postgresql;port='.($v['port']??5433).';dbname='.$v['database'], $v['user'],$v['password'],[PDO::ATTR_ERRMODE=>PDO::ERRMODE_EXCEPTION]);
$s=$d->query($v['sql']); echo json_encode($s->columnCount()>0?$s->fetchAll(PDO::FETCH_COLUMN):[]);}
catch(Throwable $e){fwrite(STDERR,"database operation denied ".$e->getCode()."\n");exit(21);}'''


def credentials(user, password, database, sql='SELECT 1', ok=True, port=5433):
    data = json.dumps(dict(user=user, password=password, database=database, sql=sql, port=port))
    out = subprocess.run(['/usr/bin/php', '-r', PHP], input=data, text=True, capture_output=True, timeout=15)
    assert (out.returncode == 0) == ok, 'credential/grant result unexpected: '+out.stderr.strip()
    return json.loads(out.stdout) if out.returncode == 0 else None


def check(name):
    checks.append(name)
    print('PASS ' + name, flush=True)


def create_host(engine='postgresql', prefix='dbu'):
    name = prefix + secrets.token_hex(4)
    out = api('POST', '/api/v1/hosting-accounts', dict(username=name, email='smoke@example.invalid',
              hostname=name+'.example.com', plan_name='basic'), 202)
    created.append((out['account_id'], name))
    wait(out['job_id'])
    base = '/api/v1/hosting-accounts/' + out['account_id']
    mutate(base+'/databases', dict(engine=engine, name='app'))
    database = api('GET', base+'/databases')['data'][0]
    return base, name, database


def run():
    base, username, db = create_host()
    other, _, cross = create_host()
    psql(db['database_name'], 'CREATE TABLE public.existing_data(id integer); INSERT INTO public.existing_data VALUES(1);', 'hp_'+username)
    password = 'Initial!' + secrets.token_hex(16)
    rotated = 'Rotated!' + secrets.token_hex(16)
    path = base+'/database-users'
    body = dict(database_id=db['id'], name='app_login', password=password)
    idem = secrets.token_hex(12)
    first = api('POST', path, body, 202, idem)
    replay = api('POST', path, body, 202, idem)
    assert first['job_id'] == replay['job_id'], 'idempotent replay changed job'
    wait(first['job_id'])
    listing = api('GET', path)
    user = listing['data'][0]
    assert all(not {'password','password_hash'}.intersection(item) for item in listing['data']), 'public response contains secret field'
    assert listing['connection']['public_listener'] is False
    role, database = user['db_user'], db['database_name']
    roles.append(role)
    credentials(role, password, database)
    credentials(role, password, database, 'INSERT INTO public.existing_data VALUES(2)')
    assert credentials(role, password, database, 'SELECT count(*) FROM public.existing_data') == [2]
    credentials(role, 'Wrong!' + secrets.token_hex(16), database, ok=False)
    credentials(role, password, cross['database_name'], ok=False)
    credentials(role, password, 'postgres', ok=False)
    credentials(role, password, 'hosting_panel', ok=False, port=5432)
    assert psql('postgres', "SELECT NOT(rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls) FROM pg_roles WHERE rolname='"+role+"'") == 't'
    check('SCRAM login, wrong password and cross-hosting/control-database isolation')
    psql(database, 'CREATE TABLE public.owner_data(id integer); INSERT INTO public.owner_data VALUES(1);', 'hp_'+username)
    credentials(role, password, database, 'INSERT INTO public.owner_data VALUES(2)')
    assert credentials(role, password, database, 'SELECT count(*) FROM public.owner_data') == [2]
    credentials(role, password, database, 'CREATE TABLE public.login_data(id serial PRIMARY KEY)')
    credentials(role, password, database, 'INSERT INTO public.login_data DEFAULT VALUES')
    assert psql(database, 'SELECT count(*) FROM public.login_data', 'hp_'+username) == '1'
    check('existing and future peer-owned objects plus reciprocal owner access')
    api('DELETE', base+'/databases/'+db['id'], expected=409)
    active = subprocess.Popen(['/usr/bin/php', '-r', PHP], stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                              stderr=subprocess.PIPE, text=True)
    active.stdin.write(json.dumps(dict(user=role, password=password, database=database, sql='SELECT pg_sleep(120)')))
    active.stdin.close()
    try:
        for _ in range(30):
            if psql('postgres', "SELECT count(*) FROM pg_stat_activity WHERE usename='"+role+"' AND query LIKE '%pg_sleep%'") == '1':
                break
            time.sleep(.2)
        else:
            raise AssertionError('credential session did not start')
        mutate(path+'/'+user['id']+'/password', dict(expected_revision=1, password=rotated))
        assert active.wait(timeout=8) == 21, 'rotation did not terminate previous sessions'
    finally:
        if active.poll() is None:
            active.kill()
            active.wait(timeout=5)
    credentials(role, password, database, ok=False)
    credentials(role, rotated, database)
    api('POST', path+'/'+user['id']+'/password', dict(expected_revision=1, password=password), 409)
    check('password rotation revokes previous secret and active session; stale revision rejected')
    mutate(base+'/suspend', dict(reason='billing_suspended'))
    credentials(role, rotated, database, ok=False)
    api('POST', path, dict(database_id=db['id'], name='blocked', password=password), 409)
    mutate(path+'/'+user['id']+'/password', dict(expected_revision=2, password=password))
    credentials(role, password, database, ok=False)
    mutate(base+'/unsuspend', dict(reason='billing_suspended'))
    credentials(role, password, database)
    check('suspend blocks credentials; maintenance rotation stays locked until unsuspend')
    mutate(path+'/'+user['id'], dict(expected_revision=3), 'DELETE')
    credentials(role, password, database, ok=False)
    assert psql('postgres', "SELECT count(*) FROM pg_roles WHERE rolname='"+role+"'") == '0'
    assert psql(database, 'SELECT count(*) FROM public.login_data', 'hp_'+username) == '1'
    api('POST', path, body, 409)
    check('delete login preserves database objects and rejects tombstoned name reuse')
    mutate(path, dict(database_id=db['id'], name='second_login', password=rotated))
    roles.extend(u['db_user'] for u in api('GET', path)['data'] if u['db_user'] not in roles)
    check('second credential ready for full hosting cleanup')


def cleanup_fixtures():
    for aid, name in reversed(created):
        base = '/api/v1/hosting-accounts/'+aid
        account = api('GET', base)
        if account['lifecycle'] != 'deleted':
            mutate(base, method='DELETE')
        assert psql('postgres', "SELECT count(*) FROM pg_roles WHERE rolname='hp_"+name+"'") == '0'
        assert psql('postgres', "SELECT count(*) FROM pg_database WHERE datname='hn_"+name+"_app'") == '0'
    if created:
        for role in roles:
            assert psql('postgres', "SELECT count(*) FROM pg_roles WHERE rolname='"+role+"'") == '0'
        check('own fixture hostings, databases and credential roles removed')
if __name__ == '__main__':
    try:
        run()
    finally:
        cleanup_fixtures()
    print('PASS database-users smoke completed; '+str(len(checks))+' checks')
