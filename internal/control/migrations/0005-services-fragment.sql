ALTER TABLE plan_idempotency DROP CONSTRAINT plan_idempotency_status_check;
ALTER TABLE plan_idempotency ADD CONSTRAINT plan_idempotency_status_check CHECK(status IN (200,201,202));
CREATE TABLE IF NOT EXISTS server_operations (
 id text PRIMARY KEY CHECK (id ~ '^srv_[a-f0-9]{24}$'),
 actor text NOT NULL,
 service text NOT NULL CHECK(service IN ('nginx','mariadb','postgresql','php83-fpm','postfix','dovecot')),
 action text NOT NULL CHECK(action IN ('start','stop','restart','reload')),
 status text NOT NULL CHECK(status IN ('queued','running','succeeded','failed','uncertain')),
 error text NOT NULL DEFAULT '',
 attempts bigint NOT NULL DEFAULT 0 CHECK(attempts>=0),
 lease_until timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS server_operations_busy ON server_operations(service) WHERE status IN ('queued','running');
CREATE INDEX IF NOT EXISTS server_operations_queue ON server_operations(created_at) WHERE status IN ('queued','running');
