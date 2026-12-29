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

try:
    name='smtpr'+secrets.token_hex(4);domain=name+'.smoke.test'
    ack=call('POST','hosting-accounts',{'username':name,'email':'fixture@example.invalid','hostname':domain,'plan_name':'basic'},202)
    aid=ack['account_id'];wait_job(ack);base='hosting-accounts/'+aid
    d=call('POST',base+'/mail-domains',{'hostname':domain},201)['mail_domain']
    require(re.fullmatch(r'maildom_[0-9a-f]{24}',d['id']) is not None,'Unexpected mail domain identity')
    sql("UPDATE hosting_mail_domains SET state='verified',verified_at=clock_timestamp(),verification_expires_at=clock_timestamp()+interval '15 minutes' WHERE id='"+d['id']+"' AND account_id='"+aid+"'")
    wait_job(call('POST',base+'/mailboxes',{'mail_domain_id':d['id'],'local_part':'info','password':password},202))
    address='info@'+domain
    rcpt(address,[554],25)
    rcpt('unknown@'+domain,[550])
    rcpt('info+tag@'+domain,[550])
    rcpt('probe@example.net',[554])
    rcpt('root@localhost',[504,550,554])
    rcpt(address,[250])
    print('PASS 1: public25 reject-all; staging exact mailbox, no unknown/plus-address/relay/AUTH',flush=True)
    with smtp() as client:
        result=client.sendmail('fixture@example.invalid',[address],
            'From: fixture@example.invalid\r\nTo: '+address+'\r\nSubject: Local staged SMTP fixture\r\nMessage-ID: <'+name+'@fixture.invalid>\r\n\r\nSynthetic staged SMTP message.\r\n')
        require(not result,'SMTP rejected valid fixture')
    state=call('GET',base+'/mailboxes');port=state['port']
    client=login(port,password)
    for _ in range(25):
        client.select('INBOX');status,messages=client.search(None,'ALL')
        if status=='OK' and messages[0].strip():break
        time.sleep(1)
    require(status=='OK' and messages[0].strip(),'SMTP message not delivered to IMAPS inbox')
    client.logout()
    print('PASS 2: verified TLS SMTP DATA -> Postfix queue -> native LMTP -> IMAPS inbox',flush=True)
    wait_job(call('POST',base+'/suspend',{'reason':'billing_suspended'},202))
    rcpt(address,[450,451])
    wait_job(call('POST',base+'/unsuspend',{'reason':'billing_suspended'},202))
    rcpt(address,[250])
    print('PASS 3: suspend defers recipient, unsuspend restores eligibility',flush=True)
    hook('stop')
    try:
        rcpt(address,[450,451])
    finally:
        subprocess.run(['systemctl','start','hosting-mail-router.socket'],check=True)
    rcpt(address,[250])
    print('PASS 4: router outage fails closed and recovers via socket activation',flush=True)
    # Kernel EDQUOT uses only the owned fixture UID and its managed tmp directory.
    fill=ROOT/name/'tmp'/'smtp-quota-fixture'
    try:
        outcome=subprocess.run(['runuser','-u','hp_'+name,'--','dd','if=/dev/zero','of='+str(fill),'bs=1M','count=160','status=none'],capture_output=True)
        require(outcome.returncode!=0 and b'Disk quota exceeded' in outcome.stderr,'Fixture did not hit kernel quota')
        for _ in range(30):
            current=call('GET',base)
            if 'disk_over_limit' in current['restrictions'] and current['lifecycle']=='ready':break
            time.sleep(1)
        require('disk_over_limit' in current['restrictions'],'Quota monitor did not block account')
        rcpt(address,[450,451])
    finally:
        fill.unlink(missing_ok=True)
    for _ in range(30):
        current=call('GET',base)
        if not current['restrictions'] and current['lifecycle']=='ready':break
        time.sleep(1)
    require(not current['restrictions'] and current['lifecycle']=='ready','Quota recovery did not finish')
    rcpt(address,[250])
    print('PASS 5: aggregate kernel quota defers SMTP and resumes after fixture data removal',flush=True)
    rotation=call('POST',base+'/mail-domains/'+d['id']+'/challenge',{'expected_revision':d['revision']})
    wait_job(rotation)
    rcpt(address,[450,451,554])
    print('PASS 6: revoked ownership rejects/defer recipient; no external delivery enabled',flush=True)
    for _ in range(20):
        if subprocess.check_output(['postqueue','-j'],text=True).strip()=='':break
        time.sleep(1)
    require(subprocess.check_output(['postqueue','-j'],text=True).strip()=='','Unexpected queued mail; preserve for operator inspection')
finally:
    subprocess.run(['systemctl','start','hosting-mail-router.socket'],check=True)
    if aid:
        for _ in range(120):
            if call('GET','hosting-accounts/'+aid)['lifecycle']!='provisioning':break
            time.sleep(1)
        wait_job(call('DELETE','hosting-accounts/'+aid,{},202))
        require(not (ROOT/name).exists(),'SMTP fixture resources remain')
        print('CLEANUP PASS: owned hosting, mailbox data and temporary quota fill removed',flush=True)
