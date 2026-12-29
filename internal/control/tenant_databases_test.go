package control

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestTenantDatabaseScopeCeilings(t *testing.T) {
	for _, scope := range []string{"hosting.databases", "hosting.database_users"} {
		for _, tc := range []struct {
			name           string
			snapshot, live []string
			want           bool
		}{
			{"explicit", []string{scope}, []string{scope}, true},
			{"issuer wildcard", []string{scope}, []string{"*"}, true},
			{"old snapshot", []string{"hosting.read"}, []string{"*"}, false},
			{"narrowed issuer", []string{scope}, []string{"hosting.read"}, false},
			{"stored wildcard", []string{"*"}, []string{"*"}, false},
		} {
			t.Run(scope+"/"+tc.name, func(t *testing.T) {
				got := userFileScopes(tc.snapshot, tc.live)
				if hasScope(got, scope) != tc.want || hasScope(got, "*") {
					t.Fatal(got)
				}
			})
		}
		if !hasScope(passwordUserScopes(), scope) || !hasScope(issueUserScopes([]string{"*"}), scope) || hasScope(issueUserScopes([]string{"hosting.autologin"}), scope) {
			t.Fatal("incorrect tenant grant", scope)
		}
	}
	for _, scope := range []string{"*", "hosting.database_backups", "hosting.delete", "keys.manage", "hosting.panel_passwords"} {
		if hasScope(passwordUserScopes(), scope) || hasScope(issueUserScopes([]string{"*"}), scope) {
			t.Fatal("tenant promoted to sensitive operation", scope)
		}
	}
}

// The catalog is a transport fixture; control state, locks, jobs, audit and
// idempotency use real PostgreSQL. Native application is tested separately.
func tenantDatabaseCatalog(f *integrationFixture, installed bool) {
	f.databaseAdmin(installed)
	flag := fmt.Sprint(installed)
	f.user = (&Server{Store: f.store, Role: "user", AgentClient: &http.Client{Transport: integrationTransport(func(*http.Request) (*http.Response, error) {
		return integrationAgentResponse(200, `{"data":[{"id":"postgresql","installed":`+flag+`},{"id":"mariadb","installed":`+flag+`}]}`)
	})}}).Handler()
}

func TestIntegrationTenantDatabaseLifecycleBothEngines(t *testing.T) {
	for _, engine := range []string{"postgresql", "mariadb"} {
		t.Run(engine, func(t *testing.T) {
			f := newIntegrationFixture(t)
			tenantDatabaseCatalog(f, true)
			aid, _ := f.create("dbtenant")
			bid, _ := f.create("dbother")
			f.step(f.successWorker())
			f.step(f.successWorker())
			key := f.key([]string{"hosting.read", "hosting.databases", "hosting.database_users"}, aid)
			other := f.key([]string{"hosting.read", "hosting.databases", "hosting.database_users"}, bid)
			reader := f.key([]string{"hosting.read"}, aid)
			base := "/api/v1/hosting-accounts/" + aid
			foreign := "/api/v1/hosting-accounts/" + bid
			catalog := integrationJSON[databaseEngineCatalog](t, f.request(f.user, "GET", "/api/v1/database-engines", key, "", "", 200))
			if len(catalog.Data) != 2 || !catalog.Data[0].Installed || !catalog.Data[1].Installed {
				t.Fatal(catalog)
			}
			body := `{"engine":"` + engine + `","name":"app"}`
			f.request(f.user, "POST", base+"/databases", reader, "missing-scope", body, 403)
			f.request(f.user, "POST", foreign+"/databases", key, "cross-account", body, 404)
			f.request(f.user, "POST", base+"/databases", key, "", body, 400)
			w := f.request(f.user, "POST", base+"/databases", key, "create-tenant-db", body, 202)
			job := integrationJSON[map[string]string](t, w)["job_id"]
			replay := f.request(f.user, "POST", base+"/databases", key, "create-tenant-db", body, 202)
			if integrationJSON[map[string]string](t, replay)["job_id"] != job {
				t.Fatal("duplicate database job")
			}
			f.request(f.user, "POST", base+"/databases", key, "create-tenant-db", strings.ReplaceAll(body, "app", "changed"), 409)
			f.request(f.user, "GET", "/api/v1/jobs/"+job, other, "", "", 404)
			f.request(f.user, "POST", base+"/databases", key, "busy-database", strings.ReplaceAll(body, "app", "next"), 409)
			f.step(f.successWorker())
			dbs, err := f.store.hostingDatabases(f.ctx, aid)
			if err != nil || len(dbs) != 1 {
				t.Fatal(dbs, err)
			}
			did := dbs[0].ID
			users := base + "/database-users"
			body = `{"database_id":"` + did + `","name":"app_login","password":"Initial-Safe-Password!123"}`
			f.request(f.user, "POST", users, reader, "no-user-scope", body, 403)
			f.request(f.user, "POST", foreign+"/database-users", key, "cross-user-account", body, 404)
			f.request(f.user, "POST", foreign+"/database-users", other, "cross-database-id", body, 404)
			f.request(f.user, "DELETE", foreign+"/databases/"+did, other, "cross-db-delete", "", 404)
			f.request(f.user, "POST", users, key, "unsupported-grants", strings.TrimSuffix(body, "}")+`,"grants":["ALL"]}`, 400)
			w = f.request(f.user, "POST", users, key, "create-tenant-user", body, 202)
			job = integrationJSON[map[string]string](t, w)["job_id"]
			replay = f.request(f.user, "POST", users, key, "create-tenant-user", body, 202)
			if integrationJSON[map[string]string](t, replay)["job_id"] != job {
				t.Fatal("duplicate user job")
			}
			f.request(f.user, "POST", users, key, "create-tenant-user", strings.ReplaceAll(body, "Initial", "Changed"), 409)
			f.step(f.successWorker())
			var uid, old string
			if err := f.store.DB.QueryRowContext(f.ctx, `SELECT id,password_hash FROM hosting_database_users WHERE account_id=$1`, aid).Scan(&uid, &old); err != nil {
				t.Fatal(err)
			}
			view := f.request(f.user, "GET", users, key, "", "", 200)
			if strings.Contains(view.Body.String(), old) || strings.Contains(view.Body.String(), "Initial-Safe") {
				t.Fatal("secret leaked")
			}
			rotation := `{"expected_revision":1,"password":"Rotated-Safe-Password!123"}`
			for _, op := range []struct{ method, path, body string }{
				{"POST", foreign + "/database-users/" + uid + "/password", rotation},
				{"DELETE", foreign + "/database-users/" + uid, `{"expected_revision":1}`},
			} {
				f.request(f.user, op.method, op.path, key, "wrong-owner-account", op.body, 404)
				f.request(f.user, op.method, op.path, other, "wrong-owner-id", op.body, 404)
			}
			f.request(f.user, "DELETE", base+"/databases/"+did, key, "users-prevent-drop", "", 409)
			// Restrictions block new resources, but maintenance/deletion remains available.
			f.exec(`UPDATE accounts SET restrictions='["billing_suspended","disk_over_limit"]' WHERE id=$1`, aid)
			f.request(f.user, "POST", base+"/databases", key, "restricted-create", `{"engine":"`+engine+`","name":"blocked"}`, 409)
			f.request(f.user, "POST", users, key, "restricted-user", strings.ReplaceAll(body, "app_login", "blocked"), 409)
			f.request(f.user, "POST", users+"/"+uid+"/password", key, "rotate-tenant-user", rotation, 202)
			f.step(f.successWorker())
			if f.count(`SELECT count(*) FROM hosting_database_users WHERE id=$1 AND revision=2 AND password_hash<>$2`, uid, old) != 1 {
				t.Fatal("rotation missing")
			}
			f.request(f.user, "POST", users+"/"+uid+"/password", key, "stale-rotation", rotation, 409)
			f.request(f.user, "DELETE", users+"/"+uid, key, "delete-tenant-user", `{"expected_revision":2}`, 202)
			f.step(f.successWorker())
			if f.count(`SELECT count(*) FROM hosting_database_users WHERE id=$1 AND state='absent' AND revision=3 AND password_hash=''`, uid) != 1 {
				t.Fatal("verifier retained")
			}
			f.request(f.user, "POST", users+"/"+uid+"/password", key, "revive-user", `{"expected_revision":3,"password":"Rotated-Safe-Password!123"}`, 409)
			f.request(f.user, "DELETE", base+"/databases/"+did, key, "delete-tenant-database", "", 202)
			f.step(f.successWorker())
			if f.count(`SELECT count(*) FROM hosting_databases WHERE id=$1 AND state='absent'`, did) != 1 {
				t.Fatal("database not absent")
			}
			a, err := f.store.account(f.ctx, aid)
			if err != nil || !reflect.DeepEqual(a.Restrictions, []string{"billing_suspended", "disk_over_limit"}) {
				t.Fatal("restrictions lost", a, err)
			}
			p, err := (&Server{Store: f.store}).lookupKey(f.ctx, key, "127.0.0.1:12345")
			if err != nil {
				t.Fatal(err)
			}
			if f.count(`SELECT count(*) FROM audit WHERE account_id=$1 AND actor=$2 AND action IN ('database.create','database.delete','database_user.create','database_user.password','database_user.delete')`, aid, p.ID) != 5 {
				t.Fatal("wrong mutation actor/count")
			}
		})
	}
}

func TestIntegrationTenantDatabasePasswordCSRFActorRollback(t *testing.T) {
	f, aid, passwordEP := panelPasswordFixture(t)
	tenantDatabaseCatalog(f, true)
	setTestPanelPassword(f, passwordEP, testPanelPassword, "database-panel-password", 0)
	login := panelLoginRequest(f, "passwordone", testPanelPassword)
	state := browserIntegrationSessionBody(t, login, "user")
	cookie := browserIntegrationCookie(t, login, "user", false)
	for _, scope := range []string{"hosting.databases", "hosting.database_users"} {
		if !hasScope(state.Scopes, scope) {
			t.Fatal(state.Scopes)
		}
	}
	// Legacy password sessions derive the fixed set after live revision checks.
	f.exec(`UPDATE sessions SET scopes='["hosting.read"]' WHERE secret_hash=$1`, hash(cookie.Value))
	ep := browserUserOrigin + "/api/v1/hosting-accounts/" + aid + "/databases"
	body := `{"engine":"postgresql","name":"app"}`
	integrationStatus(t, browserIntegrationRequest(f.user, "POST", ep, browserUserOrigin, "", body, cookie), 403)
	integrationStatus(t, browserIntegrationRequest(f.user, "POST", ep, browserAdminOrigin, state.CSRF, body, cookie), 403)
	// Reject the final audit insert after resource/job/idempotency writes.
	f.exec(`CREATE FUNCTION reject_database_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.action='database.create' THEN RAISE EXCEPTION 'test audit failure'; END IF; RETURN NEW; END $$;
CREATE TRIGGER reject_database_audit BEFORE INSERT ON audit FOR EACH ROW EXECUTE FUNCTION reject_database_audit()`)
	integrationStatus(t, browserIntegrationRequest(f.user, "POST", ep, browserUserOrigin, state.CSRF, body, cookie), 500)
	if f.count(`SELECT count(*) FROM hosting_databases WHERE account_id=$1`, aid) != 0 || f.count(`SELECT count(*) FROM idempotency WHERE key_id LIKE 'session_%'`) != 0 || f.count(`SELECT count(*) FROM jobs WHERE account_id=$1 AND status='queued'`, aid) != 0 {
		t.Fatal("failed mutation committed partial state")
	}
	a, err := f.store.account(f.ctx, aid)
	if err != nil || a.Lifecycle != "ready" {
		t.Fatal("lifecycle did not roll back", a, err)
	}
	f.exec(`DROP TRIGGER reject_database_audit ON audit`)
	w := browserIntegrationRequest(f.user, "POST", ep, browserUserOrigin, state.CSRF, body, cookie)
	integrationStatus(t, w, 202)
	replay := browserIntegrationRequest(f.user, "POST", ep, browserUserOrigin, state.CSRF, body, cookie)
	integrationStatus(t, replay, 202)
	if integrationJSON[map[string]string](t, w)["job_id"] != integrationJSON[map[string]string](t, replay)["job_id"] {
		t.Fatal("cookie replay duplicated job")
	}
	actor := "session_" + hash(cookie.Value)[:12]
	if f.count(`SELECT count(*) FROM idempotency WHERE key_id=$1`, actor) != 1 || f.count(`SELECT count(*) FROM audit WHERE actor=$1 AND action='database.create'`, actor) != 1 {
		t.Fatal("password session actor missing")
	}
	f.step(f.successWorker())
	// Separate password sessions can use the same request key independently.
	second := panelLoginRequest(f, "passwordone", testPanelPassword)
	state2 := browserIntegrationSessionBody(t, second, "user")
	cookie2 := browserIntegrationCookie(t, second, "user", false)
	w = browserIntegrationRequest(f.user, "POST", ep, browserUserOrigin, state2.CSRF, strings.ReplaceAll(body, "app", "other"), cookie2)
	integrationStatus(t, w, 202)
	f.step(f.successWorker())
	dbs, err := f.store.hostingDatabases(f.ctx, aid)
	if err != nil || len(dbs) != 2 {
		t.Fatal(dbs, err)
	}
	did := dbs[0].ID
	usersEP := browserUserOrigin + "/api/v1/hosting-accounts/" + aid + "/database-users"
	// Exercise each new browser mutation through CSRF, rollback and replay using
	// the same password-session actor (there is no backing API-key row).
	f.exec(`CREATE OR REPLACE FUNCTION reject_database_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.action LIKE 'database%' THEN RAISE EXCEPTION 'test audit failure'; END IF; RETURN NEW; END $$`)
	mutate := func(method, target, key, body string) {
		t.Helper()
		request := func(csrf string, payload string) *httptest.ResponseRecorder {
			r := httptest.NewRequest(method, target, strings.NewReader(payload))
			r.RemoteAddr = "127.0.0.1:12345"
			r.Header.Set("Origin", browserUserOrigin)
			r.Header.Set("X-CSRF-Token", csrf)
			r.Header.Set("Idempotency-Key", key)
			r.Header.Set("Content-Type", "application/json")
			r.AddCookie(cookie)
			w := httptest.NewRecorder()
			f.user.ServeHTTP(w, r)
			return w
		}
		integrationStatus(t, request("", body), 403)
		const snapshot = `SELECT jsonb_build_object('account',(SELECT to_jsonb(a) FROM accounts a WHERE id=$1),'databases',(SELECT jsonb_agg(d ORDER BY id) FROM hosting_databases d WHERE account_id=$1),'users',(SELECT jsonb_agg(u ORDER BY id) FROM hosting_database_users u WHERE account_id=$1),'jobs',(SELECT jsonb_agg(j ORDER BY id) FROM jobs j WHERE account_id=$1),'ledger',(SELECT jsonb_agg(i ORDER BY key_id,request_key) FROM idempotency i),'audit',(SELECT jsonb_agg(a ORDER BY id) FROM audit a))::text`
		readSnapshot := func() string {
			var value string
			if err := f.store.DB.QueryRowContext(f.ctx, snapshot, aid).Scan(&value); err != nil {
				t.Fatal(err)
			}
			return value
		}
		before := readSnapshot()
		f.exec(`CREATE TRIGGER reject_database_audit BEFORE INSERT ON audit FOR EACH ROW EXECUTE FUNCTION reject_database_audit()`)
		integrationStatus(t, request(state.CSRF, body), 500)
		if after := readSnapshot(); after != before {
			t.Fatal("audit failure left partial database mutation", method, target)
		}
		f.exec(`DROP TRIGGER reject_database_audit ON audit`)
		first := request(state.CSRF, body)
		integrationStatus(t, first, 202)
		replay := request(state.CSRF, body)
		integrationStatus(t, replay, 202)
		if integrationJSON[map[string]string](t, first)["job_id"] != integrationJSON[map[string]string](t, replay)["job_id"] {
			t.Fatal("maintenance replay duplicated job")
		}
		integrationStatus(t, request(state.CSRF, body+" "), 409)
		f.step(f.successWorker())
	}
	mutate("POST", usersEP, "cookie-database-user-create", `{"database_id":"`+did+`","name":"cookie_login","password":"Cookie-Safe-Password!123"}`)
	var uid string
	if err := f.store.DB.QueryRowContext(f.ctx, `SELECT id FROM hosting_database_users WHERE account_id=$1`, aid).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	mutate("POST", usersEP+"/"+uid+"/password", "cookie-database-user-rotate", `{"expected_revision":1,"password":"Rotated-Safe-Password!123"}`)
	mutate("DELETE", usersEP+"/"+uid, "cookie-database-user-delete", `{"expected_revision":2}`)
	mutate("DELETE", ep+"/"+did, "cookie-database-delete", "")
	setTestPanelPassword(f, passwordEP, testPanelNewPassword, "database-revoke-panel", 1)
	integrationStatus(t, browserIntegrationRequest(f.user, "POST", ep, browserUserOrigin, state.CSRF, body, cookie), 401)
	integrationStatus(t, browserIntegrationRequest(f.user, "POST", ep, browserUserOrigin, state2.CSRF, body, cookie2), 401)
}

func TestIntegrationTenantDatabaseBoundKeyGrantValidation(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, _ := f.create("dbkeygrant")
	f.step(f.successWorker())
	for _, scopes := range [][]string{{"hosting.read"}, {"hosting.databases"}, {"hosting.database_users"}} {
		key := f.key(scopes, aid)
		p, err := (&Server{Store: f.store}).lookupKey(f.ctx, key, "127.0.0.1:12345")
		if err != nil || !reflect.DeepEqual(p.Scopes, scopes) {
			t.Fatal("implicit key upgrade", p, err)
		}
	}
	for _, scope := range []string{"*", "hosting.database_backups", "hosting.delete", "hosting.panel_passwords", "keys.manage"} {
		body, _ := json.Marshal(map[string]any{"name": "denied", "account_id": aid, "scopes": []string{scope}, "cidrs": []string{"127.0.0.0/8"}})
		f.request(f.admin, "POST", "/api/v1/api-keys", f.root, "", string(body), 400)
	}
	limited := f.key([]string{"keys.manage", "hosting.read"}, "")
	for _, scope := range []string{"hosting.databases", "hosting.database_users"} {
		body, _ := json.Marshal(map[string]any{"name": "denied-delegation", "account_id": aid, "scopes": []string{scope}, "cidrs": []string{"127.0.0.0/8"}})
		f.request(f.admin, "POST", "/api/v1/api-keys", limited, "", string(body), 403)
	}
	// No tenant database capability exposes backup or administrative mutations.
	key := f.key([]string{"hosting.read", "hosting.databases", "hosting.database_users"}, aid)
	base := "/api/v1/hosting-accounts/" + aid
	for _, op := range []struct{ method, path string }{
		{"POST", base + "/database-backups"}, {"POST", base + "/database-backups/missing/restore"}, {"DELETE", base + "/database-backups/missing"},
		{"DELETE", base}, {"POST", base + "/suspend"}, {"POST", "/api/v1/api-keys"},
	} {
		w := integrationRequest(f.user, op.method, op.path, key, "admin-only-mutation", `{}`, "127.0.0.1:12345")
		if w.Code != 404 && w.Code != 405 {
			t.Fatalf("admin route exposed: %s %s: %d", op.method, op.path, w.Code)
		}
	}
	f.request(f.admin, "POST", base+"/database-backups", key, "admin-backup-scope", `{}`, 403)
}

func TestIntegrationTenantDatabaseSSOCeilings(t *testing.T) {
	for _, browser := range []bool{false, true} {
		t.Run(fmt.Sprint("browser=", browser), func(t *testing.T) {
			f := newIntegrationFixture(t)
			aid, _ := f.create("dbsso")
			f.step(f.successWorker())
			issuer := f.key([]string{"hosting.autologin"}, "")
			mint := func() string {
				w := f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/login-links", issuer, "", `{}`, 201)
				return integrationJSON[map[string]any](t, w)["login_token"].(string)
			}
			exchange := func(token string) string {
				if browser {
					w := browserIntegrationRequest(f.user, "POST", browserUserOrigin+"/api/v1/browser/exchange", browserUserOrigin, "", browserIntegrationPayload("token", token), nil)
					browserIntegrationSessionBody(t, w, "user")
					return browserIntegrationCookie(t, w, "user", false).Value
				}
				w := f.request(f.user, "POST", "/api/v1/sessions/exchange", "", "", browserIntegrationPayload("token", token), 201)
				return integrationJSON[map[string]any](t, w)["access_token"].(string)
			}
			check := func(token string, want bool) {
				p, err := (&Server{Store: f.store, Role: "user"}).lookupSession(f.ctx, token, "127.0.0.1:12345", browser)
				if err != nil {
					t.Fatal(err)
				}
				for _, scope := range []string{"hosting.databases", "hosting.database_users"} {
					if hasScope(p.Scopes, scope) != want {
						t.Fatal("SSO ceiling", scope, p.Scopes)
					}
				}
				if hasScope(p.Scopes, "*") || hasScope(p.Scopes, "hosting.database_backups") {
					t.Fatal("SSO promoted", p.Scopes)
				}
			}
			oldLink := mint()
			oldSession := exchange(mint())
			f.exec(`UPDATE api_keys SET scopes='["hosting.autologin","hosting.databases","hosting.database_users"]' WHERE secret_hash=$1`, hash(issuer))
			check(oldSession, false)
			check(exchange(oldLink), false)
			fresh := exchange(mint())
			pending := mint()
			check(fresh, true)
			f.exec(`UPDATE api_keys SET scopes='["hosting.autologin"]' WHERE secret_hash=$1`, hash(issuer))
			check(fresh, false)
			narrow := exchange(pending)
			check(narrow, false)
			f.exec(`UPDATE api_keys SET scopes='["*"]' WHERE secret_hash=$1`, hash(issuer))
			check(narrow, false)
			check(exchange(mint()), true)
			f.exec(`UPDATE api_keys SET revoked_at=now() WHERE secret_hash=$1`, hash(issuer))
			if _, err := (&Server{Store: f.store, Role: "user"}).lookupSession(f.ctx, fresh, "127.0.0.1:12345", browser); err == nil {
				t.Fatal("revoked issuer still authorized")
			}
		})
	}
}
