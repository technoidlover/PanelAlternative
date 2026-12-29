import importlib.util,json,os,pathlib,secrets,sys,base64,subprocess
spec=importlib.util.spec_from_file_location('h','/opt/hosting-native/deploy/verify-database-users-dev.py');h=importlib.util.module_from_spec(spec);spec.loader.exec_module(h)
p=pathlib.Path('/root/file-create-browser-state.json')
def save(s):p.write_text(json.dumps(s));os.chmod(p,0o600)
if sys.argv[1]=='init':
 assert not p.exists(),'Existing fixture journal requires inspection'
 name='cft'+secrets.token_hex(4)
 out=h.api('POST','/api/v1/hosting-accounts',dict(username=name,email='file-create@example.invalid',hostname=name+'.example.test',plan_name='basic'),202);out['username']=name;save(out);h.wait(out['job_id'])
 base='/api/v1/hosting-accounts/'+out['account_id']
 h.api('POST',base+'/files/directories',dict(area='public_html',path='parent'))
 h.api('PUT',base+'/files/content',dict(area='public_html',path='existing.txt',content_base64=base64.b64encode(b'Existing file must remain').decode(),expected_sha256=''))
 out['existing_sha']=h.api('GET',base+'/files/content?area=public_html&path=existing.txt')['sha256'];save(out)
 for area in ['public_html','app','private','tmp']:
  result=h.api('PUT',base+'/files/content',dict(area=area,path='native-empty.txt',content_base64='',expected_sha256=''))
  assert result['size']==0 and result['sha256']=='e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855'
  body=h.api('GET',base+'/files/content?area='+area+'&path=native-empty.txt');assert body['size']==0 and body['content_base64']==''
 h.api('PUT',base+'/files/content',dict(area='public_html',path='existing.txt',content_base64='',expected_sha256=''),409)
 assert h.api('GET',base+'/files/content?area=public_html&path=existing.txt')['sha256']==out['existing_sha']
 h.api('PUT',base+'/files/content',dict(area='public_html',path='../escape.txt',content_base64='',expected_sha256=''),400)
 print('PASS native empty file creation four areas; exact empty SHA; existing file cannot be overwritten; traversal rejected')
elif sys.argv[1]=='browser-link':
 out=json.loads(p.read_text());link=h.api('POST','/api/v1/hosting-accounts/'+out['account_id']+'/login-links',{},201);print(json.dumps({'account_id':out['account_id'],'login_url':link['login_url']}))
elif sys.argv[1]=='cleanup':
 out=json.loads(p.read_text());base='/api/v1/hosting-accounts/'+out['account_id']
 assert h.api('GET',base+'/files/content?area=public_html&path=existing.txt')['sha256']==out['existing_sha']
 print('PASS original existing.txt SHA unchanged after native/public create and conflict checks')
 if h.api('GET',base)['lifecycle']!='deleted':h.mutate(base,method='DELETE')
 p.unlink();print('PASS own create-file fixture and root journal deleted')
