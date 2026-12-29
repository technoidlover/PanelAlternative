package control

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestFeatureManagerStrictInput(t *testing.T) {
	good := `{"file_manager":true,"databases":false,"database_backups":true,"domains":true,"mail":false,"sftp":true}`
	if flags, err := parseFeatureFlags([]byte(good)); err != nil || flags["databases"] || !flags["file_manager"] {
		t.Fatal(flags, err)
	}
	for _, raw := range []string{`null`, `[]`, `{}`, strings.Replace(good, `"file_manager":true`, `"file_manager":null`, 1), strings.Replace(good, `"databases":false`, `"databases":"false"`, 1), strings.Replace(good, `"sftp":true`, `"sftp":true,"runtime":false`, 1), strings.Replace(good, `"sftp":true`, `"sftp":true,"sftp":false`, 1)} {
		if _, err := parseFeatureFlags([]byte(raw)); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	for _, raw := range []string{`null`, `[]`, `{"name":"x"}`, `{"name":"x","features":{},"Name":"y"}`, `{"name":"x","name":"y","features":{}}`, `{"name":"x","features":{}} {}`} {
		if _, err := decodeFeatureObject([]byte(raw), []string{"name", "features"}); err == nil {
			t.Fatal(raw)
		}
	}
	for _, name := range []string{"", " leading", "trailing ", "line\nbreak", strings.Repeat("界", 34), string([]byte{255})} {
		if validFeatureName(name) {
			t.Fatalf("accepted %q", name)
		}
	}
	if !validFeatureName("Danh sách riêng") || !validFeatureName(strings.Repeat("界", 33)) {
		t.Fatal("valid UTF8 name rejected")
	}
}

func TestFeatureManagerPolicyAndPaths(t *testing.T) {
	flags := allNativeFeatures()
	for k := range flags {
		flags[k] = false
	}
	scopes := append(passwordUserScopes(), "hosting.database_backups", "hosting.domains", "hosting.mail_domains", "hosting.mailboxes", "hosting.sftp", "hosting.panel_passwords", "panel.login")
	filtered := filteredFeatureScopes(scopes, flags)
	for _, scope := range []string{"hosting.read", "hosting.runtime", "hosting.panel_passwords", "panel.login"} {
		if !hasScope(filtered, scope) {
			t.Fatal("protected capability removed", scope, filtered)
		}
	}
	for _, group := range nativeFeatureScopes {
		for _, scope := range group {
			if hasScope(filtered, scope) {
				t.Fatal("disabled scope survived", scope, filtered)
			}
		}
	}
	wildcard := filteredFeatureScopes([]string{"*"}, flags)
	if hasScope(wildcard, "hosting.files.read") || !hasScope(wildcard, "hosting.runtime") {
		t.Fatal(wildcard)
	}
	if !reflect.DeepEqual(filteredFeatureScopes(scopes, allNativeFeatures()), scopes) {
		t.Fatal("unbound scope change")
	}
	p := principal{AccountID: "host_a", Features: flags}
	for _, path := range []string{"/api/v1/hosting-accounts/host_a/files", "/api/v1/hosting-accounts/host_a/files/content", "/api/v1/hosting-accounts/host_a/database-users/x/password", "/api/v1/hosting-accounts/host_a/database-backups/x/restore", "/api/v1/hosting-accounts/host_a/domains", "/api/v1/hosting-accounts/host_a/dns/lookup", "/api/v1/hosting-accounts/host_a/mailboxes/x/password", "/api/v1/hosting-accounts/host_a/mail-domains", "/api/v1/hosting-accounts/host_a/sftp/keys", "/api/v1/database-engines"} {
		if featureResourceAllowed(p, path) {
			t.Fatal("allowed disabled resource", path)
		}
		if !featureResourceAllowed(principal{}, path) {
			t.Fatal("global admin blocked", path)
		}
	}
	for _, path := range []string{"/api/v1/hosting-accounts/host_a/runtime", "/api/v1/runtimes", "/api/v1/hosting-accounts/host_a/panel-password", "/api/v1/browser/password", "/api/v1/browser/session", "/api/v1/jobs/job_a", "/api/v1/hosting-accounts/host_a/usage", "/api/v1/me", "/api/v1/hosting-accounts/host_b/databases", "/api/v1/hosting-accounts/host_a/databases-other", "/arbitrary/databases"} {
		if !featureResourceAllowed(p, path) {
			t.Fatal("unrelated resource blocked", path)
		}
	}
	flags["databases"] = true
	if !featureResourceAllowed(p, "/api/v1/hosting-accounts/host_a/databases") || featureResourceAllowed(p, "/api/v1/hosting-accounts/host_a/database-backups") {
		t.Fatal("independent feature boundary")
	}
}

func TestFeatureManagerGuardsAndVersions(t *testing.T) {
	for _, tc := range []struct {
		role, account string
		scopes        []string
	}{
		{"user", "", []string{"*"}}, {"admin", "tenant", []string{"*"}}, {"admin", "", []string{"plans.manage"}},
	} {
		s := &Server{Role: tc.role}
		r := httptest.NewRequest("GET", "/api/v1/admin/feature-lists", nil)
		r = r.WithContext(context.WithValue(r.Context(), principalContext{}, principal{AccountID: tc.account, Scopes: tc.scopes}))
		w := httptest.NewRecorder()
		s.featureLists(w, r)
		if w.Code != 403 {
			t.Fatal(tc, w.Code)
		}
	}
	s := &Server{Role: "admin"}
	r := httptest.NewRequest("POST", "/api/v1/admin/feature-list-bindings", nil)
	r = r.WithContext(context.WithValue(r.Context(), principalContext{}, principal{Scopes: []string{"features.manage"}}))
	w := httptest.NewRecorder()
	s.mutateFeatureListBinding(w, r)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
	original := managedFeatureList{ID: "fl_" + strings.Repeat("a", 24), Name: "A", Features: allNativeFeatures(), revision: 1}
	version := featureListVersion(original)
	if !featureVersionPattern.MatchString(version) {
		t.Fatal(version)
	}
	copy := original
	copy.revision = 2
	if featureListVersion(copy) == version {
		t.Fatal("ABA revision ignored")
	}
	if !knownScopes["features.manage"] {
		t.Fatal("scope not delegable")
	}
}

// Exercise the actual SQL-bound policy read and fail-closed request behavior
// without requiring PostgreSQL. Global admins must perform no policy lookup.
type featurePolicyDriver struct{}

func (featurePolicyDriver) Open(string) (driver.Conn, error) { return nil, errors.New("use connector") }

type featurePolicyConnector struct{ state *featurePolicyConn }

func (c featurePolicyConnector) Driver() driver.Driver                        { return featurePolicyDriver{} }
func (c featurePolicyConnector) Connect(context.Context) (driver.Conn, error) { return c.state, nil }

type featurePolicyConn struct {
	t       *testing.T
	raw     driver.Value
	err     error
	queries int
}

func (c *featurePolicyConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("unexpected prepare")
}
func (c *featurePolicyConn) Close() error { return nil }
func (c *featurePolicyConn) Begin() (driver.Tx, error) {
	return nil, errors.New("unexpected transaction")
}
func (c *featurePolicyConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.queries++
	if !strings.Contains(query, "LEFT JOIN plan_feature_lists") || len(args) != 1 || args[0].Value != "host_'bound" {
		c.t.Fatal(query, args)
	}
	if c.err != nil {
		return nil, c.err
	}
	return &featurePolicyRows{value: c.raw}, nil
}

type featurePolicyRows struct {
	value driver.Value
	done  bool
}

func (r *featurePolicyRows) Columns() []string { return []string{"features"} }
func (r *featurePolicyRows) Close() error      { return nil }
func (r *featurePolicyRows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	dest[0] = r.value
	r.done = true
	return nil
}
func TestFeatureManagerPolicyReadAndFailure(t *testing.T) {
	for _, raw := range []driver.Value{nil, []byte(`{"file_manager":false,"databases":false,"database_backups":false,"domains":false,"mail":false,"sftp":false}`), []byte(`{"runtime":false}`)} {
		state := &featurePolicyConn{t: t, raw: raw}
		db := sql.OpenDB(featurePolicyConnector{state})
		s := &Server{Store: &Store{DB: db}, Role: "user"}
		p := principal{AccountID: "host_'bound", Scopes: passwordUserScopes()}
		err := s.applyFeaturePolicy(t.Context(), &p)
		if raw == nil {
			if err != nil || !p.Features["file_manager"] {
				t.Fatal(p, err)
			}
		} else if strings.Contains(string(raw.([]byte)), "runtime") {
			if err == nil {
				t.Fatal("invalid policy accepted")
			}
		} else if err != nil || hasScope(p.Scopes, "hosting.files.read") || !hasScope(p.Scopes, "hosting.runtime") {
			t.Fatal(p, err)
		}
		before := state.queries
		if err = s.applyFeaturePolicy(t.Context(), &principal{Scopes: []string{"*"}}); err != nil || state.queries != before {
			t.Fatal("admin policy query")
		}
		db.Close()
	}
	state := &featurePolicyConn{t: t, err: errors.New("private policy database failure")}
	db := sql.OpenDB(featurePolicyConnector{state})
	defer db.Close()
	s := &Server{Store: &Store{DB: db}}
	p := principal{AccountID: "host_'bound"}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/v1/me", nil)
	if s.featurePolicyRequest(w, r, &p) || w.Code != 500 || strings.Contains(w.Body.String(), "private policy") {
		t.Fatal(w.Code, w.Body.String())
	}
}

func featureManagerTestHandler(s *Server) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/admin/feature-lists", s.featureLists)
	mux.HandleFunc("POST /api/v1/admin/feature-lists", s.mutateFeatureList)
	mux.HandleFunc("PATCH /api/v1/admin/feature-lists/{id}", s.mutateFeatureList)
	mux.HandleFunc("DELETE /api/v1/admin/feature-lists/{id}", s.mutateFeatureList)
	mux.HandleFunc("GET /api/v1/admin/feature-list-bindings", s.featureListBindings)
	mux.HandleFunc("POST /api/v1/admin/feature-list-bindings", s.mutateFeatureListBinding)
	return s.authorize(mux)
}
func featureTestBody(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
func featureTestFixture(t *testing.T) (*integrationFixture, http.Handler) {
	t.Helper()
	f := newIntegrationFixture(t)
	f.exec(featureManagerSchemaSQL)
	return f, featureManagerTestHandler(&Server{Store: f.store, Role: "admin"})
}
func featureTestCreate(f *integrationFixture, h http.Handler, name, key string, flags featureFlags) managedFeatureList {
	f.t.Helper()
	w := f.request(h, "POST", "/api/v1/admin/feature-lists", f.root, key, featureTestBody(f.t, map[string]any{"name": name, "features": flags}), 201)
	return integrationJSON[struct {
		List managedFeatureList `json:"feature_list"`
	}](f.t, w).List
}
func featureTestBindings(f *integrationFixture, h http.Handler) featureBindingsResponse {
	return integrationJSON[featureBindingsResponse](f.t, f.request(h, "GET", "/api/v1/admin/feature-list-bindings", f.root, "", "", 200))
}
func featureTestBind(f *integrationFixture, h http.Handler, listID *string, key string) {
	snapshot := featureTestBindings(f, h)
	var plan managedFeatureBinding
	for _, row := range snapshot.Data {
		if row.PlanName == "basic" {
			plan = row
		}
	}
	f.request(h, "POST", "/api/v1/admin/feature-list-bindings", f.root, key, featureTestBody(f.t, map[string]any{"plan_id": plan.PlanID, "plan_version": plan.PlanVersion, "feature_list_id": listID, "expected_revision": snapshot.Revision}), 200)
}

func TestFeatureManagerPostgresCRUDOptimisticReplayAndBinding(t *testing.T) {
	f, h := featureTestFixture(t)
	flags := allNativeFeatures()
	list := featureTestCreate(f, h, "Feature A", "feature-create-a", flags)
	if !featureIDPattern.MatchString(list.ID) || !featureVersionPattern.MatchString(list.Version) {
		t.Fatal(list)
	}
	replay := featureTestCreate(f, h, "Feature A", "feature-create-a", flags)
	if !reflect.DeepEqual(list, replay) {
		t.Fatal("create replay changed")
	}
	f.request(h, "POST", "/api/v1/admin/feature-lists", f.root, "feature-name-conflict", featureTestBody(t, map[string]any{"name": list.Name, "features": flags}), 409)
	f.request(h, "POST", "/api/v1/admin/feature-lists", f.root, "feature-create-a", featureTestBody(t, map[string]any{"name": "other", "features": flags}), 409)
	limited := f.key([]string{"features.manage"}, "")
	bindings := featureTestBindings(f, h)
	if len(bindings.Data) != 2 {
		t.Fatal(bindings)
	}
	bindBody := featureTestBody(t, map[string]any{"plan_id": "basic", "plan_version": 1, "feature_list_id": list.ID, "expected_revision": bindings.Revision})
	f.request(h, "POST", "/api/v1/admin/feature-list-bindings", limited, "feature-bind-denied", bindBody, 403)
	f.request(h, "POST", "/api/v1/admin/feature-list-bindings", f.root, "feature-bind-a", bindBody, 200)
	bound := featureTestBindings(f, h)
	if bound.Revision == bindings.Revision {
		t.Fatal("binding revision unchanged")
	}
	f.request(h, "POST", "/api/v1/admin/feature-list-bindings", f.root, "feature-bind-a", bindBody, 200)
	f.request(h, "POST", "/api/v1/admin/feature-list-bindings", f.root, "feature-bind-stale", bindBody, 409)
	ep := "/api/v1/admin/feature-lists/" + list.ID
	deleteBody := featureTestBody(t, map[string]any{"expected_version": list.Version, "confirmation": list.Name})
	f.request(h, "DELETE", ep, f.root, "feature-delete-assigned", deleteBody, 409)
	flags["file_manager"] = false
	update := featureTestBody(t, map[string]any{"name": "Feature B", "features": flags, "expected_version": list.Version})
	changed := integrationJSON[struct {
		List managedFeatureList `json:"feature_list"`
	}](t, f.request(h, "PATCH", ep, f.root, "feature-update-a", update, 200)).List
	if changed.Version == list.Version || changed.Name != "Feature B" {
		t.Fatal(changed)
	}
	f.request(h, "PATCH", ep, f.root, "feature-update-stale", update, 409)
	featureTestBind(f, h, nil, "feature-unassign-a")
	unbound := featureTestBindings(f, h)
	if unbound.Revision == bindings.Revision {
		t.Fatal("unassign ABA reused revision")
	}
	f.request(h, "DELETE", ep, f.root, "feature-delete-wrong", featureTestBody(t, map[string]any{"expected_version": changed.Version, "confirmation": "wrong"}), 400)
	deleteBody = featureTestBody(t, map[string]any{"expected_version": changed.Version, "confirmation": changed.Name})
	f.request(h, "DELETE", ep, f.root, "feature-delete-a", deleteBody, 200)
	f.request(h, "DELETE", ep, f.root, "feature-delete-a", deleteBody, 200)
	if f.count(`SELECT count(*) FROM audit WHERE action LIKE 'feature_list.%'`) != 5 {
		t.Fatal("missing or duplicate feature mutation audit")
	}
	f.request(h, "GET", "/api/v1/admin/feature-lists?unknown=1", f.root, "", "", 400)
	f.request(h, "GET", "/api/v1/admin/feature-lists", f.key([]string{"plans.manage"}, ""), "", "", 403)
	for i, body := range []string{`{"name":"x","features":{}}`, `{"name":"x","name":"y","features":{}}`, `{"name":null,"features":{}}`} {
		f.request(h, "POST", "/api/v1/admin/feature-lists", f.root, id("feature_bad_"+string(rune('a'+i))), body, 400)
	}
}

func TestFeatureManagerPostgresImmediateTenantPolicy(t *testing.T) {
	f, h := featureTestFixture(t)
	f.exec(`INSERT INTO accounts(id,username,email,hostname,plan_name,lifecycle) VALUES('feature_a','featurea','owner@example.test','featurea.example.test','basic','ready'),('feature_b','featureb','owner@example.test','featureb.example.test','business','ready')`)
	// The binding follows the catalog's plan name, including accounts pinned to
	// an older immutable package version.
	f.request(f.admin, "POST", "/api/v1/plans/basic/versions", f.root, "feature-publish-basic", `{"expected_version":1,"cpu_percent":100,"memory_bytes":268435456,"tasks_max":64,"disk_bytes":134217728,"inodes":8192}`, 201)
	tenant := f.key(passwordUserScopes(), "feature_a")
	other := f.key(passwordUserScopes(), "feature_b")
	base := "/api/v1/hosting-accounts/feature_a"
	f.request(f.user, "GET", base+"/databases", tenant, "", "", 200)
	flags := allNativeFeatures()
	for k := range flags {
		flags[k] = false
	}
	list := featureTestCreate(f, h, "Deny native features", "feature-deny-create", flags)
	featureTestBind(f, h, &list.ID, "feature-deny-bind")
	for _, resource := range []string{"files", "databases", "database-users", "database-backups", "domains", "mail-domains", "mailboxes", "sftp", "dns/lookup"} {
		w := f.request(f.user, "GET", base+"/"+resource, tenant, "", "", 403)
		if !strings.Contains(w.Body.String(), "feature_disabled") {
			t.Fatal(resource, w.Body.String())
		}
	}
	f.request(f.user, "GET", "/api/v1/database-engines", tenant, "", "", 403)
	f.request(f.user, "POST", base+"/databases", tenant, "feature-db-deny", "{}", 403)
	f.request(f.user, "GET", "/api/v1/hosting-accounts/feature_b/databases", other, "", "", 200)
	f.request(f.user, "GET", "/api/v1/hosting-accounts/feature_b/databases", tenant, "", "", 404)
	f.request(f.admin, "GET", base+"/databases", f.root, "", "", 200)
	f.request(h, "GET", "/api/v1/admin/feature-lists", tenant, "", "", 403)
	// Even an inherited/corrupted tenant wildcard on the admin listener must
	// not bypass feature policy or gain global Feature Manager access.
	f.exec(`INSERT INTO api_keys(id,name,secret_hash,scopes,cidrs,account_id) VALUES('key_feature_wildcard','Legacy bound wildcard',$1,'["*"]','["127.0.0.0/8"]','feature_a')`, hash("feature-bound-wildcard"))
	f.request(f.admin, "GET", base+"/databases", "feature-bound-wildcard", "", "", 403)
	f.request(h, "GET", "/api/v1/admin/feature-lists", "feature-bound-wildcard", "", "", 403)
	f.request(f.user, "GET", base+"/panel-password", tenant, "", "", 200)
	// Runtime remains available with every feature disabled; use the existing
	// static runtime and normal leased job, without changing a real tenant.
	f.request(f.user, "POST", base+"/runtime", tenant, "feature-runtime-open", `{"runtime":"static"}`, 202)
	f.exec(`UPDATE jobs SET status='succeeded' WHERE account_id='feature_a'; UPDATE accounts SET lifecycle='ready' WHERE id='feature_a'`)
	featureTestBind(f, h, nil, "feature-restore-unbound")
	f.request(f.user, "GET", base+"/databases", tenant, "", "", 200)
	if f.count(`SELECT count(*) FROM api_keys WHERE secret_hash=$1 AND revoked_at IS NULL`, hash(tenant)) != 1 {
		t.Fatal("feature policy revoked owner credential")
	}
}

func TestFeatureManagerPostgresPasswordAndAutologinSessions(t *testing.T) {
	f, h := featureTestFixture(t)
	aid, _ := f.create("featurepw")
	f.step(f.successWorker())
	setTestPanelPassword(f, "/api/v1/hosting-accounts/"+aid+"/panel-password", testPanelPassword, "feature-set-password", 0)
	beforeBinding := panelLoginRequest(f, "featurepw", testPanelPassword)
	integrationStatus(t, beforeBinding, 200)
	existingCookie := browserIntegrationCookie(t, beforeBinding, "user", false)
	flags := allNativeFeatures()
	flags["file_manager"] = false
	flags["databases"] = false
	list := featureTestCreate(f, h, "Session policy", "feature-session-create", flags)
	featureTestBind(f, h, &list.ID, "feature-session-bind")
	login := panelLoginRequest(f, "featurepw", testPanelPassword)
	integrationStatus(t, login, 200)
	cookie := browserIntegrationCookie(t, login, "user", false)
	session := integrationJSON[browserIntegrationSession](t, login)
	if hasScope(session.Scopes, "hosting.files.read") || hasScope(session.Scopes, "hosting.databases") || !hasScope(session.Scopes, "hosting.runtime") {
		t.Fatal(session.Scopes)
	}
	if f.count(`SELECT count(*) FROM sessions WHERE secret_hash=$1 AND scopes ? 'hosting.files.read'`, hash(cookie.Value)) != 1 {
		t.Fatal("filtered features stored permanently")
	}
	target := browserUserOrigin + "/api/v1/hosting-accounts/" + aid + "/databases"
	integrationStatus(t, browserIntegrationRequest(f.user, "GET", target, browserUserOrigin, "", "", existingCookie), 403)
	integrationStatus(t, browserIntegrationRequest(f.user, "GET", target, browserUserOrigin, "", "", cookie), 403)
	sessionURL := browserUserOrigin + "/api/v1/browser/session"
	out := integrationJSON[browserIntegrationSession](t, browserIntegrationRequest(f.user, "GET", sessionURL, browserUserOrigin, "", "", cookie))
	if hasScope(out.Scopes, "hosting.databases") {
		t.Fatal(out.Scopes)
	}
	link := integrationJSON[map[string]any](t, f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/login-links", f.root, "", `{}`, 201))
	exchange := browserIntegrationRequest(f.user, "POST", browserUserOrigin+"/api/v1/browser/exchange", browserUserOrigin, "", featureTestBody(t, map[string]any{"token": link["login_token"]}), nil)
	integrationStatus(t, exchange, 200)
	tokenSession := integrationJSON[browserIntegrationSession](t, exchange)
	if hasScope(tokenSession.Scopes, "hosting.files.read") || !hasScope(tokenSession.Scopes, "hosting.runtime") {
		t.Fatal(tokenSession.Scopes)
	}
	autologinCookie := browserIntegrationCookie(t, exchange, "user", false)
	integrationStatus(t, browserIntegrationRequest(f.user, "GET", target, browserUserOrigin, "", "", autologinCookie), 403)
	legacyLink := integrationJSON[map[string]any](t, f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/login-links", f.root, "", `{}`, 201))
	legacy := integrationJSON[map[string]any](t, f.request(f.user, "POST", "/api/v1/sessions/exchange", "", "", featureTestBody(t, map[string]any{"token": legacyLink["login_token"]}), 201))
	legacyToken, _ := legacy["access_token"].(string)
	if legacyToken == "" {
		t.Fatal("missing legacy bearer session")
	}
	f.request(f.user, "GET", "/api/v1/hosting-accounts/"+aid+"/databases", legacyToken, "", "", 403)
	flags["file_manager"] = true
	flags["databases"] = true
	f.request(h, "PATCH", "/api/v1/admin/feature-lists/"+list.ID, f.root, "feature-session-enable", featureTestBody(t, map[string]any{"name": list.Name, "features": flags, "expected_version": list.Version}), 200)
	out = integrationJSON[browserIntegrationSession](t, browserIntegrationRequest(f.user, "GET", sessionURL, browserUserOrigin, "", "", cookie))
	if !hasScope(out.Scopes, "hosting.databases") || !hasScope(out.Scopes, "hosting.files.read") {
		t.Fatal("same session did not restore", out.Scopes)
	}
	integrationStatus(t, browserIntegrationRequest(f.user, "GET", target, browserUserOrigin, "", "", cookie), 200)
	integrationStatus(t, browserIntegrationRequest(f.user, "GET", target, browserUserOrigin, "", "", existingCookie), 200)
	integrationStatus(t, browserIntegrationRequest(f.user, "GET", target, browserUserOrigin, "", "", autologinCookie), 200)
	f.request(f.user, "GET", "/api/v1/hosting-accounts/"+aid+"/databases", legacyToken, "", "", 200)
}

func TestFeatureManagerPostgresConcurrentRevisionAndCSRF(t *testing.T) {
	f, h := featureTestFixture(t)
	list := featureTestCreate(f, h, "Concurrent policy", "feature-concurrent-create", allNativeFeatures())
	statuses := make(chan int, 2)
	var workers sync.WaitGroup
	for _, name := range []string{"Writer A", "Writer B"} {
		body := featureTestBody(t, map[string]any{"name": name, "features": allNativeFeatures(), "expected_version": list.Version})
		workers.Add(1)
		go func(name, body string) {
			defer workers.Done()
			w := integrationRequest(h, "PATCH", "/api/v1/admin/feature-lists/"+list.ID, f.root, "feature-concurrent-"+name, body, "127.0.0.1:12345")
			statuses <- w.Code
		}(name, body)
	}
	workers.Wait()
	close(statuses)
	counts := map[int]int{}
	for status := range statuses {
		counts[status]++
	}
	if counts[200] != 1 || counts[409] != 1 {
		t.Fatal(counts)
	}
	cookie, session := browserIntegrationLogin(t, f, f.root)
	body := featureTestBody(t, map[string]any{"name": "Browser policy", "features": allNativeFeatures()})
	endpoint := browserAdminOrigin + "/api/v1/admin/feature-lists"
	integrationStatus(t, browserIntegrationRequest(h, "POST", endpoint, browserAdminOrigin, "", body, cookie), 403)
	integrationStatus(t, browserIntegrationRequest(h, "POST", endpoint, "https://attacker.test", session.CSRF, body, cookie), 403)
	integrationStatus(t, browserIntegrationRequest(h, "POST", endpoint, browserAdminOrigin, session.CSRF, body, cookie), 201)
}
