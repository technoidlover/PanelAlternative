-- Inventory fragment; included in the parent's aggregate migration 0005.
CREATE TABLE IF NOT EXISTS admin_usage_samples (
 account_id text PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
 disk_used_bytes bigint CHECK(disk_used_bytes >= 0),
 inodes_used bigint CHECK(inodes_used >= 0),
 sampled_at timestamptz,
 observed_at timestamptz NOT NULL DEFAULT now(),
 available boolean NOT NULL,
 CHECK (NOT available OR (disk_used_bytes IS NOT NULL AND inodes_used IS NOT NULL AND sampled_at IS NOT NULL))
);
