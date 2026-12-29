package control

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func databaseUserFixture(t *testing.T) (*integrationFixture, string, string) {
	t.Helper()
	f := newIntegrationFixture(t)
	f.databaseAdmin(true)
	aid, _ := f.create("dbusersone")
	f.step(f.successWorker())
	f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/databases", f.root, "create-user-db", `{"engine":"postgresql","name":"app"}`, 202)
	f.step(f.successWorker())
	d, err := f.store.hostingDatabases(f.ctx, aid)
	if err != nil || len(d) != 1 {
		t.Fatal("database fixture unavailable")
	}
	return f, aid, d[0].ID
}

func TestIntegrationDatabaseUsersLifecycleAndSecretBoundaries(t *testing.T) {
	f, aid, did := databaseUserFixture(t)
	endpoint := "/api/v1/hosting-accounts/" + aid + "/database-users"
	body := `{"database_id":"` + did + `","name":"app_login","password":"Initial-Safe-Password!123"}`
	first := f.request(f.admin, "POST", endpoint, f.root, "create-db-login", body, 202)
	job := integrationJSON[map[string]string](t, first)["job_id"]
	replay := f.request(f.admin, "POST", endpoint, f.root, "create-db-login", body, 202)
	if integrationJSON[map[string]string](t, replay)["job_id"] != job {
		t.Fatal("duplicate credential job")
	}
	f.request(f.admin, "POST", endpoint, f.root, "create-db-login", strings.ReplaceAll(body, "Initial-Safe", "Another-Safe"), 409)
	var uid, h, fp string
	if err := f.store.DB.QueryRowContext(f.ctx, `SELECT id,password_hash FROM hosting_database_users WHERE account_id=$1`, aid).Scan(&uid, &h); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "SCRAM-SHA-256$32768:") {
		t.Fatal("password is not SCRAM verifier")
	}
	if err := f.store.DB.QueryRowContext(f.ctx, `SELECT fingerprint FROM idempotency WHERE request_key='create-db-login'`).Scan(&fp); err != nil || !strings.HasPrefix(fp, "hmac-sha256:") {
		t.Fatal("secret request fingerprint not keyed")
	}
	worker := f.worker(func(r *http.Request) (*http.Response, error) {
		var p struct {
			AccountID  string `json:"account_id"`
			Generation int64  `json:"generation"`
			Databases  []struct {
				ID    string                `json:"id"`
				Users []databaseDesiredUser `json:"users"`
			} `json:"databases"`
		}
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			t.Fatal(err)
		}
		if p.AccountID != aid || p.Generation < 3 || len(p.Databases) != 1 || p.Databases[0].ID != did || len(p.Databases[0].Users) != 1 {
			t.Fatal("missing fenced credential desired state")
		}
		u := p.Databases[0].Users[0]
		if u.ID != uid || u.PasswordHash != h || u.Revision != 1 {
			t.Fatal("incorrect credential desired state")
		}
		return integrationAgentResponse(200, `{"status":"applied"}`)
	})
	f.step(worker)
	reader := f.key([]string{"hosting.read"}, aid)
	view := f.request(f.user, "GET", endpoint, reader, "", "", 200)
	if strings.Contains(view.Body.String(), h) || strings.Contains(view.Body.String(), `"password"`) || strings.Contains(view.Body.String(), `"password_hash"`) || !strings.Contains(view.Body.String(), "hnu_"+uid[4:]) {
		t.Fatal("public response leaks a secret or misses login role")
	}
	f.request(f.admin, "DELETE", "/api/v1/hosting-accounts/"+aid+"/databases/"+did, f.root, "delete-db-with-user", "", 409)
	f.request(f.admin, "POST", endpoint+"/"+uid+"/password", f.root, "rotate-stale-login", `{"expected_revision":2,"password":"Rotated-Safe-Password!123"}`, 409)
	f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/suspend", f.root, "suspend-db-login", `{"reason":"billing_suspended"}`, 202)
	f.step(f.successWorker())
	f.request(f.admin, "POST", endpoint, f.root, "create-suspended-login", strings.ReplaceAll(body, "app_login", "blocked"), 409)
	f.request(f.admin, "POST", endpoint+"/"+uid+"/password", f.root, "rotate-db-login", `{"expected_revision":1,"password":"Rotated-Safe-Password!123"}`, 202)
	f.step(f.successWorker())
	var rotated string
	if err := f.store.DB.QueryRowContext(f.ctx, `SELECT password_hash FROM hosting_database_users WHERE id=$1`, uid).Scan(&rotated); err != nil || rotated == h {
		t.Fatal("rotation did not replace verifier")
	}
	f.request(f.admin, "DELETE", endpoint+"/"+uid, f.root, "delete-db-login", `{"expected_revision":2}`, 202)
	f.step(f.successWorker())
	if f.count(`SELECT count(*) FROM hosting_database_users WHERE id=$1 AND state='absent' AND password_hash='' AND revision=3`, uid) != 1 {
		t.Fatal("deletion retained verifier")
	}
	f.request(f.admin, "POST", endpoint+"/"+uid+"/password", f.root, "revive-db-login", `{"expected_revision":3,"password":"Rotated-Safe-Password!123"}`, 409)
	f.request(f.admin, "DELETE", "/api/v1/hosting-accounts/"+aid+"/databases/"+did, f.root, "delete-db-after-user", "", 202)
	f.step(f.successWorker())
}

func TestIntegrationDatabaseUsersAuthorizationAndValidation(t *testing.T) {
	f, aid, did := databaseUserFixture(t)
	bid, _ := f.create("dbuserstwo")
	f.step(f.successWorker())
	ep := "/api/v1/hosting-accounts/" + aid + "/database-users"
	body := `{"database_id":"` + did + `","name":"app_login","password":"Initial-Safe-Password!123"}`
	for i, scopes := range [][]string{{"hosting.databases"}, {"hosting.read"}} {
		key := f.key(scopes, "")
		f.request(f.admin, "POST", ep, key, fmt.Sprintf("scope-db-user-%d", i), body, 403)
	}
	scoped := f.key([]string{"hosting.read"}, aid)
	// A tenant capability is valid on both listeners, still bounded by account ownership.
	f.exec(`UPDATE api_keys SET scopes='["hosting.database_users"]'::jsonb WHERE secret_hash=$1`, hash(scoped))
	f.request(f.admin, "POST", ep, scoped, "bound-db-user-key", strings.ReplaceAll(body, did, "missing-db"), 404)
	f.request(f.user, "POST", ep, f.key([]string{"hosting.read"}, aid), "user-db-login-key", body, 403)
	f.request(f.user, "GET", ep, f.key([]string{"hosting.read"}, bid), "", "", 404)
	for i, b := range []string{strings.ReplaceAll(body, "app_login", "Invalid"), strings.ReplaceAll(body, "Initial-Safe-Password!123", "short"), strings.ReplaceAll(body, "Initial-Safe-Password!123", "Bad Password With Spaces"), strings.TrimSuffix(body, "}") + `,"privileges":"superuser"}`} {
		f.request(f.admin, "POST", ep, f.root, fmt.Sprintf("invalid-db-user-%d", i), b, 400)
	}
	f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+bid+"/database-users", f.root, "cross-db-user-key", body, 404)
	global := f.key([]string{"hosting.database_users"}, "")
	f.request(f.admin, "POST", ep, global, "global-db-user-key", body, 202)
	f.step(f.successWorker())
	f.request(f.admin, "POST", ep, global, "duplicate-db-user-key", body, 409)
	f.request(f.admin, "DELETE", "/api/v1/hosting-accounts/"+aid, f.root, "delete-user-hosting", "", 202)
	f.step(f.successWorker())
	if f.count(`SELECT count(*) FROM hosting_database_users WHERE account_id=$1 AND state='absent' AND password_hash=''`, aid) != 1 {
		t.Fatal("hosting deletion did not clear credentials")
	}
}

func TestIntegrationDatabaseUsersAccountWideLimits(t *testing.T) {
	f, aid, did := databaseUserFixture(t)
	h, err := databasePasswordHash(f.ctx, "Capacity-Safe-Password!123")
	if err != nil {
		t.Fatal(err)
	}
	f.exec(`INSERT INTO hosting_database_users(id,account_id,database_id,name,password_hash)
 SELECT 'dbu_'||lpad(to_hex(n),24,'0'),$1,$2,'login_'||n,$3 FROM generate_series(1,10) n`, aid, did, h)
	ep := "/api/v1/hosting-accounts/" + aid + "/database-users"
	body := `{"database_id":"` + did + `","name":"extra_login","password":"Capacity-Safe-Password!123"}`
	f.request(f.admin, "POST", ep, f.root, "db-user-present-capacity", body, 409)
	f.exec(`UPDATE hosting_database_users SET state='absent',password_hash='',revision=2 WHERE account_id=$1`, aid)
	f.exec(`INSERT INTO hosting_database_users(id,account_id,database_id,name,password_hash,state)
 SELECT 'dbu_'||lpad(to_hex(n),24,'0'),$1,$2,'login_'||n,'','absent' FROM generate_series(11,40) n`, aid, did)
	f.request(f.admin, "POST", ep, f.root, "db-user-history-capacity", body, 409)
}
