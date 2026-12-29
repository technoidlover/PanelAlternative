package control

import (
	"crypto/sha256"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestAdminMigrationRegistry(t *testing.T) {
	registry := schemaMigrations()
	if len(registry) != 6 || registry[0].Version != 1 || registry[0].Name != "native-panel-baseline" || registry[1].Version != 2 || registry[1].Name != "admin-password-auth" || registry[2].Version != 3 || registry[2].Name != "tenant-runtime-idempotency" || registry[3].Version != 4 || registry[3].Name != "account-disk-quota" {
		t.Fatalf("unexpected migration registry: %+v", registry)
	}
	const frozenChecksum = "4e7ffbfcee679551c82a84aa03e10f900e573c43d7a0595188e8151c86820cf6"
	checksum := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.ReplaceAll(registry[0].SQL, "\r\n", "\n"))))
	if checksum != frozenChecksum {
		t.Fatalf("migration 1 changed: checksum=%s", checksum)
	}
	if err := validateMigrationRegistry(registry); err != nil {
		t.Fatal(err)
	}
}

func TestIntegrationMigrationUpgradesRealV1(t *testing.T) {
	f := newIntegrationFixture(t)
	s := emptyMigrationStore(t, f)
	if err := s.migrate(f.ctx, schemaMigrations()[:1]); err != nil {
		t.Fatalf("initialize frozen v1: %v", err)
	}
	legacy := &integrationFixture{t: t, ctx: f.ctx, store: s}
	legacy.exec(`INSERT INTO accounts(id,username,email,hostname,plan_name,lifecycle)
 VALUES('legacy-account','legacyuser','legacy@example.test','legacy.example.test','basic','ready');
 INSERT INTO api_keys(id,name,secret_hash,scopes,cidrs,account_id)
 VALUES('legacy-key','legacy key','legacy-key-hash','["hosting.read"]','["127.0.0.1/32"]','legacy-account');
 INSERT INTO sessions(secret_hash,account_id,role,expires_at,browser,csrf_token,source_key_id,scopes)
 VALUES('legacy-session','legacy-account','user',now()+interval '1 day',true,'legacy-csrf','legacy-key','["hosting.read"]');
 INSERT INTO sessions(secret_hash,account_id,role,expires_at,browser,csrf_token,password_revision)
 VALUES('legacy-password-session','legacy-account','user',now()+interval '1 day',true,'legacy-password-csrf',7);
 INSERT INTO login_tokens(secret_hash,account_id,role,expires_at,source_key_id,scopes)
 VALUES('legacy-token','legacy-account','user',now()+interval '1 hour','legacy-key','["hosting.read"]')`)
	legacy.exec(`INSERT INTO panel_credentials(account_id,password_hash,enabled,revision,failed_attempts,blocked_until)
 VALUES('legacy-account',$1,true,7,3,now()+interval '1 hour')`,
		"$argon2id$v=19$m=65536,t=3,p=1$"+strings.Repeat("A", 22)+"$"+strings.Repeat("B", 43))
	const snapshot = `SELECT jsonb_build_object(
 'plans',(SELECT jsonb_agg(p ORDER BY name) FROM plans p),
 'versions',(SELECT jsonb_agg(v ORDER BY name,version) FROM plan_versions v),
 'accounts',(SELECT jsonb_agg(to_jsonb(a)-'disk_quota_override_bytes'-'quota_revision' ORDER BY id) FROM accounts a),
 'credentials',(SELECT jsonb_agg(c ORDER BY account_id) FROM panel_credentials c),
 'keys',(SELECT jsonb_agg(k ORDER BY id) FROM api_keys k),
 'sessions',(SELECT jsonb_agg(to_jsonb(s)-'admin_user_id'-'admin_revision' ORDER BY secret_hash) FROM sessions s),
 'tokens',(SELECT jsonb_agg(to_jsonb(l)-'admin_user_id'-'admin_revision' ORDER BY secret_hash) FROM login_tokens l))::text`
	before := migrationJSONSnapshot(t, legacy, snapshot)
	v1LedgerBefore := migrationJSONSnapshot(t, legacy, migrationLedgerSnapshot)
	baselineBefore := migrationJSONSnapshot(t, legacy, `SELECT to_jsonb(m)::text FROM schema_migrations m WHERE version=1`)
	if legacy.count(`SELECT count(*) FROM information_schema.columns WHERE table_schema=current_schema() AND
 (table_name='admin_users' OR (table_name IN ('sessions','login_tokens') AND column_name IN ('admin_user_id','admin_revision')))`) != 0 {
		t.Fatal("v1 fixture already contains v2 objects")
	}
	status, err := s.SchemaStatus(f.ctx)
	if err != nil {
		t.Fatalf("inspect v1: %v", err)
	}
	if status.CurrentVersion != 1 || status.RequiredVersion != len(schemaMigrations()) || status.Compatible || status.Uninitialized || !reflect.DeepEqual(status.Pending, []int{2, 3, 4, 5, 6}) || len(status.Migrations) != 1 {
		t.Fatalf("unexpected v1 status: %+v", status)
	}
	if err := s.CheckSchema(f.ctx); err == nil {
		t.Fatal("v1 passed startup with migration 2 pending")
	}
	if migrationJSONSnapshot(t, legacy, migrationLedgerSnapshot) != v1LedgerBefore {
		t.Fatal("read-only v1 inspection changed the ledger")
	}
	if err := s.Migrate(f.ctx); err != nil {
		t.Fatalf("upgrade v1 to v2: %v", err)
	}
	assertMigrationRegistry(t, f, s.DB)
	if err := s.CheckSchema(f.ctx); err != nil {
		t.Fatalf("check upgraded schema: %v", err)
	}
	if after := migrationJSONSnapshot(t, legacy, snapshot); after != before {
		t.Fatal("v2 changed legacy credentials, source keys, sessions, tokens, or account/catalog data")
	}
	if after := migrationJSONSnapshot(t, legacy, `SELECT to_jsonb(m)::text FROM schema_migrations m WHERE version=1`); after != baselineBefore {
		t.Fatal("upgrade changed frozen baseline ledger row")
	}
	if legacy.count(`SELECT count(*) FROM admin_users`) != 0 {
		t.Fatal("upgrade created an unsolicited admin credential")
	}
	if legacy.count(`SELECT count(*) FROM sessions WHERE admin_user_id IS NOT NULL OR admin_revision IS NOT NULL`) != 0 ||
		legacy.count(`SELECT count(*) FROM login_tokens WHERE admin_user_id IS NOT NULL OR admin_revision IS NOT NULL`) != 0 {
		t.Fatal("upgrade assigned admin identity to legacy credentials")
	}
	ledgerBefore := migrationJSONSnapshot(t, legacy, migrationLedgerSnapshot)
	for i := 0; i < 2; i++ {
		if err := s.Migrate(f.ctx); err != nil {
			t.Fatalf("repeat v2 migration: %v", err)
		}
	}
	if migrationJSONSnapshot(t, legacy, migrationLedgerSnapshot) != ledgerBefore || migrationJSONSnapshot(t, legacy, snapshot) != before {
		t.Fatal("repeat migration changed ledger timestamps or legacy data")
	}
}

func TestIntegrationMigrationRejectsAdminColumnDrift(t *testing.T) {
	for _, tc := range []struct{ name, change, column string }{
		{"admin-hash-missing", `ALTER TABLE admin_users DROP COLUMN password_hash`, "admin_users.password_hash"},
		{"admin-revision-type", `ALTER TABLE admin_users ALTER COLUMN revision TYPE bigint`, "admin_users.revision"},
		{"admin-enabled-nullable", `ALTER TABLE admin_users ALTER COLUMN enabled DROP NOT NULL`, "admin_users.enabled"},
		{"session-admin-missing", `ALTER TABLE sessions DROP COLUMN admin_user_id`, "sessions.admin_user_id"},
		{"token-admin-missing", `ALTER TABLE login_tokens DROP COLUMN admin_revision`, "login_tokens.admin_revision"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newIntegrationFixture(t)
			f.exec(tc.change)
			before := migrationJSONSnapshot(t, f, migrationLedgerSnapshot)
			if err := f.store.CheckSchema(f.ctx); err == nil || !strings.Contains(err.Error(), tc.column) {
				t.Fatalf("admin column drift passed startup: %v", err)
			}
			if err := f.store.Migrate(f.ctx); err == nil {
				t.Fatal("migration silently repaired admin schema drift")
			}
			if migrationJSONSnapshot(t, f, migrationLedgerSnapshot) != before {
				t.Fatal("rejected admin column drift changed the ledger")
			}
		})
	}
}

func TestIntegrationMigrationPreservesAdminDataAndDoesNotReplayV2(t *testing.T) {
	f := newIntegrationFixture(t)
	f.exec(`INSERT INTO api_keys(id,name,secret_hash,scopes,cidrs)
 VALUES('admkey_000000000000000000000001','migration admin','migration-admin-hash','["*"]','["127.0.0.1/32"]');
 INSERT INTO admin_users(id,username,source_key_id,password_hash,enabled,revision,failed_attempts,blocked_until)
 VALUES('adm_000000000000000000000001','migrationadmin','admkey_000000000000000000000001','',false,4,3,now()+interval '1 hour');
 INSERT INTO sessions(secret_hash,role,expires_at,browser,csrf_token,source_key_id,scopes,admin_user_id,admin_revision)
 VALUES('migration-admin-session','admin',now()+interval '1 day',true,'migration-admin-csrf','admkey_000000000000000000000001','["*"]','adm_000000000000000000000001',4);
 INSERT INTO login_tokens(secret_hash,role,expires_at,source_key_id,scopes,admin_user_id,admin_revision)
 VALUES('migration-admin-token','admin',now()+interval '1 hour','admkey_000000000000000000000001','["*"]','adm_000000000000000000000001',4)`)
	const snapshot = `SELECT jsonb_build_object(
 'admins',(SELECT jsonb_agg(a ORDER BY id) FROM admin_users a),
 'keys',(SELECT jsonb_agg(k ORDER BY id) FROM api_keys k),
 'sessions',(SELECT jsonb_agg(s ORDER BY secret_hash) FROM sessions s),
 'tokens',(SELECT jsonb_agg(l ORDER BY secret_hash) FROM login_tokens l))::text`
	before := migrationJSONSnapshot(t, f, snapshot)
	// This simulates the older tests' missing ledger, while retaining the v2 schema.
	f.exec(`DROP TABLE schema_migrations`)
	if err := f.store.Migrate(f.ctx); err != nil {
		t.Fatalf("re-adopt v2 schema without ledger: %v", err)
	}
	assertMigrationRegistry(t, f, f.store.DB)
	if migrationJSONSnapshot(t, f, snapshot) != before {
		t.Fatal("legacy adoption changed admin credentials, keys, sessions, or tokens")
	}
	ledgerBefore := migrationJSONSnapshot(t, f, migrationLedgerSnapshot)
	// This optional index is outside the column contract; replaying v2 would recreate it.
	f.exec(`DROP INDEX sessions_admin_identity`)
	for i := 0; i < 2; i++ {
		if err := f.store.Migrate(f.ctx); err != nil {
			t.Fatalf("repeat admin migration: %v", err)
		}
	}
	if f.count(`SELECT count(*) FROM pg_class WHERE relnamespace=current_schema()::regnamespace AND relname='sessions_admin_identity'`) != 0 {
		t.Fatal("migration 2 SQL was replayed")
	}
	if migrationJSONSnapshot(t, f, migrationLedgerSnapshot) != ledgerBefore || migrationJSONSnapshot(t, f, snapshot) != before {
		t.Fatal("repeat admin migration changed ledger timestamps or auth data")
	}
	if err := f.store.CheckSchema(f.ctx); err != nil {
		t.Fatalf("repeated migration left incompatible schema: %v", err)
	}
}
