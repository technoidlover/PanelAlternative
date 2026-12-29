#!/usr/bin/env python3
"""Owned installer drift/refusal and staged transport boundaries; no mail DATA."""
import hashlib
import json
import os
from pathlib import Path
import smtplib
import stat
import subprocess
import tempfile

assert os.geteuid()==0
environment=Path('/etc/hosting-native/mail-router.env')
metadata=environment.lstat()
assert stat.S_ISREG(metadata.st_mode) and (metadata.st_uid,metadata.st_gid,metadata.st_nlink)==(0,0,1)
original=environment.read_bytes()
manifest=json.loads(Path('/var/lib/hosting-native-smtp-routing/current-hashes.json').read_text())
assert hashlib.sha256(original).hexdigest()==manifest[str(environment)]['sha256']
changed=original+b'\n# controlled SMTP installer drift fixture\n'
try:
    environment.write_bytes(changed)
    result=subprocess.run(['bash','/opt/hosting-native/deploy/install-smtp-routing-dev.sh'],capture_output=True,text=True,timeout=30)
    assert result.returncode!=0 and 'Manual drift; refusing overwrite' in result.stderr, 'Installer accepted managed-file drift'
    assert environment.read_bytes()==changed,'Installer overwrote manual drift'
finally:
    assert environment.read_bytes()==changed,'Concurrent change preserved; restore requires operator review'
    fd,temporary=tempfile.mkstemp(prefix='.smtp-restore-',dir=environment.parent)
    try:
        with os.fdopen(fd,'wb') as handle:
            handle.write(original);handle.flush();os.fchmod(handle.fileno(),stat.S_IMODE(metadata.st_mode));os.fchown(handle.fileno(),metadata.st_uid,metadata.st_gid);os.fsync(handle.fileno())
        os.replace(temporary,environment)
    finally:
        if os.path.exists(temporary):os.unlink(temporary)
assert hashlib.sha256(environment.read_bytes()).hexdigest()==manifest[str(environment)]['sha256']
print('PASS installer refuses manual drift without overwriting; original managed bytes restored')
probe=subprocess.run(['runuser','-u','nobody','--','python3','-c',"import socket;s=socket.socket(socket.AF_UNIX);s.connect('/run/hosting-native-smtp/socketmap')"],capture_output=True)
assert probe.returncode!=0 and b'PermissionError' in probe.stderr,'Unprivileged UID reached routing socket'
print('PASS unprivileged UID cannot connect routing socket')
with smtplib.SMTP('127.0.0.1',2525,timeout=10) as client:
    client.ehlo('config-fixture.invalid')
    assert not client.has_extn('auth') and not client.has_extn('smtputf8')
    assert client.esmtp_features.get('size')=='1048576'
    code,_=client.mail('fixture@example.invalid',options=['SIZE=1048577'])
    assert code==552,'Staged size limit not enforced before DATA'
    client.rset()
print('PASS staged 1MiB size bound, no SMTPUTF8/AUTH; no DATA sent')
