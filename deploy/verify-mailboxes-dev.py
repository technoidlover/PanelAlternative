#!/usr/bin/env python3
"""Root-only .test fixtures: native LMTP/IMAPS, no external email or DNS proof claim."""
import http.client
import fcntl
import imaplib
import json
import os
import pathlib
import re
import secrets
import smtplib
import socket
import ssl
import subprocess
import time
import urllib.error
import urllib.request

HOST = 'hostingmail.minhtech.com.vn'
ROOT = pathlib.Path('/srv/hosting-native/accounts')
TLS = ssl.create_default_context(cafile='/etc/hosting-native/tls/cert.pem')
env = dict(line.split('=', 1) for line in pathlib.Path('/etc/hosting-native/panel.env').read_text().splitlines() if '=' in line)
key = env['BOOTSTRAP_API_KEY']
aid = None
name = 'mbxv' + secrets.token_hex(4)
domain = name + '.smoke.test'
password = secrets.token_urlsafe(24)
password2 = secrets.token_urlsafe(24)
assert os.geteuid() == 0
lock = os.open('/var/lib/hosting-native-mailboxes-bootstrap/verification.lock', os.O_CREAT | os.O_RDWR | os.O_NOFOLLOW, 0o600)
fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)

def require(ok, message):
    if not ok:
        raise RuntimeError(message)

def call(method, path, data=None, expected=200):
    req = urllib.request.Request('https://127.0.0.1:2087/api/v1/' + path, method=method,
        data=json.dumps(data).encode() if data is not None else None,
        headers={'Authorization': 'Bearer ' + key, 'Content-Type': 'application/json', 'Idempotency-Key': secrets.token_hex(16)})
    try:
        with urllib.request.urlopen(req, context=TLS, timeout=35) as res:
            require(res.status == expected, 'Unexpected API success status')
            return json.load(res)
    except urllib.error.HTTPError as err:
        # Never print a request body or credentials on failures.
        raise RuntimeError('API ' + method + ' ' + path + ' failed: HTTP ' + str(err.code)) from None

def wait_job(ack):
    for _ in range(120):
        j = call('GET', 'jobs/' + ack['job_id'])
        if j['status'] == 'succeeded':
            return
        if j['status'] == 'failed':
            raise RuntimeError('Native fixture job failed; inspect sanitized service logs')
        time.sleep(1)
    raise RuntimeError('Fixture job timeout')

def sql(statement):
    result = subprocess.run(['runuser', '-u', 'hostingpanel', '--', 'psql', '-X', '-v', 'ON_ERROR_STOP=1', '-At',
        'postgresql:///hosting_panel?host=/var/run/postgresql&user=hostingpanel', '-c', statement], capture_output=True, text=True)
    require(result.returncode == 0, 'Controlled fixture SQL failed')
    return result.stdout.strip()

class LocalIMAP(imaplib.IMAP4_SSL):
    def _create_socket(self, timeout):
        raw = socket.create_connection(('127.0.0.1', self.port), timeout)
        return ssl.create_default_context().wrap_socket(raw, server_hostname=HOST)

def login(port, secret):
    client = LocalIMAP(HOST, port, timeout=8)
    client.login('info@' + domain, secret)
    return client

def denied(port, secret):
    client = None
    try:
        client = login(port, secret)
    except (imaplib.IMAP4.error, OSError, EOFError):
        return
    finally:
        if client:
            try: client.logout()
            except (imaplib.IMAP4.error, OSError, EOFError): pass
    raise RuntimeError('Unexpected successful mailbox authentication')

def closed(client):
    try:
        client.noop()
    except (imaplib.IMAP4.error, OSError, EOFError):
        return
    raise RuntimeError('Old IMAP connection survived a stop/reset')

def smtp_closed():
    with smtplib.SMTP('127.0.0.1', 25, timeout=5) as smtp:
        smtp.ehlo('native-fixture.invalid')
        require(not smtp.has_extn('auth'), 'Public SMTP AUTH enabled unexpectedly')
        smtp.mail('fixture@example.invalid')
        code, _ = smtp.rcpt('info@' + domain)
        require(code == 554, 'Public SMTP no longer rejects recipient')

try:
    smtp_closed()
    ack = call('POST', 'hosting-accounts', {'username': name, 'email': 'fixture@example.invalid', 'hostname': domain, 'plan_name': 'basic'}, 202)
    aid = ack['account_id']
    require(bool(re.fullmatch('host_[0-9a-f]{24}', aid)), 'Unexpected fixture account ID')
    wait_job(ack)
    base = 'hosting-accounts/' + aid
    wait_job(call('POST', base + '/runtime', {'runtime': 'php', 'runtime_version': '8.3'}, 202))
    d = call('POST', base + '/mail-domains', {'hostname': domain}, 201)['mail_domain']
    require(bool(re.fullmatch('maildom_[0-9a-f]{24}', d['id'])), 'Unexpected mail domain ID')
    # Controlled positive fixture only: never call this a real public DNS verification.
    sql("UPDATE hosting_mail_domains m SET state='verified',verified_at=clock_timestamp(),verification_expires_at=clock_timestamp()+interval '15 minutes' WHERE m.id='" + d['id'] + "' AND m.account_id='" + aid + "' AND EXISTS(SELECT 1 FROM accounts a WHERE a.id=m.account_id AND a.hostname='" + domain + "')")
    wait_job(call('POST', base + '/mailboxes', {'mail_domain_id': d['id'], 'local_part': 'info', 'password': password}, 202))
    state = call('GET', base + '/mailboxes')
    require(state.get('applied', {}).get('running') and state['port'] >= 40000, 'Native mailbox did not become active')
    port = state['port']
    box = state['data'][0]
    mailbox = ROOT / name / 'mail' / box['id']
    require(mailbox.stat().st_uid == (ROOT / name / 'public_html').stat().st_uid, 'Mailbox is outside account UID quota')
    unit = 'hosting-native-mail-' + name + '.service'
    require(subprocess.check_output(['systemctl', 'show', unit, '-p', 'Slice', '--value'], text=True).strip() == 'hosting-native-' + name + '.slice', 'Wrong mailbox cgroup slice')
    app = 'hosting-native-app-' + name + '.service'
    pid = subprocess.check_output(['systemctl', 'show', app, '-p', 'MainPID', '--value'], text=True).strip()
    require(pid.isdigit() and int(pid) > 0, 'Fixture PHP runtime is not active')
    probe = subprocess.run(['nsenter', '-t', pid, '-m', '--', 'runuser', '-u', 'hp_' + name, '--', 'test', '-r', str(mailbox)], capture_output=True)
    require(probe.returncode == 1, 'PHP service namespace exposes newly created Maildir')
    print('PASS 1: API provisioning, controlled .test proof, native loopback IMAPS, shared UID quota', flush=True)
    denied(port, secrets.token_urlsafe(24))
    client = login(port, password)
    with smtplib.LMTP('/run/hosting-native-mail/' + name + '/lmtp', timeout=8) as lmtp:
        result = lmtp.sendmail('fixture@example.invalid', ['info@' + domain],
            'From: fixture@example.invalid\r\nTo: info@' + domain + '\r\nSubject: Native local-only fixture\r\n\r\nSynthetic local LMTP message.\r\n')
        require(not result, 'LMTP rejected controlled local message')
    require(client.select('INBOX')[0] == 'OK', 'Cannot open inbox')
    status, messages = client.search(None, 'ALL')
    require(status == 'OK' and messages[0].strip(), 'Local message not visible in IMAP')
    print('PASS 2: wrong password denied, root-local LMTP delivery and IMAPS inbox read', flush=True)
    wait_job(call('POST', base + '/mailboxes/' + box['id'] + '/password', {'expected_revision': box['revision'], 'password': password2}, 202))
    closed(client)
    denied(port, password)
    client = login(port, password2)
    print('PASS 3: password reset closes existing sessions and invalidates old password', flush=True)
    wait_job(call('POST', base + '/suspend', {'reason': 'billing_suspended'}, 202))
    closed(client)
    denied(port, password2)
    wait_job(call('POST', base + '/unsuspend', {'reason': 'billing_suspended'}, 202))
    client = login(port, password2)
    print('PASS 4: hosting suspend/unsuspend controls native mailbox sessions', flush=True)
    sql("UPDATE hosting_mail_domains SET verified_at=clock_timestamp(),verification_expires_at=clock_timestamp()+interval '15 seconds' WHERE id='" + d['id'] + "' AND account_id='" + aid + "'")
    wait_job(call('POST', base + '/reconcile', {}, 202))
    # The absolute timer must stop the instance without relying on API/worker availability.
    client = login(port, password2)
    subprocess.run(['systemctl', 'stop', 'hosting-panel'], check=True)
    try:
        time.sleep(17)
        closed(client)
        denied(port, password2)
        require(subprocess.run(['/opt/hosting-native/bin/hosting-agent', '--mail-guard', name], capture_output=True).returncode != 0, 'Expired proof passed native startup guard')
    finally:
        subprocess.run(['systemctl', 'start', 'hosting-panel'], check=True)
        for _ in range(15):
            try:
                call('GET', base)
                break
            except (OSError, RuntimeError):
                time.sleep(1)
    print('PASS 5: absolute ownership deadline closes sessions and startup guard denies expired proof', flush=True)
    for _ in range(20):
        if call('GET', base)['lifecycle'] != 'provisioning': break
        time.sleep(1)
    state = call('GET', base + '/mailboxes')
    box = state['data'][0]
    wait_job(call('DELETE', base + '/mailboxes/' + box['id'], {'expected_revision': box['revision']}, 202))
    require(not mailbox.exists(), 'Deleted mailbox data remains')
    smtp_closed()
    require(subprocess.check_output(['postqueue', '-j'], text=True).strip() == '', 'Unexpected Postfix queue entries')
    print('PASS 6: mailbox purge with expired proof; public Postfix remains reject-all, queue empty', flush=True)
finally:
    if aid:
        base = 'hosting-accounts/' + aid
        for _ in range(120):
            a = call('GET', base)
            if a['lifecycle'] != 'provisioning': break
            time.sleep(1)
        wait_job(call('DELETE', base, {}, 202))
        require(not (ROOT / name).exists(), 'Fixture account directory remains')
        print('CLEANUP PASS: fixture hosting and native resources removed', flush=True)
