package control

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"hostingnative/internal/node"
)

// Opt in on a disposable Linux node with both production socket endpoints and
// password authentication configured. This runs the real native manager/CLIs;
// a success transport alone is never evidence that a database/login exists.
// TEST_DATABASE_URL still supplies the isolated control schema.
func TestIntegrationTenantDatabaseNativeBothEngines(t *testing.T) {
	if os.Getenv("TEST_NATIVE_DATABASES") != "1" {
		t.Skip("set TEST_NATIVE_DATABASES=1 on a disposable Linux database node to run native PostgreSQL/MariaDB tests")
	}
	if runtime.GOOS != "linux" {
		t.Fatal("native database integration requires Linux")
	}
	f := newIntegrationFixture(t)
	m := node.NewDatabaseManager(nil)
	m.Store = &node.FileDatabaseManifestStore{Root: filepath.Join(t.TempDir(), "database-state")}
	for _, engine := range []string{"postgresql", "mariadb"} {
		if err := m.Engines[engine].Probe(f.ctx); err != nil {
			t.Fatalf("required native %s unavailable: %v", engine, err)
		}
	}
	client := &http.Client{Transport: integrationTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/v1/database-engines" {
			t.Fatalf("unexpected native catalog request %s", r.URL.Path)
		}
		body, err := json.Marshal(map[string]any{"data": m.Catalog(r.Context())})
		if err != nil {
			return nil, err
		}
		return integrationAgentResponse(200, string(body))
	})}
	f.admin = (&Server{Store: f.store, Role: "admin", AgentClient: client}).Handler()
	f.user = (&Server{Store: f.store, Role: "user", AgentClient: client}).Handler()
	username := "dbnative" + secret()[:10]
	aid, _ := f.create(username)
	f.step(f.successWorker()) // Empty hosting setup; native database work starts below.
	key := f.key([]string{"hosting.read", "hosting.databases", "hosting.database_users"}, aid)
	base := "/api/v1/hosting-accounts/" + aid
	var generation int64
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := m.RemoveAllIdentity(ctx, username, aid, generation+1); err != nil {
			t.Errorf("native cleanup failed: %v", err)
		}
	})
	worker := f.worker(func(r *http.Request) (*http.Response, error) {
		var p struct {
			Username   string              `json:"username"`
			AccountID  string              `json:"account_id"`
			Generation int64               `json:"generation"`
			Suspended  bool                `json:"suspended"`
			Databases  []node.DatabaseSpec `json:"databases"`
		}
		if r.URL.Path != "/v1/accounts/apply" {
			t.Fatalf("unexpected native operation %s", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			return nil, err
		}
		if p.Username != username || p.AccountID != aid {
			t.Fatal("native worker lost tenant identity")
		}
		generation = p.Generation
		if err := m.ApplyIdentity(r.Context(), p.Username, p.Databases, p.Suspended, p.AccountID, p.Generation); err != nil {
			t.Fatalf("native database apply failed: %v", err)
		}
		return integrationAgentResponse(200, `{"status":"applied"}`)
	})
	for _, engine := range []string{"postgresql", "mariadb"} {
		t.Run(engine, func(t *testing.T) {
			// Use this subtest for response assertions without replacing fixture cleanup.
			originalT := f.t
			f.t = t
			defer func() { f.t = originalT }()
			for _, name := range []string{"app", "private"} {
				f.request(f.user, "POST", base+"/databases", key, "native-create-"+engine+name, `{"engine":"`+engine+`","name":"`+name+`"}`, 202)
				f.step(worker)
			}
			dbs, err := f.store.hostingDatabases(f.ctx, aid)
			if err != nil {
				t.Fatal(err)
			}
			var did, physical, private string
			for _, d := range dbs {
				if d.Engine == engine && d.Name == "app" {
					did, physical = d.ID, d.DatabaseName
				}
				if d.Engine == engine && d.Name == "private" {
					private = d.DatabaseName
				}
			}
			if did == "" || private == "" {
				t.Fatal("missing native database metadata")
			}
			if ok, err := m.Engines[engine].DatabaseExists(f.ctx, physical); err != nil || !ok {
				t.Fatal("native database not created", err)
			}
			initial := "Initial-Native-Password!123"
			rotated := "Rotated-Native-Password!123"
			f.request(f.user, "POST", base+"/database-users", key, "native-user-"+engine, `{"database_id":"`+did+`","name":"login_`+engine+`","password":"`+initial+`"}`, 202)
			f.step(worker)
			var uid string
			if err := f.store.DB.QueryRowContext(f.ctx, `SELECT id FROM hosting_database_users WHERE database_id=$1`, did).Scan(&uid); err != nil {
				t.Fatal(err)
			}
			role := "hnu_" + uid[4:]
			if ok, err := m.Engines[engine].RoleExists(f.ctx, role); err != nil || !ok {
				t.Fatal("native credential not created", err)
			}
			if !tenantNativeLogin(f.ctx, engine, role, physical, initial, "CREATE TABLE native_probe (id integer); INSERT INTO native_probe VALUES (7); SELECT id FROM native_probe") {
				t.Fatal("native login cannot read/write its own database")
			}
			if tenantNativeLogin(f.ctx, engine, role, private, initial, "SELECT 1") {
				t.Fatal("native credential accessed another database")
			}
			userEP := base + "/database-users/" + uid
			f.request(f.user, "POST", userEP+"/password", key, "native-rotate-"+engine, `{"expected_revision":1,"password":"`+rotated+`"}`, 202)
			f.step(worker)
			if tenantNativeLogin(f.ctx, engine, role, physical, initial, "SELECT 1") {
				t.Fatal("native old password still works")
			}
			if !tenantNativeLogin(f.ctx, engine, role, physical, rotated, "SELECT id FROM native_probe") {
				t.Fatal("native rotated password failed or data lost")
			}
			f.request(f.user, "DELETE", userEP, key, "native-drop-user-"+engine, `{"expected_revision":2}`, 202)
			f.step(worker)
			if ok, err := m.Engines[engine].RoleExists(f.ctx, role); err != nil || ok {
				t.Fatal("native credential not removed", err)
			}
			if tenantNativeLogin(f.ctx, engine, role, physical, rotated, "SELECT 1") {
				t.Fatal("native deleted login still works")
			}
			f.request(f.user, "DELETE", base+"/databases/"+did, key, "native-drop-db-"+engine, "", 202)
			f.step(worker)
			if ok, err := m.Engines[engine].DatabaseExists(f.ctx, physical); err != nil || ok {
				t.Fatal("native database not removed", err)
			}
		})
	}
}

func tenantNativeLogin(ctx context.Context, engine, role, database, password, query string) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	env := []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C", "LC_ALL=C", "HOME=/nonexistent"}
	if engine == "postgresql" {
		cmd = exec.CommandContext(ctx, "/usr/bin/psql", "-X", "-q", "-w", "-h", "/var/run/postgresql", "-p", "5433", "-U", role, "-d", database, "-v", "ON_ERROR_STOP=1", "-At", "-f", "-")
		env = append(env, "PGPASSWORD="+password, "PGCONNECT_TIMEOUT=2", "PSQL_HISTORY=/dev/null")
	} else {
		cmd = exec.CommandContext(ctx, "/usr/bin/mariadb", "--no-defaults", "--protocol=socket", "--socket=/run/mysqld/mysqld.sock", "--user="+role, "--database="+database, "--connect-timeout=2", "--batch", "--skip-column-names")
		env = append(env, "MYSQL_PWD="+password, "MYSQL_HISTFILE=/dev/null")
	}
	cmd.Env = env
	cmd.Stdin = strings.NewReader(query + ";\n")
	// Native diagnostics and password values must never reach test output.
	return cmd.Run() == nil
}
