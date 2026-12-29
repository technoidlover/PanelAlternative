CREATE TABLE IF NOT EXISTS admin_dns_zones (
 name text PRIMARY KEY CHECK (length(name) BETWEEN 3 AND 253),
 zone jsonb NOT NULL,
 version text NOT NULL CHECK (version ~ '^[a-f0-9]{64}$'),
 applied_version text NOT NULL DEFAULT '',
 status text NOT NULL CHECK (status IN ('pending','ready','failed','uncertain','deleted')),
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS admin_dns_operations (
 id text PRIMARY KEY CHECK (id ~ '^dns_[a-f0-9]{24}$'),
 actor text NOT NULL,
 zone_name text NOT NULL REFERENCES admin_dns_zones(name),
 action text NOT NULL CHECK (action IN ('upsert','delete')),
 payload jsonb NOT NULL,
 recover boolean NOT NULL DEFAULT false,
 status text NOT NULL CHECK (status IN ('queued','running','succeeded','failed','uncertain')),
 error text NOT NULL DEFAULT '',
 attempts integer NOT NULL DEFAULT 0,
 lease_until timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS admin_dns_one_pending ON admin_dns_operations(zone_name) WHERE status IN ('queued','running','uncertain');
CREATE INDEX IF NOT EXISTS admin_dns_operation_queue ON admin_dns_operations(created_at,id) WHERE status IN ('queued','running');
