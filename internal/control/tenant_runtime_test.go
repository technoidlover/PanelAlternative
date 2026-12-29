package control

import (
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
)

func TestTenantRuntimeScopeCeilings(t *testing.T) {
	for _, tc := range []struct {
		name           string
		snapshot, live []string
		want           bool
	}{
		{"explicit", []string{"hosting.runtime"}, []string{"hosting.runtime"}, true},
		{"wildcard issuer", []string{"hosting.runtime"}, []string{"*"}, true},
		{"old session", []string{"hosting.read"}, []string{"*"}, false},
		{"live narrowing", []string{"hosting.runtime"}, []string{"hosting.read"}, false},
		{"stored wildcard", []string{"*"}, []string{"*"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := userFileScopes(tc.snapshot, tc.live)
			if hasScope(got, "hosting.runtime") != tc.want || hasScope(got, "*") {
				t.Fatal(got)
			}
		})
	}
	if !hasScope(issueUserScopes([]string{"*"}), "hosting.runtime") || hasScope(issueUserScopes([]string{"hosting.autologin"}), "hosting.runtime") {
		t.Fatal("issuance bypassed issuer ceiling")
	}
}

func TestIntegrationTenantRuntimeAllFiveEveryPlan(t *testing.T) {
	f := newIntegrationFixture(t)
	f.runtimeAdmin(true)
	// Exercise both shipped packages through the same tenant API and catalog.
	for _, plan := range []string{"basic", "business"} {
		t.Run(plan, func(t *testing.T) {
			child := *f
			child.t = t
			f := &child
			aid, _ := f.create("tenant" + plan)
			f.step(f.successWorker())
			if plan != "basic" {
				f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/change-plan", f.root, "runtime-test-plan", `{"plan_name":"`+plan+`"}`, 202)
				f.step(f.successWorker())
			}
			link := f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/login-links", f.root, "", `{}`, 201)
			token := integrationJSON[map[string]any](t, link)["login_token"].(string)
			exchange := f.request(f.user, "POST", "/api/v1/sessions/exchange", "", "", browserIntegrationPayload("token", token), 201)
			key := integrationJSON[map[string]any](t, exchange)["access_token"].(string)
			catalog := integrationJSON[runtimeCatalog](t, f.request(f.user, "GET", "/api/v1/runtimes", key, "", "", 200))
			ids := []string{}
			for _, option := range catalog.Data {
				if !option.Installed {
					t.Fatal("installed runtime hidden", option)
				}
				ids = append(ids, option.ID)
			}
			if !reflect.DeepEqual(ids, []string{"static", "php", "node", "java", "dotnet"}) {
				t.Fatal(ids)
			}
			for _, runtime := range ids {
				body := `{"runtime":"` + runtime + `"}`
				w := f.request(f.user, "POST", "/api/v1/hosting-accounts/"+aid+"/runtime", key, "tenant-runtime-"+runtime, body, 202)
				job := integrationJSON[map[string]string](t, w)["job_id"]
				f.request(f.user, "GET", "/api/v1/jobs/"+job, key, "", "", 200)
				f.step(f.successWorker())
				a, err := f.store.account(f.ctx, aid)
				if err != nil || a.Runtime != runtime || a.PlanName != plan || a.Lifecycle != "ready" {
					t.Fatal(a, err)
				}
			}
		})
	}
}

func TestIntegrationTenantRuntimeBoundKeyGrantValidation(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, _ := f.create("runtimekeygrant")
	f.step(f.successWorker())
	reader := f.key([]string{"hosting.read"}, aid)
	runtimeKey := f.key([]string{"hosting.runtime"}, aid)
	for _, tc := range []struct {
		key  string
		want []string
	}{{reader, []string{"hosting.read"}}, {runtimeKey, []string{"hosting.runtime"}}} {
		p, err := (&Server{Store: f.store}).lookupKey(f.ctx, tc.key, "127.0.0.1:12345")
		if err != nil || !reflect.DeepEqual(p.Scopes, tc.want) {
			t.Fatal("key scopes implicitly expanded", p, err)
		}
	}
	for _, scope := range []string{"hosting.autologin", "hosting.delete", "keys.manage", "*"} {
		body, _ := json.Marshal(map[string]any{"name": "denied-bound-scope", "account_id": aid, "scopes": []string{scope}, "cidrs": []string{"127.0.0.0/8"}})
		w := f.request(f.admin, "POST", "/api/v1/api-keys", f.root, "", string(body), 400)
		if integrationJSON[map[string]string](t, w)["error"] != "hosting-bound keys support hosting.read, hosting.runtime, hosting.databases, hosting.database_users and file scopes only" {
			t.Fatal(w.Body.String())
		}
	}
	limitedIssuer := f.key([]string{"keys.manage", "hosting.read"}, "")
	body, _ := json.Marshal(map[string]any{"name": "no-runtime-delegation", "account_id": aid, "scopes": []string{"hosting.runtime"}, "cidrs": []string{"127.0.0.0/8"}})
	f.request(f.admin, "POST", "/api/v1/api-keys", limitedIssuer, "", string(body), 403)
}

func TestIntegrationTenantRuntimeIdempotencyUpgradeFromV2(t *testing.T) {
	f := newIntegrationFixture(t)
	s := emptyMigrationStore(t, f)
	if err := s.migrate(f.ctx, schemaMigrations()[:2]); err != nil {
		t.Fatal(err)
	}
	legacy := &integrationFixture{t: t, ctx: f.ctx, store: s}
	legacy.exec(`INSERT INTO accounts(id,username,email,hostname,plan_name,lifecycle) VALUES('runtime-upgrade','runtimeupgrade','owner@example.test','runtimeupgrade.example.test','basic','ready');
INSERT INTO api_keys(id,name,secret_hash,scopes,cidrs,account_id) VALUES('runtime-upgrade-key','legacy reader','runtime-upgrade-hash','["hosting.read"]','["127.0.0.0/8"]','runtime-upgrade');
INSERT INTO jobs(id,account_id,operation,status,generation) VALUES('runtime-upgrade-job','runtime-upgrade','apply','succeeded',1);
INSERT INTO idempotency(key_id,request_key,fingerprint,job_id) VALUES('runtime-upgrade-key','legacy-request','legacy-fingerprint','runtime-upgrade-job')`)
	const snapshot = `SELECT jsonb_build_object('keys',(SELECT jsonb_agg(k ORDER BY id) FROM api_keys k),'ledger',(SELECT jsonb_agg(i ORDER BY key_id,request_key) FROM idempotency i))::text`
	before := migrationJSONSnapshot(t, legacy, snapshot)
	if err := s.Migrate(f.ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(f.ctx); err != nil {
		t.Fatal(err)
	}
	if after := migrationJSONSnapshot(t, legacy, snapshot); after != before {
		t.Fatal("upgrade changed keys or existing idempotency rows")
	}
	legacy.exec(`INSERT INTO idempotency(key_id,request_key,fingerprint,job_id) VALUES('session_runtime_upgrade','session-request','session-fingerprint','runtime-upgrade-job')`)
	if _, err := s.DB.ExecContext(f.ctx, `INSERT INTO idempotency(key_id,request_key,fingerprint,job_id) VALUES('session_runtime_upgrade','session-request','another-fingerprint','runtime-upgrade-job')`); err == nil {
		t.Fatal("upgrade lost actor/request uniqueness")
	}
	if _, err := s.DB.ExecContext(f.ctx, `INSERT INTO idempotency(key_id,request_key,fingerprint,job_id) VALUES('session_runtime_upgrade','missing-job','fingerprint','missing-job')`); err == nil {
		t.Fatal("upgrade lost job foreign key")
	}
}

func TestIntegrationTenantRuntimeOwnershipScopeLifecycle(t *testing.T) {
	f := newIntegrationFixture(t)
	f.runtimeAdmin(true)
	aid, _ := f.create("runtimetenant")
	bid, _ := f.create("runtimeother")
	f.step(f.successWorker())
	f.step(f.successWorker())
	key := f.key([]string{"hosting.read", "hosting.runtime"}, aid)
	reader := f.key([]string{"hosting.read"}, aid)
	ep := "/api/v1/hosting-accounts/" + aid + "/runtime"
	body := `{"runtime":"node"}`
	f.request(f.user, "POST", ep, reader, "tenant-no-scope", body, 403)
	f.request(f.admin, "POST", ep, reader, "admin-no-scope", body, 403)
	f.request(f.user, "POST", "/api/v1/hosting-accounts/"+bid+"/runtime", key, "tenant-cross-account", body, 404)
	f.request(f.user, "POST", ep, key, "", body, 400)
	f.request(f.user, "POST", ep, key, "tenant-invalid-entry", `{"runtime":"java","entrypoint":"../app.jar"}`, 400)
	w := f.request(f.user, "POST", ep, key, "tenant-runtime-replay", body, 202)
	job := integrationJSON[map[string]string](t, w)["job_id"]
	replay := f.request(f.user, "POST", ep, key, "tenant-runtime-replay", body, 202)
	if integrationJSON[map[string]string](t, replay)["job_id"] != job {
		t.Fatal("duplicate job")
	}
	f.request(f.user, "POST", ep, key, "tenant-runtime-replay", `{"runtime":"php"}`, 409)
	f.request(f.user, "POST", ep, key, "tenant-busy-job", body, 409)
	other := f.key([]string{"hosting.read", "hosting.runtime"}, bid)
	f.request(f.user, "GET", "/api/v1/jobs/"+job, other, "", "", 404)
	f.step(f.successWorker())
	f.exec(`UPDATE accounts SET lifecycle='deleting' WHERE id=$1`, aid)
	f.request(f.user, "POST", ep, key, "tenant-deleting", body, 409)
	f.exec(`UPDATE accounts SET lifecycle='deleted' WHERE id=$1`, aid)
	f.request(f.user, "POST", ep, key, "tenant-deleted", body, 409)
	if n := f.count(`SELECT count(*) FROM audit WHERE account_id=$1 AND action='hosting.runtime'`, aid); n != 1 {
		t.Fatal("unexpected mutations", n)
	}
	f.runtimeAdmin(false)
	f.request(f.user, "POST", "/api/v1/hosting-accounts/"+bid+"/runtime", other, "tenant-uninstalled", body, 503)
}

func TestIntegrationTenantRuntimePasswordCSRFAndRevocation(t *testing.T) {
	f, aid, passwordEP := panelPasswordFixture(t)
	f.runtimeAdmin(true)
	setTestPanelPassword(f, passwordEP, testPanelPassword, "runtime-password-set", 0)
	login := panelLoginRequest(f, "passwordone", testPanelPassword)
	state := browserIntegrationSessionBody(t, login, "user")
	cookie := browserIntegrationCookie(t, login, "user", false)
	if !hasScope(state.Scopes, "hosting.runtime") {
		t.Fatal(state.Scopes)
	}
	// A pre-feature password session gets the fixed tenant set, but still has
	// to pass credential revision/enabled validation on every request.
	f.exec(`UPDATE sessions SET scopes='["hosting.read"]' WHERE secret_hash=$1`, hash(cookie.Value))
	ep := browserUserOrigin + "/api/v1/hosting-accounts/" + aid + "/runtime"
	body := `{"runtime":"dotnet"}`
	integrationStatus(t, browserIntegrationRequest(f.user, "POST", ep, browserUserOrigin, "", body, cookie), 403)
	integrationStatus(t, browserIntegrationRequest(f.user, "POST", ep, browserAdminOrigin, state.CSRF, body, cookie), 403)
	accepted := browserIntegrationRequest(f.user, "POST", ep, browserUserOrigin, state.CSRF, body, cookie)
	integrationStatus(t, accepted, 202)
	replay := browserIntegrationRequest(f.user, "POST", ep, browserUserOrigin, state.CSRF, body, cookie)
	integrationStatus(t, replay, 202)
	if integrationJSON[map[string]string](t, replay)["job_id"] != integrationJSON[map[string]string](t, accepted)["job_id"] {
		t.Fatal("cookie replay duplicated job")
	}
	f.step(f.successWorker())
	setTestPanelPassword(f, passwordEP, testPanelNewPassword, "runtime-password-rotate", 1)
	integrationStatus(t, browserIntegrationRequest(f.user, "POST", ep, browserUserOrigin, state.CSRF, body, cookie), 401)
}

func TestIntegrationTenantRuntimeSSOSnapshotAndLiveRevocation(t *testing.T) {
	f := newIntegrationFixture(t)
	f.runtimeAdmin(true)
	aid, _ := f.create("runtimesso")
	f.step(f.successWorker())
	for _, browser := range []bool{false, true} {
		issuer := f.key([]string{"hosting.autologin"}, "")
		mint := func() string {
			w := f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/login-links", issuer, "", `{}`, 201)
			return integrationJSON[map[string]any](t, w)["login_token"].(string)
		}
		oldToken := mint()
		f.exec(`UPDATE api_keys SET scopes='["hosting.autologin","hosting.runtime"]' WHERE secret_hash=$1`, hash(issuer))
		// Increasing an integration key's scopes must not upgrade pending links.
		oldExchange := browserIntegrationRequest(f.user, "POST", browserUserOrigin+"/api/v1/browser/exchange", browserUserOrigin, "", browserIntegrationPayload("token", oldToken), nil)
		oldState := browserIntegrationSessionBody(t, oldExchange, "user")
		if hasScope(oldState.Scopes, "hosting.runtime") {
			t.Fatal("live expansion upgraded old login token")
		}
		oldCookie := browserIntegrationCookie(t, oldExchange, "user", false)
		integrationStatus(t, browserIntegrationRequest(f.user, "POST", browserUserOrigin+"/api/v1/hosting-accounts/"+aid+"/runtime", browserUserOrigin, oldState.CSRF, `{"runtime":"node"}`, oldCookie), 403)
		token := mint()
		pending := mint()
		var access string
		var cookie *http.Cookie
		var csrf string
		if browser {
			w := browserIntegrationRequest(f.user, "POST", browserUserOrigin+"/api/v1/browser/exchange", browserUserOrigin, "", browserIntegrationPayload("token", token), nil)
			state := browserIntegrationSessionBody(t, w, "user")
			if !hasScope(state.Scopes, "hosting.runtime") {
				t.Fatal(state.Scopes)
			}
			csrf, cookie = state.CSRF, browserIntegrationCookie(t, w, "user", false)
		} else {
			w := f.request(f.user, "POST", "/api/v1/sessions/exchange", "", "", browserIntegrationPayload("token", token), 201)
			access = integrationJSON[map[string]any](t, w)["access_token"].(string)
		}
		post := func(status int) {
			ep := "/api/v1/hosting-accounts/" + aid + "/runtime"
			if browser {
				integrationStatus(t, browserIntegrationRequest(f.user, "POST", browserUserOrigin+ep, browserUserOrigin, csrf, `{"runtime":"java"}`, cookie), status)
			} else {
				f.request(f.user, "POST", ep, access, "sso-runtime-mutation", `{"runtime":"java"}`, status)
			}
		}
		post(202)
		f.step(f.successWorker())
		f.exec(`UPDATE api_keys SET scopes='["hosting.autologin"]' WHERE secret_hash=$1`, hash(issuer))
		post(403)
		// Exchange also intersects the token snapshot with the live key.
		w := f.request(f.user, "POST", "/api/v1/sessions/exchange", "", "", browserIntegrationPayload("token", pending), 201)
		narrow := integrationJSON[map[string]any](t, w)["access_token"].(string)
		f.exec(`UPDATE api_keys SET scopes='["hosting.autologin","hosting.runtime"]' WHERE secret_hash=$1`, hash(issuer))
		f.request(f.user, "POST", "/api/v1/hosting-accounts/"+aid+"/runtime", narrow, "sso-no-expansion", `{"runtime":"node"}`, 403)
		f.exec(`UPDATE api_keys SET revoked_at=now() WHERE secret_hash=$1`, hash(issuer))
		post(401)
	}
}

func TestIntegrationTenantRuntimePreservesSuspensionAndQuota(t *testing.T) {
	f := newIntegrationFixture(t)
	f.runtimeAdmin(true)
	aid, _ := f.create("runtimerestricted")
	f.step(f.successWorker())
	key := f.key([]string{"hosting.read", "hosting.runtime"}, aid)
	for _, reason := range []string{"admin_suspended", "billing_suspended", "disk_over_limit"} {
		f.exec(`UPDATE accounts SET restrictions=$2 WHERE id=$1`, aid, `["`+reason+`"]`)
		before, err := f.store.account(f.ctx, aid)
		if err != nil {
			t.Fatal(err)
		}
		f.request(f.user, "POST", "/api/v1/hosting-accounts/"+aid+"/runtime", key, "restricted-"+reason, `{"runtime":"node"}`, 202)
		worker := f.worker(func(r *http.Request) (*http.Response, error) {
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			if payload["suspended"] != (reason != "disk_over_limit") || payload["runtime"] != "node" || payload["disk_bytes"] != float64(before.Plan.DiskBytes) || payload["inodes"] != float64(before.Plan.Inodes) || payload["cpu_percent"] != float64(before.Plan.CPUPercent) || payload["memory_bytes"] != float64(before.Plan.MemoryBytes) || payload["tasks_max"] != float64(before.Plan.TasksMax) {
				t.Fatal("runtime bypassed enforcement", payload)
			}
			return integrationAgentResponse(200, `{"status":"applied","quota_over_limit":true}`)
		})
		f.step(worker)
		a, err := f.store.account(f.ctx, aid)
		if err != nil || !hasScope(a.Restrictions, reason) || !hasScope(a.Restrictions, "disk_over_limit") {
			t.Fatal("restrictions lost", a, err)
		}
	}
}
