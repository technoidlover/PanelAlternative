package control

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type schemaMigration struct {
	Version int
	Name    string
	SQL     string
}

// schema.sql is the frozen adoption baseline. Append new versions here instead of editing it.
func schemaMigrations() []schemaMigration {
	return []schemaMigration{{Version: 1, Name: "native-panel-baseline", SQL: schema}, {Version: 2, Name: "admin-password-auth", SQL: adminPasswordSchema}, {Version: 3, Name: "tenant-runtime-idempotency", SQL: tenantRuntimeIdempotencySchema}, {Version: 4, Name: "account-disk-quota", SQL: accountDiskQuotaSchema}, {Version: 5, Name: "admin-native-management", SQL: unlimitedQuotaSchema + "\n" + featureManagerSchemaSQL + "\n" + nativeServicesSchema + "\n" + adminInventorySchema}, {Version: 6, Name: "admin-dns-process-control", SQL: AdminDNSSchemaSQL + "\n" + responseLedgerSchema}}
}

type MigrationStatus struct {
	Version   int       `json:"version"`
	Name      string    `json:"name"`
	Checksum  string    `json:"checksum"`
	AppliedAt time.Time `json:"applied_at"`
}

type SchemaStatus struct {
	CurrentVersion  int               `json:"current_version"`
	RequiredVersion int               `json:"required_version"`
	Compatible      bool              `json:"compatible"`
	Uninitialized   bool              `json:"uninitialized"`
	Pending         []int             `json:"pending"`
	Migrations      []MigrationStatus `json:"migrations"`
	Error           string            `json:"error,omitempty"`
}

type schemaColumn struct {
	Table   string `json:"table"`
	Column  string `json:"column"`
	Type    string `json:"type"`
	NotNull bool   `json:"not_null"`
}

// This minimum structural contract allows additive objects but never inherited tables from search_path.
func checkBaselineColumns(ctx context.Context, tx *sql.Tx) error {
	var required []schemaColumn
	if err := json.Unmarshal(schemaColumnsV1, &required); err != nil || len(required) == 0 {
		return fmt.Errorf("invalid embedded baseline column contract")
	}
	return checkRequiredColumns(ctx, tx, required)
}

func checkAdminColumns(ctx context.Context, tx *sql.Tx) error {
	required := []schemaColumn{}
	for _, name := range []string{"id", "username", "source_key_id", "password_hash"} {
		required = append(required, schemaColumn{Table: "admin_users", Column: name, Type: "text", NotNull: true})
	}
	required = append(required, schemaColumn{Table: "admin_users", Column: "enabled", Type: "boolean", NotNull: true})
	for _, name := range []string{"revision", "failed_attempts"} {
		required = append(required, schemaColumn{Table: "admin_users", Column: name, Type: "integer", NotNull: true})
	}
	required = append(required, schemaColumn{Table: "admin_users", Column: "blocked_until", Type: "timestamp with time zone"}, schemaColumn{Table: "admin_users", Column: "updated_at", Type: "timestamp with time zone", NotNull: true})
	for _, table := range []string{"sessions", "login_tokens"} {
		required = append(required, schemaColumn{Table: table, Column: "admin_user_id", Type: "text"}, schemaColumn{Table: table, Column: "admin_revision", Type: "integer"})
	}
	return checkRequiredColumns(ctx, tx, required)
}

func checkAccountQuotaColumns(ctx context.Context, tx *sql.Tx) error {
	return checkRequiredColumns(ctx, tx, []schemaColumn{
		{Table: "accounts", Column: "disk_quota_override_bytes", Type: "bigint", NotNull: false},
		{Table: "accounts", Column: "quota_revision", Type: "bigint", NotNull: true},
	})
}

func checkAdminManagementColumns(ctx context.Context, tx *sql.Tx) error {
	return checkRequiredColumns(ctx, tx, []schemaColumn{
		{Table: "feature_lists", Column: "id", Type: "text", NotNull: true},
		{Table: "feature_lists", Column: "features", Type: "jsonb", NotNull: true},
		{Table: "feature_lists", Column: "revision", Type: "bigint", NotNull: true},
		{Table: "plan_feature_lists", Column: "plan_name", Type: "text", NotNull: true},
		{Table: "plan_feature_lists", Column: "revision", Type: "bigint", NotNull: true},
		{Table: "server_operations", Column: "status", Type: "text", NotNull: true},
		{Table: "server_operations", Column: "attempts", Type: "bigint", NotNull: true},
		{Table: "admin_usage_samples", Column: "available", Type: "boolean", NotNull: true},
	})
}

func checkAdminDNSColumns(ctx context.Context, tx *sql.Tx) error {
	return checkRequiredColumns(ctx, tx, []schemaColumn{
		{Table: "admin_dns_zones", Column: "name", Type: "text", NotNull: true},
		{Table: "admin_dns_zones", Column: "zone", Type: "jsonb", NotNull: true},
		{Table: "admin_dns_zones", Column: "version", Type: "text", NotNull: true},
		{Table: "admin_dns_zones", Column: "status", Type: "text", NotNull: true},
		{Table: "admin_dns_operations", Column: "payload", Type: "jsonb", NotNull: true},
		{Table: "admin_dns_operations", Column: "recover", Type: "boolean", NotNull: true},
		{Table: "admin_dns_operations", Column: "attempts", Type: "integer", NotNull: true},
	})
}

func checkRequiredColumns(ctx context.Context, tx *sql.Tx, required []schemaColumn) error {
	rows, err := tx.QueryContext(ctx, `SELECT c.relname,a.attname,format_type(a.atttypid,a.atttypmod),a.attnotnull
 FROM pg_attribute a JOIN pg_class c ON c.oid=a.attrelid JOIN pg_namespace n ON n.oid=c.relnamespace
 WHERE n.nspname=current_schema() AND c.relkind='r' AND a.attnum>0 AND NOT a.attisdropped`)
	if err != nil {
		return err
	}
	defer rows.Close()
	actual := make(map[string]schemaColumn)
	for rows.Next() {
		var column schemaColumn
		if err = rows.Scan(&column.Table, &column.Column, &column.Type, &column.NotNull); err != nil {
			return err
		}
		actual[column.Table+"."+column.Column] = column
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, want := range required {
		if got, ok := actual[want.Table+"."+want.Column]; !ok || got != want {
			return fmt.Errorf("baseline column contract mismatch at %s.%s", want.Table, want.Column)
		}
	}
	return nil
}

func migrationSQL(m schemaMigration) string { return strings.ReplaceAll(m.SQL, "\r\n", "\n") }
func migrationChecksum(m schemaMigration) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(migrationSQL(m))))
}

func validateMigrationRegistry(migrations []schemaMigration) error {
	if len(migrations) == 0 {
		return fmt.Errorf("empty migration registry")
	}
	names := make(map[string]bool)
	for i, m := range migrations {
		if m.Version != i+1 || m.Name == "" || strings.TrimSpace(m.Name) != m.Name || names[m.Name] || strings.TrimSpace(m.SQL) == "" {
			return fmt.Errorf("invalid migration registry at version %d", i+1)
		}
		names[m.Name] = true
	}
	return nil
}

func migrationStatus(ctx context.Context, tx *sql.Tx, migrations []schemaMigration) (SchemaStatus, error) {
	status := SchemaStatus{RequiredVersion: len(migrations), Pending: []int{}, Migrations: []MigrationStatus{}}
	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=current_schema() AND c.relname='schema_migrations' AND c.relkind='r')`).Scan(&exists); err != nil {
		return status, err
	}
	status.Uninitialized = !exists
	if exists {
		rows, err := tx.QueryContext(ctx, `SELECT version,name,checksum,applied_at FROM schema_migrations ORDER BY version`)
		if err != nil {
			return status, err
		}
		defer rows.Close()
		for rows.Next() {
			var record MigrationStatus
			if err = rows.Scan(&record.Version, &record.Name, &record.Checksum, &record.AppliedAt); err != nil {
				return status, err
			}
			status.Migrations = append(status.Migrations, record)
		}
		if err = rows.Err(); err != nil {
			return status, err
		}
	}
	for i, record := range status.Migrations {
		if record.Version != i+1 || record.Version > len(migrations) {
			return status, fmt.Errorf("unsupported or nonconsecutive schema migration version %d", record.Version)
		}
		m := migrations[i]
		if record.Name != m.Name || record.Checksum != migrationChecksum(m) {
			return status, fmt.Errorf("schema migration %d identity/checksum mismatch", record.Version)
		}
		status.CurrentVersion = record.Version
	}
	for version := status.CurrentVersion + 1; version <= len(migrations); version++ {
		status.Pending = append(status.Pending, version)
	}
	if status.CurrentVersion >= 1 {
		if err := checkBaselineColumns(ctx, tx); err != nil {
			return status, err
		}
	}
	if status.CurrentVersion >= 2 {
		if err := checkAdminColumns(ctx, tx); err != nil {
			return status, err
		}
	}
	if status.CurrentVersion >= 4 {
		if err := checkAccountQuotaColumns(ctx, tx); err != nil {
			return status, err
		}
	}
	if status.CurrentVersion >= 5 {
		if err := checkAdminManagementColumns(ctx, tx); err != nil {
			return status, err
		}
	}
	status.Compatible = !status.Uninitialized && len(status.Pending) == 0
	if status.CurrentVersion >= 6 {
		if err := checkAdminDNSColumns(ctx, tx); err != nil {
			return status, err
		}
	}
	return status, nil
}

func (s *Store) SchemaStatus(ctx context.Context) (SchemaStatus, error) {
	migrations := schemaMigrations()
	if err := validateMigrationRegistry(migrations); err != nil {
		return SchemaStatus{}, err
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return SchemaStatus{}, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SET LOCAL lock_timeout='5s'; SET LOCAL statement_timeout='10s'`); err != nil {
		return SchemaStatus{}, err
	}
	status, err := migrationStatus(ctx, tx, migrations)
	if err != nil {
		return status, err
	}
	return status, tx.Commit()
}

func (s *Store) CheckSchema(ctx context.Context) error {
	status, err := s.SchemaStatus(ctx)
	if err != nil {
		return err
	}
	if !status.Compatible {
		return fmt.Errorf("schema migration required: database version %d, binary requires %d; run --migrate before starting panel", status.CurrentVersion, status.RequiredVersion)
	}
	return nil
}

func (s *Store) Migrate(ctx context.Context) error { return s.migrate(ctx, schemaMigrations()) }

func (s *Store) migrate(ctx context.Context, migrations []schemaMigration) error {
	if err := validateMigrationRegistry(migrations); err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SET LOCAL lock_timeout='5s'; SET LOCAL statement_timeout='60s'; SELECT pg_advisory_xact_lock(20872083)`); err != nil {
		return err
	}
	// READ COMMITTED starts this inspection after the preceding migrator committed.
	status, err := migrationStatus(ctx, tx, migrations)
	if err != nil {
		return err
	}
	if status.Uninitialized {
		if _, err = tx.ExecContext(ctx, `CREATE TABLE schema_migrations (
 version integer PRIMARY KEY CHECK(version>0), name text NOT NULL UNIQUE,
 checksum text NOT NULL CHECK(checksum ~ '^[a-f0-9]{64}$'), applied_at timestamptz NOT NULL DEFAULT now()
)`); err != nil {
			return err
		}
	}
	for _, m := range migrations[status.CurrentVersion:] {
		if _, err = tx.ExecContext(ctx, migrationSQL(m)); err != nil {
			return fmt.Errorf("apply schema migration %d (%s): %w", m.Version, m.Name, err)
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO schema_migrations(version,name,checksum) VALUES($1,$2,$3)`, m.Version, m.Name, migrationChecksum(m)); err != nil {
			return err
		}
	}
	if err = checkBaselineColumns(ctx, tx); err != nil {
		return err
	}
	if len(migrations) >= 2 && migrations[1].Name == "admin-password-auth" {
		if err = checkAdminColumns(ctx, tx); err != nil {
			return err
		}
	}
	if len(migrations) >= 4 && migrations[3].Name == "account-disk-quota" {
		if err := checkAccountQuotaColumns(ctx, tx); err != nil {
			return err
		}
	}
	if len(migrations) >= 5 && migrations[4].Name == "admin-native-management" {
		if err := checkAdminManagementColumns(ctx, tx); err != nil {
			return err
		}
	}
	if len(migrations) >= 6 && migrations[5].Name == "admin-dns-process-control" {
		if err := checkAdminDNSColumns(ctx, tx); err != nil {
			return err
		}
	}
	return tx.Commit()
}
