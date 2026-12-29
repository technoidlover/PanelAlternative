#!/usr/bin/env python3
"""Root-only staged SMTP fixture; synthetic .test proof, no external delivery."""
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

def smtp(port=2525):
    client=smtplib.SMTP(timeout=12)
    client._host=HOST
    client.connect('127.0.0.1',port)
    client.ehlo('smtp-fixture.invalid')
    require(not client.has_extn('auth'),'Unexpected SMTP AUTH')
    client.starttls(context=ssl.create_default_context())
    client.ehlo('smtp-fixture.invalid')
    return client

def rcpt(address,expected,port=2525):
    with smtp(port) as client:
        require(client.mail('fixture@example.invalid')[0]==250,'SMTP sender rejected')
        code,_=client.rcpt(address)
        require(code in expected,'Unexpected SMTP recipient result '+str(code))
        client.rset()

def hook(action):
    subprocess.run(['systemctl',action,'hosting-mail-router.socket','hosting-mail-router.service'],check=True)

fixture=None
marker='<native-queue-'+secrets.token_hex(12)+'@fixture.invalid>'
try:
    require(subprocess.check_output(['postqueue','-j'],text=True).strip()=='','Queue must be empty before owned recovery fixture')
    name='eodq'+secrets.token_hex(4);domain=name+'.smoke.test'
    ack=call('POST','hosting-accounts',{'username':name,'email':'fixture@example.invalid','hostname':domain,'plan_name':'basic'},202)
    fixture={'id':ack['account_id'],'username':name};wait_job(ack);base='hosting-accounts/'+fixture['id']
    md=call('POST',base+'/mail-domains',{'hostname':domain},201)['mail_domain']
    sql("UPDATE hosting_mail_domains SET state='verified',verified_at=clock_timestamp(),verification_expires_at=clock_timestamp()+interval '15 minutes' WHERE id='"+md['id']+"' AND account_id='"+fixture['id']+"'")
    wait_job(call('POST',base+'/mailboxes',{'mail_domain_id':md['id'],'local_part':'info','password':password},202))
    port=call('GET',base+'/mailboxes')['port'];address='info@'+domain
    subprocess.run(['systemctl','stop','hosting-native-mail-'+name+'.service'],check=True)
    with smtp() as client:
        require(not client.sendmail('fixture@example.invalid',[address],
            'From: fixture@example.invalid\r\nTo: '+address+'\r\nSubject: Owned local queue recovery\r\nMessage-ID: '+marker+'\r\n\r\nSynthetic local-only recovery fixture.\r\n'),'Owned SMTP queue fixture rejected')
    selected=None
    for _ in range(20):
        rows=[json.loads(line) for line in subprocess.check_output(['postqueue','-j'],text=True).splitlines() if line]
        owned=[row for row in rows if row.get('sender')=='fixture@example.invalid' and [entry['address'] for entry in row.get('recipients',[])]==[address]]
        if len(owned)==1 and owned[0].get('queue_name')=='deferred':selected=owned[0];break
        time.sleep(0.5)
    require(selected is not None,'Expected owned deferred message missing')
    qid=selected['queue_id'];require(re.fullmatch(r'[A-Za-z0-9]{5,32}',qid) is not None,'Unsafe queue ID')
    headers=subprocess.check_output(['postcat','-q','-h',qid],text=True)
    require(marker in headers,'Queue identity does not match owned fixture')
    print('PASS accepted local message remains deferred during native LMTP outage',flush=True)
    wait_job(call('POST',base+'/reconcile',{},202))
    # Schedule only the exact owned queue ID; never flush or delete the global queue.
    subprocess.run(['postqueue','-i',qid],check=True)
    client=LocalIMAP(HOST,port,timeout=8);client.login(address,password)
    try:
        for _ in range(30):
            client.select('INBOX');status,data=client.search(None,'HEADER','Message-ID',marker)
            if status=='OK' and data[0].strip():break
            time.sleep(1)
        require(status=='OK' and data[0].strip(),'Deferred fixture did not reach restored mailbox')
    finally:client.logout()
    for _ in range(20):
        if not subprocess.check_output(['postqueue','-j'],text=True).strip():break
        time.sleep(0.5)
    require(not subprocess.check_output(['postqueue','-j'],text=True).strip(),'Queue did not drain after owned recovery')
    expected={'maximal_queue_lifetime':'1h','bounce_queue_lifetime':'1h','delay_warning_time':'0h','minimal_backoff_time':'60s','maximal_backoff_time':'300s','queue_run_delay':'60s','queue_minfree':'268435456'}
    for parameter,value in expected.items():require(subprocess.check_output(['postconf','-h',parameter],text=True).strip()==value,'Queue policy mismatch '+parameter)
    probe=subprocess.run(['runuser','-u','nobody','--','python3','-c',"import socket;s=socket.socket(socket.AF_UNIX);s.connect('/run/hosting-native-smtp/policy')"],capture_output=True)
    require(probe.returncode!=0 and b'PermissionError' in probe.stderr,'Unprivileged UID reached policy socket')
    print('PASS targeted queue recovery delivers to IMAPS, queue drains, lifetime/backoff/free-space config and policy socket boundary verified',flush=True)
finally:
    if fixture:
        for _ in range(120):
            if call('GET','hosting-accounts/'+fixture['id'])['lifecycle']!='provisioning':break
            time.sleep(1)
        wait_job(call('DELETE','hosting-accounts/'+fixture['id'],{},202));require(not (ROOT/fixture['username']).exists(),'Queue recovery fixture remains')
    print('CLEANUP PASS: owned queue recovery fixture removed; no queue-wide flush or deletion',flush=True)
