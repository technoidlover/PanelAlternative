#!/usr/bin/env python3
"""Real tenant cookie/API and native database checks; owns its disposable hosting."""
import http.client
import importlib.util
import json
import pathlib
import secrets
import subprocess
import time

spec=importlib.util.spec_from_file_location('support',pathlib.Path(__file__).with_name('verify-database-users-dev.py'))
h=importlib.util.module_from_spec(spec);spec.loader.exec_module(h)
created=None;cookie=csrf=None;last=0

def request(method,path,body=None,expected=200,key=None,bad_csrf=False):
 global last
 time.sleep(max(0,.7-(time.monotonic()-last)));last=time.monotonic()
 c=http.client.HTTPSConnection('127.0.0.1',2083,context=h.tls,timeout=40,source_address=('127.0.0.4',0))
 headers={'Content-Type':'application/json','Origin':'https://127.0.0.1:2083'}
 if cookie:headers['Cookie']=cookie
 if csrf:headers['X-CSRF-Token']='bad' if bad_csrf else csrf
 if method!='GET':headers['Idempotency-Key']=key or secrets.token_hex(12)
 try:
  c.request(method,path,None if body is None else json.dumps(body).encode(),headers);r=c.getresponse();status,raw,sc=r.status,r.read(),r.getheader('Set-Cookie')
 finally:c.close()
 assert status==expected,f'tenant database {method} status {status}, expected {expected}'
 return (json.loads(raw) if raw else None),sc

def mutate(path,body=None,method='POST'):
 key=secrets.token_hex(12);out,_=request(method,path,body,202,key)
 replay,_=request(method,path,body,202,key);assert replay['job_id']==out['job_id']
 h.wait(out['job_id']);return out

def sql(engine,user,password,database,query,allowed=True):
 if engine=='postgresql':
  h.credentials(user,password,database,query,ok=allowed)
 else:
  config='[client]\nuser='+user+'\npassword='+password+'\nsocket=/run/mysqld/mysqld.sock\n'
  # Pass credential bytes through an inherited pipe, not command arguments or logs.
  import os
  read_fd,write_fd=os.pipe()
  try:
   os.write(write_fd,config.encode());os.close(write_fd);write_fd=None
   p=subprocess.run(['/usr/bin/mariadb','--defaults-file=/dev/fd/'+str(read_fd),'--protocol=socket','--database='+database,'--batch','--skip-column-names'],input=query,text=True,capture_output=True,pass_fds=(read_fd,),timeout=20)
   assert (p.returncode==0)==allowed,'MariaDB credential effect mismatch'
  finally:
   os.close(read_fd)
   if write_fd is not None:os.close(write_fd)

try:
 before=[a for a in h.api('GET','/api/v1/hosting-accounts?per_page=200')['data'] if a['lifecycle']!='deleted'];fields=['username','hostname','email','runtime','plan_name','restrictions','lifecycle']
 protected={a['id']:{k:a.get(k) for k in fields} for a in before}
 name='tdb'+secrets.token_hex(4);created=h.api('POST','/api/v1/hosting-accounts',dict(username=name,email='db-smoke@example.invalid',hostname=name+'.example.test',plan_name='basic'),202);h.wait(created['job_id'])
 base='/api/v1/hosting-accounts/'+created['account_id'];password='Tenant!'+secrets.token_hex(16)
 h.api('POST',base+'/panel-password',dict(expected_revision=0,password=password))
 state,sc=request('POST','/api/v1/browser/password-login',dict(username=name,password=password));cookie=sc.split(';',1)[0];csrf=state['csrf_token']
 assert {'hosting.databases','hosting.database_users'}.issubset(state['scopes'])
 catalog,_=request('GET','/api/v1/database-engines');assert {r['id'] for r in catalog['data'] if r['installed']}=={'postgresql','mariadb'}
 request('POST',base+'/databases',dict(engine='postgresql',name='denied'),403,bad_csrf=True)
 if protected:
  request('POST','/api/v1/hosting-accounts/'+next(iter(protected))+'/databases',dict(engine='postgresql',name='denied'),404)
 print('PASS tenant database catalog, password scopes, CSRF and foreign account rejection',flush=True)
 for engine in ['postgresql','mariadb']:
  mutate(base+'/databases',dict(engine=engine,name=engine))
  databases,_=request('GET',base+'/databases');db=next(r for r in databases['data'] if r['name']==engine)
  first='Database!'+secrets.token_hex(16);second='Rotated!'+secrets.token_hex(16)
  mutate(base+'/database-users',dict(database_id=db['id'],name=engine,password=first))
  users,_=request('GET',base+'/database-users');user=next(r for r in users['data'] if r['name']==engine)
  for query in ['CREATE TABLE tenant_probe(n INTEGER);','INSERT INTO tenant_probe VALUES(73);','SELECT n FROM tenant_probe;']:
   sql(engine,user['db_user'],first,db['database_name'],query)
  request('DELETE',base+'/databases/'+db['id'],expected=409)
  mutate(base+'/database-users/'+user['id']+'/password',dict(password=second,expected_revision=user['revision']))
  sql(engine,user['db_user'],first,db['database_name'],'SELECT n FROM tenant_probe;',False)
  sql(engine,user['db_user'],second,db['database_name'],'SELECT n FROM tenant_probe;')
  users,_=request('GET',base+'/database-users');user=next(r for r in users['data'] if r['id']==user['id'])
  mutate(base+'/database-users/'+user['id'],dict(expected_revision=user['revision']),method='DELETE')
  sql(engine,user['db_user'],second,db['database_name'],'SELECT n FROM tenant_probe;',False)
  # Owner data remains after revoking the separate password user.
  owner=next(r for r in request('GET',base+'/databases')[0]['data'] if r['id']==db['id'])
  if engine=='postgresql':assert h.psql(db['database_name'],'SELECT n FROM tenant_probe')=='73'
  else:
   p=subprocess.run(['/usr/bin/mariadb','--no-defaults','--socket=/run/mysqld/mysqld.sock','-N','-B',db['database_name'],'-e','SELECT n FROM tenant_probe'],capture_output=True,text=True,timeout=15);assert p.returncode==0 and p.stdout.strip()=='73'
  mutate(base+'/databases/'+db['id'],method='DELETE')
  assert next(r for r in request('GET',base+'/databases')[0]['data'] if r['id']==db['id'])['state']=='absent'
  print('PASS '+engine+' tenant create, native SQL, rotate old-password denial, revoke with retained data, delete and same-key replay',flush=True)
 request('DELETE','/api/v1/session',expected=204)
finally:
 if created:
  h.mutate('/api/v1/hosting-accounts/'+created['account_id'],method='DELETE');print('PASS owned hosting fixture deleted',flush=True)
 if 'protected' in globals():
  for aid,values in protected.items():
   current=h.api('GET','/api/v1/hosting-accounts/'+aid);assert {k:current.get(k) for k in fields}==values
  print('PASS pre-existing hosting metadata unchanged',flush=True)
print('PASS tenant databases native smoke completed',flush=True)
