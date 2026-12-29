#!/usr/bin/env python3
"""Rehearse additive migration and guarded rollback in an isolated database."""
import json
import os
import pathlib
import secrets
import subprocess

assert os.geteuid()==0
base=pathlib.Path('/opt/hosting-native')
database='hosting_b03_rollout_'+secrets.token_hex(6)
env=dict(os.environ,DATABASE_URL=f'postgresql:///{database}?host=/var/run/postgresql&user=hostingpanel')
old_binary=os.environ.get('OLD_PANEL_BINARY','panel')
def run(args,expect=0,input=None):
    p=subprocess.run(args,input=input,text=True,capture_output=True,timeout=90,env=env)
    assert p.returncode==expect, 'isolated rollout command unexpected exit: '+args[-1]
    return p.stdout
def panel(binary,flag,expect=0):
    return run(['runuser','-u','hostingpanel','--',str(base/'bin'/binary),flag],expect)
def sql(statement,expect=0):
    return run(['runuser','-u','hostingpanel','--','psql','-X','-qAt','-v','ON_ERROR_STOP=1','-h','/var/run/postgresql','-d',database],expect,statement)
rollback=(base/'rollback-account-quota-v4.sql').read_text()
created=False
try:
    run(['runuser','-u','postgres','--','createdb','-O','hostingpanel',database]);created=True
    panel('panel.admin-batch-03','--migrate')
    assert json.loads(panel('panel.admin-batch-03','--schema-status'))['current_version']==4
    panel(old_binary,'--schema-status',1)
    sql(rollback)
    assert json.loads(panel(old_binary,'--schema-status'))['compatible']
    panel('panel.admin-batch-03','--migrate')
    sql("INSERT INTO accounts(id,username,email,hostname,plan_name,lifecycle,plan_version) VALUES('host_b03rollback','b03rollback','b03@example.invalid','b03rollback.example.test','basic','ready',1); UPDATE accounts SET disk_quota_override_bytes=9437184,quota_revision=1 WHERE id='host_b03rollback';")
    sql(rollback,3)
    assert json.loads(panel('panel.admin-batch-03','--schema-status'))['current_version']==4
    assert sql("SELECT disk_quota_override_bytes FROM accounts WHERE id='host_b03rollback'").strip()=='9437184'
    sql("UPDATE accounts SET disk_quota_override_bytes=NULL;DELETE FROM schema_migrations;")
    sql(rollback,3)
    assert sql("SELECT count(*) FROM information_schema.columns WHERE table_schema='public' AND table_name='accounts' AND column_name='quota_revision'").strip()=='1'
    result={'pass':True,'isolated_database':True,'checks':['new binary migrates v4','old binary refuses v4','guarded no-override rollback permits old v3','re-migration succeeds','custom quota blocks rollback and remains intact','empty migration ledger blocks rollback']}
    (base/'.local/admin-batch-03-rollout-result.json').write_text(json.dumps(result,indent=2)+'\n')
    print(json.dumps(result))
finally:
    if created:run(['runuser','-u','postgres','--','dropdb',database])
