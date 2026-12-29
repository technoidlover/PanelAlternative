-- Fragment for the parent-owned migration 5. Preserve migration 4 unchanged.
-- NULL selects the immutable package; zero explicitly disables only the disk-byte ceiling.
ALTER TABLE accounts DROP CONSTRAINT accounts_disk_quota_override_check;
ALTER TABLE accounts ADD CONSTRAINT accounts_disk_quota_override_check
 CHECK(disk_quota_override_bytes IS NULL OR disk_quota_override_bytes=0 OR
 (disk_quota_override_bytes BETWEEN 8388608 AND 8589934592 AND disk_quota_override_bytes%1024=0));
