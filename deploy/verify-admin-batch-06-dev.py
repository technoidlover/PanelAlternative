#!/usr/bin/env python3
"""Exercise only an owned authoritative DNS zone; never change delegation."""
import importlib.util
import json
import os
import pathlib
import secrets
import subprocess
import time

assert os.geteuid() == 0
base = pathlib.Path('/opt/hosting-native')
spec = importlib.util.spec_from_file_location('b06_helpers', base/'verify-database-users-dev.py')
h = importlib.util.module_from_spec(spec)
spec.loader.exec_module(h)
zone = 'b06-' + secrets.token_hex(4) + '.example.test'
path = '/api/v1/admin/dns/zones/' + zone
checks = []
created = False

def check(value, label):
    assert value, label
    checks.append(label)

def wait(oid):
    until = time.monotonic() + 100
    while time.monotonic() < until:
        op = h.api('GET', '/api/v1/admin/dns/operations/' + oid)
        if op['status'] == 'succeeded':
            return
        assert op['status'] not in ('failed', 'uncertain'), 'DNS fixture requires recovery: ' + oid
        time.sleep(1)
    raise AssertionError('DNS fixture timeout: ' + oid)

def dig(name, typ):
    p = subprocess.run(['dig', '@127.0.0.1', name, typ, '+norecurse', '+short', '+time=2', '+tries=1'], capture_output=True, text=True, timeout=8)
    assert p.returncode == 0, 'query failed'
    return p.stdout.strip()

try:
    records = [
        dict(name='@', type='NS', ttl=300, value='ns.'+zone),
        dict(name='ns', type='A', ttl=300, value='150.95.105.71'),
        dict(name='www', type='A', ttl=300, value='192.0.2.61'),
        dict(name='v6', type='AAAA', ttl=300, value='2001:db8::61'),
        dict(name='alias', type='CNAME', ttl=300, value='www.'+zone),
        dict(name='@', type='MX', ttl=300, value='www.'+zone, priority=10),
        dict(name='@', type='TXT', ttl=300, value='b06 owned fixture'),
        dict(name='_sip._tcp', type='SRV', ttl=300, value='www.'+zone, priority=10, weight=20, port=5060),
        dict(name='@', type='CAA', ttl=300, value='ca.example', flags=128, tag='issue'),
    ]
    payload = dict(name=zone, primary_ns='ns.'+zone, hostmaster='hostmaster.'+zone, records=records)
    listing = h.api('GET', '/api/v1/admin/dns/zones')
    check({'SRV', 'CAA'}.issubset(listing['record_types']), 'API advertises extended native DNS types')
    key = 'b06-create-' + secrets.token_hex(8)
    out = h.api('POST', '/api/v1/admin/dns/zones', payload, 202, key)
    created = True
    check(h.api('POST', '/api/v1/admin/dns/zones', payload, 202, key) == out, 'create replay keeps the same operation')
    wait(out['operation_id'])
    z = h.api('GET', path)
    check(z['status'] == 'ready' and z['version'] == z['applied_version'], 'native BIND validation and SOA readback confirm ready')
    check(dig('_sip._tcp.'+zone, 'SRV') == '10 20 5060 www.'+zone+'.', 'SRV priority weight port and target resolve on native port53')
    check(dig(zone, 'CAA') == '128 issue "ca.example"', 'CAA critical flag tag and value resolve on native port53')
    check(dig('www.'+zone, 'A') == '192.0.2.61' and dig('v6.'+zone, 'AAAA') == '2001:db8::61' and 'b06 owned fixture' in dig(zone, 'TXT'), 'legacy DNS record types remain readable')
    # Reject invalid destructive edit without modifying the active version.
    bad = dict(payload, records=records[1:], expected_version=z['version'])
    h.api('PATCH', path, bad, 400)
    check(h.api('GET', path)['version'] == z['version'], 'removing the required apex NS is rejected without native change')
    records[-2].update(weight=30, port=5061, ttl=600)
    records[-1].update(tag='issuewild', value='ca2.example', flags=0, ttl=600)
    update = dict(payload, expected_version=z['version'])
    out = h.api('PATCH', path, update, 202)
    wait(out['operation_id'])
    check(dig('_sip._tcp.'+zone, 'SRV') == '10 30 5061 www.'+zone+'.' and dig(zone, 'CAA') == '0 issuewild "ca2.example"', 'typed edit changes live SRV and CAA answers')
    h.api('PATCH', path, update, 409)
    check(True, 'stale version rejected after native edit')
    z = h.api('GET', path)
    remove = dict(payload, records=records[:-2], expected_version=z['version'])
    out = h.api('PATCH', path, remove, 202)
    wait(out['operation_id'])
    z = h.api('GET', path)
    check(not dig('_sip._tcp.'+zone, 'SRV') and not dig(zone, 'CAA') and len(z['zone']['records']) == 7, 'record deletion removes authoritative answers while preserving unrelated records')
finally:
    if created:
        z = h.api('GET', path)
        assert z['status'] == 'ready', 'fixture needs recovery before cleanup: ' + zone
        out = h.api('DELETE', path, dict(expected_version=z['version'], confirmation=zone), 202)
        wait(out['operation_id'])
        h.api('GET', path, expected=404)
        check(True, 'owned zone cleaned; no user zone or delegation modified')

result = dict(checks=checks, fixture_zone=zone)
result['pass'] = True
dest = base/'.local/admin-batch-06-native-result.json'
dest.write_text(json.dumps(result, indent=2)+'\n')
os.chmod(dest, 0o600)
print(json.dumps(result))
