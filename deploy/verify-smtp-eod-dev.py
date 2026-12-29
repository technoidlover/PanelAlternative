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

fixtures=[]
runid=secrets.token_hex(8)
locker=None

def identity(phase):return '<native-eod-'+runid+'-'+phase+'@fixture.invalid>'

def begin(recipients):
    client=smtp()
    require(client.mail('fixture@example.invalid')[0]==250,'MAIL failed')
    for address in recipients:require(client.rcpt(address)[0]==250,'Expected eligible RCPT was rejected')
    require(client.docmd('DATA')[0]==354,'DATA was not opened')
    return client

def finish(client,phase,expected):
    body='From: fixture@example.invalid\r\nSubject: Native EOD fixture '+phase+'\r\nMessage-ID: '+identity(phase)+'\r\n\r\nSynthetic local-only EOD fixture.\r\n.\r\n'
    client.send(body.encode('ascii'))
    code,_=client.getreply()
    try:require(code in expected,'Unexpected EOD reply '+str(code)+' for '+phase)
    finally:client.close()

def assert_mail(box,phase,present):
    client=LocalIMAP(HOST,box['port'],timeout=8);client.login(box['address'],box['password'])
    try:
        attempts=20 if present else 3
        found=False
        for _ in range(attempts):
            client.select('INBOX');status,data=client.search(None,'HEADER','Message-ID',identity(phase))
            require(status=='OK','IMAP query failed');found=bool(data[0].strip())
            if found:break
            time.sleep(0.3 if not present else 1)
        require(found==present,'Unexpected delivery result for '+phase)
    finally:client.logout()

def restore_proof(fixture):
    sql("UPDATE hosting_mail_domains SET state='verified',verified_at=clock_timestamp(),verification_expires_at=clock_timestamp()+interval '15 minutes' WHERE id='"+fixture['mail_domain']['id']+"' AND account_id='"+fixture['id']+"'")
    wait_job(call('POST','hosting-accounts/'+fixture['id']+'/reconcile',{},202))

def release_lock():
    global locker
    if locker is not None:
        locker.communicate(timeout=14);require(locker.returncode==0,'Controlled DB lock did not release');locker=None

try:
    require(subprocess.check_output(['postqueue','-j'],text=True).strip()=='','Require empty queue before EOD fixtures')
    for index in range(2):
        name='eodv'+secrets.token_hex(4);domain=name+'.smoke.test';pw=secrets.token_urlsafe(24)
        ack=call('POST','hosting-accounts',{'username':name,'email':'fixture@example.invalid','hostname':domain,'plan_name':'basic'},202)
        fixture={'id':ack['account_id'],'username':name,'domain':domain,'boxes':[]};fixtures.append(fixture)
        wait_job(ack);base='hosting-accounts/'+fixture['id']
        md=call('POST',base+'/mail-domains',{'hostname':domain},201)['mail_domain'];fixture['mail_domain']=md
        # Controlled .smoke.test proof, never a claim of public DNS ownership verification.
        restore_proof(fixture)
        for local in (['info','other'] if index==0 else ['info']):
            wait_job(call('POST',base+'/mailboxes',{'mail_domain_id':md['id'],'local_part':local,'password':pw},202))
            state=call('GET',base+'/mailboxes');box=next(row for row in state['data'] if row['local_part']==local)
            fixture['boxes'].append({'address':local+'@'+domain,'port':state['port'],'password':pw,'id':box['id']})
    first,second=fixtures;one,other=first['boxes'];two=second['boxes'][0]
    finish(begin([one['address']]),'single',[250]);assert_mail(one,'single',True)
    finish(begin([one['address'],other['address'],two['address']]),'multi',[250])
    for box in [one,other,two]:assert_mail(box,'multi',True)
    finish(begin([one['address'],one['address']]),'duplicate',[250]);assert_mail(one,'duplicate',True)
    client=smtp();require(not client.has_extn('chunking'),'Untested BDAT path remains advertised');client.mail('fixture@example.invalid');require(client.rcpt(one['address'])[0]==250,'BDAT setup RCPT failed');bdat_code,_=client.docmd('BDAT','0 LAST');require(500<=bdat_code<600,'BDAT command was not disabled: '+str(bdat_code));client.close()
    client=smtp();require(client.mail('')[0]==250,'Null sender rejected');require(client.rcpt(one['address'])[0]==250,'Null sender RCPT failed');require(client.docmd('DATA')[0]==354,'Null sender DATA failed');finish(client,'null-sender',[250]);assert_mail(one,'null-sender',True)
    client=smtp();client.mail('fixture@example.invalid');require(client.rcpt(one['address'])[0]==250,'RSET setup RCPT failed');client.rset();client.mail('fixture@example.invalid');require(client.rcpt(two['address'])[0]==250,'Post-RSET RCPT failed');require(client.docmd('DATA')[0]==354,'RSET DATA failed');finish(client,'rset',[250]);assert_mail(two,'rset',True);assert_mail(one,'rset',False)
    print('PASS 1: single/multi/duplicate RCPT and RSET transactions deliver with verified TLS and IMAPS',flush=True)
    print('PASS protocol: null sender accepted through EOD; CHUNKING/BDAT disabled',flush=True)
    if '--protocol-only' in __import__('sys').argv:raise SystemExit(0)
    client=begin([one['address'],two['address']])
    wait_job(call('POST','hosting-accounts/'+first['id']+'/suspend',{'reason':'billing_suspended'},202))
    finish(client,'suspend-multi',[451]);assert_mail(two,'suspend-multi',False)
    wait_job(call('POST','hosting-accounts/'+first['id']+'/unsuspend',{'reason':'billing_suspended'},202))
    assert_mail(one,'suspend-multi',False)
    print('PASS 2: suspend during DATA rejects entire multi-hosting message without partial delivery',flush=True)
    client=begin([one['address']])
    response=call('POST','hosting-accounts/'+first['id']+'/mail-domains/'+first['mail_domain']['id']+'/challenge',{'expected_revision':first['mail_domain']['revision']})
    wait_job(response);finish(client,'revoke',[451]);restore_proof(first);assert_mail(one,'revoke',False)
    sql("UPDATE hosting_mail_domains SET verified_at=clock_timestamp(),verification_expires_at=clock_timestamp()+interval '4 seconds' WHERE id='"+first['mail_domain']['id']+"' AND account_id='"+first['id']+"'")
    client=begin([one['address']]);time.sleep(5);finish(client,'expire',[451]);restore_proof(first);assert_mail(one,'expire',False)
    print('PASS 3: proof rotation and expiry after accepted RCPT are rejected at EOD',flush=True)
    client=begin([one['address']]);subprocess.run(['systemctl','restart','hosting-mail-policy.service'],check=True);finish(client,'restart',[451]);assert_mail(one,'restart',False)
    finish(begin([one['address']]),'restart-recovery',[250]);assert_mail(one,'restart-recovery',True)
    client=begin([one['address']]);subprocess.run(['systemctl','stop','hosting-mail-policy.socket','hosting-mail-policy.service'],check=True)
    try:finish(client,'outage',[451])
    finally:subprocess.run(['systemctl','start','hosting-mail-policy.socket'],check=True)
    assert_mail(one,'outage',False);finish(begin([one['address']]),'outage-recovery',[250]);assert_mail(one,'outage-recovery',True)
    print('PASS 4: policy state loss/restart/outage fail closed at EOD, fresh transactions recover',flush=True)
    client=begin([one['address']])
    statement="SET application_name='hosting-eod-lock-fixture';BEGIN; SET LOCAL lock_timeout='2s';LOCK TABLE hosting_mail_domains IN ACCESS EXCLUSIVE MODE;SELECT pg_sleep(8);ROLLBACK;"
    locker=subprocess.Popen(['runuser','-u','hostingpanel','--','psql','-X','-v','ON_ERROR_STOP=1','hosting_panel','-Atc',statement],stdout=subprocess.PIPE,stderr=subprocess.PIPE)
    for _ in range(20):
        if sql("SELECT count(*) FROM pg_locks l JOIN pg_stat_activity a ON a.pid=l.pid WHERE a.application_name='hosting-eod-lock-fixture' AND l.relation='hosting_mail_domains'::regclass AND l.mode='AccessExclusiveLock' AND l.granted")=='1':break
        time.sleep(0.1)
    else:raise RuntimeError('Controlled EOD lock not acquired')
    finish(client,'database-timeout',[451]);release_lock();assert_mail(one,'database-timeout',False)
    finish(begin([one['address']]),'database-recovery',[250]);assert_mail(one,'database-recovery',True)
    print('PASS 5: EOD query timeout rejects before acceptance and recovers after lock release',flush=True)
    client=begin([other['address']]);state=call('GET','hosting-accounts/'+first['id']+'/mailboxes');box=next(b for b in state['data'] if b['id']==other['id'])
    wait_job(call('DELETE','hosting-accounts/'+first['id']+'/mailboxes/'+box['id'],{'expected_revision':box['revision']},202));finish(client,'mailbox-delete',[451]);assert_mail(one,'mailbox-delete',False)
    rcpt(one['address'],[554],25)
    require(subprocess.check_output(['postqueue','-j'],text=True).strip()=='','Rejected EOD fixtures left queued mail; preserve for inspection')
    print('PASS 6: deleted recipient rejected at EOD; public25 remains reject-all and queue is empty',flush=True)
finally:
    release_lock()
    subprocess.run(['systemctl','start','hosting-mail-policy.socket'],check=True)
    for fixture in reversed(fixtures):
        for _ in range(120):
            if call('GET','hosting-accounts/'+fixture['id'])['lifecycle']!='provisioning':break
            time.sleep(1)
        wait_job(call('DELETE','hosting-accounts/'+fixture['id'],{},202));require(not (ROOT/fixture['username']).exists(),'EOD fixture resources remain')
    print('CLEANUP PASS: owned EOD fixtures removed',flush=True)
