#!/usr/bin/env python3
"""Restore real PostgreSQL/MariaDB local snapshots into fresh same-hosting databases."""
import http.client
import importlib.util
import json
import pathlib
import secrets
import socket
import stat
import subprocess

spec=importlib.util.spec_from_file_location('maria_smoke',pathlib.Path(__file__).with_name('verify-mariadb-users-dev.py'))
m=importlib.util.module_from_spec(spec)
spec.loader.exec_module(m)
s=m.s
checks=[]


def check(message):
    checks.append(message)
    print('PASS '+message,flush=True)


def native(request):
    connection=http.client.HTTPConnection('localhost',timeout=30)
    connection.sock=socket.socket(socket.AF_UNIX,socket.SOCK_STREAM)
    connection.sock.connect('/run/hosting-native/agent.sock')
    try:
        connection.request('POST','/v1/database-backups/restore',json.dumps(request),{'Content-Type':'application/json'})
        result=connection.getresponse()
        result.read()
        return result.status
    finally:
        connection.close()


def query(owner,database,engine,sql):
    if engine=='postgresql':return s.psql(database,sql,'hp_'+owner)
    return m.sql('USE `'+database+'`; '+sql,owner)


def run():
    base,owner,pg=s.create_host('postgresql','bku')
    s.mutate(base+'/databases',dict(engine='mariadb',name='my_app'))
    databases=s.api('GET',base+'/databases')['data']
    endpoint=base+'/database-backups'
    for database in databases:
        engine,name=database['engine'],database['database_name']
        query(owner,name,engine,'CREATE TABLE parent_data(id integer PRIMARY KEY,amount integer); INSERT INTO parent_data VALUES(1,17),(2,23); CREATE TABLE child_data(id integer PRIMARY KEY,parent_id integer REFERENCES parent_data(id)); INSERT INTO child_data VALUES(1,1);')
        generated='serial PRIMARY KEY' if engine=='postgresql' else 'integer PRIMARY KEY AUTO_INCREMENT'
        query(owner,name,engine,'CREATE TABLE sequence_data(id '+generated+",note varchar(80)); INSERT INTO sequence_data(note) VALUES('Dữ liệu ''quoted''');")
        label='before_'+('pg' if engine=='postgresql' else 'my')
        body=dict(database_id=database['id'],label=label)
        key=secrets.token_hex(12)
        ack=s.api('POST',endpoint,body,202,key)
        assert s.api('POST',endpoint,body,202,key)['job_id']==ack['job_id']
        s.wait(ack['job_id'])
        backup=next(b for b in s.api('GET',endpoint)['data'] if b['label']==label)
        assert backup['status']=='ready' and 0<backup['size_bytes']<=67108864 and len(backup['sha256'])==64
        artifact=pathlib.Path('/var/lib/hosting-native-database-backups')/(owner+'-'+backup['id']+'.archive')
        info=artifact.lstat()
        assert stat.S_ISREG(info.st_mode) and stat.S_IMODE(info.st_mode)==0o600 and info.st_uid==0
        denied=subprocess.run(['/usr/sbin/runuser','-u','hp_'+owner,'--','/usr/bin/test','-r',str(artifact)]).returncode
        assert denied!=0, 'tenant can read private root backup archive'
        check(engine+' snapshot published once with bounded digest metadata and private archive')
        query(owner,name,engine,'UPDATE parent_data SET amount=999 WHERE id=1;')
        clone='restore_'+('pg' if engine=='postgresql' else 'my')
        restore=s.api('POST',endpoint+'/'+backup['id']+'/restore',dict(name=clone),202)
        s.wait(restore['job_id'])
        target=next(d for d in s.api('GET',base+'/databases')['data'] if d['name']==clone)
        assert query(owner,target['database_name'],engine,'SELECT SUM(amount) FROM parent_data')=='40'
        assert query(owner,name,engine,'SELECT amount FROM parent_data WHERE id=1')=='999'
        assert query(owner,target['database_name'],engine,'SELECT COUNT(*) FROM child_data')=='1'
        assert query(owner,target['database_name'],engine,'SELECT note FROM sequence_data')=="Dữ liệu 'quoted'"
        query(owner,target['database_name'],engine,"INSERT INTO sequence_data(note) VALUES('after restore')")
        assert query(owner,target['database_name'],engine,'SELECT MAX(id) FROM sequence_data')=='2'
        check(engine+' fresh clone restores snapshot rows and preserves live source changes')
        query(owner,target['database_name'],engine,'INSERT INTO parent_data VALUES(3,31)')
        generation=s.api('GET','/api/v1/jobs/'+restore['job_id'])['generation']
        request=dict(username=owner,account_id=s.created[0][0],generation=generation,backup_id=backup['id'],
                     database_id=target['id'],engine=engine,name=clone)
        assert native(request)==200
        assert query(owner,target['database_name'],engine,'SELECT SUM(amount) FROM parent_data')=='71'
        check(engine+' native retry returns completed journal without replacing later application writes')
        s.api('POST',endpoint+'/'+backup['id']+'/restore',dict(name=clone),409)
        s.mutate(base+'/databases/'+database['id'],method='DELETE')
        clone_after='after_'+('pg' if engine=='postgresql' else 'my')
        s.mutate(endpoint+'/'+backup['id']+'/restore',dict(name=clone_after))
        after=next(d for d in s.api('GET',base+'/databases')['data'] if d['name']==clone_after)
        assert query(owner,after['database_name'],engine,'SELECT SUM(amount) FROM parent_data')=='40'
        check(engine+' snapshot remains restorable after source database deletion')
        if engine=='postgresql':
            s.mutate(endpoint+'/'+backup['id'],method='DELETE')
            assert not artifact.exists()
            s.api('POST',endpoint+'/'+backup['id']+'/restore',dict(name='deleted_backup'),409)
            check('explicit backup deletion removes artifact and disables restore')
        # MariaDB snapshot is retained until hosting deletion to verify full cleanup.


def cleanup():
    for aid,name in reversed(s.created):
        base='/api/v1/hosting-accounts/'+aid
        databases=s.api('GET',base+'/databases')['data']
        if s.api('GET',base)['lifecycle']!='deleted':s.mutate(base,method='DELETE')
        for database in databases:
            if database['engine']=='postgresql':
                assert s.psql('postgres',"SELECT count(*) FROM pg_database WHERE datname='"+database['database_name']+"'")=='0'
            else:
                assert m.sql("SELECT COUNT(*) FROM information_schema.SCHEMATA WHERE SCHEMA_NAME='"+database['database_name']+"'")=='0'
        root=pathlib.Path('/var/lib/hosting-native-database-backups')
        assert not list(root.glob(name+'-*.archive'))
        ledger=json.loads((root/(name+'.json')).read_text())
        assert not ledger.get('Records') and not ledger.get('Restores') and not ledger.get('Fresh')
        check('own hosting databases/archives removed and minimal backup deletion fence retained')


if __name__=='__main__':
    try:run()
    finally:cleanup()
    print('PASS database backup smoke completed; '+str(len(checks))+' checks')
