#!/usr/bin/env python3
"""Native UID/helper protocol checks restricted to one newly created hosting."""
import base64
import http.client
import importlib.util
import json
import os
import pathlib
import pwd
import secrets
import time

spec=importlib.util.spec_from_file_location('support',pathlib.Path(__file__).with_name('verify-database-users-dev.py'))
h=importlib.util.module_from_spec(spec);spec.loader.exec_module(h)
created=None;cookie=csrf=None;last=0;unsafe=[]

def call(method,path,body=None,expected=200,csrf_bad=False):
 global last
 time.sleep(max(0,.6-(time.monotonic()-last)));last=time.monotonic()
 c=http.client.HTTPSConnection('127.0.0.1',2083,context=h.tls,timeout=35,source_address=('127.0.0.5',0))
 headers={'Content-Type':'application/json','Origin':'https://127.0.0.1:2083'}
 if cookie:headers['Cookie']=cookie
 if csrf:headers['X-CSRF-Token']='wrong' if csrf_bad else csrf
 try:
  c.request(method,path,None if body is None else json.dumps(body).encode(),headers);r=c.getresponse();code,raw,sc=r.status,r.read(),r.getheader('Set-Cookie')
 finally:c.close()
 assert code==expected,f'file transfer {method} returned {code}, expected {expected}'
 return (json.loads(raw) if raw else None),sc

def write(name,data):return call('PUT',base+'/files/content',dict(area='public_html',path=name,content_base64=base64.b64encode(data).decode(),expected_sha256=''))[0]
def mkdir(name):call('POST',base+'/files/directories',dict(area='public_html',path=name))
def entries(path=''):return call('GET',base+'/files?area=public_html&path='+path)[0]['data']
def transfer(op,source,dest,expected=200,version=None):
 if version is None:
  parent,_,leaf=source.rpartition('/');version=next(x['version'] for x in entries(parent) if x['name']==leaf)
 return call('POST',base+'/files/operations',dict(area='public_html',path=source,destination=dest,operation=op,expected_version=version),expected)[0]

try:
 protected=[{k:a.get(k) for k in ('id','username','hostname','email','lifecycle','runtime','restrictions')} for a in h.api('GET','/api/v1/hosting-accounts?per_page=200')['data'] if a['lifecycle']!='deleted']
 name='ftr'+secrets.token_hex(4);created=h.api('POST','/api/v1/hosting-accounts',dict(username=name,email='transfer@example.invalid',hostname=name+'.example.test',plan_name='basic'),202);h.wait(created['job_id'])
 base='/api/v1/hosting-accounts/'+created['account_id'];password='FileOnly!'+secrets.token_hex(16)
 h.api('POST',base+'/panel-password',dict(expected_revision=0,password=password))
 state,sc=call('POST','/api/v1/browser/password-login',dict(username=name,password=password));cookie=sc.split(';',1)[0];csrf=state['csrf_token']
 mkdir('source');mkdir('target');mkdir('source/sub')
 write('source/sub/data.bin',b'native-copy\x00\xff');write('one.txt',b'one')
 version=next(x['version'] for x in entries() if x['name']=='one.txt')
 payload=dict(area='public_html',path='one.txt',destination='two.txt',operation='rename',expected_version=version)
 call('POST',base+'/files/operations',payload,403,True)
 if protected:call('POST','/api/v1/hosting-accounts/'+protected[0]['id']+'/files/operations',payload,404)
 transfer('rename','one.txt','two.txt')
 assert not any(x['name']=='one.txt' for x in entries())
 transfer('copy','source','copied')
 data=call('GET',base+'/files/content?area=public_html&path=copied/sub/data.bin')[0]
 assert base64.b64decode(data['content_base64'])==b'native-copy\x00\xff'
 transfer('move','copied','target/moved')
 assert not any(x['name']=='copied' for x in entries())
 assert any(x['name']=='moved' for x in entries('target'))
 transfer('rename','target/moved','target/renamed')
 transfer('copy','two.txt','target/renamed/sub/data.bin',409)
 transfer('copy','source','source/inside',400)
 transfer('copy','two.txt','../outside',400)
 print('PASS native user file/directory rename, tree copy, move, binary content, CSRF, ownership and exclusive destination',flush=True)
 old=next(x['version'] for x in entries() if x['name']=='two.txt')
 content=call('GET',base+'/files/content?area=public_html&path=two.txt')[0]
 call('PUT',base+'/files/content',dict(area='public_html',path='two.txt',expected_sha256=content['sha256'],content_base64=base64.b64encode(b'changed').decode()))
 transfer('copy','two.txt','stale-copy',409,old)
 user=pwd.getpwnam('hp_'+name);home=pathlib.Path(user.pw_dir)/'public_html'
 def permissions(path,mode,expected=200,version=None):
  if version is None:
   parent,_,leaf=path.rpartition('/');version=next(x['version'] for x in entries(parent) if x['name']==leaf)
  return call('POST',base+'/files/operations',dict(area='public_html',path=path,operation='chmod',mode=mode,expected_version=version),expected)[0]
 for rel,modes in [('two.txt',['0600','0000','0640']),('source',['0000','0750'])]:
  before=(home/rel).stat();owner=(before.st_uid,before.st_gid)
  for mode in modes:
   permissions(rel,mode)
   after=(home/rel).stat();assert (after.st_mode&0o7777)==int(mode,8) and (after.st_uid,after.st_gid)==owner
   entry=next(x for x in entries() if x['name']==rel);assert entry['mode']==mode
   if rel=='source' and mode=='0000':call('GET',base+'/files?area=public_html&path=source',expected=403)
 assert (home/'two.txt').read_bytes()==b'changed'
 assert (home/'source/sub/data.bin').read_bytes()==b'native-copy\x00\xff'
 old=next(x['version'] for x in entries() if x['name']=='two.txt')
 os.chmod(home/'two.txt',0o610);permissions('two.txt','0600',409,old)
 permissions('two.txt','4755',400);permissions('two.txt','0644')
 print('PASS native UID chmod file/directory, 0000 restore, octal listing, stale version, special bits rejected, owner/bytes unchanged',flush=True)

 sym=home/'unsafe-link';os.symlink('/etc/passwd',sym);os.lchown(sym,user.pw_uid,user.pw_gid);unsafe.append(sym)
 transfer('move','unsafe-link','never-published',403,'a'*64)
 permissions('unsafe-link','0600',403,'a'*64)
 hard=home/'unsafe-hard';os.link(home/'two.txt',hard);unsafe.append(hard)
 transfer('copy','unsafe-hard','never-hard',403,'a'*64)
 permissions('unsafe-hard','0600',403,'a'*64)
 for item in unsafe:item.unlink();unsafe=[]
 large=home/'large.bin'
 with open(large,'wb') as output:output.truncate(9*1024*1024)
 os.chown(large,user.pw_uid,user.pw_gid)
 transfer('copy','large.bin','large-copy',413)
 transfer('rename','large.bin','large-renamed.bin')
 assert (home/'large-renamed.bin').stat().st_size==9*1024*1024
 assert not any(x['name'].startswith('.hosting-native-copy-') for x in entries())
 h.mutate(base+'/suspend',dict(reason='admin_suspended'))
 permissions('two.txt','0600')
 transfer('move','two.txt','target/maintenance.txt')
 assert 'admin_suspended' in h.api('GET',base)['restrictions']
 print('PASS stale version, symlink/hardlink, copy-size budget, large-file rename and suspended maintenance without unsuspend',flush=True)
finally:
 for item in unsafe:item.unlink(missing_ok=True)
 if created:h.mutate('/api/v1/hosting-accounts/'+created['account_id'],method='DELETE');print('PASS own transfer fixture deleted',flush=True)
 if 'protected' in globals():
  for prior in protected:
   current=h.api('GET','/api/v1/hosting-accounts/'+prior['id']);assert {k:current.get(k) for k in prior}==prior
  print('PASS pre-existing hosting metadata unchanged',flush=True)
print('PASS native permissions completed',flush=True)
