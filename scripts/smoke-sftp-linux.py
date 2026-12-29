#!/usr/bin/env python3
"""Dev-only native SFTP verification; generates and cleans its own fixtures."""
import base64
import hashlib
import importlib.util
import json
import os
import pathlib
import pwd
import secrets
import subprocess
import tempfile
import time
import urllib.parse

spec = importlib.util.spec_from_file_location('quota_helpers', pathlib.Path(__file__).with_name('smoke-quota-linux.py'))
q = importlib.util.module_from_spec(spec)
spec.loader.exec_module(q)
request = q.request
root = pathlib.Path('/srv/hosting-native/accounts')
created = []
checks = []
api_keys = []
plan = 'sfplan_' + secrets.token_hex(5)
processes = []
plan_created = False

def check(label):
    checks.append(label)
    print('PASS ' + label, flush=True)

def cmd(*args, timeout=30):
    return subprocess.run(args, capture_output=True, text=True, timeout=timeout)

def psql(sql):
    p = cmd('runuser','-u','hostingpanel','--','psql','-X','hosting_panel','-v','ON_ERROR_STOP=1','-Atc',sql)
    assert p.returncode == 0, 'operator fixture SQL failed'
    return p.stdout.strip()

def wait_idle(aid):
    deadline = time.monotonic()+180
    while True:
        rows = request('GET','/api/v1/jobs?account_id='+aid)['data']
        if not any(j['status'] in ('queued','running') for j in rows): return
        assert time.monotonic()<deadline, 'fixture stayed busy'
        time.sleep(1)

def mutation(path, body=None, method='POST'):
    aid = path.split('/')[4]
    wait_idle(aid)
    r = request(method,path,body,idem=secrets.token_hex(12),expected=202)
    deadline = time.monotonic()+180
    while True:
        job = request('GET','/api/v1/jobs/'+r['job_id'])
        if job['status']=='succeeded': return r
        assert job['status']!='failed', 'native job failed; consult operator journal: '+r['job_id']
        assert time.monotonic()<deadline, 'native job timed out'
        time.sleep(1)

def sftp_state(aid, running=None):
    deadline=time.monotonic()+45
    while True:
        r=request('GET',f'/api/v1/hosting-accounts/{aid}/sftp')
        if running is None or r.get('applied',{}).get('running')==running: return r
        assert time.monotonic()<deadline, 'SFTP did not reach requested native state'
        time.sleep(1)

def guard_delete(aid,name,expected=200,version=None):
    rows=request('GET',f'/api/v1/hosting-accounts/{aid}/files?area=app')['data']
    entry=next(e for e in rows if e['name']==name)
    query=urllib.parse.urlencode({'area':'app','path':name,'expected_version':version or entry['version']})
    return request('DELETE',f'/api/v1/hosting-accounts/{aid}/files?'+query,expected=expected)

def ssh_args(state,key,known):
    return ['-i',str(key),'-p',str(state['port']),'-oBatchMode=yes','-oIdentitiesOnly=yes',
            '-oStrictHostKeyChecking=yes','-oUserKnownHostsFile='+str(known),'-oConnectTimeout=5']

def transfer(state,key,known,batch,ok=True,limit=None,background=False):
    args=['sftp','-q','-b','-','-i',str(key),'-P',str(state['port']),'-oBatchMode=yes',
          '-oIdentitiesOnly=yes','-oStrictHostKeyChecking=yes','-oUserKnownHostsFile='+str(known),'-oConnectTimeout=5']
    if limit: args+=['-l',str(limit)]
    args += [state['username']+'@127.0.0.1']
    p=subprocess.Popen(args,stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True)
    if background:
        p.stdin.write(batch+'\n');p.stdin.close();p.stdin=None
        processes.append(p)
        time.sleep(0.6)
        assert p.poll() is None, 'expected live transfer'
        return p
    out,err=p.communicate(batch+'\n',timeout=90)
    assert (p.returncode==0)==ok, 'unexpected SFTP result: '+err[:300]
    return out

def await_closed(p):
    p.wait(timeout=12)
    assert p.returncode!=0, 'revoked transfer completed unexpectedly'

def quota_flag(aid, expected):
    deadline=time.monotonic()+60
    while True:
        a=request('GET','/api/v1/hosting-accounts/'+aid)
        if ('disk_over_limit' in a['restrictions'])==expected and a['lifecycle']=='ready': return a
        assert time.monotonic()<deadline, 'quota policy did not settle'
        time.sleep(1)

def main():
    global plan_created
    before={p:hashlib.sha256(pathlib.Path(p).read_bytes()).hexdigest() for p in ['/etc/ssh/sshd_config','/etc/pam.d/sshd']}
    psql(f"INSERT INTO plans(name,cpu_percent,memory_bytes,tasks_max,disk_bytes,inodes) VALUES('{plan}',100,268435456,64,16777216,8192)")
    plan_created = True
    with tempfile.TemporaryDirectory(prefix='hn-sftp-smoke-') as temp:
        temp=pathlib.Path(temp)
        keys=[]
        for label in ('a','a2','b'):
            path=temp/label
            p=cmd('ssh-keygen','-q','-t','ed25519','-N','','-f',str(path));assert p.returncode==0
            keys.append(path)
        for label in ('a','b'):
            username='sfp'+secrets.token_hex(5)+label
            r=request('POST','/api/v1/hosting-accounts',{'username':username,'email':'sftp-smoke@example.test',
                'hostname':username+'.example.test','plan_name':'basic'},idem=secrets.token_hex(12),expected=202)
            created.append((r['account_id'],username))
            wait_idle(r['account_id'])
        aid,user=created[0];bid,other=created[1]
        mutation(f'/api/v1/hosting-accounts/{aid}/change-plan',{'plan_name':plan})
        states=[]; key_ids=[]
        for (account,username),key in zip(created,(keys[0],keys[2])):
            ep=f'/api/v1/hosting-accounts/{account}/sftp'
            mutation(ep+'/keys',{'name':'fixture','public_key':key.with_suffix('.pub').read_text()})
            initial=sftp_state(account)
            assert not initial['enabled'] and initial['port']==0
            key_ids.append(initial['keys'][0]['id'])
            mutation(ep,{'enabled':True})
            state=sftp_state(account,True)
            assert state['username']=='hp_'+username and state['port']>=30000
            states.append(state)
        a,b=states
        assert a['port']!=b['port'] and a['applied']['host_fingerprint']!=b['applied']['host_fingerprint']
        known=temp/'known_hosts'
        known.write_text(''.join(f"[127.0.0.1]:{s['port']} {s['applied']['host_public_key']}\n" for s in states))
        check('two native SFTP instances, independent ports/hostkeys and pinned known_hosts')
        source=temp/'large.bin';source.write_bytes(b'Z'*(12*1024*1024))
        output=temp/'roundtrip.bin'
        transfer(a,keys[0],known,f'put {source} /app/upload.bin\nget /app/upload.bin {output}')
        assert hashlib.sha256(source.read_bytes()).digest()==hashlib.sha256(output.read_bytes()).digest()
        u=pwd.getpwnam('hp_'+user)
        assert (root/user/'app/upload.bin').stat().st_uid==u.pw_uid
        usage=request('GET',f'/api/v1/hosting-accounts/{aid}/usage');assert usage['disk_used_bytes']>=source.stat().st_size
        request('GET',f'/api/v1/hosting-accounts/{aid}/files/content?area=app&path=upload.bin',expected=413)
        old=next(e for e in request('GET',f'/api/v1/hosting-accounts/{aid}/files?area=app')['data'] if e['name']=='upload.bin')['version']
        source.write_bytes(b'Y'*(12*1024*1024));transfer(a,keys[0],known,f'put {source} /app/upload.bin')
        guard_delete(aid,'upload.bin',expected=409,version=old)
        check('12MiB SFTP roundtrip, UID/kernel usage and stale large-file delete protection')
        listing=transfer(a,keys[0],known,'ls -1 /')
        assert all('/'+d in listing for d in ['public_html','app','private','tmp'])
        for batch in ['ls /../../etc/hosting-native','get /etc/passwd '+str(temp/'outside'),
                      'ln /app/upload.bin /app/hard.bin','ln -s /app/upload.bin /app/sym.bin']:
            transfer(a,keys[0],known,batch,ok=False)
        transfer(b,keys[0],known,'pwd',ok=False)
        for options in [[],['-oPreferredAuthentications=password','-oPubkeyAuthentication=no','-oNumberOfPasswordPrompts=0']]:
            p=cmd('ssh',*ssh_args(a,keys[0],known),*options,'-T',a['username']+'@127.0.0.1','echo SFTP_EXEC_MUST_NOT_RUN',timeout=8)
            assert p.returncode!=0 and 'SFTP_EXEC_MUST_NOT_RUN' not in p.stdout
        p=cmd('ssh',*ssh_args(a,keys[0],known),'-oExitOnForwardFailure=yes','-N','-R','0:127.0.0.1:22',a['username']+'@127.0.0.1',timeout=8)
        assert p.returncode!=0
        check('chroot traversal, shell/password/forwarding, cross-key, symlink and hardlink denied')
        live=transfer(a,keys[0],known,f'put {source} /app/inflight.bin',limit=512,background=True)
        children=[]
        for p in pathlib.Path('/proc').iterdir():
            try:
                if p.name.isdigit() and p.stat().st_uid==u.pw_uid: children.append((p/'cgroup').read_text())
            except FileNotFoundError: pass
        assert children and all('hosting-native-'+user+'.slice/hosting-native-sftp-'+user+'.service' in cg for cg in children)
        mutation(f'/api/v1/hosting-accounts/{aid}/sftp/keys/{key_ids[0]}',method='DELETE')
        await_closed(live)
        assert not sftp_state(aid,False)['enabled']
        mutation(f'/api/v1/hosting-accounts/{aid}/sftp/keys',{'name':'replacement','public_key':keys[1].with_suffix('.pub').read_text()})
        mutation(f'/api/v1/hosting-accounts/{aid}/sftp',{'enabled':True})
        again=sftp_state(aid,True)
        assert again['port']==a['port'] and again['applied']['host_fingerprint']==a['applied']['host_fingerprint']
        transfer(a,keys[0],known,'pwd',ok=False);transfer(a,keys[1],known,'pwd')
        check('actual child cgroup and revocation drops in-flight transfer; hostkey/port stable')
        for row in request('GET',f'/api/v1/hosting-accounts/{aid}/files?area=app')['data']:
            if row['name']=='inflight.bin':guard_delete(aid,row['name'])
        live=transfer(a,keys[1],known,f'put {source} /app/disable.bin',limit=512,background=True)
        mutation(f'/api/v1/hosting-accounts/{aid}/sftp',{'enabled':False});await_closed(live)
        mutation(f'/api/v1/hosting-accounts/{aid}/sftp',{'enabled':True});sftp_state(aid,True)
        check('explicit disable terminates sessions and preserves enabled-again identity')
        source.write_bytes(b'Q'*(24*1024*1024))
        transfer(a,keys[1],known,f'put {source} /app/quota.bin',ok=False)
        quota_flag(aid,True);sftp_state(aid,False)
        mutation(f'/api/v1/hosting-accounts/{aid}/suspend',{'reason':'billing_suspended'})
        guard_delete(aid,'upload.bin')
        locked=quota_flag(aid,False);assert locked['restrictions']==['billing_suspended']
        sftp_state(aid,False)
        mutation(f'/api/v1/hosting-accounts/{aid}/unsuspend',{'reason':'billing_suspended'})
        sftp_state(aid,True);transfer(a,keys[1],known,'pwd')
        transfer(b,keys[2],known,'pwd')
        check('kernel quota stops SFTP; large-file panel deletion recovers without clearing billing lock')
        mutation(f'/api/v1/hosting-accounts/{aid}/change-plan',{'plan_name':'basic'})
        for account,username in created:
            mutation('/api/v1/hosting-accounts/'+account,method='DELETE')
            assert not (root/username).exists()
            assert not pathlib.Path('/etc/hosting-native-sftp',username).exists()
            assert not pathlib.Path('/srv/hosting-native/sftp-jails',username).exists()
            assert psql(f"SELECT count(*) FROM accounts WHERE id='{account}' AND sftp_port IS NULL AND sftp_enabled=false")=='1'
        check('account deletion cleans native sessions, jail/config/hostkeys and Linux user')
    assert before=={p:hashlib.sha256(pathlib.Path(p).read_bytes()).hexdigest() for p in before}
    check('main SSH configuration and PAM remain unchanged')

if __name__=='__main__':
    try:
        main()
    finally:
        for p in processes:
            if p.poll() is None:p.kill();p.wait()
        failures=[]
        for aid,user in created:
            try:
                wait_idle(aid)
                state=request('GET','/api/v1/hosting-accounts/'+aid)
                if state['lifecycle']!='deleted':
                    if state['plan_name']==plan:mutation(f'/api/v1/hosting-accounts/{aid}/change-plan',{'plan_name':'basic'})
                    mutation('/api/v1/hosting-accounts/'+aid,method='DELETE')
            except Exception: failures.append(aid)
        if not failures and plan_created: psql(f"DELETE FROM plans WHERE name='{plan}'")
        assert not failures,'fixture cleanup incomplete: '+','.join(failures)
    print(json.dumps({'status':'passed','checks':checks,'test_accounts_cleaned':len(created)},indent=2))
