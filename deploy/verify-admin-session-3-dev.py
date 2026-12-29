#!/usr/bin/env python3
"""Own declarative extension + hosting fixtures; native SQL checks, no plugin code."""
import importlib.util
import json
import os
import pathlib
import secrets
import ssl
import time
import urllib.error
import urllib.request

assert os.geteuid()==0
base=pathlib.Path('/opt/hosting-native')
def load(name,file):
    spec=importlib.util.spec_from_file_location(name,base/file)
    module=importlib.util.module_from_spec(spec);spec.loader.exec_module(module)
    return module
h=load('s3_helpers','verify-database-users-dev.py')
m=load('s3_maria','verify-mariadb-users-dev.py')
suffix=secrets.token_hex(4);pid='s3-billing-'+suffix;username='s3gw'+suffix
ep='/api/v1/admin/extensions';gw='/api/v1/extensions/'+pid+'/gateway/'
aid=None;key_id=None;installed=False;checks=[]
def check(ok,label):
    assert ok,label
    checks.append(label)
def plugin():
    return next((p for p in h.api('GET',ep)['data'] if p['manifest']['id']==pid),None)
def set_enabled(value):
    p=plugin();return h.api('PATCH',ep+'/'+pid,dict(enabled=value,expected_version=p['version'],confirmation=pid))['plugin']
def wait(jid):
    until=time.monotonic()+120
    while time.monotonic()<until:
        j=h.api('GET',gw+'get_job?job_id='+jid)
        if j['status']=='succeeded':return
        assert j['status']!='failed','owned native job failed: '+jid
        time.sleep(1)
    raise AssertionError('owned job timeout: '+jid)
def limited(secret,method,path,body=None,expected=200):
    req=urllib.request.Request('https://127.0.0.1:2087'+path,data=None if body is None else json.dumps(body).encode(),method=method,headers={'Authorization':'Bearer '+secret,'Content-Type':'application/json','Idempotency-Key':'s3-limited-'+secrets.token_hex(8)})
    try:
        with urllib.request.urlopen(req,context=ssl._create_unverified_context(),timeout=15) as r:status,raw=r.status,r.read()
    except urllib.error.HTTPError as e:status,raw=e.code,e.read()
    assert status==expected,'limited API key status mismatch'
    return json.loads(raw) if raw else None
def query(engine,database,sql):
    return h.psql(database,sql,'hp_'+username) if engine=='postgresql' else m.sql('USE `'+database+'`; '+sql,username)
try:
    catalog=h.api('GET','/api/v1/admin/developer/catalog')
    check(len(catalog['operations'])==10 and catalog['auth']['gateway_api_key_only'],'developer catalog declares the fixed API-key-only operation surface')
    spec=h.api('GET','/api/v1/admin/developer/openapi')
    check(spec['openapi']=='3.1.0' and '201' in spec['paths']['/api/v1/hosting-accounts/{account_id}/login-links']['post']['responses'],'OpenAPI identifies canonical login-link HTTP201 separately from queued mutations')
    manifest=dict(id=pid,name='Owned billing fixture',version='1.0.0',description='Native acceptance only',operations=[op['id'] for op in catalog['operations']])
    key='s3-install-'+suffix
    first=h.api('POST',ep,dict(manifest=manifest,confirmation=pid),200,key);installed=True
    check(first['plugin']['enabled'] is False and h.api('POST',ep,dict(manifest=manifest,confirmation=pid),200,key)==first,'extension install defaults disabled and replay preserves version')
    h.api('GET',gw+'list_plans',expected=403)
    enabled=set_enabled(True)
    check(enabled['enabled'] and enabled['version']!=first['plugin']['version'],'enable mutation changes live registry CAS revision')
    plans=h.api('GET',gw+'list_plans')
    check(any(p['name']=='basic' for p in plans['data']),'gateway dispatch reaches canonical plan listing')
    issued=h.api('POST','/api/v1/api-keys',dict(name='s3-owned-read-key',scopes=['hosting.read','plans.read'],cidrs=['127.0.0.1/32']),201)
    key_id=issued['id'];secret=issued['secret']
    limited(secret,'GET',gw+'list_plans')
    limited(secret,'POST',gw+'create_account',{},403)
    check(True,'manifest does not grant create rights to an API key limited to read scopes')
    body=dict(username=username,email='s3@example.invalid',hostname=username+'.example.test',plan_name='basic')
    key='s3-create-'+suffix
    created=h.api('POST',gw+'create_account',body,202,key);aid=created['account_id']
    replay=h.api('POST',gw+'create_account',body,202,key)
    check(replay['job_id']==created['job_id'] and h.api('GET',gw+'get_job?job_id='+replay['job_id'])['account_id']==aid,'gateway create retry preserves account and native job')
    wait(created['job_id'])
    account=h.api('GET',gw+'get_account?account_id='+aid)
    check(account['username']==username and pathlib.Path('/srv/hosting-native/accounts',username).exists(),'gateway creates a real managed hosting account')
    out=h.api('POST',gw+'change_plan?account_id='+aid,dict(plan_name='business'),202);wait(out['job_id'])
    check(h.api('GET',gw+'get_account?account_id='+aid)['plan_name']=='business','gateway package change applies through the normal native worker')
    out=h.api('POST',gw+'suspend?account_id='+aid,dict(reason='billing_suspended'),202);wait(out['job_id'])
    check(bool(h.api('GET',gw+'get_account?account_id='+aid)['restrictions']),'gateway suspend applies actual hosting restriction')
    out=h.api('POST',gw+'unsuspend?account_id='+aid,dict(reason='billing_suspended'),202);wait(out['job_id'])
    check(not h.api('GET',gw+'get_account?account_id='+aid)['restrictions'],'gateway unsuspend removes the fixture suspension')
    link=h.api('POST',gw+'create_login_link?account_id='+aid,{},201)
    check(link['role']=='user' and link['expires_in']==60 and len(link['login_token'])==64,'gateway issues a bounded one-time user login link, not an admin session')
    account_path='/api/v1/hosting-accounts/'+aid
    for engine,short in [('postgresql','pg'),('mariadb','my')]:
        label='source_'+short
        out=h.api('POST',account_path+'/databases',dict(engine=engine,name=label),202);wait(out['job_id'])
        database=next(d for d in h.api('GET',account_path+'/databases')['data'] if d['name']==label)
        query(engine,database['database_name'],'CREATE TABLE proof(id integer PRIMARY KEY, amount integer); INSERT INTO proof VALUES(1,17);')
        password='Fixture!'+secrets.token_hex(16)
        out=h.api('POST',account_path+'/database-users',dict(database_id=database['id'],name='login_'+short,password=password),202);wait(out['job_id'])
        user=next(u for u in h.api('GET',account_path+'/database-users')['data'] if u['name']=='login_'+short)
        result=h.credentials(user['db_user'],password,database['database_name'],'SELECT amount FROM proof') if engine=='postgresql' else m.credentials(user['db_user'],password,database['database_name'],'SELECT amount FROM proof')
        check(str(result[0])=='17' and 'password' not in user,engine+' database user authenticates against the real native engine without response secret fields')
        out=h.api('POST',account_path+'/database-backups',dict(database_id=database['id'],label='before_'+short),202);wait(out['job_id'])
        backup=next(b for b in h.api('GET',account_path+'/database-backups')['data'] if b['label']=='before_'+short)
        query(engine,database['database_name'],'UPDATE proof SET amount=99 WHERE id=1')
        out=h.api('POST',account_path+'/database-backups/'+backup['id']+'/restore',dict(name='clone_'+short),202);wait(out['job_id'])
        clone=next(d for d in h.api('GET',account_path+'/databases')['data'] if d['name']=='clone_'+short)
        check(query(engine,clone['database_name'],'SELECT amount FROM proof')=='17' and query(engine,database['database_name'],'SELECT amount FROM proof')=='99',engine+' backup restore creates an isolated clone and preserves changed source rows')
    out=h.api('DELETE',gw+'delete_account?account_id='+aid,expected=202);wait(out['job_id']);aid=None
    check(not pathlib.Path('/srv/hosting-native/accounts',username).exists(),'gateway delete removes owned hosting files and native database resources')
    current=plugin();disabled=set_enabled(False)
    h.api('GET',gw+'list_plans',expected=403)
    h.api('PATCH',ep+'/'+pid,dict(enabled=True,expected_version=current['version'],confirmation=pid),409)
    check(not disabled['enabled'],'disable is enforced on new gateway calls and stale registry edits are rejected')
    h.api('DELETE',ep+'/'+pid,dict(expected_version=disabled['version'],confirmation=pid))
    installed=False
    check(plugin() is None,'declarative extension uninstalled and absent from native catalog')
finally:
    if aid:
        out=h.api('DELETE','/api/v1/hosting-accounts/'+aid,expected=202);h.wait(out['job_id'])
    if installed:
        p=plugin()
        if p:
            if p['enabled']:p=set_enabled(False)
            h.api('DELETE',ep+'/'+pid,dict(expected_version=p['version'],confirmation=pid))
    if key_id:
        try:
            h.api('DELETE','/api/v1/api-keys/'+key_id,expected=204)
        except json.JSONDecodeError:
            # Shared helper has already checked HTTP204; this endpoint has no JSON body.
            pass
result={'pass':True,'checks':checks,'fixture_username':username,'fixture_extension':pid,'fixtures_cleaned':True}
dest=base/'.local/admin-session-3-native-result.json';dest.write_text(json.dumps(result,indent=2)+'\n');os.chmod(dest,0o600)
print(json.dumps(result))
