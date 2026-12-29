#!/usr/bin/env python3
"""Owned hosting files and CSR fixtures only; no overwrite of existing tenants."""
import base64
import hashlib
import importlib.util
import json
import os
import pathlib
import re
import secrets
import stat
import subprocess

assert os.geteuid()==0
base=pathlib.Path('/opt/hosting-native')
spec=importlib.util.spec_from_file_location('s2_helpers',base/'verify-database-users-dev.py')
h=importlib.util.module_from_spec(spec);spec.loader.exec_module(h)
suffix=secrets.token_hex(4);username='s2bk'+suffix;aid=None;csr=None;checks=[]
def check(value,label):
    assert value,label
    checks.append(label)
def getfile(area,path):
    return h.api('GET','/api/v1/hosting-accounts/'+aid+'/files/content?area='+area+'&path='+path)
def putfile(value,expected=''):
    return h.api('PUT','/api/v1/hosting-accounts/'+aid+'/files/content',dict(area='public_html',path='checkpoint.txt',content_base64=base64.b64encode(value).decode(),expected_sha256=expected))
try:
    out=h.api('POST','/api/v1/hosting-accounts',dict(username=username,email='s2@example.invalid',hostname=username+'.example.test',plan_name='basic'),202)
    aid=out['account_id'];h.wait(out['job_id']);ep='/api/v1/hosting-accounts/'+aid+'/file-backups'
    check(h.api('GET',ep)['data']==[],'owned hosting starts with an empty file backup catalogue')
    putfile(b'before backup')
    body=dict(area='public_html',label='before_change',confirmation=username)
    key='s2-create-'+suffix;out=h.api('POST',ep,body,200,key);backup=out['backup']
    check(out['status']=='ready' and backup['size_bytes']>0,'file backup exports tenant data and reports ready')
    check(h.api('POST',ep,body,200,key)==out,'backup create replay preserves native identity and archive')
    archive=pathlib.Path('/var/lib/hosting-native-file-backups')/(backup['id']+'.zip')
    check(hashlib.sha256(archive.read_bytes()).hexdigest()==backup['sha256'] and stat.S_IMODE(archive.stat().st_mode)==0o600 and archive.stat().st_uid==0,'backup archive SHA256 and root-only ownership agree with receipt')
    current=getfile('public_html','checkpoint.txt');putfile(b'after backup',current['sha256'])
    restore=h.api('POST',ep+'/'+backup['id']+'/restore',dict(confirmation=username),200,'s2-restore-'+suffix)
    recovery=restore['restored_path'].removeprefix('private/')
    recovered=getfile('private',recovery+'/public_html/checkpoint.txt')
    check(base64.b64decode(recovered['content_base64'])==b'before backup','restore recovers snapshot bytes into an isolated private directory')
    check(base64.b64decode(getfile('public_html','checkpoint.txt')['content_base64'])==b'after backup','restore preserves the live website file')
    check(h.api('POST',ep+'/'+backup['id']+'/restore',dict(confirmation=username),200,'s2-restore-'+suffix)==restore,'restore replay returns the same directory without repeating extraction')
    h.api('DELETE',ep+'/'+backup['id'],dict(confirmation='wrong'),409,'s2-wrong-'+suffix)
    check(archive.exists(),'wrong destructive confirmation cannot delete the backup')
    deleted=h.api('DELETE',ep+'/'+backup['id'],dict(confirmation=username),200,'s2-delete-'+suffix)
    check(deleted['status']=='absent' and not archive.exists() and next(b for b in h.api('GET',ep)['data'] if b['id']==backup['id'])['status']=='absent','backup deletion removes archive with native catalogue readback')
    second=h.api('POST',ep,dict(body,label='cleanup_probe'),200,'s2-second-'+suffix)['backup']
    second_path=archive.parent/(second['id']+'.zip')
    check(second_path.exists(),'second owned archive exists for account cleanup verification')
    out=h.api('DELETE','/api/v1/hosting-accounts/'+aid,expected=202);h.wait(out['job_id']);aid=None
    check(not second_path.exists() and not pathlib.Path('/srv/hosting-native/accounts',username).exists(),'deleting hosting purges backup archives and restored account files')
    hostname='s2csr-'+suffix+'.example.test';csrkey='s2-csr-'+suffix
    csr=h.api('POST','/api/v1/admin/tls/csr',dict(hostname=hostname,confirmation=hostname),200,csrkey)
    check(re.fullmatch(r'csr_[a-f0-9]{24}',csr['id']) is not None and 'PRIVATE KEY' not in json.dumps(csr),'CSR response contains public material only')
    der=base64.b64decode(''.join(line for line in csr['csr_pem'].splitlines() if not line.startswith('-----')))
    check(hashlib.sha256(der).hexdigest()==csr['sha256'],'CSR DER SHA256 agrees with API fingerprint')
    result=subprocess.run(['/usr/bin/openssl','req','-noout','-verify'],input=csr['csr_pem'],text=True,capture_output=True,timeout=10)
    check(result.returncode==0,'OpenSSL verifies native CSR signature')
    keypath=pathlib.Path('/var/lib/hosting-native-tls-requests')/(csr['id']+'.key.pem')
    check(keypath.stat().st_uid==0 and stat.S_IMODE(keypath.stat().st_mode)==0o600,'CSR private key is retained as a root-only file')
    check(h.api('POST','/api/v1/admin/tls/csr',dict(hostname=hostname,confirmation=hostname),200,csrkey)==csr,'CSR replay preserves key request and public receipt')
finally:
    if aid:
        out=h.api('DELETE','/api/v1/hosting-accounts/'+aid,expected=202);h.wait(out['job_id'])
    if csr:
        root=pathlib.Path('/var/lib/hosting-native-tls-requests')
        manifest=root/(csr['id']+'.ready.json')
        assert re.fullmatch(r'csr_[a-f0-9]{24}',csr['id']) and json.loads(manifest.read_text())['hostname']=='s2csr-'+suffix+'.example.test'
        for ext in ['.pending.json','.key.pem','.csr.pem','.ready.json']:
            p=root/(csr['id']+ext)
            if p.exists():
                info=p.lstat();assert stat.S_ISREG(info.st_mode) and info.st_uid==0
                p.unlink()
        check(True,'owned unpublished CSR fixture artifacts cleaned without touching other requests')
result={'pass':True,'checks':checks,'fixture_username':username,'csr_fixture_removed':bool(csr)}
dest=base/'.local/admin-session-2-native-result.json';dest.write_text(json.dumps(result,indent=2)+'\n');os.chmod(dest,0o600)
print(json.dumps(result))
