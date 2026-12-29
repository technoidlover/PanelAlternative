#!/usr/bin/env python3
"""Real TLS tenant password/cookie lifecycle. No passwords/tokens are printed."""
import base64
import concurrent.futures
import http.client
import importlib.util
import json
import pathlib
import secrets
import ssl
import time

spec=importlib.util.spec_from_file_location('support',pathlib.Path(__file__).with_name('verify-database-users-dev.py'))
s=importlib.util.module_from_spec(spec);spec.loader.exec_module(s)
checks=[]
created=[]


def check(label):
    checks.append(label);print('PASS '+label,flush=True)


def request(method,path,body=None,cookie=None,csrf=None,port=2083,expected=200,ip='127.0.0.2',bearer=None,origin=None):
    c=http.client.HTTPSConnection('127.0.0.1',port,context=s.tls,timeout=30,source_address=(ip,0))
    headers={'Content-Type':'application/json','Origin':origin or 'https://127.0.0.1:'+str(port)}
    if cookie:headers['Cookie']=cookie
    if csrf:headers['X-CSRF-Token']=csrf
    if bearer:headers['Authorization']='Bearer '+bearer
    try:
        c.request(method,path,None if body is None else json.dumps(body).encode(),headers)
        r=c.getresponse();data=r.read();status=r.status;raw_cookie=r.getheader('Set-Cookie')
    finally:c.close()
    allowed=expected if isinstance(expected,tuple) else (expected,)
    assert status in allowed,f'password API status {status}, expected {expected}'
    return (json.loads(data) if data else None,raw_cookie,status)


def login(username,password,ip='127.0.0.2',expected=200):
    data,cookie,status=request('POST','/api/v1/browser/password-login',dict(username=username,password=password),ip=ip,expected=expected)
    if status==200:
        assert cookie and cookie.startswith('__Host-hn_user=') and all(x in cookie for x in ['Secure','HttpOnly','SameSite=Strict','Path=/'])
        assert data['role']=='user' and set(data['scopes'])=={'hosting.read','hosting.files.read','hosting.files.write','hosting.runtime','hosting.databases','hosting.database_users'}
        assert not {'password','password_hash','token','session_token'}.intersection(data)
        return data,cookie.split(';',1)[0]
    return data,None


def create_host():
    name='pwu'+secrets.token_hex(4)
    result=s.api('POST','/api/v1/hosting-accounts',dict(username=name,email='shared-owner@example.invalid',hostname=name+'.example.com',plan_name='basic'),202)
    created.append((result['account_id'],name));s.wait(result['job_id'])
    return '/api/v1/hosting-accounts/'+result['account_id'],name


def set_password(base,password,revision,key=None):
    return s.api('POST',base+'/panel-password',dict(expected_revision=revision,password=password),200,key)


def run():
    base,name=create_host();other,other_name=create_host()
    first='Initial!'+secrets.token_hex(16);second='Rotated!'+secrets.token_hex(16);third='Changed!'+secrets.token_hex(16)
    idem=secrets.token_hex(12)
    metadata=set_password(base,first,0,idem)
    assert metadata['enabled'] and metadata['revision']==1
    assert set_password(base,first,0,idem)==metadata
    set_password(other,second,0)
    session,cookie=login(name,first)
    other_session,other_cookie=login(other_name,second,'127.0.0.3')
    request('GET','/api/v1/browser/session',cookie=cookie)
    request('GET',other,cookie=cookie,expected=404)
    request('GET','/api/v1/browser/session',port=2087,cookie=cookie.replace('__Host-hn_user=','__Host-hn_admin='),expected=401)
    request('GET','/api/v1/me',bearer=cookie.split('=',1)[1],expected=401)
    check('separate usernames sharing contact email; scoped secure user cookie; cross-account/port/Bearer denied')
    path=base+'/files/content'
    request('PUT',path,dict(area='public_html',path='password-smoke.txt',content_base64=base64.b64encode(b'password session owned file').decode(),expected_sha256=''),cookie=cookie,csrf=session['csrf_token'])
    request('POST','/api/v1/browser/password',dict(current_password=first,new_password=second),cookie=cookie,csrf='bad',expected=403)
    check('password session can manage own files; password change requires session CSRF')
    old_link=s.api('POST',base+'/login-links',{},201)['login_token']
    set_password(base,second,1)
    request('GET','/api/v1/browser/session',cookie=cookie,expected=401)
    request('GET','/api/v1/browser/session',cookie=other_cookie)
    request('POST','/api/v1/browser/exchange',dict(token=old_link),expected=401)
    login(name,first,expected=401)
    session,cookie=login(name,second)
    check('admin reset invalidates prior password/cookie/one-time link and preserves other hosting session')
    request('POST','/api/v1/browser/password',dict(current_password=second,new_password=third),cookie=cookie,csrf=session['csrf_token'],expected=204)
    request('GET','/api/v1/browser/session',cookie=cookie,expected=401)
    session,cookie=login(name,third)
    s.api('DELETE',base+'/panel-password',dict(expected_revision=3),200)
    request('GET','/api/v1/browser/session',cookie=cookie,expected=401)
    login(name,third,expected=401)
    check('user change clears own/sibling sessions; disable clears verifier and rejects password login')
    set_password(base,third,4)
    for _ in range(5):login(name,first,'127.0.0.4',401)
    login(name,third,'127.0.0.4',401)
    set_password(base,third,5)
    login(name,third,'127.0.0.4')
    check('persistent five-failure lock cannot be bypassed by correct password; operator reset recovers')
    request('POST','/api/v1/browser/password-login',dict(username=name,password=third),ip='127.0.0.5',origin='https://127.0.0.1:2087',expected=403)
    memory=pathlib.Path('/sys/fs/cgroup/system.slice/hosting-panel.service/memory.events')
    before=memory.read_text()
    def unknown(i):
        return request('POST','/api/v1/browser/password-login',dict(username='missingtenant',password=first),ip='127.0.0.'+str(10+i),expected=(401,503))[2]
    with concurrent.futures.ThreadPoolExecutor(max_workers=6) as pool: statuses=list(pool.map(unknown,range(6)))
    assert 503 in statuses and 401 in statuses
    assert memory.read_text().split('oom_kill ')[1].splitlines()[0]==before.split('oom_kill ')[1].splitlines()[0]
    peak=int(pathlib.Path('/sys/fs/cgroup/system.slice/hosting-panel.service/memory.peak').read_text())
    assert peak<256*1024*1024,'password load exceeded service memory budget'
    check('same-origin protection and bounded concurrent dummy hashing under 256MiB service without OOM')
    print('password-load memory peak bytes',peak,flush=True)


def cleanup():
    for aid,name in reversed(created):
        base='/api/v1/hosting-accounts/'+aid
        if s.api('GET',base)['lifecycle']!='deleted':s.mutate(base,method='DELETE')
    if created:check('all own test hostings and credentials deleted')


if __name__=='__main__':
    try:run()
    finally:cleanup()
    print('PASS panel password smoke completed; '+str(len(checks))+' checks')
