CREATE TABLE IF NOT EXISTS plans (
 name text PRIMARY KEY, version integer NOT NULL DEFAULT 1,
 cpu_percent integer NOT NULL CHECK(cpu_percent BETWEEN 1 AND 1600),
 memory_bytes bigint NOT NULL CHECK(memory_bytes BETWEEN 67108864 AND 17179869184),
 tasks_max integer NOT NULL CHECK(tasks_max BETWEEN 16 AND 4096)
);
INSERT INTO plans(name,cpu_percent,memory_bytes,tasks_max) VALUES
 ('basic',100,268435456,64),('business',200,536870912,128)
 ON CONFLICT DO NOTHING;
CREATE TABLE IF NOT EXISTS accounts (
 id text PRIMARY KEY, username text NOT NULL UNIQUE, email text NOT NULL,
 hostname text NOT NULL UNIQUE, plan_name text NOT NULL REFERENCES plans(name),
 lifecycle text NOT NULL CHECK(lifecycle IN ('provisioning','ready','deleting','deleted','failed')),
 restrictions jsonb NOT NULL DEFAULT '[]', created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS api_keys (
 id text PRIMARY KEY, name text NOT NULL, secret_hash text NOT NULL UNIQUE,
 scopes jsonb NOT NULL, cidrs jsonb NOT NULL, account_id text REFERENCES accounts(id),
 expires_at timestamptz, revoked_at timestamptz, created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS hosting_domains (
 id text NOT NULL UNIQUE, account_id text NOT NULL REFERENCES accounts(id),
 hostname text PRIMARY KEY CHECK(hostname=lower(hostname) AND length(hostname) BETWEEN 3 AND 253),
 kind text NOT NULL CHECK(kind IN ('primary','alias')),
 state text NOT NULL DEFAULT 'present' CHECK(state IN ('present','absent')),
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS hosting_domains_one_primary ON hosting_domains(account_id) WHERE kind='primary';
CREATE INDEX IF NOT EXISTS hosting_domains_account ON hosting_domains(account_id);
INSERT INTO hosting_domains(id,account_id,hostname,kind,state,created_at)
 SELECT 'dom_'||md5(id),id,hostname,'primary',CASE WHEN lifecycle='deleted' THEN 'absent' ELSE 'present' END,created_at FROM accounts
 ON CONFLICT(hostname) DO NOTHING;
DO $$ BEGIN
 IF EXISTS (SELECT 1 FROM accounts a LEFT JOIN hosting_domains d ON d.hostname=a.hostname
            WHERE d.hostname IS NULL OR d.account_id<>a.id OR d.kind<>'primary') THEN
  RAISE EXCEPTION 'domain reservation conflicts with an existing primary hostname';
 END IF;
END $$;


CREATE TABLE IF NOT EXISTS jobs (
 id text PRIMARY KEY, account_id text NOT NULL REFERENCES accounts(id),
 operation text NOT NULL CHECK(operation IN ('apply','delete')),
 status text NOT NULL CHECK(status IN ('queued','running','succeeded','failed')),
 attempts integer NOT NULL DEFAULT 0, lease_until timestamptz,
 run_after timestamptz NOT NULL DEFAULT now(), error text NOT NULL DEFAULT '',
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS jobs_poll ON jobs(status,run_after,created_at);
CREATE UNIQUE INDEX IF NOT EXISTS one_active_job_per_account ON jobs(account_id) WHERE status IN ('queued','running');
CREATE TABLE IF NOT EXISTS idempotency (
 key_id text NOT NULL REFERENCES api_keys(id), request_key text NOT NULL,
 fingerprint text NOT NULL, job_id text NOT NULL REFERENCES jobs(id),
 PRIMARY KEY(key_id,request_key)
);
CREATE TABLE IF NOT EXISTS login_tokens (
 secret_hash text PRIMARY KEY, account_id text REFERENCES accounts(id),
 role text NOT NULL CHECK(role IN ('admin','user')), expires_at timestamptz NOT NULL,
 consumed_at timestamptz
);
CREATE TABLE IF NOT EXISTS sessions (
 secret_hash text PRIMARY KEY, account_id text REFERENCES accounts(id),
 role text NOT NULL CHECK(role IN ('admin','user')), expires_at timestamptz NOT NULL
);
CREATE TABLE IF NOT EXISTS audit (
 id bigserial PRIMARY KEY, actor text NOT NULL, action text NOT NULL,
 account_id text, request_id text NOT NULL, created_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS browser boolean NOT NULL DEFAULT false;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS csrf_token text NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS source_key_id text REFERENCES api_keys(id);
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS scopes jsonb NOT NULL DEFAULT '["hosting.read"]';
ALTER TABLE login_tokens ADD COLUMN IF NOT EXISTS source_key_id text REFERENCES api_keys(id);
ALTER TABLE login_tokens ADD COLUMN IF NOT EXISTS scopes jsonb NOT NULL DEFAULT '["hosting.read"]';
CREATE INDEX IF NOT EXISTS sessions_expiry ON sessions(expires_at);
CREATE INDEX IF NOT EXISTS login_tokens_expiry ON login_tokens(expires_at);
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS runtime text NOT NULL DEFAULT 'static' CHECK(runtime IN ('static','php','node','java','dotnet'));
DO $$ BEGIN
 IF EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid='accounts'::regclass AND conname='accounts_runtime_check' AND pg_get_constraintdef(oid) NOT LIKE '%java%') THEN
  ALTER TABLE accounts DROP CONSTRAINT accounts_runtime_check;
  ALTER TABLE accounts ADD CONSTRAINT accounts_runtime_check CHECK(runtime IN ('static','php','node','java','dotnet'));
 END IF;
END $$;
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS runtime_version text NOT NULL DEFAULT '';
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS entrypoint text NOT NULL DEFAULT '';
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS node_port integer CHECK(node_port BETWEEN 20000 AND 29999);
CREATE UNIQUE INDEX IF NOT EXISTS accounts_node_port_unique ON accounts(node_port) WHERE node_port IS NOT NULL;
CREATE TABLE IF NOT EXISTS hosting_databases (
 id text PRIMARY KEY, account_id text NOT NULL REFERENCES accounts(id),
 engine text NOT NULL CHECK(engine IN ('postgresql','mariadb')),
 name text NOT NULL CHECK(name ~ '^[a-z][a-z0-9_]{0,23}$'),
 database_name text NOT NULL, db_user text NOT NULL,
 state text NOT NULL DEFAULT 'present' CHECK(state IN ('present','absent')),
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(account_id,engine,name), UNIQUE(engine,database_name)
);
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS sftp_enabled boolean NOT NULL DEFAULT false;
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS sftp_port integer CHECK(sftp_port BETWEEN 30000 AND 39999);
CREATE UNIQUE INDEX IF NOT EXISTS accounts_sftp_port_unique ON accounts(sftp_port) WHERE sftp_port IS NOT NULL;
CREATE TABLE IF NOT EXISTS hosting_sftp_keys (
 id text PRIMARY KEY, account_id text NOT NULL REFERENCES accounts(id),
 name text NOT NULL CHECK(length(name) BETWEEN 1 AND 64), public_key text NOT NULL,
 fingerprint text NOT NULL, state text NOT NULL DEFAULT 'present' CHECK(state IN ('present','absent')),
 created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(account_id,fingerprint)
);
DO $$
BEGIN
 IF NOT EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='plans' AND column_name='disk_bytes') THEN
  ALTER TABLE plans ADD COLUMN disk_bytes bigint NOT NULL DEFAULT 134217728 CHECK(disk_bytes BETWEEN 8388608 AND 8589934592 AND disk_bytes%1024=0);
  UPDATE plans SET disk_bytes=536870912 WHERE name='business';
 END IF;
 IF NOT EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='plans' AND column_name='inodes') THEN
  ALTER TABLE plans ADD COLUMN inodes bigint NOT NULL DEFAULT 8192 CHECK(inodes BETWEEN 32 AND 1000000);
  UPDATE plans SET inodes=32768 WHERE name='business';
 END IF;
END $$;

ALTER TABLE plans ADD COLUMN IF NOT EXISTS active boolean NOT NULL DEFAULT true;
CREATE TABLE IF NOT EXISTS plan_versions (
 name text NOT NULL, version integer NOT NULL CHECK(version>0),
 cpu_percent integer NOT NULL CHECK(cpu_percent BETWEEN 1 AND 1600),
 memory_bytes bigint NOT NULL CHECK(memory_bytes BETWEEN 67108864 AND 17179869184),
 tasks_max integer NOT NULL CHECK(tasks_max BETWEEN 16 AND 4096),
 disk_bytes bigint NOT NULL CHECK(disk_bytes BETWEEN 8388608 AND 8589934592 AND disk_bytes%1024=0),
 inodes bigint NOT NULL CHECK(inodes BETWEEN 32 AND 1000000),
 PRIMARY KEY(name,version)
);
INSERT INTO plan_versions(name,version,cpu_percent,memory_bytes,tasks_max,disk_bytes,inodes)
 SELECT name,version,cpu_percent,memory_bytes,tasks_max,disk_bytes,inodes FROM plans
 ON CONFLICT DO NOTHING;
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM plans p JOIN plan_versions v USING(name,version)
 WHERE ROW(p.cpu_percent,p.memory_bytes,p.tasks_max,p.disk_bytes,p.inodes)
 IS DISTINCT FROM ROW(v.cpu_percent,v.memory_bytes,v.tasks_max,v.disk_bytes,v.inodes)) THEN
  RAISE EXCEPTION 'plan catalog does not match immutable revision';
 END IF;
END $$;
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS plan_version integer;
UPDATE accounts a SET plan_version=p.version FROM plans p WHERE p.name=a.plan_name AND a.plan_version IS NULL;
ALTER TABLE accounts ALTER COLUMN plan_version SET NOT NULL;
DO $$ BEGIN
 IF NOT EXISTS(SELECT 1 FROM pg_constraint WHERE conrelid='accounts'::regclass AND conname='accounts_plan_revision_fk') THEN
  ALTER TABLE accounts ADD CONSTRAINT accounts_plan_revision_fk FOREIGN KEY(plan_name,plan_version) REFERENCES plan_versions(name,version);
 END IF;
END $$;

CREATE OR REPLACE FUNCTION reject_plan_revision_mutation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 RAISE EXCEPTION 'plan revisions are immutable' USING ERRCODE='23514';
END $$;
DROP TRIGGER IF EXISTS plan_revision_immutable ON plan_versions;
CREATE TRIGGER plan_revision_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON plan_versions
 FOR EACH STATEMENT EXECUTE FUNCTION reject_plan_revision_mutation();

CREATE OR REPLACE FUNCTION snapshot_plan_revision() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='UPDATE' THEN
  IF NEW.name<>OLD.name THEN
   RAISE EXCEPTION 'plan name is immutable' USING ERRCODE='23514';
  END IF;
  IF NEW.version=OLD.version AND ROW(NEW.cpu_percent,NEW.memory_bytes,NEW.tasks_max,NEW.disk_bytes,NEW.inodes)
    IS NOT DISTINCT FROM ROW(OLD.cpu_percent,OLD.memory_bytes,OLD.tasks_max,OLD.disk_bytes,OLD.inodes) THEN
   RETURN NEW;
  END IF;
  IF NEW.version<>OLD.version+1 THEN
   RAISE EXCEPTION 'publish a new consecutive plan version' USING ERRCODE='23514';
  END IF;
 ELSIF NEW.version<>1 THEN
  RAISE EXCEPTION 'first plan version must be 1' USING ERRCODE='23514';
 END IF;
 INSERT INTO plan_versions(name,version,cpu_percent,memory_bytes,tasks_max,disk_bytes,inodes)
  VALUES(NEW.name,NEW.version,NEW.cpu_percent,NEW.memory_bytes,NEW.tasks_max,NEW.disk_bytes,NEW.inodes);
 RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS plan_catalog_snapshot ON plans;
CREATE TRIGGER plan_catalog_snapshot AFTER INSERT OR UPDATE ON plans FOR EACH ROW EXECUTE FUNCTION snapshot_plan_revision();

CREATE OR REPLACE FUNCTION pin_account_plan_revision() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE selected_version integer;
BEGIN
 IF TG_OP='INSERT' THEN
  SELECT version INTO selected_version FROM plans WHERE name=NEW.plan_name FOR SHARE;
  IF NEW.plan_version IS NULL THEN NEW.plan_version=selected_version; END IF;
 ELSIF NEW.plan_name<>OLD.plan_name AND NEW.plan_version=OLD.plan_version THEN
  SELECT version INTO selected_version FROM plans WHERE name=NEW.plan_name FOR SHARE;
  NEW.plan_version=selected_version;
 END IF;
 RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS account_plan_pin ON accounts;
CREATE TRIGGER account_plan_pin BEFORE INSERT OR UPDATE OF plan_name,plan_version ON accounts
 FOR EACH ROW EXECUTE FUNCTION pin_account_plan_revision();

CREATE TABLE IF NOT EXISTS plan_idempotency (
 key_id text NOT NULL REFERENCES api_keys(id), request_key text NOT NULL,
 fingerprint text NOT NULL, status integer NOT NULL CHECK(status IN (200,201)),
 response jsonb NOT NULL, created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(key_id,request_key)
);

CREATE UNIQUE INDEX IF NOT EXISTS hosting_domains_identity_account ON hosting_domains(id,account_id);
CREATE TABLE IF NOT EXISTS hosting_mail_domains (
 id text PRIMARY KEY, account_id text NOT NULL REFERENCES accounts(id),
 domain_id text NOT NULL,
 state text NOT NULL DEFAULT 'pending' CHECK(state IN ('pending','verified','revoked')),
 revision integer NOT NULL DEFAULT 1 CHECK(revision BETWEEN 1 AND 2147483646),
 challenge_value text NOT NULL, challenge_expires_at timestamptz NOT NULL,
 verified_at timestamptz, verification_expires_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(account_id,domain_id),
 FOREIGN KEY(domain_id,account_id) REFERENCES hosting_domains(id,account_id),
 CHECK((state='verified' AND verified_at IS NOT NULL AND verification_expires_at IS NOT NULL) OR
       (state<>'verified' AND verified_at IS NULL AND verification_expires_at IS NULL)),
 CHECK(verification_expires_at IS NULL OR verification_expires_at>verified_at),
 CHECK((state='revoked' AND challenge_value='') OR
       (state<>'revoked' AND challenge_value ~ '^hosting-native-mail=[a-f0-9]{64}$'))
);

ALTER TABLE accounts ADD COLUMN IF NOT EXISTS node_generation bigint NOT NULL DEFAULT 0 CHECK(node_generation>=0);
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS generation bigint NOT NULL DEFAULT 0 CHECK(generation>=0);
WITH upgraded AS (
 UPDATE accounts a SET node_generation=1 WHERE a.node_generation=0
 AND EXISTS(SELECT 1 FROM jobs j WHERE j.account_id=a.id AND j.generation=0 AND j.status IN ('queued','running')) RETURNING id
)
UPDATE jobs j SET generation=1 FROM upgraded a WHERE j.account_id=a.id AND j.generation=0 AND j.status IN ('queued','running');
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS mail_port integer UNIQUE CHECK(mail_port BETWEEN 40000 AND 49999);
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS mail_next_expiry timestamptz;
CREATE UNIQUE INDEX IF NOT EXISTS hosting_mail_domains_identity_account ON hosting_mail_domains(id,account_id);
CREATE TABLE IF NOT EXISTS hosting_mailboxes (
 id text PRIMARY KEY CHECK(id ~ '^mbx_[a-f0-9]{24}$'),
 account_id text NOT NULL REFERENCES accounts(id), mail_domain_id text NOT NULL,
 local_part text NOT NULL CHECK(local_part ~ '^[a-z0-9][a-z0-9._-]{0,63}$'),
 password_hash text NOT NULL,
 state text NOT NULL DEFAULT 'present' CHECK(state IN ('present','absent')),
 revision integer NOT NULL DEFAULT 1 CHECK(revision BETWEEN 1 AND 2147483646),
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(account_id,mail_domain_id,local_part),
 FOREIGN KEY(mail_domain_id,account_id) REFERENCES hosting_mail_domains(id,account_id),
 CHECK((state='absent' AND password_hash='') OR (state='present' AND password_hash LIKE '{ARGON2ID}$argon2id$v=19$m=65536,t=3,p=1$%'))
);

CREATE UNIQUE INDEX IF NOT EXISTS hosting_databases_identity_account ON hosting_databases(id,account_id);
CREATE TABLE IF NOT EXISTS hosting_database_users (
 id text PRIMARY KEY CHECK(id ~ '^dbu_[a-f0-9]{24}$'),
 account_id text NOT NULL REFERENCES accounts(id), database_id text NOT NULL,
 name text NOT NULL CHECK(name ~ '^[a-z][a-z0-9_]{0,23}$'),
 password_hash text NOT NULL,
 state text NOT NULL DEFAULT 'present' CHECK(state IN ('present','absent')),
 revision integer NOT NULL DEFAULT 1 CHECK(revision BETWEEN 1 AND 2147483646),
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(account_id,name),
 FOREIGN KEY(database_id,account_id) REFERENCES hosting_databases(id,account_id),
 CONSTRAINT hosting_database_users_password_hash_check CHECK((state='absent' AND password_hash='') OR
       (state='present' AND (password_hash ~ '^SCRAM-SHA-256\$32768:[A-Za-z0-9+/]{22}==\$[A-Za-z0-9+/]{43}=:[A-Za-z0-9+/]{43}=$' OR password_hash ~ '^\*[A-F0-9]{40}$')))
);
ALTER TABLE hosting_database_users DROP CONSTRAINT IF EXISTS hosting_database_users_check;
DO $$ BEGIN
 IF NOT EXISTS(SELECT 1 FROM pg_constraint WHERE conrelid='hosting_database_users'::regclass AND conname='hosting_database_users_password_hash_check') THEN
  ALTER TABLE hosting_database_users ADD CONSTRAINT hosting_database_users_password_hash_check
   CHECK((state='absent' AND password_hash='') OR
    (state='present' AND (password_hash ~ '^SCRAM-SHA-256\$32768:[A-Za-z0-9+/]{22}==\$[A-Za-z0-9+/]{43}=:[A-Za-z0-9+/]{43}=$' OR password_hash ~ '^\*[A-F0-9]{40}$')));
 END IF;
END $$;

ALTER TABLE jobs DROP CONSTRAINT IF EXISTS jobs_operation_check;
ALTER TABLE jobs ADD CONSTRAINT jobs_operation_check CHECK(operation IN ('apply','delete','database_backup','database_restore','database_backup_delete'));
CREATE TABLE IF NOT EXISTS hosting_database_backups (
 id text PRIMARY KEY CHECK(id ~ '^bkp_[a-f0-9]{24}$'), account_id text NOT NULL REFERENCES accounts(id),
 source_database_id text NOT NULL, engine text NOT NULL CHECK(engine IN ('postgresql','mariadb')),
 source_database_name text NOT NULL, label text NOT NULL CHECK(label ~ '^[a-z][a-z0-9_]{0,23}$'),
 status text NOT NULL DEFAULT 'queued' CHECK(status IN ('queued','ready','failed','deleting','absent')),
 size_bytes bigint NOT NULL DEFAULT 0 CHECK(size_bytes BETWEEN 0 AND 67108864), sha256 text NOT NULL DEFAULT '',
 created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(account_id,label), UNIQUE(id,account_id),
 FOREIGN KEY(source_database_id,account_id) REFERENCES hosting_databases(id,account_id),
 CHECK((status='ready' AND size_bytes>0 AND sha256 ~ '^[a-f0-9]{64}$') OR status<>'ready')
);
CREATE INDEX IF NOT EXISTS hosting_database_backups_account_created ON hosting_database_backups(account_id,created_at,id);
CREATE TABLE IF NOT EXISTS database_backup_tasks (
 job_id text PRIMARY KEY REFERENCES jobs(id), account_id text NOT NULL REFERENCES accounts(id),
 backup_id text NOT NULL, target_database_id text,
 FOREIGN KEY(backup_id,account_id) REFERENCES hosting_database_backups(id,account_id),
 FOREIGN KEY(target_database_id,account_id) REFERENCES hosting_databases(id,account_id)
);

CREATE TABLE IF NOT EXISTS panel_credentials (
 account_id text PRIMARY KEY REFERENCES accounts(id), password_hash text NOT NULL,
 enabled boolean NOT NULL, revision integer NOT NULL CHECK(revision BETWEEN 1 AND 2147483646),
 failed_attempts integer NOT NULL DEFAULT 0 CHECK(failed_attempts BETWEEN 0 AND 5),
 blocked_until timestamptz, updated_at timestamptz NOT NULL DEFAULT now(),
 CHECK((NOT enabled AND password_hash='') OR
  (enabled AND password_hash ~ '^\$argon2id\$v=19\$m=65536,t=3,p=1\$[A-Za-z0-9+/]{22}\$[A-Za-z0-9+/]{43}$'))
);
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS password_revision integer;
DO $$ BEGIN
 IF NOT EXISTS(SELECT 1 FROM pg_constraint WHERE conrelid='sessions'::regclass AND conname='sessions_password_source_check') THEN
  ALTER TABLE sessions ADD CONSTRAINT sessions_password_source_check CHECK(password_revision IS NULL OR
   (password_revision BETWEEN 1 AND 2147483646 AND browser AND role='user' AND account_id IS NOT NULL AND source_key_id IS NULL));
 END IF;
END $$;
