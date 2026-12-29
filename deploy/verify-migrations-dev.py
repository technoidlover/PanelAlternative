#!/usr/bin/env python3
"""CLI migration checks use only a random schema in the dedicated test database."""
import hashlib,json,os,pathlib,secrets,subprocess,sys

BINARY=os.environ.get('PANEL_BINARY','/opt/hosting-native/bin/panel.admin-password')

def query(database,sql):
    return subprocess.run(['runuser','-u','hostingpanel','--','psql','-XqAt','-v','ON_ERROR_STOP=1','-d',database],input=sql,text=True,capture_output=True,check=True).stdout.strip()

def snapshot():
    tables=query('hosting_panel',"SELECT tablename FROM pg_tables WHERE schemaname='public' AND tablename<>'schema_migrations' ORDER BY tablename").splitlines()
    result={}
    for table in tables:
        quoted='"'+table.replace('"','""')+'"'
        row='to_jsonb(t)'
        if table in ('sessions','login_tokens'):
            row="(to_jsonb(t)-'admin_user_id'-'admin_revision')"
        rows=query('hosting_panel','SELECT COALESCE(jsonb_agg('+row+' ORDER BY '+row+'::text),\'[]\'::jsonb)::text FROM public.'+quoted+' t')
        result[table]=hashlib.sha256(rows.encode()).hexdigest()
    return result

def cli_checks():
    name='migration_cli_'+secrets.token_hex(10)
    def sql(text):return query('hosting_panel_test','SET search_path='+name+';\n'+text)
    def panel(*args,read_only=False,unreachable=False):
        dsn='postgresql:///hosting_panel_test?host=/var/run/postgresql&user=hostingpanel&search_path='+name
        if read_only:dsn+='&default_transaction_read_only=on'
        if unreachable:dsn='postgresql:///hosting_panel_test?host=/run/hosting-native-does-not-exist&user=hostingpanel'
        return subprocess.run(['runuser','-u','hostingpanel','--','env','DATABASE_URL='+dsn,'BOOTSTRAP_API_KEY='+'synthetic-test-key-'+'a'*64,BINARY,*args],capture_output=True,text=True,timeout=90)
    query('hosting_panel_test','CREATE SCHEMA '+name)
    try:
        before=panel('--schema-status')
        assert before.returncode!=0 and json.loads(before.stdout)['uninitialized']
        start=panel()
        assert start.returncode!=0 and 'schema is incompatible' in start.stderr and 'bootstrap failed' not in start.stderr
        assert sql("SELECT count(*) FROM pg_class WHERE relnamespace=current_schema()::regnamespace")=='0'
        print('PASS missing ledger inspection/startup fail before bootstrap or DDL',flush=True)
        first=panel('--migrate');assert first.returncode==0,first.stderr
        state=panel('--schema-status',read_only=True);assert state.returncode==0,state.stderr
        record=json.loads(state.stdout)
        assert record['compatible'] and record['current_version']==record['required_version']==2 and len(record['migrations'])==2
        ledger=sql('SELECT row_to_json(m)::text FROM schema_migrations m')
        assert panel('--migrate').returncode==0
        assert sql('SELECT row_to_json(m)::text FROM schema_migrations m')==ledger
        print('PASS migrate/status with read-only transactions; repeated baseline preserves applied_at',flush=True)
        sql("INSERT INTO schema_migrations(version,name,checksum) VALUES(99,'future',repeat('0',64))")
        future=panel('--schema-status')
        assert future.returncode!=0 and json.loads(future.stdout)['error']=='schema_inspection_failed'
        start=panel()
        assert start.returncode!=0 and 'schema is incompatible' in start.stderr
        assert sql('SELECT count(*) FROM api_keys')=='0'
        assert panel('--migrate').returncode!=0
        print('PASS future ledger rejects migrate/startup and leaves bootstrap untouched',flush=True)
        unavailable=panel('--schema-status',unreachable=True)
        assert unavailable.returncode!=0 and json.loads(unavailable.stdout)['error']=='database_unavailable'
        print('PASS unavailable database emits machine-readable nonzero schema status',flush=True)
    finally:
        query('hosting_panel_test','DROP SCHEMA '+name+' CASCADE')
    print('PASS migration CLI checks completed; isolated schema removed',flush=True)

if __name__=='__main__':
    if len(sys.argv)==3 and sys.argv[1]=='snapshot':
        path=pathlib.Path(sys.argv[2]);path.write_text(json.dumps(snapshot(),sort_keys=True)+'\n');os.chmod(path,0o600)
        print('PASS saved application-table digest snapshot')
    elif len(sys.argv)==3 and sys.argv[1]=='compare':
        before=json.loads(pathlib.Path(sys.argv[2]).read_text());after=snapshot()
        assert before==after,'migration changed application rows or table identities'
        print('PASS application-table row digests unchanged by adoption/replay')
    else:cli_checks()
