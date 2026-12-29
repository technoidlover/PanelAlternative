package control

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestIntegrationMigrationRejectsColumnDrift(t *testing.T) {
	for _, tc := range []struct{ name, change string }{
		{"missing", `ALTER TABLE accounts DROP COLUMN email`},
		{"wrong-type", `ALTER TABLE accounts ALTER COLUMN email TYPE bigint USING email::bigint`},
		{"wrong-nullability", `ALTER TABLE accounts ALTER COLUMN email DROP NOT NULL`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newIntegrationFixture(t)
			f.exec(tc.change)
			if err := f.store.CheckSchema(f.ctx); err == nil || !strings.Contains(err.Error(), "accounts.email") {
				t.Fatalf("column drift passed startup: %v", err)
			}
			if err := f.store.Migrate(f.ctx); err == nil {
				t.Fatal("versioned migration silently repaired drift")
			}
			f.exec(`DROP TABLE schema_migrations`)
			if err := f.store.Migrate(f.ctx); err == nil || !strings.Contains(err.Error(), "accounts.email") {
				t.Fatalf("legacy drift was stamped as baseline: %v", err)
			}
			if f.count(`SELECT count(*) FROM pg_class WHERE relnamespace=current_schema()::regnamespace AND relname='schema_migrations'`) != 0 {
				t.Fatal("failed legacy adoption retained ledger")
			}
		})
	}
}

func TestIntegrationMigrationCanceledLockDoesNotLeak(t *testing.T) {
	f := newIntegrationFixture(t)
	tx, err := f.store.DB.BeginTx(f.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(f.ctx, `SELECT pg_advisory_xact_lock(20872083)`); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(f.ctx, 150*time.Millisecond)
	defer cancel()
	if err = f.store.Migrate(ctx); err == nil {
		t.Fatal("migration ignored context while waiting for lock")
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err = f.store.Migrate(f.ctx); err != nil {
		t.Fatalf("canceled migration retained locks or poisoned pool: %v", err)
	}
	var lockTimeout, statementTimeout string
	if err = f.store.DB.QueryRowContext(f.ctx, `SELECT current_setting('lock_timeout'),current_setting('statement_timeout')`).Scan(&lockTimeout, &statementTimeout); err != nil {
		t.Fatal(err)
	}
	if lockTimeout != "0" || statementTimeout != "0" {
		t.Fatalf("transaction-local timeouts leaked: %s/%s", lockTimeout, statementTimeout)
	}
}

func TestIntegrationMigrationOverridesSessionIsolation(t *testing.T) {
	f := newIntegrationFixture(t)
	f.store.DB.SetMaxOpenConns(1)
	f.exec(`SET default_transaction_isolation='repeatable read'`)
	registry := schemaMigrations()
	migrations := append(registry, schemaMigration{Version: len(registry) + 1, Name: "isolation-probe", SQL: `CREATE TABLE migration_isolation_probe AS SELECT current_setting('transaction_isolation') AS level`})
	if err := f.store.migrate(f.ctx, migrations); err != nil {
		t.Fatal(err)
	}
	var level string
	if err := f.store.DB.QueryRowContext(f.ctx, `SELECT level FROM migration_isolation_probe`).Scan(&level); err != nil || level != "read committed" {
		t.Fatalf("migration used session isolation instead of READ COMMITTED: %s, %v", level, err)
	}
}

func TestIntegrationMigrationRollsBackIncompatiblePendingDDL(t *testing.T) {
	f := newIntegrationFixture(t)
	before := migrationJSONSnapshot(t, f, migrationLedgerSnapshot)
	registry := schemaMigrations()
	migrations := append(registry, schemaMigration{Version: len(registry) + 1, Name: "incompatible-column-removal", SQL: `ALTER TABLE accounts DROP COLUMN email`})
	if err := f.store.migrate(f.ctx, migrations); err == nil || !strings.Contains(err.Error(), "accounts.email") {
		t.Fatalf("incompatible pending DDL committed: %v", err)
	}
	if after := migrationJSONSnapshot(t, f, migrationLedgerSnapshot); after != before {
		t.Fatal("incompatible DDL retained its version record")
	}
	if err := f.store.CheckSchema(f.ctx); err != nil {
		t.Fatalf("incompatible DDL damaged existing schema: %v", err)
	}
}
