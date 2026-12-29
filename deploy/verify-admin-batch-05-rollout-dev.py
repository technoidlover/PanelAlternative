#!/usr/bin/env python3
"""Rehearse v5 -> v6 on a newly created isolated database, never production."""
import json
import os
import pathlib
import secrets
import subprocess

assert os.geteuid() == 0
base = pathlib.Path('/opt/hosting-native')
database = 'hosting_b05_rollout_' + secrets.token_hex(6)
env = dict(os.environ, DATABASE_URL=f'postgresql:///{database}?host=/var/run/postgresql&user=hostingpanel')

def run(args, expect=0, data=None):
    p = subprocess.run(args, input=data, text=True, capture_output=True, timeout=90, env=env)
    assert p.returncode == expect, 'isolated rollout failed: ' + args[-1] + ': ' + p.stderr[:600]
    return p.stdout

def panel(name, flag, expect=0):
    return run(['runuser','-u','hostingpanel','--',str(base/'bin'/name),flag],expect)

def sql(statement, expect=0):
    return run(['runuser','-u','hostingpanel','--','psql','-X','-qAt','-v','ON_ERROR_STOP=1','-h','/var/run/postgresql','-d',database],expect,statement)

created = False
try:
    run(['runuser','-u','postgres','--','createdb','-O','hostingpanel',database]);created = True
    panel('panel','--migrate')
    old = json.loads(panel('panel','--schema-status'))
    assert old['current_version'] == 5 and old['compatible']
    sql("INSERT INTO accounts(id,username,email,hostname,plan_name,lifecycle,plan_version,disk_quota_override_bytes,quota_revision) VALUES('host_rollout04','rollout04','owner@example.invalid','rollout04.example.test','basic','ready',1,9437184,2)")
    before = sql("SELECT row_to_json(a) FROM accounts a WHERE id='host_rollout04'")
    panel('panel.admin-batch-05','--migrate')
    state = json.loads(panel('panel.admin-batch-05','--schema-status'))
    assert state['current_version'] == 6 and state['compatible']
    assert before == sql("SELECT row_to_json(a) FROM accounts a WHERE id='host_rollout04'")
    assert old['migrations'] == state['migrations'][:5]
    panel('panel','--schema-status',1)
    sql("UPDATE accounts SET disk_quota_override_bytes=0 WHERE id='host_rollout04'")
    assert sql("SELECT disk_quota_override_bytes FROM accounts WHERE id='host_rollout04'").strip() == '0'
    # Repeat explicit migrate must not replay DDL or change the ledger.
    ledger = sql("SELECT row_to_json(m) FROM schema_migrations m ORDER BY version")
    panel('panel.admin-batch-05','--migrate')
    assert ledger == sql("SELECT row_to_json(m) FROM schema_migrations m ORDER BY version")
    result={'pass':True,'schema':6,'isolated_database':True,'checks':['v5 upgrades to v6','v1-v5 identities preserved','account metadata preserved','old binary rejects v6','explicit unlimited persists','migration replay leaves ledger unchanged'],'recovery':'roll-forward after new feature state; no automatic downgrade'}
    (base/'.local/admin-batch-05-rollout-result.json').write_text(json.dumps(result,indent=2)+'\n')
    print(json.dumps(result))
finally:
    if created: run(['runuser','-u','postgres','--','dropdb',database])
