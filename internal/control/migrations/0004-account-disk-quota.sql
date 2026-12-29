-- Per-account desired disk quota; package revisions remain immutable.
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS disk_quota_override_bytes bigint;
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS quota_revision bigint NOT NULL DEFAULT 0;
DO $$ BEGIN
 IF NOT EXISTS(SELECT 1 FROM pg_constraint WHERE conrelid='accounts'::regclass AND conname='accounts_disk_quota_override_check') THEN
  ALTER TABLE accounts ADD CONSTRAINT accounts_disk_quota_override_check CHECK(disk_quota_override_bytes IS NULL OR (disk_quota_override_bytes BETWEEN 8388608 AND 8589934592 AND disk_quota_override_bytes%1024=0));
 END IF;
 IF NOT EXISTS(SELECT 1 FROM pg_constraint WHERE conrelid='accounts'::regclass AND conname='accounts_quota_revision_check') THEN
  ALTER TABLE accounts ADD CONSTRAINT accounts_quota_revision_check CHECK(quota_revision>=0);
 END IF;
END $$;
