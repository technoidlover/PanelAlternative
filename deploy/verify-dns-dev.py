#!/usr/bin/env python3
"""Own-fixture DNS smoke and browser handoff. No persistent passwords/keys."""
import importlib.util,json,os,pathlib,secrets,sys,time,urllib.request,urllib.error,urllib.parse

spec=importlib.util.spec_from_file_location('h','/opt/hosting-native/deploy/verify-database-users-dev.py')
h=importlib.util.module_from_spec(spec);spec.loader.exec_module(h)
journal=pathlib.Path('/root/dns-browser-state.json')

def save(state):
    journal.write_text(json.dumps(state));os.chmod(journal,0o600)

def user_get(state, suffix, expected=200):
    time.sleep(.65)
    request=urllib.request.Request('https://127.0.0.1:2083/api/v1/hosting-accounts/'+suffix,headers={'Authorization':'Bearer '+state['access_token']})
    try:
        with urllib.request.urlopen(request,context=h.tls,timeout=15) as response:status,body=response.status,response.read()
    except urllib.error.HTTPError as error:status,body=error.code,error.read()
    assert status==expected,f'DNS user GET returned {status}, expected {expected}'
    return json.loads(body)

def initialize():
    assert not journal.exists(),'Existing fixture journal requires inspection'
    state={'accounts':[]};save(state)
    for _ in range(2):
        name='dnt'+secrets.token_hex(4)
        out=h.api('POST','/api/v1/hosting-accounts',dict(username=name,email='dns-fixture@example.invalid',hostname=name+'.example.test',plan_name='basic'),202)
        state['accounts'].append(out);save(state);h.wait(out['job_id'])
    state['account_id']=state['accounts'][0]['account_id'];save(state)
    link=h.api('POST','/api/v1/hosting-accounts/'+state['account_id']+'/login-links',{},201)
    request=urllib.request.Request('https://127.0.0.1:2083/api/v1/sessions/exchange',data=json.dumps({'token':link['login_token']}).encode(),headers={'Content-Type':'application/json'},method='POST')
    with urllib.request.urlopen(request,context=h.tls,timeout=15) as response:state['access_token']=json.load(response)['access_token']
    save(state)
    base=state['account_id']+'/dns/lookup?'
    for kind in ['ALL','A','AAAA','MX','CNAME','NS','TXT','SOA','CAA']:
        result=user_get(state,base+urllib.parse.urlencode({'domain':'example.com','type':kind}))
        assert result['domain']=='example.com' and result['query_type']==kind
        assert [q['type'] for q in result['queries']]==(['A','AAAA','MX'] if kind=='ALL' else [kind])
        for query in result['queries']:
            assert query['rcode']=='NOERROR' and query['status'] in ['answer','no_records']
            assert isinstance(query['records'],list) and len(query['records'])<=64
        if kind=='NS':assert any(r['type']=='NS' for r in result['queries'][0]['records'])
    print('PASS native resolver A/AAAA/MX/CNAME/NS/TXT/SOA/CAA and combined lookup; real nameservers returned')
    own=user_get(state,base+'domain=hostingmail.minhtech.com.vn&type=A')
    assert any('150.95.105.71' in r['text'] for q in own['queries'] for r in q['records'])
    negative=user_get(state,base+'domain=hn-'+secrets.token_hex(8)+'.invalid&type=A')
    assert negative['queries'][0]['status']=='nxdomain' and negative['queries'][0]['records']==[]
    print('PASS owned public hostname address and reserved .invalid NXDOMAIN distinct from no-record result')
    for query in ['domain=example.com&resolver=127.0.0.1','domain=127.0.0.1','domain=https%3A%2F%2Fexample.com','domain=example.com&type=ANY','domain=example.com&domain=other.com']:
        user_get(state,base+query,400)
    user_get(state,state['accounts'][1]['account_id']+'/dns/lookup?domain=example.com&type=A',404)
    print('PASS native user account boundary and invalid input/custom resolver rejection')
    h.mutate('/api/v1/hosting-accounts/'+state['account_id']+'/suspend',{'reason':'admin_suspended'})
    user_get(state,base+'domain=example.com&type=A')
    assert 'admin_suspended' in h.api('GET','/api/v1/hosting-accounts/'+state['account_id'])['restrictions']
    h.mutate('/api/v1/hosting-accounts/'+state['account_id']+'/unsuspend',{'reason':'admin_suspended'})
    print('PASS suspended maintenance DNS lookup does not unsuspend hosting')
    print('PASS DNS native smoke; own fixture retained for browser')

def cleanup():
    state=json.loads(journal.read_text())
    for account in reversed(state['accounts']):
        aid=account['account_id']
        if h.api('GET','/api/v1/hosting-accounts/'+aid)['lifecycle']!='deleted':h.mutate('/api/v1/hosting-accounts/'+aid,method='DELETE')
    journal.unlink();print('PASS own DNS fixture accounts and root journal deleted')

if sys.argv[1]=='init':initialize()
elif sys.argv[1]=='cleanup':cleanup()
elif sys.argv[1]=='browser-link':
    state=json.loads(journal.read_text());link=h.api('POST','/api/v1/hosting-accounts/'+state['account_id']+'/login-links',{},201)
    print(json.dumps({'account_id':state['account_id'],'login_url':link['login_url']}))
else:raise SystemExit('Unsupported action')
