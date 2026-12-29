#!/usr/bin/env bash
set -euo pipefail
test "$(id -u)" = 0
python3 - <<'PY'
import hashlib
import json
import os
import pathlib
import stat
import subprocess
import tempfile

CONFIG = pathlib.Path('/etc/postgresql/16/hosting/pg_hba.conf')
MARKER = CONFIG.parent / '.hosting-native-tenant-cluster'
STATE = pathlib.Path('/var/lib/hosting-native-database-users-bootstrap')
BLOCK = b'''# BEGIN hosting-native database-users v1
local /^hn_[a-z0-9_]+$ /^hnu_[a-f0-9]{24}$ scram-sha-256
local all /^hnu_[a-f0-9]{24}$ reject
# END hosting-native database-users v1
'''
assert '150.95.105.71' in subprocess.check_output(['/usr/bin/hostname', '-I'], text=True).split(), 'unexpected development node'
import pwd
postgres = pwd.getpwnam('postgres').pw_uid

def trusted(path, owners, directory=False):
    info = path.lstat()
    assert (stat.S_ISDIR(info.st_mode) if directory else stat.S_ISREG(info.st_mode)), 'unexpected file type: '+str(path)
    assert info.st_uid in owners and info.st_mode & 0o022 == 0, 'untrusted ownership or mode: '+str(path)
    return info

for parent in reversed(CONFIG.parents):
    trusted(parent, {0, postgres}, True)
original_stat = trusted(CONFIG, {0, postgres})
assert trusted(MARKER, {0}).st_mode & 0o777 == 0o600, 'untrusted cluster marker'
assert MARKER.stat().st_size == 0, 'unexpected cluster marker contents'
trusted(STATE.parent, {0}, True)
if not STATE.exists():
    STATE.mkdir(mode=0o700)
assert trusted(STATE, {0}, True).st_mode & 0o777 == 0o700

def atomic(path, data, uid=0, gid=0, mode=0o600):
    fd, temporary = tempfile.mkstemp(prefix='.dbusers-', dir=path.parent)
    try:
        os.fchmod(fd, mode)
        os.fchown(fd, uid, gid)
        with os.fdopen(fd, 'wb') as output:
            output.write(data)
            output.flush()
            os.fsync(output.fileno())
        os.replace(temporary, path)
        descriptor = os.open(path.parent, os.O_DIRECTORY)
        try: os.fsync(descriptor)
        finally: os.close(descriptor)
    finally:
        if os.path.exists(temporary): os.unlink(temporary)

def sql(query):
    result = subprocess.run(['/usr/sbin/runuser','-u','postgres','--','/usr/bin/psql','-X','-qAt','-h','/var/run/postgresql','-p','5433','-U','postgres','-d','postgres','-v','ON_ERROR_STOP=1'],
                            input=query,text=True,capture_output=True,timeout=10,
                            env={'PATH':'/usr/sbin:/usr/bin:/sbin:/bin','LANG':'C','PGCONNECT_TIMEOUT':'2'})
    assert result.returncode == 0, 'tenant PostgreSQL verification failed'
    return result.stdout.strip()

assert sql('SHOW hba_file') == str(CONFIG), 'unexpected tenant HBA file'
assert sql('SHOW config_file') == '/etc/postgresql/16/hosting/postgresql.conf', 'unexpected cluster'
assert sql('SHOW listen_addresses') == '', 'tenant PostgreSQL must remain Unix-only'
assert sql('SHOW port') == '5433'

def digest(data): return hashlib.sha256(data).hexdigest()

ledger_path, backup_path = STATE/'ledger.json', STATE/'pg_hba.conf.before'
current = CONFIG.read_bytes()
if ledger_path.exists():
    assert trusted(ledger_path, {0}).st_mode & 0o777 == 0o600
    ledger = json.loads(ledger_path.read_text())
    assert ledger.get('version') == 1
    assert trusted(backup_path, {0}).st_mode & 0o777 == 0o600
    before = backup_path.read_bytes()
    assert digest(before) == ledger['before_sha256'], 'backup changed'
    desired = BLOCK + before
    assert digest(desired) == ledger['after_sha256'], 'installer version or ledger changed'
    assert digest(current) in {ledger['before_sha256'],ledger['after_sha256']}, 'manual HBA drift; refusing overwrite'
else:
    assert not backup_path.exists(), 'unowned backup exists'
    assert b'hosting-native database-users' not in current and b'hnu_' not in current, 'unmanaged credential HBA rules exist'
    before = current
    desired = BLOCK + before
    atomic(backup_path, before)
    ledger = dict(version=1,before_sha256=digest(before),after_sha256=digest(desired))
    atomic(ledger_path,json.dumps(ledger,sort_keys=True).encode())

changed = current != desired
try:
    if changed:
        atomic(CONFIG,desired,original_stat.st_uid,original_stat.st_gid,stat.S_IMODE(original_stat.st_mode))
    assert sql('SELECT count(*) FROM pg_hba_file_rules WHERE error IS NOT NULL') == '0', 'invalid HBA rules'
    assert sql("SELECT count(*) FROM pg_hba_file_rules WHERE line_number=2 AND type='local' AND auth_method='scram-sha-256'") == '1'
    assert sql("SELECT count(*) FROM pg_hba_file_rules WHERE line_number=3 AND type='local' AND auth_method='reject'") == '1'
    subprocess.run(['/usr/bin/pg_ctlcluster','16','hosting','reload'],check=True,timeout=15)
    assert sql('SHOW listen_addresses') == ''
except BaseException:
    if changed and CONFIG.read_bytes() == desired:
        atomic(CONFIG,current,original_stat.st_uid,original_stat.st_gid,stat.S_IMODE(original_stat.st_mode))
        subprocess.run(['/usr/bin/pg_ctlcluster','16','hosting','reload'],check=True,timeout=15)
    raise
print('PASS managed PostgreSQL credential HBA installed; tenant Unix-only and peer rules retained')
PY
