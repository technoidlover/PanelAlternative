#!/usr/bin/env python3
"""Remove only a specifically identified, unpublished CSR browser fixture."""
import json
import os
import pathlib
import re
import stat
import sys

assert os.geteuid()==0 and len(sys.argv)==3
ident,hostname=sys.argv[1:]
assert re.fullmatch(r'csr_[a-f0-9]{24}',ident)
assert re.fullmatch(r's2ui[a-f0-9]{8}-csr\.example\.test',hostname)
root=pathlib.Path('/var/lib/hosting-native-tls-requests')
manifest=root/(ident+'.ready.json')
data=json.loads(manifest.read_text())
assert data['hostname']==hostname and data['id']==ident
for suffix in ['.pending.json','.key.pem','.csr.pem','.ready.json']:
    target=root/(ident+suffix)
    if target.exists():
        info=target.lstat()
        assert stat.S_ISREG(info.st_mode) and info.st_uid==0
        target.unlink()
print(json.dumps({'pass':True,'unpublished_owned_csr_fixture_removed':ident}))
