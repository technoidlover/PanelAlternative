package control

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestIntegrationMariaDatabaseUsersMixedEngineLifecycle(t *testing.T) {
	f, aid, pgid := databaseUserFixture(t)
	base := "/api/v1/hosting-accounts/" + aid
	f.request(f.admin, "POST", base+"/databases", f.root, "create-maria-user-db", `{"engine":"mariadb","name":"app"}`, 202)
	f.step(f.successWorker())
	databases, err := f.store.hostingDatabases(f.ctx, aid)
	if err != nil {
		t.Fatal(err)
	}
	var did string
	for _, d := range databases {
		if d.Engine == "mariadb" {
			did = d.ID
		}
	}
	if did == "" {
		t.Fatal("missing MariaDB database")
	}
	ep := base + "/database-users"
	for _, spec := range []struct{ id, name string }{{pgid, "pg_login"}, {did, "maria_login"}} {
		body := `{"database_id":"` + spec.id + `","name":"` + spec.name + `","password":"Mixed-Safe-Password!123"}`
		f.request(f.admin, "POST", ep, f.root, "create-"+spec.name, body, 202)
		f.step(f.successWorker())
	}
	var uid, old string
	if err = f.store.DB.QueryRowContext(f.ctx, `SELECT id,password_hash FROM hosting_database_users WHERE account_id=$1 AND name='maria_login'`, aid).Scan(&uid, &old); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(old, "*") || len(old) != 41 {
		t.Fatal("incorrect MariaDB verifier")
	}
	view := f.request(f.user, "GET", ep, f.key([]string{"hosting.read"}, aid), "", "", 200)
	if strings.Contains(view.Body.String(), old) || !strings.Contains(view.Body.String(), `"mariadb":true`) || !strings.Contains(view.Body.String(), `"mariadb_authentication":"mysql_native_password"`) {
		t.Fatal("incorrect public mixed response")
	}
	f.request(f.admin, "POST", ep, f.root, "duplicate-engine-label", `{"database_id":"`+pgid+`","name":"maria_login","password":"Mixed-Safe-Password!123"}`, 409)
	f.request(f.admin, "DELETE", base+"/databases/"+did, f.root, "blocked-maria-db-delete", "", 409)
	f.request(f.admin, "POST", base+"/suspend", f.root, "suspend-maria-users", `{"reason":"billing_suspended"}`, 202)
	f.step(f.successWorker())
	f.request(f.admin, "POST", ep+"/"+uid+"/password", f.root, "rotate-maria-user", `{"expected_revision":1,"password":"Rotated-Safe-Password!123"}`, 202)
	f.step(f.worker(func(r *http.Request) (*http.Response, error) {
		var payload struct {
			Databases []struct {
				Engine string                `json:"engine"`
				Users  []databaseDesiredUser `json:"users"`
			} `json:"databases"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for _, d := range payload.Databases {
			if len(d.Users) != 1 {
				t.Fatal("missing engine user")
			}
			seen[d.Engine] = true
			if d.Engine == "mariadb" && (len(d.Users[0].PasswordHash) != 41 || d.Users[0].PasswordHash == old || d.Users[0].Revision != 2) {
				t.Fatal("missing rotated MariaDB verifier")
			}
			if d.Engine == "postgresql" && !strings.HasPrefix(d.Users[0].PasswordHash, "SCRAM-SHA-256$") {
				t.Fatal("PostgreSQL verifier changed format")
			}
		}
		if len(seen) != 2 {
			t.Fatal("missing engine in desired state")
		}
		return integrationAgentResponse(200, `{"status":"applied"}`)
	}))
	f.request(f.admin, "DELETE", ep+"/"+uid, f.root, "delete-maria-login", `{"expected_revision":2}`, 202)
	f.step(f.successWorker())
	if f.count(`SELECT count(*) FROM hosting_database_users WHERE id=$1 AND state='absent' AND password_hash='' AND revision=3`, uid) != 1 {
		t.Fatal("MariaDB deletion retained verifier")
	}
	f.request(f.admin, "DELETE", base, f.root, "delete-mixed-user-hosting", "", 202)
	f.step(f.successWorker())
	if f.count(`SELECT count(*) FROM hosting_database_users WHERE account_id=$1 AND password_hash<>''`, aid) != 0 {
		t.Fatal("hosting deletion retained verifier")
	}
}

func TestIntegrationDatabaseUserVerifierConstraintUpgrade(t *testing.T) {
	f, aid, did := databaseUserFixture(t)
	f.exec(`DROP TABLE schema_migrations`)
	pgHash, err := databasePasswordHash(f.ctx, "Migration-Safe-Password!123")
	if err != nil {
		t.Fatal(err)
	}
	f.exec(`ALTER TABLE hosting_database_users DROP CONSTRAINT hosting_database_users_password_hash_check`)
	f.exec(`ALTER TABLE hosting_database_users ADD CONSTRAINT hosting_database_users_check CHECK((state='absent' AND password_hash='') OR (state='present' AND password_hash LIKE 'SCRAM-SHA-256$32768:%'))`)
	f.exec(`INSERT INTO hosting_database_users(id,account_id,database_id,name,password_hash) VALUES('dbu_aaaaaaaaaaaaaaaaaaaaaaaa',$1,$2,'old_pg_login',$3)`, aid, did, pgHash)
	if err = f.store.Migrate(f.ctx); err != nil {
		t.Fatal(err)
	}
	if f.count(`SELECT count(*) FROM hosting_database_users WHERE account_id=$1 AND password_hash=$2`, aid, pgHash) != 1 {
		t.Fatal("migration changed prior PostgreSQL verifier")
	}
	mariaHash, err := databasePasswordHashForEngine(f.ctx, "mariadb", "Migration-Safe-Password!123")
	if err != nil {
		t.Fatal(err)
	}
	// The node validates verifier/engine matching; SQL rejects malformed formats.
	f.exec(`INSERT INTO hosting_database_users(id,account_id,database_id,name,password_hash) VALUES('dbu_bbbbbbbbbbbbbbbbbbbbbbbb',$1,$2,'hash_format',$3)`, aid, did, mariaHash)
	if _, err = f.store.DB.ExecContext(f.ctx, `UPDATE hosting_database_users SET password_hash='*invalid' WHERE name='hash_format'`); err == nil {
		t.Fatal("malformed MariaDB verifier accepted")
	}
	if err = f.store.Migrate(f.ctx); err != nil {
		t.Fatal("migration not idempotent", err)
	}
}
