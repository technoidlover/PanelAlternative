#!/usr/bin/env python3
"""Native UID/helper protocol checks restricted to one newly created hosting."""
import base64
import io
import zipfile
import warnings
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
 def archive(op,source,destination=None,expected=200,version=None):
  if version is None:
   parent,_,leaf=source.rpartition('/');version=next(x['version'] for x in entries(parent) if x['name']==leaf)
  if op=='archive_list':return call('GET',base+'/files/archive?area=public_html&path='+source+'&expected_version='+version,expected=expected)[0]
  return call('POST',base+'/files/operations',dict(operation=op,area='public_html',path=source,destination=destination,expected_version=version),expected)[0]
 mkdir('source/empty')
 archive('compress','source','tree.zip')
 preview=archive('archive_list','tree.zip')
 assert preview['format']=='zip' and any(x['path']=='source/empty' and x['type']=='directory' for x in preview['entries'])
 with zipfile.ZipFile(home/'tree.zip') as z:assert z.read('source/sub/data.bin')==b'native-copy\x00\xff'
 archive('extract','tree.zip','unpacked')
 extracted=home/'unpacked/source/sub/data.bin';assert extracted.read_bytes()==b'native-copy\x00\xff'
 st=extracted.stat();assert st.st_uid==user.pw_uid and st.st_mode&0o777==0o644
 assert (home/'unpacked/source/empty').is_dir()
 archive('compress','source','tree.zip',409);archive('extract','tree.zip','unpacked',409)
 old=next(x['version'] for x in entries() if x['name']=='tree.zip');os.chmod(home/'tree.zip',0o600)
 archive('extract','tree.zip','stale-output',409,old)
 print('PASS native UID ZIP tree/binary/empty-directory roundtrip, preview, ownership, fixed modes, exclusive destination and stale source',flush=True)
 def manifest(paths):
  listed={e['name']:e for e in entries()};return [dict(path=p,expected_version=listed[p]['version']) for p in paths]
 def batch(sources,destination,expected=200):return call('POST',base+'/files/operations',dict(operation='compress_many',area='public_html',destination=destination,sources=sources),expected)[0]
 selected=manifest(['source','two.txt']);result=batch(selected,'many.zip')
 assert result['sources']==selected and result['destination']=='many.zip' and result['status']=='compressed'
 with zipfile.ZipFile(home/'many.zip') as z:
  assert z.read('source/sub/data.bin')==b'native-copy\x00\xff' and z.read('two.txt')==b'changed'
 batch(selected,'many.zip',409);batch([selected[0],selected[0]],'duplicate-many.zip',400);batch(selected,'source/inside.zip',400)
 stale=manifest(['source','two.txt']);os.chmod(home/'two.txt',0o600);batch(stale,'stale-many.zip',409)
 assert not (home/'stale-many.zip').exists()
 link=home/'batch-unsafe';os.symlink('/etc/passwd',link);os.lchown(link,user.pw_uid,user.pw_gid);unsafe.append(link)
 batch([manifest(['source'])[0],dict(path='batch-unsafe',expected_version='a'*64)],'unsafe-many.zip',403)
 assert not (home/'unsafe-many.zip').exists();link.unlink();unsafe.remove(link)
 assert not any(x['name'].startswith('.hosting-native-archive-') for x in entries())
 print('PASS native UID multi-source ZIP: exact mixed manifest/content, collision/duplicate/nesting/stale/unsafe member rejected without partial archive',flush=True)

 def zipped(items):
  out=io.BytesIO()
  with warnings.catch_warnings():
   warnings.simplefilter('ignore')
   with zipfile.ZipFile(out,'w',compression=zipfile.ZIP_DEFLATED) as z:
    for path,data in items:z.writestr(path,data)
  return out.getvalue()
 bad=[('slip.zip',zipped([('../escaped.txt',b'x')]),400),('parent.zip',zipped([('a',b'x'),('a/b',b'y')]),400),('duplicate.zip',zipped([('a',b'x'),('a',b'y')]),400),('bomb.zip',zipped([('big',bytes(8*1024*1024+1))]),413)]
 out=io.BytesIO()
 with zipfile.ZipFile(out,'w',compression=zipfile.ZIP_STORED) as z:z.writestr('payload',b'crc fixture')
 crc=bytearray(out.getvalue());crc[30+len('payload')]^=1;bad.append(('crc.zip',bytes(crc),400))
 out=io.BytesIO();link=zipfile.ZipInfo('link');link.create_system=3;link.external_attr=0o120777<<16
 with zipfile.ZipFile(out,'w') as z:z.writestr(link,'/etc/passwd')
 bad.append(('symlink.zip',out.getvalue(),400))
 for index,(path,data,status) in enumerate(bad):
  write(path,data);archive('archive_list',path,expected=status);archive('extract',path,'rejected-'+str(index),status)
  assert not (home/('rejected-'+str(index))).exists()
 assert not (home/'escaped.txt').exists()
 assert not any(x['name'].startswith('.hosting-native-archive-') for x in entries())
 print('PASS traversal, file-parent conflict, duplicate names, declared-size bomb, CRC corruption and ZIP symlink rejected before publication',flush=True)

 sym=home/'unsafe-link';os.symlink('/etc/passwd',sym);os.lchown(sym,user.pw_uid,user.pw_gid);unsafe.append(sym)
 transfer('move','unsafe-link','never-published',403,'a'*64)
 hard=home/'unsafe-hard';os.link(home/'two.txt',hard);unsafe.append(hard)
 transfer('copy','unsafe-hard','never-hard',403,'a'*64)
 for item in unsafe:item.unlink();unsafe=[]
 large=home/'large.bin'
 with open(large,'wb') as output:output.truncate(9*1024*1024)
 os.chown(large,user.pw_uid,user.pw_gid)
 transfer('copy','large.bin','large-copy',413)
 transfer('rename','large.bin','large-renamed.bin')
 assert (home/'large-renamed.bin').stat().st_size==9*1024*1024
 assert not any(x['name'].startswith('.hosting-native-copy-') for x in entries())
 h.mutate(base+'/suspend',dict(reason='admin_suspended'))
 archive('compress','source','suspended.zip')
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
print('PASS native multi-source ZIP completed',flush=True)
