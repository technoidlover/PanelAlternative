#!/usr/bin/env python3
"""MariaDB native credential lifecycle, isolation and mixed-engine smoke suite."""
import importlib.util
import json
import pathlib
import re
import secrets
import subprocess
import time

spec = importlib.util.spec_from_file_location('database_users_support', pathlib.Path(__file__).with_name('verify-database-users-dev.py'))
s = importlib.util.module_from_spec(spec)
spec.loader.exec_module(s)

PHP = r'''$v=json_decode(stream_get_contents(STDIN),true,512,JSON_THROW_ON_ERROR);
try {$d=new PDO('mysql:unix_socket=/run/mysqld/mysqld.sock;dbname='.$v['database'],$v['user'],$v['password'],[PDO::ATTR_ERRMODE=>PDO::ERRMODE_EXCEPTION]);
$q=$d->query($v['sql']);echo json_encode($q->columnCount()>0?$q->fetchAll(PDO::FETCH_COLUMN):[]);}
catch(Throwable $e){fwrite(STDERR,"database operation denied ".$e->getCode()."\n");exit(21);}'''

roles = []
sentinel = None


def sql(query, owner=None):
    command = ['/usr/bin/mariadb','--no-defaults','--protocol=socket','--socket=/run/mysqld/mysqld.sock',
               '--user='+('hp_'+owner if owner else 'root'),'--batch','--skip-column-names','--raw']
    if owner:
        command = ['/usr/sbin/runuser','-u','hp_'+owner,'--']+command
    result = subprocess.run(command,input=query,text=True,capture_output=True,timeout=15)
    assert result.returncode == 0, 'private MariaDB native check failed'
    return result.stdout.strip()


def credentials(user, password, database, query='SELECT 1', ok=True):
    result = subprocess.run(['/usr/bin/php','-r',PHP],input=json.dumps(dict(user=user,password=password,database=database,sql=query)),
                            text=True,capture_output=True,timeout=15)
    assert (result.returncode == 0) == ok, 'MariaDB credential/grant result unexpected: '+result.stderr.strip()
    return json.loads(result.stdout) if result.returncode == 0 else None


def run():
    global sentinel
    base, owner, db = s.create_host('mariadb', 'myu')
    other, _, otherdb = s.create_host('mariadb', 'myu')
    database = db['database_name']
    sql('CREATE TABLE `'+database+'`.existing_data(id integer); INSERT INTO `'+database+'`.existing_data VALUES(1);',owner)
    password, rotated = 'Initial!'+secrets.token_hex(16), 'Rotated!'+secrets.token_hex(16)
    path = base+'/database-users'
    body = dict(database_id=db['id'],name='maria_login',password=password)
    key = secrets.token_hex(12)
    first = s.api('POST',path,body,202,key)
    assert s.api('POST',path,body,202,key)['job_id'] == first['job_id']
    s.wait(first['job_id'])
    listing = s.api('GET',path)
    assert listing['capabilities']['mariadb'] is True
    assert listing['connection']['mariadb_authentication'] == 'mysql_native_password'
    user = listing['data'][0]
    role = user['db_user']
    roles.append(role)
    assert user['engine']=='mariadb' and 'password' not in json.dumps(listing['data']).lower()
    credentials(role,password,database)
    credentials(role,'Wrong!'+secrets.token_hex(16),database,ok=False)
    credentials(role,password,otherdb['database_name'],ok=False)
    credentials(role,password,'mysql',ok=False)
    credentials(role,password,database,'CREATE USER denied_user',ok=False)
    assert sql("SELECT COUNT(*) FROM mysql.global_priv WHERE User='"+role+"' AND Host='localhost' AND JSON_UNQUOTE(JSON_EXTRACT(Priv,'$.plugin'))='mysql_native_password' AND JSON_EXTRACT(Priv,'$.access')=0")=='1'
    s.check('MariaDB PDO login, wrong password and cross-hosting/system-database/global-privilege denial')
    wildcard = database.replace('_','x')
    assert re.fullmatch('[a-z0-9]+',wildcard)
    assert sql("SELECT COUNT(*) FROM information_schema.SCHEMATA WHERE SCHEMA_NAME='"+wildcard+"'")=='0'
    sql('CREATE DATABASE `'+wildcard+'`')
    sentinel = wildcard
    credentials(role,password,wildcard,ok=False)
    s.check('escaped database grant cannot match underscore wildcard sentinel')
    credentials(role,password,database,'INSERT INTO existing_data VALUES(2)')
    assert credentials(role,password,database,'SELECT COUNT(*) FROM existing_data') == [2]
    credentials(role,password,database,'CREATE TABLE login_data(id integer)')
    credentials(role,password,database,'INSERT INTO login_data VALUES(42)')
    assert sql('SELECT id FROM `'+database+'`.login_data',owner)=='42'
    credentials(role,password,database,'CREATE VIEW denied_view AS SELECT 1',ok=False)
    credentials(role,password,database,'CREATE TRIGGER denied_trigger BEFORE INSERT ON login_data FOR EACH ROW SET NEW.id=9',ok=False)
    credentials(role,password,database,'CREATE PROCEDURE denied_procedure() SELECT 1',ok=False)
    s.check('table read/write/DDL works; peer ownership retained; DEFINER object creation denied')
    active = subprocess.Popen(['/usr/bin/php','-r',PHP],stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True)
    active.stdin.write(json.dumps(dict(user=role,password=password,database=database,sql='SELECT SLEEP(120)')))
    active.stdin.close()
    try:
        for _ in range(30):
            if sql("SELECT COUNT(*) FROM information_schema.PROCESSLIST WHERE USER='"+role+"' AND INFO LIKE '%SLEEP%'")=='1':
                break
            time.sleep(.2)
        else:
            raise AssertionError('MariaDB active session did not start')
        s.mutate(path+'/'+user['id']+'/password',dict(expected_revision=1,password=rotated))
        assert active.wait(timeout=8)==21, 'rotation did not kill previous connection'
    finally:
        if active.poll() is None:
            active.kill()
            active.wait(timeout=5)
    credentials(role,password,database,ok=False)
    credentials(role,rotated,database)
    s.api('POST',path+'/'+user['id']+'/password',dict(expected_revision=1,password=password),409)
    s.check('password rotation revokes old secret and active session; stale revision rejected')
    s.mutate(base+'/suspend',dict(reason='billing_suspended'))
    credentials(role,rotated,database,ok=False)
    s.mutate(path+'/'+user['id']+'/password',dict(expected_revision=2,password=password))
    credentials(role,password,database,ok=False)
    s.mutate(base+'/unsuspend',dict(reason='billing_suspended'))
    credentials(role,password,database)
    s.check('suspend and maintenance rotation stay locked until unsuspend')
    s.api('DELETE',base+'/databases/'+db['id'],expected=409)
    s.mutate(path+'/'+user['id'],dict(expected_revision=3),'DELETE')
    credentials(role,password,database,ok=False)
    assert sql('SELECT id FROM `'+database+'`.login_data',owner)=='42'
    assert sql("SELECT COUNT(*) FROM mysql.global_priv WHERE User='"+role+"'")=='0'
    s.api('POST',path,body,409)
    s.check('delete credential keeps tables/data and rejects deleted name reuse')
    s.mutate(base+'/databases',dict(engine='postgresql',name='pg_app'))
    pg = next(d for d in s.api('GET',base+'/databases')['data'] if d['engine']=='postgresql')
    s.mutate(path,dict(database_id=pg['id'],name='pg_login',password=rotated))
    s.mutate(path,dict(database_id=db['id'],name='second_maria_login',password=rotated))
    current = s.api('GET',path)['data']
    roles.extend(u['db_user'] for u in current if u['db_user'] not in roles)
    for item in current:
        if item['state']!='present': continue
        if item['engine']=='postgresql': s.credentials(item['db_user'],rotated,item['database_name'])
        else: credentials(item['db_user'],rotated,item['database_name'])
    s.check('PostgreSQL and MariaDB credentials coexist in one hosting')


def cleanup():
    global sentinel
    for aid, name in reversed(s.created):
        base = '/api/v1/hosting-accounts/'+aid
        databases = s.api('GET',base+'/databases')['data']
        for user in s.api('GET',base+'/database-users')['data']:
            if user['db_user'] not in roles: roles.append(user['db_user'])
        if s.api('GET',base)['lifecycle']!='deleted': s.mutate(base,method='DELETE')
        for database in databases:
            if database['engine']=='mariadb':
                assert sql("SELECT COUNT(*) FROM information_schema.SCHEMATA WHERE SCHEMA_NAME='"+database['database_name']+"'")=='0'
            else:
                assert s.psql('postgres',"SELECT count(*) FROM pg_database WHERE datname='"+database['database_name']+"'")=='0'
        assert sql("SELECT COUNT(*) FROM mysql.global_priv WHERE User='hp_"+name+"'")=='0'
    for role in roles:
        assert sql("SELECT COUNT(*) FROM mysql.global_priv WHERE User='"+role+"'")=='0'
        assert s.psql('postgres',"SELECT count(*) FROM pg_roles WHERE rolname='"+role+"'")=='0'
    if sentinel:
        sql('DROP DATABASE `'+sentinel+'`')
        sentinel = None
    s.check('all own fixtures, native credential users and databases cleaned')


if __name__=='__main__':
    try:
        run()
    finally:
        cleanup()
    print('PASS MariaDB users smoke completed; '+str(len(s.checks))+' checks')
