#!/usr/bin/env python3
"""Inject a failing policy candidate, verify owned installer rollback, restore source."""
import hashlib
import json
import os
from pathlib import Path
import smtplib
import stat
import subprocess
import tempfile

assert os.geteuid()==0
assert subprocess.check_output(['postqueue','-j'],text=True).strip()==''
source=Path('/opt/hosting-native/deploy/hosting-mail-policy.service')
metadata=source.lstat()
assert stat.S_ISREG(metadata.st_mode) and (metadata.st_uid,metadata.st_gid,metadata.st_nlink)==(0,0,1)
original=source.read_bytes()
assert original.count(b'ExecStart=/opt/hosting-native/bin/hosting-mail-policy\n')==1
manifest=Path('/var/lib/hosting-native-smtp-routing/current-hashes.json')
ledger_bytes=manifest.read_bytes();owned=json.loads(ledger_bytes)
assert len(owned)==7
units=['hosting-mail-router.socket','hosting-mail-policy.socket','hosting-mail-router.service','hosting-mail-policy.service']
for unit in units:subprocess.run(['systemctl','is-active','--quiet',unit],check=True)
candidate=original.replace(b'ExecStart=/opt/hosting-native/bin/hosting-mail-policy\n',b'ExecStart=/usr/bin/false\n')
try:
    source.write_bytes(candidate)
    result=subprocess.run(['bash','/opt/hosting-native/deploy/install-smtp-routing-dev.sh'],capture_output=True,text=True,timeout=60)
    assert result.returncode!=0 and 'Activation failed; restoring only this transaction.' in result.stderr,'Failing candidate did not reach rollback'
finally:
    assert source.read_bytes()==candidate,'Concurrent source change preserved; operator restoration required'
    fd,temp=tempfile.mkstemp(prefix='.policy-restore-',dir=source.parent)
    try:
        with os.fdopen(fd,'wb') as stream:
            stream.write(original);stream.flush();os.fchmod(stream.fileno(),stat.S_IMODE(metadata.st_mode));os.fchown(stream.fileno(),metadata.st_uid,metadata.st_gid);os.fsync(stream.fileno())
        os.replace(temp,source)
    finally:
        if os.path.exists(temp):os.unlink(temp)
assert manifest.read_bytes()==ledger_bytes,'Rollback changed committed ledger'
for filename,expected in owned.items():
    path=Path(filename);state=path.lstat()
    assert stat.S_ISREG(state.st_mode) and state.st_nlink==1
    actual={'sha256':hashlib.sha256(path.read_bytes()).hexdigest(),'mode':stat.S_IMODE(state.st_mode),'uid':state.st_uid,'gid':state.st_gid}
    assert actual==expected,'Rollback left changed owned file '+filename
for unit in units:subprocess.run(['systemctl','is-active','--quiet',unit],check=True)
subprocess.run(['postfix','check'],check=True)
with smtplib.SMTP('127.0.0.1',25,timeout=8) as client:
    client.ehlo('rollback-fixture.invalid');client.mail('');assert client.rcpt('probe@example.invalid')[0]==554
assert subprocess.check_output(['postqueue','-j'],text=True).strip()==''
print('PASS failed live policy activation rolls back seven owned files, committed ledger and services; public25 remains reject-all; candidate source restored')
