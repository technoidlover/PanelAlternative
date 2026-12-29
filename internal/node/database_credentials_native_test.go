package node

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

const nativeTestRole = "hnu_0123456789abcdef01234567"
const nativeTestDatabase = "hn_alpha_app"
const nativeTestTenant = "hp_alpha"

type nativeCredentialCall struct{ db, sql string }

type credentialNativeRunner struct {
	t                                          *testing.T
	calls                                      []nativeCredentialCall
	exists, unmanaged, locked, sessionsClosed  bool
	parentInvalid, roleInvalid, databaseAbsent bool
	verifier                                   string
	checks                                     int
	fail                                       func(context.Context, string) error
}

func nativeTestVerifier(b byte) string {
	return "SCRAM-SHA-256$32768:" + base64.StdEncoding.EncodeToString([]byte(strings.Repeat(string(b), 16))) + "$" + base64.StdEncoding.EncodeToString([]byte(strings.Repeat(string(b), 32))) + ":" + base64.StdEncoding.EncodeToString([]byte(strings.Repeat(string(b), 32)))
}

func newCredentialNativeRunner(t *testing.T) *credentialNativeRunner {
	return &credentialNativeRunner{t: t, exists: true, verifier: nativeTestVerifier(1)}
}

func (r *credentialNativeRunner) RunSQL(ctx context.Context, db, sql string) (string, error) {
	r.calls = append(r.calls, nativeCredentialCall{db, sql})
	if r.fail != nil {
		if err := r.fail(ctx, sql); err != nil {
			return "", err
		}
	}
	switch {
	case strings.Contains(sql, "THEN 'owned'"):
		if !r.exists {
			return "missing", nil
		}
		if r.unmanaged {
			return "unmanaged", nil
		}
		return "owned", nil
	case strings.Contains(sql, "CREATE ROLE"):
		if r.exists {
			r.t.Fatal("attempted adoption or duplicate creation")
		}
		r.exists = true
		r.locked = true
		return "", nil
	case strings.HasPrefix(sql, "ALTER ROLE") && strings.HasSuffix(sql, " NOLOGIN"):
		r.locked = true
		return "", nil
	case strings.Contains(sql, "pg_terminate_backend"):
		if !r.locked {
			r.t.Fatal("terminated before locking")
		}
		r.sessionsClosed = true
		return "1", nil
	case strings.Contains(sql, "JOIN pg_roles owner"):
		if r.exists && !r.locked {
			r.t.Fatal("parent verification before lock")
		}
		if r.parentInvalid {
			return "0", nil
		}
		return "1", nil
	case strings.Contains(sql, "THEN COALESCE(r.rolpassword"):
		if !r.locked || !r.sessionsClosed {
			r.t.Fatal("full verification before lock/termination")
		}
		r.checks++
		if r.roleInvalid {
			return "invalid", nil
		}
		return r.verifier, nil
	case strings.Contains(sql, "SELECT 1 FROM pg_database WHERE datname="):
		if r.databaseAbsent {
			return "0", nil
		}
		return "1", nil
	case strings.HasPrefix(sql, "BEGIN; ALTER ROLE"):
		if !r.locked || !r.sessionsClosed {
			r.t.Fatal("hash/grants before lock/termination")
		}
		return "", nil
	case strings.Contains(sql, "REASSIGN OWNED"):
		if !r.locked || db != nativeTestDatabase {
			r.t.Fatal("cleanup outside locked own database")
		}
		return "", nil
	case strings.HasPrefix(sql, "DROP ROLE"):
		r.exists = false
		return "", nil
	case strings.HasPrefix(sql, "ALTER ROLE") && strings.HasSuffix(sql, " LOGIN"):
		if r.checks < 2 {
			r.t.Fatal("unlocked without post-grant verification")
		}
		r.locked = false
		return "", nil
	default:
		r.t.Fatalf("unexpected SQL operation (length %d)", len(sql))
		return "", nil
	}
}

func (r *credentialNativeRunner) engine() *NativeDatabaseEngine {
	return &NativeDatabaseEngine{Engine: "postgresql", SQLRunner: r}
}

func TestNativeCredentialCreateRotateSuspend(t *testing.T) {
	for _, create := range []bool{false, true} {
		for _, suspended := range []bool{false, true} {
			r := newCredentialNativeRunner(t)
			r.exists = !create
			if err := r.engine().EnsureCredential(context.Background(), nativeTestRole, nativeTestDatabase, nativeTestTenant, nativeTestVerifier(2), suspended); err != nil {
				t.Fatal(err)
			}
			if !r.exists || r.locked != suspended || !r.sessionsClosed {
				t.Fatal("incorrect final login/session state")
			}
			var grant string
			for _, call := range r.calls {
				if strings.HasPrefix(call.sql, "BEGIN; CREATE ROLE") && (!strings.Contains(call.sql, "COMMENT ON ROLE") || !strings.HasSuffix(call.sql, "COMMIT;")) {
					t.Fatal("create marker not atomic")
				}
				if strings.HasPrefix(call.sql, "BEGIN; ALTER ROLE") {
					grant = call.sql
					if call.db != nativeTestDatabase {
						t.Fatal("grants in foreign database")
					}
				}
			}
			for _, required := range []string{
				`GRANT CONNECT ON DATABASE "hn_alpha_app" TO "` + nativeTestRole + `"`,
				`GRANT USAGE,CREATE ON SCHEMA public TO "` + nativeTestRole + `"`,
				`GRANT ALL PRIVILEGES ON ALL TABLES IN SCHEMA public`,
				`GRANT ALL PRIVILEGES ON ALL SEQUENCES IN SCHEMA public`,
				`ALTER DEFAULT PRIVILEGES FOR ROLE "hp_alpha" IN SCHEMA public GRANT ALL PRIVILEGES ON TABLES TO "` + nativeTestRole + `"`,
				`ALTER DEFAULT PRIVILEGES FOR ROLE "hp_alpha" IN SCHEMA public GRANT ALL PRIVILEGES ON SEQUENCES TO "` + nativeTestRole + `"`,
				`ALTER DEFAULT PRIVILEGES FOR ROLE "` + nativeTestRole + `" GRANT ALL PRIVILEGES ON TABLES TO "hp_alpha"`,
				`ALTER DEFAULT PRIVILEGES FOR ROLE "` + nativeTestRole + `" GRANT ALL PRIVILEGES ON SEQUENCES TO "hp_alpha"`,
			} {
				if !strings.Contains(grant, required) {
					t.Fatalf("missing privilege clause %s", required)
				}
			}
			for _, forbidden := range []string{" TO PUBLIC", "WITH GRANT OPTION", "GRANT hp_", " OWNER ", "TEMPORARY"} {
				if strings.Contains(grant, forbidden) {
					t.Fatalf("unsafe privilege clause %s", forbidden)
				}
			}
		}
	}
}

func TestNativeCredentialRejectsUnmanagedWithoutMutation(t *testing.T) {
	for _, op := range []string{"ensure", "drop", "lock"} {
		r := newCredentialNativeRunner(t)
		r.unmanaged = true
		var err error
		switch op {
		case "ensure":
			err = r.engine().EnsureCredential(context.Background(), nativeTestRole, nativeTestDatabase, nativeTestTenant, nativeTestVerifier(2), false)
		case "drop":
			err = r.engine().DropCredential(context.Background(), nativeTestRole, nativeTestDatabase, nativeTestTenant)
		case "lock":
			err = r.engine().LockCredential(context.Background(), nativeTestRole, nativeTestDatabase, nativeTestTenant)
		}
		if !errors.Is(err, ErrOwnershipViolation) || len(r.calls) != 1 || r.locked {
			t.Fatalf("%s touched unmanaged role", op)
		}
	}
}

func TestNativeCredentialDriftLocksBeforeRejection(t *testing.T) {
	for _, op := range []string{"ensure", "drop"} {
		for _, drift := range []string{"parent", "role", "verifier"} {
			r := newCredentialNativeRunner(t)
			switch drift {
			case "parent":
				r.parentInvalid = true
			case "role":
				r.roleInvalid = true
			case "verifier":
				r.verifier = "md5unsafe"
			}
			var err error
			if op == "ensure" {
				err = r.engine().EnsureCredential(context.Background(), nativeTestRole, nativeTestDatabase, nativeTestTenant, nativeTestVerifier(2), false)
			} else {
				err = r.engine().DropCredential(context.Background(), nativeTestRole, nativeTestDatabase, nativeTestTenant)
			}
			if !errors.Is(err, ErrOwnershipViolation) || !r.locked || !r.sessionsClosed {
				t.Fatalf("%s/%s drift not safely locked: %v", op, drift, err)
			}
			for _, call := range r.calls {
				if strings.HasPrefix(call.sql, "BEGIN;") || strings.HasPrefix(call.sql, "DROP ROLE") {
					t.Fatal("mutated unverified role grants/objects")
				}
			}
		}
	}
}

func TestNativeCredentialFailureRelocksAndRedacts(t *testing.T) {
	for _, phase := range []string{"grants", "login", "postcheck", "terminate"} {
		r := newCredentialNativeRunner(t)
		ctx, cancel := context.WithCancel(context.Background())
		failed := false
		recoveryFresh := false
		r.fail = func(callCtx context.Context, sql string) error {
			if failed && strings.HasSuffix(sql, " NOLOGIN") {
				recoveryFresh = callCtx.Err() == nil
			}
			match := phase == "grants" && strings.HasPrefix(sql, "BEGIN; ALTER ROLE") || phase == "login" && strings.HasSuffix(sql, " LOGIN") || phase == "postcheck" && strings.Contains(sql, "THEN COALESCE(r.rolpassword") && r.checks == 1 || phase == "terminate" && strings.Contains(sql, "pg_terminate_backend")
			if match && !failed {
				failed = true
				cancel()
				if phase == "login" {
					r.locked = false
				}
				return errors.New("native stderr with " + nativeTestVerifier(2))
			}
			return nil
		}
		err := r.engine().EnsureCredential(ctx, nativeTestRole, nativeTestDatabase, nativeTestTenant, nativeTestVerifier(2), false)
		cancel()
		if err == nil || strings.Contains(err.Error(), "SCRAM") || !r.locked || !recoveryFresh {
			t.Fatalf("%s recovery/redaction failed: %v", phase, err)
		}
	}
}

func TestNativeCredentialDropPreservesDataAndMissingDatabaseRetry(t *testing.T) {
	for _, absent := range []bool{false, true} {
		r := newCredentialNativeRunner(t)
		r.databaseAbsent = absent
		if err := r.engine().DropCredential(context.Background(), nativeTestRole, nativeTestDatabase, nativeTestTenant); err != nil {
			t.Fatal(err)
		}
		if r.exists {
			t.Fatal("role survived drop")
		}
		cleanup := false
		for _, call := range r.calls {
			if strings.Contains(call.sql, "REASSIGN OWNED") {
				cleanup = true
				if !strings.Contains(call.sql, `REASSIGN OWNED BY "`+nativeTestRole+`" TO "hp_alpha"; DROP OWNED BY "`+nativeTestRole+`"; COMMIT;`) {
					t.Fatal("data-preserving reassignment missing")
				}
			}
			if absent && call.db != "postgres" {
				t.Fatal("connected to missing database")
			}
		}
		if cleanup == absent {
			t.Fatal("incorrect database cleanup path")
		}
		before := len(r.calls)
		if err := r.engine().DropCredential(context.Background(), nativeTestRole, nativeTestDatabase, nativeTestTenant); err != nil || len(r.calls) != before+1 {
			t.Fatal("drop retry not idempotent")
		}
	}
}

func TestNativeCredentialLockMissingRoleAndDrift(t *testing.T) {
	for _, exists := range []bool{false, true} {
		r := newCredentialNativeRunner(t)
		r.exists = exists
		r.roleInvalid = true
		r.parentInvalid = true
		if err := r.engine().LockCredential(context.Background(), nativeTestRole, nativeTestDatabase, nativeTestTenant); err != nil {
			t.Fatal(err)
		}
		if exists && (!r.locked || !r.sessionsClosed) {
			t.Fatal("barrier did not lock drifted owned role")
		}
		if !exists && len(r.calls) != 1 {
			t.Fatal("missing role barrier mutated state")
		}
	}
}

func TestNativeCredentialInvalidInputNoSQL(t *testing.T) {
	for _, change := range []func(*NativeDatabaseEngine, *string, *string, *string, *string){
		func(e *NativeDatabaseEngine, r, d, u, h *string) { *r = "hp_alpha" },
		func(e *NativeDatabaseEngine, r, d, u, h *string) { *d = "hn_other_app" },
		func(e *NativeDatabaseEngine, r, d, u, h *string) { *u = "alpha" },
		func(e *NativeDatabaseEngine, r, d, u, h *string) { *h = "raw password" },
		func(e *NativeDatabaseEngine, r, d, u, h *string) { e.Engine = "mariadb" },
	} {
		r := newCredentialNativeRunner(t)
		e := r.engine()
		role, db, tenant, hash := nativeTestRole, nativeTestDatabase, nativeTestTenant, nativeTestVerifier(2)
		change(e, &role, &db, &tenant, &hash)
		if err := e.EnsureCredential(context.Background(), role, db, tenant, hash, false); !errors.Is(err, ErrInvalidInput) || len(r.calls) != 0 {
			t.Fatal("invalid request reached SQL")
		}
	}
}

func TestCredentialSQLStdinCommandAndOutputBounds(t *testing.T) {
	hash := nativeTestVerifier(2)
	sql := `ALTER ROLE "` + nativeTestRole + `" PASSWORD '` + hash + `';`
	cmd := credentialCommand(nativeTestDatabase, sql)
	if strings.Contains(strings.Join(cmd.args, " "), hash) || strings.Contains(strings.Join(cmd.env, " "), hash) || !strings.Contains(cmd.stdin, hash) {
		t.Fatal("verifier is not stdin-only")
	}
	for _, arg := range []string{"/usr/bin/psql", "5433", "/var/run/postgresql", "-X", "-w", "ON_ERROR_STOP=1"} {
		if !strings.Contains(strings.Join(cmd.args, " "), arg) {
			t.Fatalf("missing fixed endpoint option %s", arg)
		}
	}
	for _, setting := range []string{"SET log_statement='none'", "SET log_min_error_statement='panic'", "SET log_error_verbosity='terse'", "SET statement_timeout='5s'", "SET log_min_duration_statement=-1", "SET search_path=pg_catalog"} {
		if strings.Index(cmd.stdin, setting) < 0 || strings.Index(cmd.stdin, setting) > strings.Index(cmd.stdin, hash) {
			t.Fatal("secret sent before logging protection")
		}
	}
	t.Setenv("PGPASSWORD", "environment-secret")
	t.Setenv("PGHOST", "remote.example")
	t.Setenv("PSQLRC", "/tmp/unsafe")
	t.Setenv("LD_PRELOAD", "/tmp/unsafe.so")
	cmd = credentialCommand(nativeTestDatabase, sql)
	for _, env := range cmd.env {
		if strings.Contains(env, "environment-secret") || strings.Contains(env, "remote.example") || strings.Contains(env, "unsafe") {
			t.Fatal("inherited unsafe environment")
		}
	}
	var out credentialOutput
	_, _ = out.Write([]byte(strings.Repeat("x", credentialOutputLimit)))
	if out.exceeded {
		t.Fatal("exact cap rejected")
	}
	_, _ = out.Write([]byte("secret"))
	if !out.exceeded || len(out.data) != credentialOutputLimit {
		t.Fatal("output cap not enforced")
	}
}

type credentialSQLResult struct {
	out string
	err error
}

func (r credentialSQLResult) RunSQL(context.Context, string, string) (string, error) {
	return r.out, r.err
}

func TestCredentialSQLErrorsNeverExposeNativeOutput(t *testing.T) {
	for _, result := range []credentialSQLResult{{out: nativeTestVerifier(2), err: errors.New("stderr " + nativeTestVerifier(2))}, {out: strings.Repeat("x", credentialOutputLimit+1)}} {
		e := &NativeDatabaseEngine{Engine: "postgresql", SQLRunner: result}
		out, err := e.credentialQuery(context.Background(), "postgres", "SELECT 1")
		if err == nil || out != "" || strings.Contains(err.Error(), "SCRAM") {
			t.Fatal("native error/output leaked")
		}
	}
}
