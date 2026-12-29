#!/usr/bin/env python3
"""Native development smoke; only the randomly created fixture is mutated."""
import importlib.util
import json
import secrets

spec = importlib.util.spec_from_file_location('helpers', '/opt/hosting-native/deploy/verify-database-users-dev.py')
h = importlib.util.module_from_spec(spec)
spec.loader.exec_module(h)
created = None
try:
    existing = h.api('GET', '/api/v1/hosting-accounts?q=usertest&per_page=200')['data']
    target = next(a for a in existing if a['username'] == 'usertest')
    shared_email = target['email']
    name = 'cnt' + secrets.token_hex(4)
    old = 'contact-smoke@example.invalid'
    created = h.api('POST', '/api/v1/hosting-accounts', {'username': name, 'email': old,
        'hostname': name+'.example.test', 'plan_name': 'basic'}, 202)
    h.wait(created['job_id'])
    base = '/api/v1/hosting-accounts/' + created['account_id']
    before = h.api('GET', base)
    key = secrets.token_hex(16)
    body = {'email': shared_email, 'expected_email': old}
    first = h.api('PATCH', base+'/contact', body, 200, key)
    assert first == {'account_id': created['account_id'], 'email': shared_email}
    after = h.api('GET', base)
    assert {k:v for k,v in before.items() if k != 'email'} == {k:v for k,v in after.items() if k != 'email'}
    print('PASS native contact update permits shared email and preserves all other account fields', flush=True)
    next_email = 'second-'+secrets.token_hex(5)+'@example.invalid'
    h.api('PATCH', base+'/contact', {'email': next_email, 'expected_email': shared_email}, 200)
    assert h.api('PATCH', base+'/contact', body, 200, key) == first
    assert h.api('GET', base)['email'] == next_email
    h.api('PATCH', base+'/contact', {'email': 'stale@example.invalid', 'expected_email': old}, 409)
    h.api('PATCH', base+'/contact', {'email': 'bad', 'expected_email': next_email}, 400)
    h.api('PATCH', base+'/contact', {'email': next_email, 'expected_email': shared_email}, 409, key)
    print('PASS replay retains original result without reverting a later update; stale CAS, bad email and key reuse rejected', flush=True)
    h.mutate(base+'/suspend', {'reason': 'admin_suspended'})
    h.api('PATCH', base+'/contact', {'email': old, 'expected_email': next_email}, 200)
    suspended = h.api('GET', base)
    assert 'admin_suspended' in suspended['restrictions']
    assert h.api('GET', '/api/v1/hosting-accounts/'+target['id'])['email'] == shared_email
    print('PASS suspended contact maintenance leaves restrictions and existing usertest contact intact', flush=True)
finally:
    if created is not None:
        h.mutate('/api/v1/hosting-accounts/'+created['account_id'], method='DELETE')
        assert h.api('GET', '/api/v1/hosting-accounts/'+created['account_id'])['lifecycle'] == 'deleted'
        h.api('PATCH', '/api/v1/hosting-accounts/'+created['account_id']+'/contact',
              {'email': 'deleted@example.invalid', 'expected_email': old}, 409)
        print('PASS own native fixture deleted; contact edits on deleted hosting rejected', flush=True)
print('PASS account contact native smoke completed', flush=True)
