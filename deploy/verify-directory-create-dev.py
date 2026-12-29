import importlib.util,json,os,pathlib,secrets,sys,base64,subprocess
spec=importlib.util.spec_from_file_location('h','/opt/hosting-native/deploy/verify-database-users-dev.py');h=importlib.util.module_from_spec(spec);spec.loader.exec_module(h)
p=pathlib.Path('/root/directory-create-browser-state.json')
def save(s):p.write_text(json.dumps(s));os.chmod(p,0o600)
if sys.argv[1]=='init':
 assert not p.exists(),'Existing fixture journal requires inspection'
 name='dct'+secrets.token_hex(4)
 out=h.api('POST','/api/v1/hosting-accounts',dict(username=name,email='directory-create@example.invalid',hostname=name+'.example.test',plan_name='basic'),202);out['username']=name;save(out);h.wait(out['job_id'])
 base='/api/v1/hosting-accounts/'+out['account_id']
 h.api('POST',base+'/files/directories',dict(area='public_html',path='parent'))
 h.api('PUT',base+'/files/content',dict(area='public_html',path='existing.txt',content_base64=base64.b64encode(b'Existing file must remain').decode(),expected_sha256=''))
 out['existing_sha']=h.api('GET',base+'/files/content?area=public_html&path=existing.txt')['sha256'];save(out)
 for area in ['public_html','app','private','tmp']:
  h.api('POST',base+'/files/directories',dict(area=area,path='native-empty'))
  listing=h.api('GET',base+'/files?area='+area+'&path=')
  entry=next(e for e in listing['data'] if e['name']=='native-empty');assert entry['type']=='directory' and entry['mode']==('0700' if area in ['private','tmp'] else '0755')
  child=h.api('GET',base+'/files?area='+area+'&path=native-empty');assert child['data']==[]
 h.api('POST',base+'/files/directories',dict(area='public_html',path='native-empty'),409)
 h.api('POST',base+'/files/directories',dict(area='public_html',path='existing.txt'),409)
 h.api('POST',base+'/files/directories',dict(area='public_html',path='../escape'),400)
 assert h.api('GET',base+'/files/content?area=public_html&path=existing.txt')['sha256']==out['existing_sha']
 print('PASS native empty directory four areas; area-specific0755/0700; existing directory/file cannot be replaced; traversal rejected')
elif sys.argv[1]=='browser-link':
 out=json.loads(p.read_text());link=h.api('POST','/api/v1/hosting-accounts/'+out['account_id']+'/login-links',{},201);print(json.dumps({'account_id':out['account_id'],'login_url':link['login_url']}))
elif sys.argv[1]=='cleanup':
 out=json.loads(p.read_text());base='/api/v1/hosting-accounts/'+out['account_id']
 assert h.api('GET',base+'/files/content?area=public_html&path=existing.txt')['sha256']==out['existing_sha']
 print('PASS original existing.txt SHA unchanged after native/public create and conflict checks')
 if h.api('GET',base)['lifecycle']!='deleted':h.mutate(base,method='DELETE')
 p.unlink();print('PASS own directory-create fixture and root journal deleted')
