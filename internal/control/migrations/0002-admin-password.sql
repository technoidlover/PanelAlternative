CREATE TABLE IF NOT EXISTS admin_users (
 id text PRIMARY KEY CHECK(id ~ '^adm_[a-f0-9]{24}$'),
 username text NOT NULL UNIQUE CHECK(username ~ '^[a-z][a-z0-9_-]{2,31}$'),
 source_key_id text NOT NULL UNIQUE REFERENCES api_keys(id) CHECK(source_key_id ~ '^admkey_[a-f0-9]{24}$'),
 password_hash text NOT NULL, enabled boolean NOT NULL,
 revision integer NOT NULL CHECK(revision BETWEEN 1 AND 2147483646),
 failed_attempts integer NOT NULL DEFAULT 0 CHECK(failed_attempts BETWEEN 0 AND 5),
 blocked_until timestamptz, updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(id,source_key_id),
 CHECK((NOT enabled AND password_hash='') OR
  (enabled AND password_hash ~ '^\$argon2id\$v=19\$m=65536,t=3,p=1\$[A-Za-z0-9+/]{22}\$[A-Za-z0-9+/]{43}$'))
);
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS admin_user_id text;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS admin_revision integer;
ALTER TABLE login_tokens ADD COLUMN IF NOT EXISTS admin_user_id text;
ALTER TABLE login_tokens ADD COLUMN IF NOT EXISTS admin_revision integer;
DO $$ BEGIN
 IF NOT EXISTS(SELECT 1 FROM pg_constraint WHERE conrelid='sessions'::regclass AND conname='sessions_admin_identity_fk') THEN
  ALTER TABLE sessions ADD CONSTRAINT sessions_admin_identity_fk FOREIGN KEY(admin_user_id,source_key_id) REFERENCES admin_users(id,source_key_id);
 END IF;
 IF NOT EXISTS(SELECT 1 FROM pg_constraint WHERE conrelid='login_tokens'::regclass AND conname='login_tokens_admin_identity_fk') THEN
  ALTER TABLE login_tokens ADD CONSTRAINT login_tokens_admin_identity_fk FOREIGN KEY(admin_user_id,source_key_id) REFERENCES admin_users(id,source_key_id);
 END IF;
 IF NOT EXISTS(SELECT 1 FROM pg_constraint WHERE conrelid='sessions'::regclass AND conname='sessions_admin_lineage_check') THEN
  ALTER TABLE sessions ADD CONSTRAINT sessions_admin_lineage_check CHECK(
   (admin_user_id IS NULL AND admin_revision IS NULL) OR
   (admin_user_id IS NOT NULL AND admin_revision IS NOT NULL AND admin_revision BETWEEN 1 AND 2147483646 AND source_key_id IS NOT NULL AND password_revision IS NULL));
 END IF;
 IF NOT EXISTS(SELECT 1 FROM pg_constraint WHERE conrelid='login_tokens'::regclass AND conname='login_tokens_admin_lineage_check') THEN
  ALTER TABLE login_tokens ADD CONSTRAINT login_tokens_admin_lineage_check CHECK(
   (admin_user_id IS NULL AND admin_revision IS NULL) OR
   (admin_user_id IS NOT NULL AND admin_revision IS NOT NULL AND admin_revision BETWEEN 1 AND 2147483646 AND source_key_id IS NOT NULL));
 END IF;
END $$;
CREATE INDEX IF NOT EXISTS sessions_admin_identity ON sessions(admin_user_id);
CREATE INDEX IF NOT EXISTS login_tokens_admin_identity ON login_tokens(admin_user_id);
