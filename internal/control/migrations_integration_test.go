package control

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// The fixture has already migrated its own schema; this second schema starts empty.
func emptyMigrationStore(t *testing.T, f *integrationFixture) *Store {
	t.Helper()
	name := "migration_it_" + secret()[:24]
	quoted := pgx.Identifier{name}.Sanitize()
	f.exec("CREATE SCHEMA " + quoted)
	t.Cleanup(func() { f.exec("DROP SCHEMA " + quoted + " CASCADE") })
	conn, err := f.store.DB.Conn(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	var cfg *pgx.ConnConfig
	err = conn.Raw(func(raw any) error {
		cfg = raw.(*stdlib.Conn).Conn().Config().Copy()
		return nil
	})
	conn.Close()
	if err != nil {
		t.Fatal(err)
	}
	cfg.RuntimeParams["search_path"] = name
	db := stdlib.OpenDB(*cfg)
	db.SetMaxOpenConns(8)
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close migration pool: %v", err)
		}
	})
	var actual string
	if err := db.QueryRowContext(f.ctx, "SELECT current_schema()").Scan(&actual); err != nil {
		t.Fatal(err)
	}
	if actual != name {
		t.Fatalf("unsafe migration search_path: got %q, want %q", actual, name)
	}
	return &Store{DB: db}
}

func migrationJSONSnapshot(t *testing.T, f *integrationFixture, query string) string {
	t.Helper()
	var value string
	if err := f.store.DB.QueryRowContext(f.ctx, query).Scan(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

const migrationLedgerSnapshot = `SELECT COALESCE(jsonb_agg(m ORDER BY version),'[]'::jsonb)::text FROM schema_migrations m`

func assertMigrationRegistry(t *testing.T, f *integrationFixture, db *sql.DB) {
	t.Helper()
	var version int
	var name, checksum string
	var applied bool
	rows, err := db.QueryContext(f.ctx, `SELECT version,name,checksum,applied_at IS NOT NULL FROM schema_migrations ORDER BY version`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for _, migration := range schemaMigrations() {
		if !rows.Next() {
			t.Fatalf("migration %d ledger row missing: %v", migration.Version, rows.Err())
		}
		if err := rows.Scan(&version, &name, &checksum, &applied); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte(strings.ReplaceAll(migration.SQL, "\r\n", "\n")))
		if version != migration.Version || name != migration.Name || checksum != hex.EncodeToString(sum[:]) || !applied {
			t.Fatalf("unexpected migration ledger: version=%d name=%q checksum=%q applied=%v", version, name, checksum, applied)
		}
	}
	if rows.Next() {
		t.Fatal("unexpected additional migration ledger row")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

func TestIntegrationMigrationBaselineAdoptsLegacyData(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, _ := f.create("migrationold")
	f.step(f.successWorker())
	old, err := f.store.account(f.ctx, aid)
	if err != nil {
		t.Fatal(err)
	}
	p := catalogPlan(old.Plan)
	p.CPUPercent, p.DiskBytes = 300, 268435456
	p = publishTestPlan(f, p)
	bid, _ := f.create("migrationnew")
	f.request(f.admin, "PATCH", "/api/v1/plans/basic", f.root, "migration-retire", `{"expected_version":2,"active":false}`, 200)
	setTestPanelPassword(f, "/api/v1/hosting-accounts/"+aid+"/panel-password", testPanelPassword, "migration-password", 0)
	f.exec(`UPDATE panel_credentials SET failed_attempts=3,blocked_until=now()+interval '1 hour' WHERE account_id=$1`, aid)
	f.key([]string{"hosting.read"}, aid)
	const snapshot = `SELECT jsonb_build_object(
	 'plans',(SELECT jsonb_agg(p ORDER BY name) FROM plans p),
	 'versions',(SELECT jsonb_agg(v ORDER BY name,version) FROM plan_versions v),
	 'accounts',(SELECT jsonb_agg(a ORDER BY id) FROM accounts a),
	 'credentials',(SELECT jsonb_agg(c ORDER BY account_id) FROM panel_credentials c),
	 'keys',(SELECT jsonb_agg(k ORDER BY id) FROM api_keys k))::text`
	before := migrationJSONSnapshot(t, f, snapshot)
	// Only this fixture's ledger is removed; all registered schema objects remain.
	f.exec(`DROP TABLE schema_migrations`)
	if err := f.store.CheckSchema(f.ctx); err == nil {
		t.Fatal("legacy schema without a ledger passed CheckSchema")
	}
	if err := f.store.Migrate(f.ctx); err != nil {
		t.Fatalf("adopt legacy schema: %v", err)
	}
	if after := migrationJSONSnapshot(t, f, snapshot); after != before {
		t.Fatal("baseline adoption changed catalog, account snapshots, or credential fields")
	}
	assertPinnedPlan(f, aid, old.Plan)
	assertPinnedPlan(f, bid, snapshotPlan(p))
	assertMigrationRegistry(t, f, f.store.DB)
	if err := f.store.CheckSchema(f.ctx); err != nil {
		t.Fatalf("check adopted schema: %v", err)
	}
}

func TestIntegrationMigrationConcurrentStartup(t *testing.T) {
	f := newIntegrationFixture(t)
	s := emptyMigrationStore(t, f)
	const workers = 8
	runConcurrently := func(migrate func() error) {
		t.Helper()
		start := make(chan struct{})
		errs := make(chan error, workers)
		var wg sync.WaitGroup
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				errs <- migrate()
			}()
		}
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatalf("concurrent migration: %v", err)
			}
		}
	}
	runConcurrently(func() error { return s.Migrate(f.ctx) })
	assertMigrationRegistry(t, f, s.DB)
	if err := s.CheckSchema(f.ctx); err != nil {
		t.Fatalf("check concurrently migrated schema: %v", err)
	}
	migrations := append([]schemaMigration(nil), schemaMigrations()...)
	baseVersions := len(migrations)
	migrations = append(migrations, schemaMigration{Version: baseVersions + 1, Name: "exactly-once", SQL: "CREATE TABLE migration_once (id integer PRIMARY KEY);\nINSERT INTO migration_once VALUES (1);\n"})
	runConcurrently(func() error { return s.migrate(f.ctx, migrations) })
	var count int
	if err := s.DB.QueryRowContext(f.ctx, `SELECT count(*) FROM migration_once WHERE id=1`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("synthetic migration did not apply exactly once: count=%d err=%v", count, err)
	}
	// A checkout's line endings must not invalidate an already applied migration.
	migrations[baseVersions].SQL = strings.ReplaceAll(migrations[baseVersions].SQL, "\n", "\r\n")
	if err := s.migrate(f.ctx, migrations); err != nil {
		t.Fatalf("CRLF-only migration change was rejected: %v", err)
	}
}

func TestIntegrationMigrationDoesNotReapplyBaseline(t *testing.T) {
	f := newIntegrationFixture(t)
	before := migrationJSONSnapshot(t, f, migrationLedgerSnapshot)
	// Even INSERT ... ON CONFLICT would fire this before-insert trigger.
	f.exec(`CREATE FUNCTION migration_reapply_guard() RETURNS trigger LANGUAGE plpgsql AS $$
	 BEGIN RAISE EXCEPTION 'baseline was executed again'; END $$;
	 CREATE TRIGGER migration_reapply_guard BEFORE INSERT ON plans
	 FOR EACH ROW EXECUTE FUNCTION migration_reapply_guard()`)
	for i := 0; i < 2; i++ {
		if err := f.store.Migrate(f.ctx); err != nil {
			t.Fatalf("repeat Migrate %d: %v", i, err)
		}
	}
	if after := migrationJSONSnapshot(t, f, migrationLedgerSnapshot); after != before {
		t.Fatal("repeat Migrate changed the ledger or applied_at")
	}
}

func TestIntegrationMigrationRollsBackEntireBatch(t *testing.T) {
	f := newIntegrationFixture(t)
	before := migrationJSONSnapshot(t, f, migrationLedgerSnapshot)
	migrations := append([]schemaMigration(nil), schemaMigrations()...)
	baseVersions := len(migrations)
	migrations = append(migrations,
		schemaMigration{Version: baseVersions + 1, Name: "transactional-ddl", SQL: `CREATE TABLE migration_rollback_probe (id integer PRIMARY KEY); INSERT INTO migration_rollback_probe VALUES (1); ALTER TABLE accounts ADD COLUMN migration_rollback_probe boolean`},
		schemaMigration{Version: baseVersions + 2, Name: "failing-migration", SQL: `DO $$ BEGIN RAISE EXCEPTION 'intentional migration failure'; END $$`},
	)
	if err := f.store.migrate(f.ctx, migrations); err == nil {
		t.Fatal("failing migration batch succeeded")
	}
	if after := migrationJSONSnapshot(t, f, migrationLedgerSnapshot); after != before {
		t.Fatal("failed batch changed the ledger")
	}
	if f.count(`SELECT count(*) FROM pg_class WHERE relnamespace=current_schema()::regnamespace AND relname='migration_rollback_probe'`) != 0 ||
		f.count(`SELECT count(*) FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='accounts' AND column_name='migration_rollback_probe'`) != 0 {
		t.Fatal("failed batch retained migration DDL")
	}
	if err := f.store.CheckSchema(f.ctx); err != nil {
		t.Fatalf("rollback left baseline incompatible: %v", err)
	}
	if err := f.store.migrate(f.ctx, migrations[:baseVersions+1]); err != nil {
		t.Fatalf("retry rolled-back migration: %v", err)
	}
	if f.count(`SELECT count(*) FROM migration_rollback_probe WHERE id=1`) != 1 || f.count(`SELECT count(*) FROM schema_migrations`) != baseVersions+1 {
		t.Fatal("retry did not apply exactly the first pending migration")
	}
}

func TestIntegrationMigrationRejectsInvalidLedger(t *testing.T) {
	for _, tc := range []struct{ name, sql string }{
		{"wrong-name", `UPDATE schema_migrations SET name='edited-baseline' WHERE version=1`},
		{"wrong-checksum", `UPDATE schema_migrations SET checksum=repeat('0',64) WHERE version=1`},
		{"future-version", `INSERT INTO schema_migrations(version,name,checksum,applied_at) VALUES(99,'future',repeat('0',64),now())`},
		{"missing-baseline", `DELETE FROM schema_migrations WHERE version=1`},
		{"obsolete-version", `ALTER TABLE schema_migrations DROP CONSTRAINT schema_migrations_version_check; UPDATE schema_migrations SET version=0 WHERE version=1`},
		{"wrong-admin-name", `UPDATE schema_migrations SET name='edited-admin' WHERE version=2`},
		{"wrong-admin-checksum", `UPDATE schema_migrations SET checksum=repeat('0',64) WHERE version=2`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newIntegrationFixture(t)
			f.exec(tc.sql)
			before := migrationJSONSnapshot(t, f, migrationLedgerSnapshot)
			if err := f.store.CheckSchema(f.ctx); err == nil {
				t.Fatal("CheckSchema accepted an invalid ledger")
			}
			if err := f.store.Migrate(f.ctx); err == nil {
				t.Fatal("Migrate accepted an invalid ledger")
			}
			if after := migrationJSONSnapshot(t, f, migrationLedgerSnapshot); after != before {
				t.Fatal("checking or rejecting an invalid ledger changed it")
			}
		})
	}
}

func TestIntegrationMigrationRejectsLedgerGap(t *testing.T) {
	f := newIntegrationFixture(t)
	migrations := append([]schemaMigration(nil), schemaMigrations()...)
	baseVersions := len(migrations)
	migrations = append(migrations,
		schemaMigration{Version: baseVersions + 1, Name: "gap-two", SQL: `CREATE TABLE migration_gap_two (id integer)`},
		schemaMigration{Version: baseVersions + 2, Name: "gap-three", SQL: `CREATE TABLE migration_gap_three (id integer)`},
	)
	if err := f.store.migrate(f.ctx, migrations); err != nil {
		t.Fatal(err)
	}
	f.exec(`DELETE FROM schema_migrations WHERE version=$1`, baseVersions+1)
	before := migrationJSONSnapshot(t, f, migrationLedgerSnapshot)
	if err := f.store.migrate(f.ctx, migrations); err == nil {
		t.Fatal("runner accepted a gap between known, correctly checksummed migrations")
	}
	if err := f.store.CheckSchema(f.ctx); err == nil {
		t.Fatal("CheckSchema accepted a gapped ledger")
	}
	if after := migrationJSONSnapshot(t, f, migrationLedgerSnapshot); after != before {
		t.Fatal("rejected gapped ledger was changed")
	}
}

func TestIntegrationMigrationCheckSchemaIsReadOnly(t *testing.T) {
	registry := schemaMigrations()
	baseVersions := len(registry)
	pending := make([]int, baseVersions)
	for i, migration := range registry {
		pending[i] = migration.Version
	}
	f := newIntegrationFixture(t)
	s := emptyMigrationStore(t, f)
	for i := 0; i < 2; i++ {
		if err := s.CheckSchema(f.ctx); err == nil {
			t.Fatal("empty schema passed CheckSchema")
		}
		status, err := s.SchemaStatus(f.ctx)
		if err != nil {
			t.Fatalf("inspect empty schema: %v", err)
		}
		encoded, err := json.Marshal(status)
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			CurrentVersion  int   `json:"current_version"`
			RequiredVersion int   `json:"required_version"`
			Compatible      bool  `json:"compatible"`
			Pending         []int `json:"pending"`
			Uninitialized   bool  `json:"uninitialized"`
		}
		if err := json.Unmarshal(encoded, &got); err != nil {
			t.Fatal(err)
		}
		if got.CurrentVersion != 0 || got.RequiredVersion != baseVersions || got.Compatible || !got.Uninitialized || !reflect.DeepEqual(got.Pending, pending) {
			t.Fatalf("unexpected empty schema status: %s", encoded)
		}
		var objects int
		if err := s.DB.QueryRowContext(f.ctx, `SELECT count(*) FROM pg_class WHERE relnamespace=current_schema()::regnamespace`).Scan(&objects); err != nil {
			t.Fatal(err)
		}
		if objects != 0 {
			t.Fatalf("read-only schema checks created %d relations", objects)
		}
	}
	if err := s.Migrate(f.ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckSchema(f.ctx); err != nil {
		t.Fatalf("initialized schema failed CheckSchema: %v", err)
	}
	assertMigrationRegistry(t, f, s.DB)
	status, err := s.SchemaStatus(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if status.CurrentVersion != baseVersions || status.RequiredVersion != baseVersions || !status.Compatible || status.Uninitialized || len(status.Pending) != 0 || len(status.Migrations) != baseVersions {
		t.Fatalf("unexpected migrated schema status: %+v", status)
	}
	for i, migration := range registry {
		record := status.Migrations[i]
		if record.Version != migration.Version || record.Name != migration.Name || record.Checksum != migrationChecksum(migration) || record.AppliedAt.IsZero() {
			t.Fatalf("unexpected migration status: %+v", record)
		}
	}
	// An existing but empty ledger is pending, rather than an unknown migration.
	if _, err := s.DB.ExecContext(f.ctx, `DELETE FROM schema_migrations`); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckSchema(f.ctx); err == nil {
		t.Fatal("CheckSchema accepted an empty ledger with a pending baseline")
	}
	var rows int
	if err := s.DB.QueryRowContext(f.ctx, `SELECT count(*) FROM schema_migrations`).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 0 {
		t.Fatal("CheckSchema applied a pending baseline")
	}
}
