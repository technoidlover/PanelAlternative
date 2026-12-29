#!/usr/bin/env python3
"""Root-only native acceptance on owned b04 fixtures; never prints credentials."""
import http.cookiejar
import importlib.util
import json
import os
import pathlib
import secrets
import subprocess
import time
import urllib.error
import urllib.request

assert os.geteuid() == 0
base=pathlib.Path('/opt/hosting-native')
spec=importlib.util.spec_from_file_location('b04_helper',base/'verify-database-users-dev.py')
h=importlib.util.module_from_spec(spec);spec.loader.exec_module(h)
suffix=secrets.token_hex(4)
username='b04'+suffix
plan_name='b04_'+suffix
password=secrets.token_hex(16)
account_id=None
feature=None
created_plan=False
checks=[]

def check(value,label):
    assert value,label
    checks.append(label)

def current(): return h.api('GET','/api/v1/hosting-accounts/'+account_id)

def bind(list_id):
    state=h.api('GET','/api/v1/admin/feature-list-bindings')
    target=next(b for b in state['data'] if b['plan_id']==plan_name)
    return h.api('POST','/api/v1/admin/feature-list-bindings',dict(plan_id=plan_name,plan_version=target['plan_version'],feature_list_id=list_id,expected_revision=state['revision']))

jar=http.cookiejar.CookieJar()
browser=urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar),urllib.request.HTTPSHandler(context=h.tls))
def tenant(method,path,body=None,expected=200):
    time.sleep(.65)
    origin='https://127.0.0.1:2083'
    req=urllib.request.Request(origin+path,method=method,data=None if body is None else json.dumps(body).encode(),headers={'Content-Type':'application/json','Origin':origin})
    try:
        with browser.open(req,timeout=35) as r: code,raw=r.status,r.read()
    except urllib.error.HTTPError as e: code,raw=e.code,e.read()
    assert code==expected, f'tenant {method} {path}: {code}, expected {expected}'
    return json.loads(raw)

try:
    plans=h.api('GET','/api/v1/plans')['data']
    template=next(p for p in plans if p['name']=='basic')
    payload={k:template[k] for k in ['cpu_percent','memory_bytes','tasks_max','disk_bytes','inodes']}
    payload.update(name=plan_name,disk_bytes=8*1024*1024)
    h.api('POST','/api/v1/plans',payload,201);created_plan=True
    out=h.api('POST','/api/v1/hosting-accounts',dict(username=username,email='b04@example.invalid',hostname=username+'.example.test',plan_name=plan_name,password=password),202)
    account_id=out['account_id'];h.wait(out['job_id'])
    a=current()
    out=h.api('POST',f'/api/v1/hosting-accounts/{account_id}/quota',dict(expected_revision=a['quota_revision'],disk_bytes=0),202)
    h.wait(out['job_id'])
    usage=h.api('GET',f'/api/v1/hosting-accounts/{account_id}/usage')
    check(usage['disk_limit_bytes']==0 and usage['applied_disk_limit_bytes']==0,'explicit unlimited is applied by kernel quota')
    home=pathlib.Path('/srv/hosting-native/accounts')/username
    file=home/'tmp'/'b04-unlimited.bin'
    writer='import os,sys; f=open(sys.argv[1],"wb"); f.write(b"U"*(12*1024*1024)); f.flush(); os.fsync(f.fileno()); f.close()'
    p=subprocess.run(['runuser','-u','hp_'+username,'--','python3','-c',writer,str(file)],capture_output=True,timeout=30)
    check(p.returncode==0 and file.stat().st_size==12*1024*1024,'tenant can write beyond package disk bytes while unlimited')
    usage=h.api('GET',f'/api/v1/hosting-accounts/{account_id}/usage')
    check(not usage['over_limit'] and usage['inodes_limit']>0,'unlimited disk preserves inode ceiling and avoids false over-limit')
    session=tenant('POST','/api/v1/browser/password-login',dict(username=username,password=password))
    check(session['role']=='user' and session['hosting']['id']==account_id,'tenant password login before feature policy')
    flags={k:True for k in ['file_manager','databases','database_backups','domains','mail','sftp']}
    feature=h.api('POST','/api/v1/admin/feature-lists',dict(name='B04 '+suffix,features=flags),201)['feature_list']
    bind(feature['id'])
    flags.update(file_manager=False,databases=False,mail=False)
    feature=h.api('PATCH','/api/v1/admin/feature-lists/'+feature['id'],dict(name=feature['name'],features=flags,expected_version=feature['version']))['feature_list']
    policy=tenant('GET','/api/v1/browser/session')
    check(policy['features']['file_manager'] is False and 'hosting.files.read' not in policy['scopes'],'existing browser session applies changed feature policy immediately')
    tenant('GET',f'/api/v1/hosting-accounts/{account_id}/files?area=tmp&path=',expected=403)
    tenant('GET',f'/api/v1/hosting-accounts/{account_id}/databases',expected=403)
    tenant('GET',f'/api/v1/hosting-accounts/{account_id}/mail-domains',expected=403)
    runtimes=tenant('GET','/api/v1/runtimes')
    check(bool(runtimes['data']),'runtime catalog remains open under disabled features')
    login_again=tenant('POST','/api/v1/browser/password-login',dict(username=username,password=password))
    check(login_again['features']['file_manager'] is False,'password login succeeds with file manager disabled')
    bind(None)
    restored=tenant('GET','/api/v1/browser/session')
    check(all(restored['features'].values()),'reset package binding restores all native feature flags')
    inventory=h.api('GET','/api/v1/admin/inventory/over-quota?per_page=100')
    check(inventory['available'] and 'coverage' in inventory,'over-quota inventory reports sample coverage without invented zeros')
    services=h.api('GET','/api/v1/admin/services')
    nginx=next(v for v in services['data'] if v['id']=='nginx')
    check(nginx['status']=='available' and 'reload' in nginx['actions'],'native service catalog confirms NGINX reload capability')
    idem='b04-reload-'+suffix
    command=dict(service='nginx',action='reload',confirmation='nginx')
    op=h.api('POST','/api/v1/admin/service-actions',command,202,idem)
    replay=h.api('POST','/api/v1/admin/service-actions',command,202,idem)
    check(op==replay,'service command replay preserves operation ID')
    deadline=time.monotonic()+60
    while time.monotonic()<deadline:
        result=h.api('GET','/api/v1/admin/service-actions/'+op['operation_id'])
        if result['status'] not in ('queued','running'): break
        time.sleep(1)
    check(result['status']=='succeeded','queued NGINX reload completes in privileged native agent')
    journal=pathlib.Path('/var/lib/hosting-native-service-actions')/(op['operation_id']+'.json')
    check(journal.exists() and json.loads(journal.read_text())['status']=='succeeded','native service completion has durable root-only journal')
    h.api('POST','/api/v1/admin/service-actions',dict(service='hosting-panel',action='restart',confirmation='hosting-panel'),400)
    # Keep all runtime/secret information out of the public acceptance artifact.
    result={'pass':True,'checks':checks,'fixture_account_id':account_id,'fixture_username':username,'fixture_plan':plan_name,'service_operation_id':op['operation_id']}
finally:
    if created_plan:
        bind(None)
    if feature is not None:
        latest=next((v for v in h.api('GET','/api/v1/admin/feature-lists')['data'] if v['id']==feature['id']),None)
        if latest: h.api('DELETE','/api/v1/admin/feature-lists/'+latest['id'],dict(expected_version=latest['version'],confirmation=latest['name']))
    if account_id:
        out=h.api('DELETE','/api/v1/hosting-accounts/'+account_id,expected=202);h.wait(out['job_id'])
        check(not (pathlib.Path('/srv/hosting-native/accounts')/username).exists(),'owned native fixture account removed')
    if created_plan:
        plan=next(v for v in h.api('GET','/api/v1/plans')['data'] if v['name']==plan_name)
        h.api('PATCH','/api/v1/plans/'+plan_name,dict(expected_version=plan['version'],active=False))

path=base/'.local/admin-batch-04-native-result.json'
path.write_text(json.dumps(result,indent=2)+'\n');os.chmod(path,0o600)
print(json.dumps(result))
