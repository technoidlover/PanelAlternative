package node

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

type memoryDatabaseStore struct {
	data     map[string][]byte
	failSave bool
}

func (s *memoryDatabaseStore) Load(u string) (*DatabaseManifest, error) {
	b := s.data[u]
	if b == nil {
		return nil, nil
	}
	var m DatabaseManifest
	err := json.Unmarshal(b, &m)
	return &m, err
}
func (s *memoryDatabaseStore) Save(m *DatabaseManifest) error {
	if s.failSave {
		return errors.New("disk unavailable")
	}
	b, err := json.Marshal(m)
	if err == nil {
		s.data[m.Username] = b
	}
	return err
}
func (s *memoryDatabaseStore) Remove(u string) error { delete(s.data, u); return nil }

type fakeDatabaseEngine struct {
	roles, databases, locked map[string]bool
	calls                    []string
	failCreate, failDrop     bool
	beforeMutate             func()
	probe                    func(context.Context) error
}

func newFakeDatabaseEngine() *fakeDatabaseEngine {
	return &fakeDatabaseEngine{roles: map[string]bool{}, databases: map[string]bool{}, locked: map[string]bool{}}
}
func (e *fakeDatabaseEngine) Probe(ctx context.Context) error {
	if e.probe != nil {
		return e.probe(ctx)
	}
	return nil
}
func (e *fakeDatabaseEngine) RoleExists(_ context.Context, u string) (bool, error) {
	return e.roles[u], nil
}
func (e *fakeDatabaseEngine) DatabaseExists(_ context.Context, n string) (bool, error) {
	return e.databases[n], nil
}
func (e *fakeDatabaseEngine) mutate(call string) {
	if e.beforeMutate != nil {
		e.beforeMutate()
	}
	e.calls = append(e.calls, call)
}
func (e *fakeDatabaseEngine) EnsureRole(_ context.Context, u string, s bool, _ []string) error {
	e.mutate("role:" + u)
	e.roles[u] = true
	e.locked[u] = s
	return nil
}
func (e *fakeDatabaseEngine) EnsureDatabase(_ context.Context, u, n string) error {
	e.mutate("create:" + n)
	e.databases[n] = true
	if e.failCreate {
		e.failCreate = false
		return errors.New("crash after create")
	}
	return nil
}
func (e *fakeDatabaseEngine) DropDatabase(_ context.Context, u, n string) error {
	e.mutate("drop:" + n)
	if e.failDrop {
		return errors.New("drop interrupted")
	}
	delete(e.databases, n)
	return nil
}
func (e *fakeDatabaseEngine) DropRole(_ context.Context, u string, _ []string) error {
	e.mutate("drop-role:" + u)
	delete(e.roles, u)
	return nil
}
func databaseTestManager() (*DatabaseManager, *memoryDatabaseStore, *fakeDatabaseEngine, *fakeDatabaseEngine) {
	s := &memoryDatabaseStore{data: map[string][]byte{}}
	p, m := newFakeDatabaseEngine(), newFakeDatabaseEngine()
	return &DatabaseManager{Store: s, Engines: map[string]DatabaseEngine{"postgresql": p, "mariadb": m}}, s, p, m
}
func databaseTestSpec(engine, name string) DatabaseSpec {
	return DatabaseSpec{ID: "db_" + strings.Repeat("a", 24), Engine: engine, Name: name, State: "present"}
}

func TestDatabaseSpecsValidationBeforeSideEffects(t *testing.T) {
	good := databaseTestSpec("postgresql", "app_data")
	for _, change := range []func(*DatabaseSpec){func(s *DatabaseSpec) { s.Name = "../evil" }, func(s *DatabaseSpec) { s.Engine = "mysql" }, func(s *DatabaseSpec) { s.ID = "db_short" }, func(s *DatabaseSpec) { s.State = "drop" }, func(s *DatabaseSpec) { s.Name = "a;DROP" }} {
		spec := good
		change(&spec)
		r, _, _, _ := newTestReconciler(t, &fakeRunner{}, newFakeBackend())
		req := ApplyAccountRequest{Username: "alpha", Hostname: "alpha.example.test", CPUPercent: 100, MemoryBytes: 268435456, TasksMax: 64, Databases: []DatabaseSpec{spec}}
		if err := r.Apply(context.Background(), req); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("accepted invalid record %+v: %v", spec, err)
		}
		if r.cfg.Backend.(*fakeBackend).ensureCalls != 0 {
			t.Fatal("invalid records caused account side effects")
		}
	}
	if ValidateDatabaseSpecs([]DatabaseSpec{good, good}) == nil {
		t.Fatal("duplicate accepted")
	}
	repeated := make([]DatabaseSpec, 41)
	if ValidateDatabaseSpecs(repeated) == nil {
		t.Fatal("record bound ignored")
	}
	if n := len(databasePhysicalName(strings.Repeat("a", 24), strings.Repeat("b", 24))); n != 52 {
		t.Fatal(n)
	}
}

func TestDatabaseManifestIntentCrashRetryOmissionAndTombstone(t *testing.T) {
	ctx := context.Background()
	manager, store, pg, maria := databaseTestManager()
	spec := databaseTestSpec("postgresql", "app_data")
	pg.beforeMutate = func() {
		m, err := store.Load("alpha")
		if err != nil || m == nil || !m.Roles["postgresql"] || len(m.Databases) != 1 || !m.Databases[0].Claimed {
			t.Fatal("engine mutated before durable intent")
		}
	}
	pg.failCreate = true
	if err := manager.Apply(ctx, "alpha", []DatabaseSpec{spec}, false); err == nil {
		t.Fatal("create interruption hidden")
	}
	// Restart manager against the persisted journal and already-created native object.
	restarted := &DatabaseManager{Store: store, Engines: manager.Engines}
	if err := restarted.Apply(ctx, "alpha", []DatabaseSpec{spec}, false); err != nil {
		t.Fatal(err)
	}
	if err := restarted.Apply(ctx, "alpha", nil, true); err != nil {
		t.Fatal(err)
	}
	if !pg.locked["hp_alpha"] || !pg.databases["hn_alpha_app_data"] {
		t.Fatal("omission dropped data or failed to suspend")
	}
	if len(maria.calls) != 0 {
		t.Fatal("created unused engine role")
	}
	spec.State = "absent"
	if err := restarted.Apply(ctx, "alpha", []DatabaseSpec{spec}, true); err != nil {
		t.Fatal(err)
	}
	if pg.databases["hn_alpha_app_data"] {
		t.Fatal("tombstone did not drop claimed DB")
	}
	manifest, _ := store.Load("alpha")
	if manifest.Databases[0].State != "absent" {
		t.Fatal("tombstone lost")
	}
	spec.State = "present"
	if err := restarted.Apply(ctx, "alpha", []DatabaseSpec{spec}, false); !errors.Is(err, ErrOwnershipViolation) {
		t.Fatal("resurrected tombstone", err)
	}
}

func TestDatabaseUnmanagedCollisionAndImmutableIdentity(t *testing.T) {
	for _, resource := range []string{"role", "database"} {
		t.Run(resource, func(t *testing.T) {
			manager, store, pg, _ := databaseTestManager()
			if resource == "role" {
				pg.roles["hp_alpha"] = true
			} else {
				pg.databases["hn_alpha_app"] = true
			}
			err := manager.Apply(context.Background(), "alpha", []DatabaseSpec{databaseTestSpec("postgresql", "app")}, false)
			if !errors.Is(err, ErrOwnershipViolation) || len(pg.calls) != 0 || len(store.data) != 0 {
				t.Fatalf("adopted unmanaged %s: %v", resource, err)
			}
		})
	}
	manager, store, pg, _ := databaseTestManager()
	spec := databaseTestSpec("postgresql", "app")
	store.failSave = true
	if err := manager.Apply(context.Background(), "alpha", []DatabaseSpec{spec}, false); err == nil || len(pg.calls) != 0 {
		t.Fatal("engine mutated despite journal write failure")
	}
	store.failSave = false
	if err := manager.Apply(context.Background(), "alpha", []DatabaseSpec{spec}, false); err != nil {
		t.Fatal(err)
	}
	spec.Engine = "mariadb"
	if err := manager.Apply(context.Background(), "alpha", []DatabaseSpec{spec}, false); !errors.Is(err, ErrOwnershipViolation) {
		t.Fatal("changed immutable engine", err)
	}
}

func TestDatabaseRemoveAllRetainsJournalAndOtherTenant(t *testing.T) {
	ctx := context.Background()
	manager, store, pg, maria := databaseTestManager()
	specs := []DatabaseSpec{databaseTestSpec("postgresql", "app"), databaseTestSpec("mariadb", "app")}
	specs[1].ID = "db_" + strings.Repeat("b", 24)
	for _, u := range []string{"alpha", "bravo"} {
		if err := manager.Apply(ctx, u, specs, false); err != nil {
			t.Fatal(err)
		}
	}
	maria.failDrop = true
	if err := manager.RemoveAll(ctx, "alpha"); err == nil {
		t.Fatal("failed deletion reported success")
	}
	if store.data["alpha"] == nil {
		t.Fatal("failure discarded recovery journal")
	}
	maria.failDrop = false
	if err := manager.RemoveAll(ctx, "alpha"); err != nil {
		t.Fatal(err)
	}
	if store.data["alpha"] != nil || pg.roles["hp_alpha"] || maria.roles["hp_alpha"] || pg.databases["hn_alpha_app"] || maria.databases["hn_alpha_app"] {
		t.Fatal("target resources remain")
	}
	if !pg.roles["hp_bravo"] || !maria.databases["hn_bravo_app"] || store.data["bravo"] == nil {
		t.Fatal("deletion affected other tenant")
	}
	calls := len(pg.calls) + len(maria.calls)
	if err := manager.RemoveAll(ctx, "alpha"); err != nil {
		t.Fatal(err)
	}
	if len(pg.calls)+len(maria.calls) != calls {
		t.Fatal("manifestless delete called engine")
	}
}

func TestDatabaseReconcilerDeleteMissingHomeUnderClaim(t *testing.T) {
	backend := newFakeBackend()
	r, root, _, _ := newTestReconciler(t, &fakeRunner{}, backend)
	manager, store, pg, _ := databaseTestManager()
	r.cfg.Databases = manager
	req := ApplyAccountRequest{Username: "alpha", Hostname: "alpha.example.test", CPUPercent: 100, MemoryBytes: 268435456, TasksMax: 64, Databases: []DatabaseSpec{databaseTestSpec("postgresql", "app")}}
	if err := r.Apply(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	dir, _ := ManagedAccountDir(root, "alpha")
	marker, err := os.ReadFile(filepath.Join(dir, OwnershipMarkerFile))
	if err != nil {
		t.Fatal(err)
	}
	claim, _ := deletionClaimPath(root, "alpha")
	if err = WriteFileAtomic(claim, marker, 0o600); err != nil {
		t.Fatal(err)
	}
	if err = os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	pg.failDrop = true
	if err = r.Delete(context.Background(), DeleteAccountRequest{Username: "alpha"}); err == nil {
		t.Fatal("database error hidden")
	}
	if backend.deleteCalls != 0 || store.data["alpha"] == nil {
		t.Fatal("user/journal removed before DB deletion completed")
	}
	pg.failDrop = false
	if err = r.Delete(context.Background(), DeleteAccountRequest{Username: "alpha"}); err != nil {
		t.Fatal(err)
	}
	if backend.deleteCalls != 1 || store.data["alpha"] != nil {
		t.Fatal("missing-home recovery incomplete")
	}
}

func TestDatabaseCatalogBoundAndEndpoint(t *testing.T) {
	manager, _, pg, maria := databaseTestManager()
	pg.probe = func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
	maria.probe = pg.probe
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	start := time.Now()
	catalog := manager.Catalog(ctx)
	if time.Since(start) > time.Second || catalog[0].Installed || catalog[1].Installed {
		t.Fatal("unreachable engine advertised or unbounded catalog")
	}
	r, _, _, _ := newTestReconciler(t, &fakeRunner{}, newFakeBackend())
	r.cfg.Databases = manager
	pg.probe = func(context.Context) error { return nil }
	maria.probe = func(context.Context) error { return errors.New("unreachable") }
	w := httptest.NewRecorder()
	NewHandler(r).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/database-engines", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"id":"postgresql","installed":true`) || !strings.Contains(w.Body.String(), `"id":"mariadb","installed":false`) {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestDatabaseNativeSQLAndFixedEndpoints(t *testing.T) {
	for _, engine := range []string{"postgresql", "mariadb"} {
		t.Run(engine, func(t *testing.T) {
			runner := &fakeRunner{onRun: func(_ context.Context, _ string, args ...string) ([]byte, int, error) {
				sql := args[len(args)-1]
				if strings.Contains(sql, "SELECT pg_terminate_backend") {
					return []byte("t\nf\n"), 0, nil
				}
				if strings.Contains(sql, "SELECT ID FROM") {
					return nil, 0, nil
				}
				if strings.Contains(sql, "SELECT CASE") || strings.Contains(sql, "SELECT IF") {
					return []byte("1\n"), 0, nil
				}
				return nil, 0, nil
			}}
			e := &NativeDatabaseEngine{Engine: engine, Runner: runner}
			ctx := context.Background()
			for _, fn := range []func() error{func() error { return e.EnsureRole(ctx, "hp_alpha", true, []string{"hn_alpha_app_data"}) }, func() error { return e.EnsureDatabase(ctx, "hp_alpha", "hn_alpha_app_data") }, func() error { return e.DropDatabase(ctx, "hp_alpha", "hn_alpha_app_data") }} {
				if err := fn(); err != nil {
					t.Fatal(err)
				}
			}
			sqls := []string{}
			for _, call := range runner.recorded() {
				sqls = append(sqls, call.args[len(call.args)-1])
				joined := strings.Join(call.args, " ")
				if engine == "postgresql" {
					if call.name != "/usr/sbin/runuser" || !strings.Contains(joined, "-p 5433") || !strings.Contains(joined, "-h /var/run/postgresql") || !strings.Contains(joined, "-c SET statement_timeout='5s' -c ") {
						t.Fatalf("unsafe PostgreSQL command: %+v", call)
					}
				} else if call.name != "/usr/bin/mariadb" || call.args[0] != "--no-defaults" || !strings.Contains(joined, "--socket=/run/mysqld/mysqld.sock") || !strings.Contains(joined, "SET SESSION lock_wait_timeout=5; SET SESSION max_statement_time=5;") {
					t.Fatalf("unsafe MariaDB command: %+v", call)
				}
			}
			joined := strings.Join(sqls, "\n")
			if engine == "postgresql" {
				for _, part := range []string{`ALTER ROLE "hp_alpha" NOLOGIN`, `usename='hp_alpha'`, `datdba=(SELECT oid FROM pg_roles WHERE rolname='postgres')`, `REVOKE ALL ON DATABASE "hn_alpha_app_data" FROM PUBLIC`, `GRANT USAGE,CREATE ON SCHEMA public`, `ALLOW_CONNECTIONS false`, `datname='hn_alpha_app_data'`} {
					if !strings.Contains(joined, part) {
						t.Fatal("missing SQL", part)
					}
				}
			} else {
				if mariaGrantPattern("hn_alpha_app_data") != `hn\_alpha\_app\_data` {
					t.Fatal("unescaped wildcard underscores")
				}
				for _, part := range []string{"ACCOUNT LOCK", `ON ` + "`hn\\_alpha\\_app\\_data`" + `.*`, "'$.plugin'", "='unix_socket'", "Grant_priv<>'N'", `Db NOT IN ('','hn\\_alpha\\_app\\_data')`} {
					if !strings.Contains(joined, part) {
						t.Fatal("missing exact-grant/identity SQL", part, joined)
					}
				}
				revoke, kill, drop := -1, -1, -1
				for i, sql := range sqls {
					if strings.Contains(sql, "REVOKE ALL PRIVILEGES") {
						revoke = i
					}
					if strings.Contains(sql, "SELECT ID FROM") && strings.Contains(sql, "DB='hn_alpha_app_data'") {
						kill = i
					}
					if strings.Contains(sql, "DROP DATABASE") {
						drop = i
					}
				}
				if !(revoke >= 0 && revoke < kill && kill < drop) {
					t.Fatal("delete must revoke, terminate target DB sessions, then drop", sqls)
				}
			}
		})
	}
}

func TestDatabasePostgresCreateOutsideTransaction(t *testing.T) {
	runner := &fakeRunner{onRun: func(_ context.Context, _ string, args ...string) ([]byte, int, error) {
		sql := args[len(args)-1]
		if strings.Contains(sql, "SELECT CASE") {
			if strings.Contains(sql, "datdba=") {
				return []byte("1\n"), 0, nil
			}
			return []byte("0\n"), 0, nil
		}
		return nil, 0, nil
	}}
	e := &NativeDatabaseEngine{Engine: "postgresql", Runner: runner}
	if err := e.EnsureDatabase(context.Background(), "hp_alpha", "hn_alpha_app"); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, call := range runner.recorded() {
		sql := call.args[len(call.args)-1]
		if strings.HasPrefix(sql, "CREATE DATABASE") {
			found = true
			if sql != `CREATE DATABASE "hn_alpha_app" OWNER postgres TEMPLATE template0` {
				t.Fatal(sql)
			}
		}
	}
	if !found {
		t.Fatal("CREATE DATABASE missing")
	}
}

func TestDatabaseMariaKillVanishedAndRejectUnsafeCatalog(t *testing.T) {
	runner := &fakeRunner{onRun: func(_ context.Context, _ string, args ...string) ([]byte, int, error) {
		sql := args[len(args)-1]
		switch {
		case strings.Contains(sql, "SELECT ID FROM"):
			return []byte("42\n"), 0, nil
		case strings.Contains(sql, "KILL 42"):
			return []byte("secret error details"), 1, errors.New("gone")
		case strings.Contains(sql, "WHERE ID=42"):
			return []byte("0\n"), 0, nil
		}
		return nil, 0, nil
	}}
	e := &NativeDatabaseEngine{Engine: "mariadb", Runner: runner}
	if err := e.killMariaSessions(context.Background(), "USER='hp_alpha'"); err != nil {
		t.Fatal("vanished session should be harmless", err)
	}
	runner.onRun = func(context.Context, string, ...string) ([]byte, int, error) {
		return []byte("42; DROP USER root"), 0, nil
	}
	if err := e.killMariaSessions(context.Background(), "USER='hp_alpha'"); err == nil {
		t.Fatal("accepted injected catalog session ID")
	}
	runner.onRun = func(context.Context, string, ...string) ([]byte, int, error) { return []byte("1\n1\n"), 0, nil }
	if _, err := e.RoleExists(context.Background(), "hp_alpha"); err == nil {
		t.Fatal("accepted ambiguous catalog rows")
	}
	runner.onRun = func(context.Context, string, ...string) ([]byte, int, error) {
		return []byte("secret native output"), 1, errors.New("secret error")
	}
	if err := e.Probe(context.Background()); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatal("native output leaked", err)
	}
}

func TestDatabaseManifestRejectsTamperedIdentity(t *testing.T) {
	manager, store, _, _ := databaseTestManager()
	m := &DatabaseManifest{Version: 1, Username: "bravo", Roles: map[string]bool{"postgresql": true}}
	b, _ := json.Marshal(m)
	store.data["alpha"] = b
	if _, err := manager.HasManifest("alpha"); !errors.Is(err, ErrOwnershipViolation) {
		t.Fatal("trusted wrong tenant journal", err)
	}
	if !reflect.DeepEqual(manager.Catalog(context.Background()), []DatabaseEngineInfo{{ID: "postgresql", Installed: true}, {ID: "mariadb", Installed: true}}) {
		t.Fatal("catalog changed IDs")
	}
}
