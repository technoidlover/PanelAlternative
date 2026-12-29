#!/usr/bin/env python3
"""Read-only verification of the uniquely prefixed browser fixtures."""
import importlib.util
import json
import pathlib
import pwd

spec = importlib.util.spec_from_file_location('helpers', pathlib.Path(__file__).with_name('verify-database-users-dev.py'))
h = importlib.util.module_from_spec(spec)
spec.loader.exec_module(h)
rows = h.api('GET', '/api/v1/hosting-accounts?q=b02ui&per_page=200')['data']
assert rows
for account in rows:
    name = account['username']
    assert name.startswith('b02ui') and name.isalnum() and account['hostname'] == name+'.example.test'
    assert account['lifecycle'] == 'deleted'
    assert not pathlib.Path('/srv/hosting-native/accounts', name).exists()
    assert not pathlib.Path('/etc/nginx/conf.d/hosting-native-'+name+'.conf').exists()
    assert not pathlib.Path('/etc/systemd/system/hosting-native-'+name+'.slice').exists()
    try:
        pwd.getpwnam('hp_'+name)
    except KeyError:
        pass
    else:
        raise AssertionError('browser fixture system user still exists')
plans = h.api('GET', '/api/v1/plans')['data']
assert not any(p['name'].startswith(('b02ui_pkg_', 'b02negative_')) for p in plans)
result = {'pass':True, 'browser_accounts_native_removed':len(rows), 'unassigned_browser_packages_removed':True, 'mutations':False}
pathlib.Path('/opt/hosting-native/.local/admin-batch-02-cleanup-result.json').write_text(json.dumps(result,indent=2)+'\n')
print(json.dumps(result))
