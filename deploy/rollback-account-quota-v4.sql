-- Rollback is permitted only before any customized quota remains in use.
-- Stop hosting-panel before running; retain all accounts, history and audit data.
BEGIN;
SET LOCAL lock_timeout='5s';
SET LOCAL statement_timeout='15s';
SELECT pg_advisory_xact_lock(20872083);
LOCK TABLE accounts IN ACCESS EXCLUSIVE MODE;
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM accounts WHERE disk_quota_override_bytes IS NOT NULL) THEN
  RAISE EXCEPTION 'quota rollback refused: customized account quotas must be preserved';
 END IF;
 IF (SELECT max(version) FROM schema_migrations) IS DISTINCT FROM 4 THEN
  RAISE EXCEPTION 'quota rollback refused: expected schema version 4';
 END IF;
END $$;
ALTER TABLE accounts DROP COLUMN disk_quota_override_bytes, DROP COLUMN quota_revision;
DELETE FROM schema_migrations WHERE version=4;
COMMIT;
