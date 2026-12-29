package control

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	_ "github.com/jackc/pgx/v5/stdlib"
	"time"
)

//go:embed schema.sql
var schema string

//go:embed schema-columns-v1.json
var schemaColumnsV1 []byte

//go:embed migrations/0002-admin-password.sql
var adminPasswordSchema string

//go:embed migrations/0003-tenant-runtime-idempotency.sql
var tenantRuntimeIdempotencySchema string

//go:embed migrations/0004-account-disk-quota.sql
var accountDiskQuotaSchema string

//go:embed migrations/0005-unlimited-fragment.sql
var unlimitedQuotaSchema string

//go:embed migrations/0005-services-fragment.sql
var nativeServicesSchema string

//go:embed migrations/0005-inventory-fragment.sql
var adminInventorySchema string

//go:embed migrations/0006-response-ledger.sql
var responseLedgerSchema string

type Store struct{ DB *sql.DB }

func Open(ctx context.Context, dsn string) (*Store, error) {
	db, e := sql.Open("pgx", dsn)
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(12)
	db.SetMaxIdleConns(4)
	db.SetConnMaxLifetime(30 * time.Minute)
	if e = db.PingContext(ctx); e != nil {
		db.Close()
		return nil, e
	}
	return &Store{db}, nil
}

type scanner interface{ Scan(...any) error }

func scanAccount(row scanner) (Account, error) {
	var a Account
	var r []byte
	var plan []byte
	e := row.Scan(&a.ID, &a.Username, &a.Email, &a.Hostname, &a.PlanName, &a.Lifecycle, &r, &a.CreatedAt, &a.Runtime, &a.RuntimeVersion, &a.Entrypoint, &a.NodePort, &a.PlanVersion, &plan, &a.DiskQuotaOverrideBytes, &a.QuotaRevision)
	if e == nil {
		e = json.Unmarshal(r, &a.Restrictions)
	}
	if e == nil {
		e = json.Unmarshal(plan, &a.Plan)
	}
	return a, e
}

const accountColumns = `id,username,email,hostname,plan_name,lifecycle,restrictions,created_at,runtime,runtime_version,entrypoint,COALESCE(node_port,0),plan_version,(SELECT to_jsonb(pv) FROM plan_versions pv WHERE pv.name=accounts.plan_name AND pv.version=accounts.plan_version),disk_quota_override_bytes,quota_revision`

func (s *Store) account(ctx context.Context, accountID string) (Account, error) {
	return scanAccount(s.DB.QueryRowContext(ctx, `SELECT `+accountColumns+` FROM accounts WHERE id=$1`, accountID))
}
func scanJob(row scanner) (Job, error) {
	var j Job
	e := row.Scan(&j.ID, &j.AccountID, &j.Operation, &j.Status, &j.Attempts, &j.Error, &j.CreatedAt, &j.Generation)
	return j, e
}

const jobColumns = `id,account_id,operation,status,attempts,error,created_at,generation`

func (s *Store) audit(ctx context.Context, tx *sql.Tx, actor, action, accountID, requestID string) error {
	_, e := tx.ExecContext(ctx, `INSERT INTO audit(actor,action,account_id,request_id) VALUES($1,$2,$3,$4)`, actor, action, accountID, requestID)
	return e
}
func enqueue(ctx context.Context, tx *sql.Tx, accountID, operation string) (string, error) {
	j := id("job_")
	var generation int64
	if e := tx.QueryRowContext(ctx, `UPDATE accounts SET node_generation=node_generation+1 WHERE id=$1 RETURNING node_generation`, accountID).Scan(&generation); e != nil {
		return "", e
	}
	_, e := tx.ExecContext(ctx, `INSERT INTO jobs(id,account_id,operation,status,generation) VALUES($1,$2,$3,'queued',$4)`, j, accountID, operation, generation)
	return j, e
}

var errConflict = errors.New("account has an active job or invalid lifecycle")

func ensureIdle(ctx context.Context, tx *sql.Tx, a Account) error {
	if a.Lifecycle == "deleted" {
		return errConflict
	}
	var busy bool
	e := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM jobs WHERE account_id=$1 AND status IN ('queued','running'))`, a.ID).Scan(&busy)
	if e != nil {
		return e
	}
	if busy {
		return errConflict
	}
	return nil
}
