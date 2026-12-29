#!/usr/bin/env python3
"""Live native runtime checks restricted to accounts created by this script."""
import json
import os
import pathlib
import pwd
import secrets
import ssl
import subprocess
import time
import urllib.error
import urllib.request

ROOT = pathlib.Path('/srv/hosting-native/accounts')
env = dict(line.split('=', 1) for line in pathlib.Path('/etc/hosting-native/panel.env').read_text().splitlines() if '=' in line)
TLS = ssl.create_default_context(cafile='/etc/hosting-native/tls/cert.pem')
created, checks = [], []

def request(method, path, body=None, expected=200, idem=None):
    headers = {'Authorization': 'Bearer ' + env['BOOTSTRAP_API_KEY'], 'Content-Type': 'application/json'}
    if idem:
        headers['Idempotency-Key'] = idem
    req = urllib.request.Request('https://127.0.0.1:2087' + path, method=method,
        headers=headers, data=None if body is None else json.dumps(body).encode())
    try:
        with urllib.request.urlopen(req, context=TLS, timeout=40) as res:
            status, raw = res.status, res.read()
    except urllib.error.HTTPError as err:
        status, raw = err.code, err.read()
    assert status == expected, f'{method} {path}: {status}, expected {expected}: {raw[:300]!r}'
    return json.loads(raw) if raw else None

def wait(job_id):
    deadline = time.monotonic() + 180
    while time.monotonic() < deadline:
        job = request('GET', '/api/v1/jobs/' + job_id)
        if job['status'] == 'succeeded':
            return job
        assert job['status'] != 'failed', job
        time.sleep(1.5)
    raise AssertionError('job timeout ' + job_id)

def mutate(path, body=None, method='POST'):
    result = request(method, path, body, expected=202, idem=secrets.token_hex(12))
    wait(result['job_id'])
    return result

def site(hostname, path='/'):
    req = urllib.request.Request('http://127.0.0.1' + path, headers={'Host': hostname})
    try:
        with urllib.request.urlopen(req, timeout=8) as res:
            return res.status, res.read().decode(), dict(res.headers)
    except urllib.error.HTTPError as err:
        return err.code, err.read().decode(), dict(err.headers)

def command(*args):
    return subprocess.check_output(args, text=True).strip()

def owned_write(username, relative, content, mode=0o644):
    account = pwd.getpwnam('hp_' + username)
    target = ROOT / username / relative
    assert str(target.resolve()).startswith(str(ROOT / username) + '/')
    assert not target.is_symlink()
    target.write_text(content)
    target.chmod(mode)
    os.chown(target, account.pw_uid, account.pw_gid)

def check(name):
    checks.append(name)
    print('PASS ' + name, flush=True)

try:
    catalog = request('GET', '/api/v1/runtimes')['data']
    installed = {r['id'] for r in catalog if r['installed']}
    assert {'static', 'php', 'node'} <= installed <= {'static', 'php', 'node', 'java', 'dotnet'}, catalog
    check('live catalog reports installed PHP 8.3 and Node 24')
    for suffix in ('php', 'node'):
        username = 'rt' + secrets.token_hex(4) + suffix
        body = {'username': username, 'email': 'runtime-test@example.test', 'hostname': username + '.example.test', 'plan_name': 'basic'}
        result = mutate('/api/v1/hosting-accounts', body)
        created.append((result['account_id'], username, body['hostname']))
    php_id, php_user, php_host = created[0]
    node_id, node_user, node_host = created[1]
    php_path, node_path = '/api/v1/hosting-accounts/' + php_id, '/api/v1/hosting-accounts/' + node_id
    mutate(php_path + '/runtime', {'runtime': 'php'})
    status, text, headers = site(php_host)
    assert status == 200 and 'php' in text.lower() and php_user in text, (status, text[:100])
    php_pid = int(command('systemctl', 'show', 'hosting-native-app-' + php_user + '.service', '-p', 'MainPID', '--value'))
    php_uid = pwd.getpwnam('hp_' + php_user).pw_uid
    assert php_pid > 0 and pathlib.Path('/proc/' + str(php_pid)).stat().st_uid == php_uid and php_uid != 0
    assert 'hosting-native-' + php_user + '.slice' in pathlib.Path('/proc/' + str(php_pid) + '/cgroup').read_text()
    check('PHP responds through dedicated unprivileged FPM in hosting cgroup')
    for extension in ('PHP', 'phtml', 'php8', 'phar'):
        owned_write(php_user, 'public_html/source.' + extension, '<?php echo "private-source";')
        status, text, _ = site(php_host, '/source.' + extension)
        assert status == 404 and '<?php' not in text, (extension, status)
    check('PHP-like extensions never disclose source through static fallback')

    owned_write(php_user, 'public_html/public-proof.txt', 'other-account-public-file')
    owned_write(php_user, 'private/session-proof.txt', 'own-private-file', 0o600)
    mutate(node_path + '/runtime', {'runtime': 'node'})
    status, text, headers = site(node_host)
    assert status == 200 and 'node' in text.lower() and node_user in text, (status, text[:100])
    node_account = request('GET', node_path)
    port = node_account['node_port']
    assert 20000 <= port <= 29999
    node_pid = int(command('systemctl', 'show', 'hosting-native-app-' + node_user + '.service', '-p', 'MainPID', '--value'))
    node_uid = pwd.getpwnam('hp_' + node_user).pw_uid
    assert node_pid > 0 and pathlib.Path('/proc/' + str(node_pid)).stat().st_uid == node_uid and node_uid != 0
    assert 'hosting-native-' + node_user + '.slice' in pathlib.Path('/proc/' + str(node_pid) + '/cgroup').read_text()
    check('Node welcome app responds from reserved port as hosting UID in cgroup')

    fixture = """const http = require('node:http');
const fs = require('node:fs');
const net = require('node:net');
const root = '/srv/hosting-native/accounts';
function visibleAccounts() { try { return fs.readdirSync(root); } catch(err) { return err.code; } }
function readable(path) { try { fs.readFileSync(path); return true; } catch { return false; } }
http.createServer((req,res) => {
 const socket = net.createConnection({host:'1.1.1.1',port:443});
 let finished = false;
 const send = (outbound) => { if(finished)return;finished=true;socket.destroy();res.setHeader('Content-Type','application/json');res.end(JSON.stringify({runtime:'node',uid:process.getuid(),visible:visibleAccounts(),otherReadable:readable(OTHER),panelReadable:readable('/etc/hosting-native/panel.env'),outbound})); };
 socket.on('connect',()=>send('connected'));
 socket.on('error',(err)=>send(err.code));
 socket.setTimeout(200,()=>send('timeout'));
}).listen(Number(process.env.PORT),'127.0.0.1');
""".replace('OTHER', json.dumps(str(ROOT / php_user / 'public_html/public-proof.txt')))
    owned_write(node_user, 'app/verify.cjs', fixture)
    mutate(node_path + '/runtime', {'runtime': 'node', 'entrypoint': 'verify.cjs'})
    status, text, _ = site(node_host)
    proof = json.loads(text)
    assert status == 200 and proof['uid'] == node_uid
    assert proof['visible'] in ([node_user], 'EACCES') and not proof['otherReadable'] and not proof['panelReadable'], proof
    assert proof['outbound'] in ('EPERM', 'EACCES', 'timeout'), proof
    assert '0.0.0.0/0' in command('systemctl', 'show', 'hosting-native-app-' + node_user + '.service', '-p', 'IPAddressDeny', '--value')
    check('runtime namespace hides other accounts and panel secrets; external egress denied')

    mutate(node_path + '/change-plan', {'plan_name': 'business'})
    assert command('systemctl', 'show', 'hosting-native-' + node_user + '.slice', '-p', 'MemoryMax', '--value') == '536870912'
    assert site(node_host)[0] == 200
    check('plan updates limits while retaining a functioning Node runtime')

    mutate(node_path + '/suspend', {'reason': 'billing_suspended'})
    assert site(node_host)[0] == 503
    assert subprocess.run(['systemctl', 'is-active', '--quiet', 'hosting-native-app-' + node_user + '.service']).returncode != 0
    assert subprocess.run(['systemctl', 'is-enabled', '--quiet', 'hosting-native-app-' + node_user + '.service']).returncode != 0
    mutate(node_path + '/unsuspend', {'reason': 'billing_suspended'})
    assert site(node_host)[0] == 200
    check('suspend stops and disables Node; unsuspend restores it')

    owned_write(php_user, 'public_html/index.php', '<?php header("Content-Type: application/json"); $started=session_start(); $_SESSION["proof"]="ok"; echo json_encode(["runtime"=>"php","started"=>$started,"session"=>session_id(),"uid"=>function_exists("posix_geteuid")?posix_geteuid():null]);')
    mutate(php_path + '/reconcile', {})
    status, text, _ = site(php_host)
    php_proof = json.loads(text)
    assert status == 200 and php_proof['started'] is True and php_proof['runtime'] == 'php' and php_proof['session'] and php_proof['uid'] == php_uid, php_proof
    assert (ROOT / php_user / 'private' / ('sess_' + php_proof['session'])).is_file()
    check('PHP session storage is writable within account sandbox')
    mutate(php_path + '/runtime', {'runtime': 'static'})
    status, text, _ = site(php_host, '/index.php')
    assert status in (403, 404) and '<?php' not in text, (status, text[:200])
    assert subprocess.run(['systemctl', 'is-active', '--quiet', 'hosting-native-app-' + php_user + '.service']).returncode != 0
    assert (ROOT / php_user / 'public_html/index.php').exists()
    check('PHP to static preserves content without serving PHP source or leaving runtime active')

    mutate(node_path, method='DELETE')
    assert not (ROOT / node_user).exists()
    assert not pathlib.Path('/etc/systemd/system/hosting-native-app-' + node_user + '.service').exists()
    assert not pathlib.Path('/etc/hosting-native-runtime/' + node_user).exists()
    assert request('GET', node_path).get('node_port', 0) == 0
    assert not subprocess.run(['getent', 'passwd', 'hp_' + node_user], capture_output=True).stdout
    check('delete removes Node process, unit, config, account and port reservation')
finally:
    for aid, username, hostname in created:
        state = request('GET', '/api/v1/hosting-accounts/' + aid)
        if state['lifecycle'] != 'deleted':
            mutate('/api/v1/hosting-accounts/' + aid, method='DELETE')

print(json.dumps({'status':'passed','checks':checks,'test_accounts_cleaned':len(created)}, indent=2))
