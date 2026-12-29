package node

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

const mariaTestRole = "hnu_0123456789abcdef01234567"
const mariaTestDB = "hn_alpha_app"
const mariaTestPeer = "hp_alpha"
const mariaTestHash = "*0123456789ABCDEF0123456789ABCDEF01234567"

type mariaCredentialMock struct {
	t                          *testing.T
	calls                      []string
	exists, locked, granted    bool
	invalidRole, invalidParent bool
	definer                    bool
	creates, verifies          int
	sessions                   []string
	fail                       func(context.Context, string) error
}

func (r *mariaCredentialMock) engine() *NativeDatabaseEngine {
	return &NativeDatabaseEngine{Engine: "mariadb", MariaCredentialSQLRunner: r}
}

func (r *mariaCredentialMock) RunMariaSQL(ctx context.Context, sql string) (string, error) {
	r.calls = append(r.calls, sql)
	if deadline, ok := ctx.Deadline(); !ok || deadline.IsZero() {
		r.t.Fatal("SQL runner received unbounded context")
	}
	if r.fail != nil {
		if err := r.fail(ctx, sql); err != nil {
			return "", err
		}
	}
	switch {
	case strings.HasPrefix(sql, "SELECT IF(EXISTS(SELECT 1 FROM mysql.global_priv"):
		return mariaTestBool(r.exists), nil
	case strings.HasPrefix(sql, "CREATE USER"):
		if r.exists || strings.Contains(sql, "IF NOT EXISTS") || !strings.HasSuffix(sql, " ACCOUNT LOCK") {
			r.t.Fatal("account creation adopted a collision or opened login")
		}
		r.exists, r.locked = true, true
		r.creates++
		return "", nil
	case strings.HasPrefix(sql, "ALTER USER"):
		if strings.HasSuffix(sql, " ACCOUNT UNLOCK") {
			if !r.granted || r.verifies < 2 {
				r.t.Fatal("unlocked without verified grants")
			}
			r.locked = false
		} else {
			if strings.Contains(sql, " USING ") && !r.locked {
				r.t.Fatal("rotated verifier while unlocked")
			}
			r.locked = true
		}
		return "", nil
	case strings.HasPrefix(sql, "SELECT ID FROM information_schema.PROCESSLIST"):
		if !r.locked {
			r.t.Fatal("session enumeration before lock")
		}
		if len(r.sessions) > 0 {
			rows := r.sessions[0]
			r.sessions = r.sessions[1:]
			return rows, nil
		}
		return "", nil
	case strings.HasPrefix(sql, "KILL CONNECTION "):
		if !r.locked {
			r.t.Fatal("session kill before lock")
		}
		return "", nil
	case strings.Contains(sql, "information_schema.SCHEMATA"):
		return mariaTestBool(!r.invalidParent), nil
	case strings.HasPrefix(sql, "SELECT IF((SELECT COUNT(*) FROM mysql.global_priv"):
		if !r.locked {
			r.t.Fatal("identity verification before lock")
		}
		r.verifies++
		if strings.Contains(sql, "FROM mysql.db WHERE BINARY User='"+mariaTestRole+"')=1") && !r.granted {
			r.t.Fatal("post-grant verification without grant")
		}
		return mariaTestBool(!r.invalidRole), nil
	case strings.HasPrefix(sql, "GRANT "):
		if !r.locked || r.verifies < 1 {
			r.t.Fatal("grant before lock and verification")
		}
		r.granted = true
		return "", nil
	case strings.Contains(sql, "information_schema.VIEWS"):
		return mariaTestBool(!r.definer), nil
	case strings.HasPrefix(sql, "DROP USER "):
		if !r.locked || r.definer {
			r.t.Fatal("unsafe account removal")
		}
		r.exists = false
		return "", nil
	default:
		r.t.Fatalf("unexpected MariaDB operation of length %d", len(sql))
		return "", nil
	}
}

func mariaTestBool(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

func TestMariaCredentialCreateRotateAndSuspend(t *testing.T) {
	for _, existing := range []bool{false, true} {
		for _, suspended := range []bool{false, true} {
			t.Run(fmt.Sprintf("existing=%v/suspended=%v", existing, suspended), func(t *testing.T) {
				r := &mariaCredentialMock{t: t, exists: existing, granted: existing, sessions: []string{"17", "18", ""}}
				if err := r.engine().ensureMariaCredential(context.Background(), mariaTestRole, mariaTestDB, mariaTestPeer, mariaTestHash, suspended); err != nil {
					t.Fatal(err)
				}
				if !r.exists || r.locked != suspended || !r.granted || len(r.sessions) != 0 {
					t.Fatal("incorrect account or session state")
				}
				grant := "GRANT " + mariaCredentialPrivileges + " ON `hn\\_alpha\\_app`.* TO '" + mariaTestRole + "'@'localhost'"
				if !mariaTestHasCall(r.calls, grant) {
					t.Fatal("fixed database privileges or escaped pattern changed")
				}
				for _, sql := range r.calls {
					if strings.HasPrefix(sql, "GRANT ") {
						for _, forbidden := range []string{"GRANT OPTION", "EXECUTE", "VIEW", "TRIGGER", "ROUTINE", "EVENT", "ALL PRIVILEGES"} {
							if strings.Contains(sql, forbidden) {
								t.Fatalf("credential gained forbidden privilege %s", forbidden)
							}
						}
						continue
					}
					if strings.Contains(sql, "USING ") && (!strings.Contains(sql, "mysql_native_password") || strings.Contains(sql, " OR ")) {
						t.Fatal("verifier plugin has fallback authentication")
					}
				}
				if !suspended && !strings.HasSuffix(r.calls[len(r.calls)-1], " ACCOUNT UNLOCK") {
					t.Fatal("unlock was not the final operation")
				}
			})
		}
	}
}

func mariaTestHasCall(calls []string, expected string) bool {
	for _, sql := range calls {
		if sql == expected {
			return true
		}
	}
	return false
}

func TestMariaCredentialPartialCreationRecovery(t *testing.T) {
	for _, failStage := range []string{"CREATE USER", "ALTER USER", "GRANT ", "postgrant"} {
		t.Run(failStage, func(t *testing.T) {
			r := &mariaCredentialMock{t: t}
			failed := false
			r.fail = func(_ context.Context, sql string) error {
				if failed {
					return nil
				}
				matches := strings.HasPrefix(sql, failStage)
				if failStage == "ALTER USER" {
					matches = strings.Contains(sql, "ALTER USER") && strings.Contains(sql, " USING ")
				}
				if failStage == "postgrant" {
					matches = r.granted && strings.HasPrefix(sql, "SELECT IF((SELECT COUNT(*)")
				}
				if !matches {
					return nil
				}
				failed = true
				if failStage == "CREATE USER" {
					// The server committed CREATE but the client lost its response.
					r.exists, r.locked = true, true
					r.creates++
				}
				return errors.New("server included secret " + mariaTestHash)
			}
			if err := r.engine().ensureMariaCredential(context.Background(), mariaTestRole, mariaTestDB, mariaTestPeer, mariaTestHash, false); err == nil || strings.Contains(err.Error(), mariaTestHash) {
				t.Fatal("interrupted creation did not fail with a sanitized error")
			}
			if !r.exists || !r.locked {
				t.Fatal("partial account was not locked for recovery")
			}
			if err := r.engine().ensureMariaCredential(context.Background(), mariaTestRole, mariaTestDB, mariaTestPeer, mariaTestHash, false); err != nil {
				t.Fatal(err)
			}
			if r.creates != 1 || !r.granted || r.locked {
				t.Fatal("retry failed to recover existing locked partial claim")
			}
		})
	}
}

func TestMariaCredentialDriftFailsClosed(t *testing.T) {
	for _, op := range []string{"ensure", "lock", "drop"} {
		t.Run(op, func(t *testing.T) {
			r := &mariaCredentialMock{t: t, exists: true, invalidRole: true}
			var err error
			switch op {
			case "ensure":
				err = r.engine().ensureMariaCredential(context.Background(), mariaTestRole, mariaTestDB, mariaTestPeer, mariaTestHash, false)
			case "lock":
				err = r.engine().lockMariaCredential(context.Background(), mariaTestRole, mariaTestDB, mariaTestPeer)
			case "drop":
				err = r.engine().dropMariaCredential(context.Background(), mariaTestRole, mariaTestDB, mariaTestPeer)
			}
			if !errors.Is(err, ErrOwnershipViolation) || !r.locked || !r.exists {
				t.Fatal("ownership conflict was adopted or left unlocked")
			}
			for _, sql := range r.calls {
				if strings.HasPrefix(sql, "DROP ") || strings.HasPrefix(sql, "GRANT ") || strings.Contains(sql, " USING ") {
					t.Fatal("ownership conflict was repaired by mutation")
				}
			}
		})
	}
}

func TestMariaCredentialRejectsForeignParent(t *testing.T) {
	for _, exists := range []bool{false, true} {
		r := &mariaCredentialMock{t: t, exists: exists, invalidParent: true}
		if err := r.engine().ensureMariaCredential(context.Background(), mariaTestRole, mariaTestDB, mariaTestPeer, mariaTestHash, false); !errors.Is(err, ErrOwnershipViolation) {
			t.Fatal("foreign or absent parent accepted")
		}
		if r.creates != 0 || r.granted || exists && !r.locked {
			t.Fatal("foreign parent changed or existing credential left unlocked")
		}
	}
}

func TestMariaCredentialCatalogPredicates(t *testing.T) {
	r := &mariaCredentialMock{t: t, exists: true}
	if err := r.engine().lockMariaCredential(context.Background(), mariaTestRole, mariaTestDB, mariaTestPeer); err != nil {
		t.Fatal(err)
	}
	sql := r.calls[len(r.calls)-1]
	for _, predicate := range []string{
		"COUNT(*) FROM mysql.global_priv", "BINARY Host='localhost'", "mysql_native_password", "$.auth_or", "$.access", "$.is_role", "$.default_role", "$.account_locked",
		"REGEXP '^[*][0-9A-F]{40}$'", "mysql.roles_mapping", "BINARY Role=", "mysql.proxies_priv", "BINARY Proxied_user=", "mysql.tables_priv", "mysql.columns_priv", "mysql.procs_priv",
		"BINARY Db='hn\\\\_alpha\\\\_app'", "Select_priv='Y'", "Lock_tables_priv='Y'", "Grant_priv='N'", "Execute_priv='N'", "Create_view_priv='N'", "Show_view_priv='N'", "Create_routine_priv='N'", "Alter_routine_priv='N'", "Event_priv='N'", "Trigger_priv='N'", "Delete_history_priv='N'",
	} {
		if !strings.Contains(sql, predicate) {
			t.Fatalf("missing native identity/grant fence: %s", predicate)
		}
	}
}

func TestMariaCredentialDropPreservesDataAndRejectsDefiners(t *testing.T) {
	for _, definer := range []bool{false, true} {
		r := &mariaCredentialMock{t: t, exists: true, granted: true, definer: definer}
		err := r.engine().dropMariaCredential(context.Background(), mariaTestRole, mariaTestDB, mariaTestPeer)
		if definer && (!errors.Is(err, ErrOwnershipViolation) || !r.exists || !r.locked) || !definer && (err != nil || r.exists) {
			t.Fatal("incorrect DEFINER dependency handling")
		}
		joined := strings.Join(r.calls, "\n")
		for _, table := range []string{"VIEWS", "TRIGGERS", "ROUTINES", "EVENTS"} {
			if !strings.Contains(joined, "information_schema."+table+" WHERE BINARY DEFINER='"+mariaTestRole+"@localhost'") {
				t.Fatal("incomplete all-schema DEFINER scan")
			}
		}
		for _, sql := range r.calls {
			if strings.HasPrefix(sql, "DROP ") && sql != "DROP USER '"+mariaTestRole+"'@'localhost'" {
				t.Fatal("deletion touched data or another identity")
			}
		}
	}
}

func TestMariaCredentialSessionRacesAndBounds(t *testing.T) {
	for _, mode := range []string{"closed", "alive", "probe-fails", "bad-id", "too-many", "persistent"} {
		t.Run(mode, func(t *testing.T) {
			r := &mariaCredentialMock{t: t, exists: true, sessions: []string{"19", ""}}
			switch mode {
			case "bad-id":
				r.sessions = []string{"19; DROP USER x"}
			case "too-many":
				r.sessions = []string{strings.Repeat("19\n", 128) + "20"}
			case "persistent":
				r.sessions = []string{"19", "19", "19", "19", "19", "19"}
			default:
				r.fail = func(_ context.Context, sql string) error {
					if strings.HasPrefix(sql, "KILL CONNECTION") {
						return errors.New("1094 native SQL " + mariaTestHash)
					}
					if strings.Contains(sql, "WHERE ID=19") {
						if mode == "probe-fails" {
							return errors.New("probe failed")
						}
						return nil
					}
					return nil
				}
			}
			// A wrapper supplies the concurrent disappearance query's result.
			engine := r.engine()
			engine.MariaCredentialSQLRunner = mariaCredentialMockFunc(func(ctx context.Context, sql string) (string, error) {
				if strings.Contains(sql, "WHERE ID=19") && mode != "probe-fails" {
					return mariaTestBool(mode == "alive"), nil
				}
				return r.RunMariaSQL(ctx, sql)
			})
			err := engine.lockMariaCredential(context.Background(), mariaTestRole, mariaTestDB, mariaTestPeer)
			if mode == "closed" && err != nil || mode != "closed" && err == nil {
				t.Fatalf("incorrect session recovery for %s", mode)
			}
			if !r.locked || err != nil && strings.Contains(err.Error(), mariaTestHash) {
				t.Fatal("session failure leaked diagnostic or left account unlocked")
			}
			if len(r.calls) > 32 {
				t.Fatal("unbounded session recovery")
			}
		})
	}
}

type mariaCredentialMockFunc func(context.Context, string) (string, error)

func (f mariaCredentialMockFunc) RunMariaSQL(ctx context.Context, sql string) (string, error) {
	return f(ctx, sql)
}

func TestMariaCredentialInvalidInputNeverReachesRunner(t *testing.T) {
	for _, args := range [][4]string{
		{"root", mariaTestDB, mariaTestPeer, mariaTestHash},
		{mariaTestRole + "@%", mariaTestDB, mariaTestPeer, mariaTestHash},
		{mariaTestRole, "hn_other_app", mariaTestPeer, mariaTestHash},
		{mariaTestRole, "hn_alpha_%", mariaTestPeer, mariaTestHash},
		{mariaTestRole, mariaTestDB, "hp_other", mariaTestHash},
		{mariaTestRole, mariaTestDB, mariaTestPeer, strings.ToLower(mariaTestHash)},
		{mariaTestRole, mariaTestDB, mariaTestPeer, "plaintext-password"},
		{mariaTestRole, mariaTestDB, mariaTestPeer, mariaTestHash + "\n"},
	} {
		r := &mariaCredentialMock{t: t}
		if err := r.engine().ensureMariaCredential(context.Background(), args[0], args[1], args[2], args[3], false); !errors.Is(err, ErrInvalidInput) || len(r.calls) != 0 {
			t.Fatal("invalid identity or verifier reached SQL runner")
		}
	}
}

func TestMariaCredentialErrorRelockIgnoresCancelledCaller(t *testing.T) {
	r := &mariaCredentialMock{t: t, exists: true, granted: true}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	relocked := false
	r.fail = func(ctx context.Context, sql string) error {
		if strings.HasSuffix(sql, " ACCOUNT UNLOCK") {
			r.locked = false // Commit succeeded, acknowledgement failed.
			cancel()
			return errors.New("native diagnostic " + mariaTestHash)
		}
		if strings.HasSuffix(sql, " ACCOUNT LOCK") && !strings.Contains(sql, " USING ") && ctx.Err() == nil && !r.locked {
			relocked = true
		}
		return nil
	}
	err := r.engine().ensureMariaCredential(ctx, mariaTestRole, mariaTestDB, mariaTestPeer, mariaTestHash, false)
	if err == nil || strings.Contains(err.Error(), mariaTestHash) || !r.locked || !relocked {
		t.Fatal("uncertain unlock did not relock with an independent bounded context")
	}
}
