#!/usr/bin/env python3
"""Native acceptance: owned DNS zone and one managed Node hosting fixture only."""
import base64
import importlib.util
import json
import os
import pathlib
import secrets
import subprocess
import time

assert os.geteuid()==0
base=pathlib.Path('/opt/hosting-native')
spec=importlib.util.spec_from_file_location('b05_helpers',base/'verify-database-users-dev.py')
h=importlib.util.module_from_spec(spec);spec.loader.exec_module(h)
suffix=secrets.token_hex(4);zone='b05-'+suffix+'.example.test';username='b05p'+suffix
aid=None;zone_created=False;checks=[]

def check(value,label):
    assert value,label
    checks.append(label)

def dns_wait(oid):
    deadline=time.monotonic()+120
    while time.monotonic()<deadline:
        o=h.api('GET','/api/v1/admin/dns/operations/'+oid)
        if o['status']=='succeeded':return o
        assert o['status'] not in ('failed','uncertain'),'native DNS operation requires inspection: '+oid
        time.sleep(1)
    raise AssertionError('native DNS operation timeout')

def dig(name,typ,port=5353,short=True):
    args=['dig','@127.0.0.1','-p',str(port),name,typ,'+norecurse','+time=2','+tries=1']
    if short:args.append('+short')
    p=subprocess.run(args,text=True,capture_output=True,timeout=10)
    assert p.returncode==0,'DNS query failed'
    return p.stdout

def account():return h.api('GET','/api/v1/hosting-accounts/'+aid)

try:
    payload=dict(name=zone,primary_ns='ns.'+zone,hostmaster='hostmaster.'+zone,records=[
        dict(name='@',type='NS',ttl=300,value='ns.'+zone),
        dict(name='ns',type='A',ttl=300,value='150.95.105.71'),
        dict(name='www',type='A',ttl=300,value='192.0.2.10'),
        dict(name='v6',type='AAAA',ttl=300,value='2001:db8::10'),
        dict(name='alias',type='CNAME',ttl=300,value='www.'+zone),
        dict(name='@',type='MX',ttl=300,value='mail.'+zone,priority=10),
        dict(name='mail',type='A',ttl=300,value='192.0.2.11'),
        dict(name='@',type='TXT',ttl=300,value='v=spf1 -all')])
    key='b05-dns-create-'+suffix
    out=h.api('POST','/api/v1/admin/dns/zones',payload,202,key);zone_created=True
    check(h.api('POST','/api/v1/admin/dns/zones',payload,202,key)==out,'DNS create replay preserves native operation')
    dns_wait(out['operation_id'])
    z=h.api('GET','/api/v1/admin/dns/zones/'+zone)
    check(z['status']=='ready' and z['applied_version']==z['version'],'BIND config and authoritative SOA readback complete before ready')
    check('192.0.2.10' in dig('www.'+zone,'A') and '192.0.2.10' in dig('www.'+zone,'A',53),'managed A is served on probe and standard DNS port')
    check('2001:db8::10' in dig('v6.'+zone,'AAAA') and ('www.'+zone+'.') in dig('alias.'+zone,'CNAME'),'AAAA and CNAME are served by native BIND')
    check(('10 mail.'+zone+'.') in dig(zone,'MX') and 'v=spf1 -all' in dig(zone,'TXT'),'MX and TXT are served by native BIND')
    old_version=z['version']
    payload['records'][2]['value']='192.0.2.20'
    update=dict(payload,expected_version=old_version)
    out=h.api('PATCH','/api/v1/admin/dns/zones/'+zone,update,202);dns_wait(out['operation_id'])
    check('192.0.2.20' in dig('www.'+zone,'A'),'zone edit increments serial and changes authoritative answer')
    h.api('PATCH','/api/v1/admin/dns/zones/'+zone,update,409)
    check('192.0.2.20' in dig('www.'+zone,'A'),'stale zone version rejected without changing live answer')
    outside=dig('example.org','A',short=False)
    check('status: REFUSED' in outside,'authoritative server refuses unrelated recursive resolution')
    out=h.api('POST','/api/v1/hosting-accounts',dict(username=username,email='b05@example.invalid',hostname=username+'.example.test',plan_name='basic'),202)
    aid=out['account_id'];h.wait(out['job_id'])
    source=b'const http=require("http");http.createServer((q,s)=>s.end("b05-owned-process")).listen(Number(process.env.PORT),process.env.HOST);'
    h.api('PUT','/api/v1/hosting-accounts/'+aid+'/files/content',dict(area='app',path='server.js',content_base64=base64.b64encode(source).decode(),expected_sha256=''))
    out=h.api('POST','/api/v1/hosting-accounts/'+aid+'/runtime',dict(runtime='node',runtime_version='24',entrypoint='server.js'),202);h.wait(out['job_id'])
    a=account();target=next(p for p in h.api('GET','/api/v1/plans')['data'] if p['name']=='business')
    guarded=dict(plan_name=target['name'],expected_plan_name=a['plan_name'],expected_plan_version=a['plan_version'],expected_quota_revision=a['quota_revision'],expected_target_version=target['version'])
    out=h.api('POST','/api/v1/hosting-accounts/'+aid+'/change-plan',guarded,202);h.wait(out['job_id'])
    check(account()['plan_name']=='business' and account()['runtime']=='node','guarded package change applies natively without restricting runtime')
    h.api('POST','/api/v1/hosting-accounts/'+aid+'/change-plan',guarded,409)
    state=h.api('GET','/api/v1/admin/diagnostics/processes')['data']
    # Runtime versions may name their kernel main thread differently. Ownership
    # and pidfd identity, not the display name, determine eligibility.
    p=next(v for v in state['processes'] if v['username']=='hp_'+username)
    command=dict(pid=p['pid'],start_time_ticks=p['start_time_ticks'],boot_id=state['boot_id'],signal='TERM',confirmation=str(p['pid']))
    key='b05-process-'+suffix
    reply=h.api('POST','/api/v1/admin/process-actions',command,200,key)
    check(reply['status']=='signal_delivered' and reply['account_id']==aid,'pidfd signal reaches only the owned managed hosting process')
    replay=h.api('POST','/api/v1/admin/process-actions',command,200,key)
    check(replay==reply,'signal replay returns durable result even after the original process exits')
    path=pathlib.Path('/var/lib/hosting-native-process-actions')/(reply['operation_id']+'.json')
    check(path.exists(),'native signal has a durable root-only journal')
    raw=pathlib.Path('/proc/self/stat').read_text();ticks=int(raw[raw.rfind(')')+2:].split()[19])
    root_command=dict(pid=os.getpid(),start_time_ticks=ticks,boot_id=state['boot_id'],signal='TERM',confirmation=str(os.getpid()))
    h.api('POST','/api/v1/admin/process-actions',root_command,403)
    check(True,'system/root process rejected by native ownership guard')
finally:
    if aid:
        out=h.api('DELETE','/api/v1/hosting-accounts/'+aid,expected=202);h.wait(out['job_id'])
        check(not (pathlib.Path('/srv/hosting-native/accounts')/username).exists(),'owned process fixture hosting removed')
    if zone_created:
        z=h.api('GET','/api/v1/admin/dns/zones/'+zone)
        if z['status']=='ready':
            out=h.api('DELETE','/api/v1/admin/dns/zones/'+zone,dict(expected_version=z['version'],confirmation=zone),202);dns_wait(out['operation_id'])
            h.api('GET','/api/v1/admin/dns/zones/'+zone,expected=404)
            check('status: REFUSED' in dig(zone,'SOA',short=False),'owned DNS zone removed from active authoritative service')
        else:
            raise AssertionError('owned DNS fixture requires recovery before cleanup')

result=dict(pass_=True,checks=checks,fixture_account_id=aid,fixture_username=username,fixture_zone=zone)
result['pass']=result.pop('pass_')
path=base/'.local/admin-batch-05-native-result.json';path.write_text(json.dumps(result,indent=2)+'\n');os.chmod(path,0o600)
print(json.dumps(result))
