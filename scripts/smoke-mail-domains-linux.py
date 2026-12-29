#!/usr/bin/env python3
"""Dev-only email domain metadata and real negative DNS probe; never sends mail."""
import importlib.util
import http.client
import json
import pathlib
import secrets

spec = importlib.util.spec_from_file_location('quota_helpers', pathlib.Path(__file__).with_name('smoke-quota-linux.py'))
q = importlib.util.module_from_spec(spec)
spec.loader.exec_module(q)
request = q.request
name = 'md' + secrets.token_hex(4)
aid = None
kid = None

def edit(path, body, method='POST', expected=200, key=None):
    return request(method, path, body, idem=key or secrets.token_hex(12), expected=expected)

try:
    made = request('POST', '/api/v1/hosting-accounts', {'username': name,
        'hostname': name+'.example.test', 'email': 'mail-domain-smoke@example.test', 'plan_name': 'basic'},
        idem=secrets.token_hex(12), expected=202)
    aid = made['account_id']
    q.wait_job(made['job_id'])
    base = '/api/v1/hosting-accounts/' + aid
    path = base + '/mail-domains'
    key = secrets.token_hex(12)
    body = {'hostname': name+'.example.test'}
    first = edit(path, body, expected=201, key=key)
    assert edit(path, body, expected=201, key=key) == first
    d = first['mail_domain']
    assert d['revision'] == 1 and d['challenge_valid'] and not d['ownership_verified']
    assert d['challenge']['name'] == '_hosting-native-mail.'+body['hostname']
    record = path+'/'+d['id']
    bad = edit(record+'/verify', {'expected_revision': 1}, expected=409)
    assert bad['code'] == 'dns_not_verified'
    assert request('GET', path)['data'][0]['revision'] == 1
    print('PASS create/replay, exact TXT challenge and negative live DNS; no false proof', flush=True)
    rotated = edit(record+'/challenge', {'expected_revision': 1})['mail_domain']
    assert rotated['revision'] == 2 and rotated['challenge']['value'] != d['challenge']['value']
    assert edit(record+'/verify', {'expected_revision': 1}, expected=409)['code'] == 'revision_conflict'
    alias = 'mail-'+name+'.example.test'
    q.mutate(base+'/domains', {'hostname': alias})
    alias_row = next(row for row in request('GET', base+'/domains')['data'] if row['hostname'] == alias)
    alias_mail = edit(path, {'hostname': alias}, expected=201)['mail_domain']
    blocked = edit(base+'/domains/'+alias_row['id'], None, method='DELETE', expected=409)
    assert blocked['code'] == 'mail_domain_exists'
    print('PASS rotation/stale CAS and alias dependency barrier', flush=True)
    q.mutate(base+'/suspend', {'reason': 'billing_suspended'})
    assert edit(record+'/verify', {'expected_revision': 2}, expected=409)['code'] == 'conflict'
    rotated = edit(record+'/challenge', {'expected_revision': 2})['mail_domain']
    assert rotated['revision'] == 3
    revoked = edit(path+'/'+alias_mail['id'], {'expected_revision': 1}, method='DELETE')['mail_domain']
    assert revoked['state'] == 'revoked' and revoked['challenge'] is None and not revoked['ownership_verified']
    q.mutate(base+'/domains/'+alias_row['id'], method='DELETE')
    print('PASS suspended proof verification denied; metadata rotation/revoke and alias cleanup permitted', flush=True)
    token = request('POST', '/api/v1/api-keys', {'name': 'mail-domain-smoke-bound',
        'scopes': ['hosting.read'], 'account_id': aid, 'cidrs': ['127.0.0.0/8']}, expected=201)
    kid = token['id']
    user = request('GET', path, token=token['secret'], port=2083)
    assert len(user['data']) == 2 and user['capabilities']['domain_ownership_verification']
    assert not any(user['capabilities'][flag] for flag in ('mailboxes', 'delivery', 'sending'))
    connection = http.client.HTTPSConnection('127.0.0.1', 2083, timeout=10, context=q.TLS)
    try:
        connection.request('POST', path, body=json.dumps(body), headers={
            'Authorization': 'Bearer '+token['secret'], 'Content-Type': 'application/json',
            'Idempotency-Key': secrets.token_hex(12),
        })
        rejected = connection.getresponse()
        rejected.read()
        assert rejected.status == 405, 'user listener unexpectedly offered a mutation route'
    finally:
        connection.close()
    print('PASS user own read-only API and explicit unavailable mailbox/delivery capabilities', flush=True)
finally:
    if kid:
        q.revoke_key(kid)
    if aid:
        state = request('GET', '/api/v1/hosting-accounts/'+aid)
        if state['lifecycle'] != 'deleted':
            q.wait_account_idle(aid)
            q.mutate('/api/v1/hosting-accounts/'+aid, method='DELETE')
        assert not (q.ROOT/name).exists()
        count = q.run_control_psql("SELECT count(*) FROM hosting_mail_domains WHERE account_id='"+aid+"' AND (state<>'revoked' OR challenge_value<>'' OR verified_at IS NOT NULL OR verification_expires_at IS NOT NULL)")
        assert count == '0', 'mail domain deletion metadata was not cleared'
        print('PASS account resources removed and challenge/proof metadata revoked', flush=True)
