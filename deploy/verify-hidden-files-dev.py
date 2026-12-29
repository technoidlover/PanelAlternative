import importlib.util,json,os,pathlib,secrets,sys,base64
spec=importlib.util.spec_from_file_location('h','/opt/hosting-native/deploy/verify-database-users-dev.py');h=importlib.util.module_from_spec(spec);spec.loader.exec_module(h)
p=pathlib.Path('/root/hidden-files-browser-state.json')
def save(s):p.write_text(json.dumps(s));os.chmod(p,0o600)
if sys.argv[1]=='init':
 assert not p.exists(),'Existing fixture journal requires inspection'
 name='hft'+secrets.token_hex(4)
 out=h.api('POST','/api/v1/hosting-accounts',dict(username=name,email='hidden-files@example.invalid',hostname=name+'.example.test',plan_name='basic'),202);save(out);h.wait(out['job_id'])
 base='/api/v1/hosting-accounts/'+out['account_id']
 for path in ['.secret','.secret/child','visible','visible/.nested','onlyhidden']:
  h.api('POST',base+'/files/directories',dict(area='public_html',path=path))
 originals={}
 for path in ['.env','.htaccess','.secret/child/plain.txt','visible/plain.txt','visible/.nested/nested.txt','onlyhidden/.only.txt']:
  text='Fixture '+path+'\n'
  h.api('PUT',base+'/files/content',dict(area='public_html',path=path,content_base64=base64.b64encode(text.encode()).decode(),expected_sha256=''))
  originals[path]=h.api('GET',base+'/files/content?area=public_html&path='+path)['sha256']
 out['originals']=originals;save(out);print('PASS own fixture with dotfiles and nested hidden directories created')
elif sys.argv[1]=='browser-link':
 out=json.loads(p.read_text());link=h.api('POST','/api/v1/hosting-accounts/'+out['account_id']+'/login-links',{},201);print(json.dumps({'account_id':out['account_id'],'login_url':link['login_url']}))
elif sys.argv[1]=='cleanup':
 out=json.loads(p.read_text());base='/api/v1/hosting-accounts/'+out['account_id']
 for path,digest in out['originals'].items():assert h.api('GET',base+'/files/content?area=public_html&path='+path)['sha256']==digest,'Visibility changed file content'
 print('PASS every fixture file SHA unchanged after visibility/navigation/editor-discard checks')
 if h.api('GET',base)['lifecycle']!='deleted':h.mutate(base,method='DELETE')
 p.unlink();print('PASS own hidden-file fixture and root journal deleted')
