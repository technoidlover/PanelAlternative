#!/usr/bin/env python3
"""Read-only OS and credential-state checks for this batch's browser fixtures."""
import importlib.util
import json
import pathlib
import pwd
import re
import subprocess

spec=importlib.util.spec_from_file_location('helpers',pathlib.Path(__file__).with_name('verify-database-users-dev.py'))
h=importlib.util.module_from_spec(spec);spec.loader.exec_module(h)
all_rows=h.api('GET','/api/v1/hosting-accounts?q=b03&per_page=200')['data']
rows=[a for a in all_rows if a['username'].startswith(('b03ui','b03neg'))]
assert rows
for a in rows:
    name=a['username'];aid=a['id']
    assert name.isalnum() and a['hostname']==name+'.example.test' and re.fullmatch(r'host_[a-f0-9]{24}',aid)
    assert a['lifecycle']=='deleted'
    assert not pathlib.Path('/srv/hosting-native/accounts',name).exists()
    assert not pathlib.Path('/etc/nginx/conf.d/hosting-native-'+name+'.conf').exists()
    assert not pathlib.Path('/etc/systemd/system/hosting-native-'+name+'.slice').exists()
    try:pwd.getpwnam('hp_'+name)
    except KeyError:pass
    else:raise AssertionError('browser fixture UID remains')
    p=subprocess.run(['runuser','-u','hostingpanel','--','psql','-X','-qAt','-h','/var/run/postgresql','-d','hosting_panel','-v','ON_ERROR_STOP=1'],input="SELECT count(*) FROM panel_credentials WHERE account_id='"+aid+"' AND enabled;",text=True,capture_output=True,timeout=15)
    assert p.returncode==0 and p.stdout.strip()=='0'
result={'pass':True,'browser_accounts_native_removed':len(rows),'credentials_disabled':True,'mutations':False}
pathlib.Path('/opt/hosting-native/.local/admin-batch-03-cleanup-result.json').write_text(json.dumps(result,indent=2)+'\n')
print(json.dumps(result))
