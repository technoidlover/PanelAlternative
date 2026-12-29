package control

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
)

const testAdminPassword = "Admin-Initial-Password!123"
const testAdminNewPassword = "Admin-Rotated-Password!123"

func adminLoginRequest(f *integrationFixture, username, password string) *httptest.ResponseRecorder {
	f.t.Helper()
	b, _ := json.Marshal(map[string]string{"username": username, "password": password})
	return browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+"/api/v1/browser/admin-password-login", browserAdminOrigin, "", string(b), nil)
}

func testAdminSetup(t *testing.T) (*integrationFixture, *Server, adminPasswordCredential) {
	t.Helper()
	f := newIntegrationFixture(t)
	m, err := f.store.SetAdminUser(f.ctx, "test_admin-1", testAdminPassword, 0)
	if err != nil {
		t.Fatal(err)
	}
	if m.Username != "test_admin-1" || !m.Enabled || m.Revision != 1 || m.UpdatedAt.IsZero() {
		t.Fatal("incorrect initial metadata")
	}
	c, err := scanAdminCredential(f.store.DB.QueryRowContext(f.ctx, `SELECT `+adminCredentialColumns+` FROM admin_users WHERE username='test_admin-1'`))
	if err != nil {
		t.Fatal("read admin credential")
	}
	return f, &Server{Store: f.store, Role: "admin"}, c
}

func TestAdminPasswordInputAndBrowserBoundary(t *testing.T) {
	for _, name := range []string{"ab", "Admin", "abc.def", "abc def", "abc/def", strings.Repeat("a", 33)} {
		if adminUsernamePattern.MatchString(name) {
			t.Errorf("accepted invalid username %q", name)
		}
	}
	for _, name := range []string{"abc", "a_b-c", "a" + strings.Repeat("0", 31)} {
		if !adminUsernamePattern.MatchString(name) {
			t.Errorf("rejected username %q", name)
		}
	}
	s := &Store{}
	if _, err := s.SetAdminUser(context.Background(), "bad name", testAdminPassword, 0); !errors.Is(err, ErrAdminUserInvalid) {
		t.Fatal("invalid username reached database")
	}
	if _, err := s.SetAdminUser(context.Background(), "admin", "short", 0); !errors.Is(err, ErrAdminUserInvalid) {
		t.Fatal("invalid password reached database")
	}
	if _, err := s.DisableAdminUser(context.Background(), "admin", 0); !errors.Is(err, ErrAdminUserInvalid) {
		t.Fatal("invalid revision reached database")
	}
	for _, tc := range []struct {
		role, method, origin, contentType string
		status                            int
	}{
		{"user", "POST", browserAdminOrigin, "application/json", 404},
		{"admin", "GET", browserAdminOrigin, "application/json", 405},
		{"admin", "POST", "", "application/json", 403},
		{"admin", "POST", browserUserOrigin, "application/json", 403},
		{"admin", "POST", browserAdminOrigin, "text/plain", 415},
	} {
		r := httptest.NewRequest(tc.method, browserAdminOrigin+"/api/v1/browser/admin-password-login", strings.NewReader(`{}`))
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("Content-Type", tc.contentType)
		w := httptest.NewRecorder()
		(&Server{Role: tc.role}).adminPasswordLogin(w, r)
		integrationStatus(t, w, tc.status)
	}
	server := &Server{Role: "admin"}
	for n := 0; n < 11; n++ {
		r := httptest.NewRequest("POST", browserAdminOrigin, strings.NewReader(`{}`))
		r.RemoteAddr = "[::1]:1000"
		r.Header.Set("Origin", browserAdminOrigin)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		allowed := server.adminPasswordBrowserRequest(w, r)
		if allowed != (n < 10) {
			t.Fatal("admin password IP limit not enforced")
		}
		if n == 10 {
			integrationStatus(t, w, 429)
		}
	}
}

func TestAdminPasswordOwnSessionBoundary(t *testing.T) {
	valid := principal{ID: "admkey_test", AdminUserID: "adm_test", AdminRevision: 1, Browser: true, Session: true}
	for _, tc := range []struct {
		name, role, authorization string
		mutate                    func(*principal)
	}{
		{"bearer", "admin", "Bearer arbitrary", nil},
		{"user port", "user", "", nil},
		{"API-key browser session", "admin", "", func(p *principal) { p.AdminUserID = ""; p.AdminRevision = 0 }},
		{"nonbrowser", "admin", "", func(p *principal) { p.Browser = false }},
		{"nonsession", "admin", "", func(p *principal) { p.Session = false }},
		{"tenant", "admin", "", func(p *principal) { p.AccountID = "tenant" }},
		{"missing revision", "admin", "", func(p *principal) { p.AdminRevision = 0 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := valid
			if tc.mutate != nil {
				tc.mutate(&p)
			}
			r := httptest.NewRequest("GET", browserAdminOrigin+"/api/v1/browser/admin-password", nil)
			r = r.WithContext(context.WithValue(r.Context(), principalContext{}, p))
			r.Header.Set("Authorization", tc.authorization)
			w := httptest.NewRecorder()
			(&Server{Role: tc.role}).adminPasswordMetadata(w, r)
			integrationStatus(t, w, 403)
		})
	}
}

func TestIntegrationAdminPasswordLoginMutationAndIsolation(t *testing.T) {
	f, server, c := testAdminSetup(t)
	f.exec(`UPDATE api_keys SET secret_hash=$1 WHERE id=$2`, hash("synthetic-backing-secret"), c.SourceKeyID)
	if _, err := server.lookupKey(f.ctx, "synthetic-backing-secret", "127.0.0.1:1"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("internal admin principal accepted as an integration API key")
	}
	w := adminLoginRequest(f, c.Username, testAdminPassword)
	integrationStatus(t, w, 200)
	cookie := browserIntegrationCookie(t, w, "admin", false)
	var out struct {
		Role   string   `json:"role"`
		Scopes []string `json:"scopes"`
		CSRF   string   `json:"csrf_token"`
		Admin  struct {
			Username string `json:"username"`
		} `json:"admin"`
	}
	if json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Role != "admin" || out.Admin.Username != c.Username || len(out.CSRF) != 64 || !reflect.DeepEqual(out.Scopes, []string{"*"}) {
		t.Fatal("incorrect admin session payload")
	}
	for _, sensitive := range []string{testAdminPassword, c.Hash, cookie.Value, c.SourceKeyID, c.ID} {
		if strings.Contains(w.Body.String(), sensitive) {
			t.Fatal("credential leaked in response")
		}
	}
	p, err := server.lookupSession(f.ctx, cookie.Value, "127.0.0.1:1", true)
	if err != nil || p.ID != c.SourceKeyID || p.AdminUserID != c.ID || p.AdminRevision != 1 || p.PasswordRevision != 0 {
		t.Fatal("admin session principal lost backing-key identity")
	}
	if _, err = server.lookupSession(f.ctx, cookie.Value, "127.0.0.1:1", false); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("password cookie accepted as bearer session")
	}
	meta := browserIntegrationRequest(f.admin, "GET", browserAdminOrigin+"/api/v1/browser/admin-password", browserAdminOrigin, "", "", cookie)
	integrationStatus(t, meta, 200)
	fields := integrationJSON[map[string]json.RawMessage](t, meta)
	if len(fields) != 4 || fields["username"] == nil || fields["enabled"] == nil || fields["revision"] == nil || fields["updated_at"] == nil {
		t.Fatal("metadata contract changed")
	}
	created := browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+"/api/v1/hosting-accounts", browserAdminOrigin, out.CSRF, `{"username":"admjobone","email":"admin@example.test","hostname":"admjobone.example.test","plan_name":"basic"}`, cookie)
	integrationStatus(t, created, 202)
	if f.count(`SELECT count(*) FROM idempotency WHERE key_id=$1`, c.SourceKeyID) < 1 {
		t.Fatal("job mutation did not retain API-key ledger identity")
	}
	// Use another request key for the plan ledger namespace.
	r := httptest.NewRequest("PATCH", browserAdminOrigin+"/api/v1/plans/basic", strings.NewReader(`{"expected_version":1,"active":false}`))
	r.RemoteAddr = "127.0.0.1:1"
	r.Header.Set("Origin", browserAdminOrigin)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-CSRF-Token", out.CSRF)
	r.Header.Set("Idempotency-Key", "admin-password-plan-mutation")
	r.AddCookie(cookie)
	w = httptest.NewRecorder()
	f.admin.ServeHTTP(w, r)
	integrationStatus(t, w, 200)
	f.request(f.admin, "GET", "/api/v1/plans", f.root, "", "", 200)
	adminAsUser := *cookie
	adminAsUser.Name = cookieName("user")
	integrationStatus(t, browserIntegrationRequest(f.user, "GET", browserUserOrigin+"/api/v1/browser/session", browserUserOrigin, "", "", &adminAsUser), 401)
	f.request(f.admin, "GET", "/api/v1/plans", cookie.Value, "", "", 401)
}

func TestIntegrationAdminPasswordResetDisableAndStaleVerification(t *testing.T) {
	f, server, c := testAdminSetup(t)
	w := adminLoginRequest(f, c.Username, testAdminPassword)
	integrationStatus(t, w, 200)
	cookie := browserIntegrationCookie(t, w, "admin", false)
	other, err := f.store.SetAdminUser(f.ctx, "other_admin", testAdminPassword, 0)
	if err != nil {
		t.Fatal(err)
	}
	otherLogin := adminLoginRequest(f, other.Username, testAdminPassword)
	integrationStatus(t, otherLogin, 200)
	otherCookie := browserIntegrationCookie(t, otherLogin, "admin", false)
	if _, err = f.store.SetAdminUser(f.ctx, c.Username, testAdminNewPassword, 0); !errors.Is(err, ErrAdminUserConflict) {
		t.Fatal("stale reset accepted")
	}
	m, err := f.store.SetAdminUser(f.ctx, c.Username, testAdminNewPassword, 1)
	if err != nil || m.Revision != 2 {
		t.Fatal("reset failed")
	}
	if _, err = server.lookupSession(f.ctx, cookie.Value, "127.0.0.1:1", true); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("reset cookie still usable")
	}
	if _, err = server.lookupSession(f.ctx, otherCookie.Value, "127.0.0.1:1", true); err != nil {
		t.Fatal("reset revoked unrelated admin")
	}
	r := httptest.NewRequest("POST", browserAdminOrigin, nil)
	r.RemoteAddr = "127.0.0.1:1"
	w = httptest.NewRecorder()
	server.finishAdminPasswordLogin(w, r, c, true)
	integrationStatus(t, w, 401)
	integrationStatus(t, adminLoginRequest(f, c.Username, testAdminPassword), 401)
	integrationStatus(t, adminLoginRequest(f, c.Username, testAdminNewPassword), 200)
	if _, err = f.store.DisableAdminUser(f.ctx, c.Username, 1); !errors.Is(err, ErrAdminUserConflict) {
		t.Fatal("stale disable accepted")
	}
	m, err = f.store.DisableAdminUser(f.ctx, c.Username, 2)
	if err != nil || m.Enabled || m.Revision != 3 {
		t.Fatal("disable failed")
	}
	integrationStatus(t, adminLoginRequest(f, c.Username, testAdminNewPassword), 401)
	if f.count(`SELECT count(*) FROM admin_users WHERE id=$1 AND password_hash='' AND failed_attempts=0 AND blocked_until IS NULL`, c.ID) != 1 {
		t.Fatal("disable retained password or lockout")
	}
	if f.count(`SELECT count(*) FROM api_keys WHERE id=$1 AND revoked_at IS NULL`, c.SourceKeyID) != 1 {
		t.Fatal("disable revoked backing API key")
	}
	if _, err = f.store.AdminUserMetadata(f.ctx, "missing_admin"); !errors.Is(err, ErrAdminUserNotFound) {
		t.Fatal("missing metadata error changed")
	}
	if _, err = f.store.DisableAdminUser(f.ctx, "missing_admin", 1); !errors.Is(err, ErrAdminUserNotFound) {
		t.Fatal("missing disable error changed")
	}
}

func TestIntegrationAdminPasswordLockoutAndSourceRestrictions(t *testing.T) {
	f, _, c := testAdminSetup(t)
	unknown := adminLoginRequest(f, "unknown_admin", testAdminPassword)
	integrationStatus(t, unknown, 401)
	for range 5 {
		w := adminLoginRequest(f, c.Username, testAdminNewPassword)
		integrationStatus(t, w, 401)
		if w.Body.String() != unknown.Body.String() {
			t.Fatal("login enumerates username")
		}
	}
	var blocked, after string
	if err := f.store.DB.QueryRowContext(f.ctx, `SELECT blocked_until::text FROM admin_users WHERE id=$1 AND failed_attempts=5`, c.ID).Scan(&blocked); err != nil {
		t.Fatal("no durable lockout")
	}
	integrationStatus(t, adminLoginRequest(f, c.Username, testAdminPassword), 401)
	if err := f.store.DB.QueryRowContext(f.ctx, `SELECT blocked_until::text FROM admin_users WHERE id=$1`, c.ID).Scan(&after); err != nil || after != blocked {
		t.Fatal("locked attempt extended lockout")
	}
	f.exec(`UPDATE admin_users SET blocked_until=clock_timestamp()-interval '1 second' WHERE id=$1`, c.ID)
	integrationStatus(t, adminLoginRequest(f, c.Username, testAdminNewPassword), 401)
	if f.count(`SELECT count(*) FROM admin_users WHERE id=$1 AND failed_attempts=1 AND blocked_until IS NULL`, c.ID) != 1 {
		t.Fatal("expired lockout not reset")
	}
	// A fresh handler avoids the independent per-IP minute limit in this test.
	f.admin = (&Server{Store: f.store, Role: "admin"}).Handler()
	for _, mutation := range []string{`cidrs='["192.0.2.0/24"]'`, `scopes='["hosting.read"]'`, `revoked_at=clock_timestamp()`, `expires_at=clock_timestamp()-interval '1 second'`} {
		f.exec(`UPDATE api_keys SET scopes='["*"]',cidrs='["0.0.0.0/0","::/0"]',revoked_at=NULL,expires_at=NULL WHERE id=$1`, c.SourceKeyID)
		f.exec(`UPDATE api_keys SET `+mutation+` WHERE id=$1`, c.SourceKeyID)
		w := adminLoginRequest(f, c.Username, testAdminPassword)
		integrationStatus(t, w, 401)
		if w.Body.String() != unknown.Body.String() {
			t.Fatal("source restriction exposed login state")
		}
	}
	if f.count(`SELECT count(*) FROM admin_users WHERE id=$1 AND failed_attempts=1`, c.ID) != 1 {
		t.Fatal("source-denied request changed password lockout")
	}
}

func TestIntegrationAdminPasswordChangeAndReplay(t *testing.T) {
	f, server, c := testAdminSetup(t)
	w := adminLoginRequest(f, c.Username, testAdminPassword)
	integrationStatus(t, w, 200)
	cookie := browserIntegrationCookie(t, w, "admin", false)
	out := integrationJSON[struct {
		CSRF string `json:"csrf_token"`
	}](t, w)
	body := `{"current_password":"` + testAdminPassword + `","new_password":"` + testAdminNewPassword + `"}`
	integrationStatus(t, browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+"/api/v1/browser/admin-password", browserAdminOrigin, "bad", body, cookie), 403)
	integrationStatus(t, browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+"/api/v1/browser/admin-password", browserUserOrigin, out.CSRF, body, cookie), 403)
	missing := `{"new_password":"` + testAdminNewPassword + `"}`
	integrationStatus(t, browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+"/api/v1/browser/admin-password", browserAdminOrigin, out.CSRF, missing, cookie), 401)
	changed := browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+"/api/v1/browser/admin-password", browserAdminOrigin, out.CSRF, body, cookie)
	integrationStatus(t, changed, 204)
	browserIntegrationCookie(t, changed, "admin", true)
	integrationStatus(t, browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+"/api/v1/browser/admin-password", browserAdminOrigin, out.CSRF, body, cookie), 401)
	if _, err := server.lookupSession(f.ctx, cookie.Value, "127.0.0.1:1", true); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("changed cookie still usable")
	}
	integrationStatus(t, adminLoginRequest(f, c.Username, testAdminNewPassword), 200)
	if f.count(`SELECT count(*) FROM admin_users WHERE id=$1 AND revision=2 AND failed_attempts=0 AND blocked_until IS NULL`, c.ID) != 1 {
		t.Fatal("change failed to reset lockout or advance revision")
	}
	// Simulate an exchange that committed its old snapshot after physical revocation.
	f.exec(`INSERT INTO sessions(secret_hash,role,expires_at,browser,csrf_token,source_key_id,scopes,admin_user_id,admin_revision) VALUES($1,'admin',clock_timestamp()+interval '30 minutes',true,$2,$3,'["*"]',$4,1)`, hash(cookie.Value), out.CSRF, c.SourceKeyID, c.ID)
	if _, err := server.lookupSession(f.ctx, cookie.Value, "127.0.0.1:1", true); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("late stale-revision session resurrected")
	}
}

func TestIntegrationAdminPasswordConcurrentCreate(t *testing.T) {
	f := newIntegrationFixture(t)
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := f.store.SetAdminUser(f.ctx, "racing_admin", testAdminPassword, 0)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	winners, conflicts := 0, 0
	for err := range errs {
		if err == nil {
			winners++
		} else if errors.Is(err, ErrAdminUserConflict) {
			conflicts++
		} else {
			t.Fatal(err)
		}
	}
	if winners != 1 || conflicts != 1 {
		t.Fatal("concurrent create was not serialized")
	}
	if f.count(`SELECT count(*) FROM api_keys WHERE id LIKE 'admkey_%'`) != 1 {
		t.Fatal("failed create orphaned backing key")
	}
}

func TestIntegrationAdminPasswordDerivedLineageAndRootIsolation(t *testing.T) {
	f, server, c := testAdminSetup(t)
	aid, _ := f.create("adminlineage")
	f.step(f.successWorker())
	setTestPanelPassword(f, "/api/v1/hosting-accounts/"+aid+"/panel-password", testPanelPassword, "lineage-tenant-password", 0)
	tenantLogin := panelLoginRequest(f, "adminlineage", testPanelPassword)
	integrationStatus(t, tenantLogin, 200)
	tenantCookie := browserIntegrationCookie(t, tenantLogin, "user", false)
	rootCookie := rotationLogin(t, f, f.root)
	rootLink := rotationMint(t, f, "admin", "", f.root)
	w := adminLoginRequest(f, c.Username, testAdminPassword)
	integrationStatus(t, w, 200)
	cookie := browserIntegrationCookie(t, w, "admin", false)
	csrf := rotationField(t, w, "csrf_token")
	mint := func(path string) string {
		t.Helper()
		w := browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+path, browserAdminOrigin, csrf, `{}`, cookie)
		integrationStatus(t, w, 201)
		return rotationField(t, w, "login_token")
	}
	adminLink := mint("/api/v1/admin/login-links")
	userLink := mint("/api/v1/hosting-accounts/" + aid + "/login-links")
	pendingLink := mint("/api/v1/admin/login-links")
	adminExchange := browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+"/api/v1/browser/exchange", browserAdminOrigin, "", browserIntegrationPayload("token", adminLink), nil)
	integrationStatus(t, adminExchange, 200)
	derivedAdmin := browserIntegrationCookie(t, adminExchange, "admin", false)
	userExchange := browserIntegrationRequest(f.user, "POST", browserUserOrigin+"/api/v1/browser/exchange", browserUserOrigin, "", browserIntegrationPayload("token", userLink), nil)
	integrationStatus(t, userExchange, 200)
	derivedUser := browserIntegrationCookie(t, userExchange, "user", false)
	if f.count(`SELECT count(*) FROM sessions WHERE admin_user_id=$1 AND admin_revision=1 AND source_key_id=$2`, c.ID, c.SourceKeyID) != 3 {
		t.Fatal("exchange dropped admin lineage")
	}
	if _, err := f.store.SetAdminUser(f.ctx, c.Username, testAdminNewPassword, 1); err != nil {
		t.Fatal(err)
	}
	for _, derived := range []*http.Cookie{cookie, derivedAdmin} {
		if _, err := server.lookupSession(f.ctx, derived.Value, "127.0.0.1:1", true); !errors.Is(err, sql.ErrNoRows) {
			t.Fatal("reset retained derived admin session")
		}
	}
	userServer := &Server{Store: f.store, Role: "user"}
	if _, err := userServer.lookupSession(f.ctx, derivedUser.Value, "127.0.0.1:1", true); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("reset retained derived tenant session")
	}
	integrationStatus(t, browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+"/api/v1/browser/exchange", browserAdminOrigin, "", browserIntegrationPayload("token", pendingLink), nil), 401)
	if _, err := server.lookupSession(f.ctx, rootCookie.Value, "127.0.0.1:1", true); err != nil {
		t.Fatal("reset revoked root API-key session")
	}
	if _, err := userServer.lookupSession(f.ctx, tenantCookie.Value, "127.0.0.1:1", true); err != nil {
		t.Fatal("reset revoked tenant password session")
	}
	integrationStatus(t, browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+"/api/v1/browser/exchange", browserAdminOrigin, "", browserIntegrationPayload("token", rootLink), nil), 200)
	// An exchange racing reset may commit stale rows, which must remain unusable.
	f.exec(`INSERT INTO login_tokens(secret_hash,role,expires_at,source_key_id,scopes,admin_user_id,admin_revision) VALUES($1,'admin',clock_timestamp()+interval '60 seconds',$2,'["*"]',$3,1)`, hash(pendingLink), c.SourceKeyID, c.ID)
	integrationStatus(t, browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+"/api/v1/browser/exchange", browserAdminOrigin, "", browserIntegrationPayload("token", pendingLink), nil), 401)
}

func TestIntegrationAdminPasswordChangeRechecksVerificationAndCaller(t *testing.T) {
	f, server, c := testAdminSetup(t)
	w := adminLoginRequest(f, c.Username, testAdminPassword)
	integrationStatus(t, w, 200)
	cookie := browserIntegrationCookie(t, w, "admin", false)
	p, err := server.lookupSession(f.ctx, cookie.Value, "127.0.0.1:1", true)
	if err != nil {
		t.Fatal("lookup admin session")
	}
	newHash, err := panelPasswordHash(f.ctx, testAdminNewPassword)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", browserAdminOrigin, nil)
	r.RemoteAddr = "127.0.0.1:1"
	// A logout after current-password verification must prevent the change.
	f.exec(`DELETE FROM sessions WHERE secret_hash=$1`, hash(cookie.Value))
	w = httptest.NewRecorder()
	server.finishAdminPasswordChange(w, r, p, c, true, newHash)
	integrationStatus(t, w, 401)
	m, err := f.store.AdminUserMetadata(f.ctx, c.Username)
	if err != nil || m.Revision != 1 {
		t.Fatal("logged-out caller changed password")
	}
	// Likewise a reset that wins while the KDF runs must invalidate the snapshot.
	if _, err = f.store.SetAdminUser(f.ctx, c.Username, testAdminNewPassword, 1); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	server.finishAdminPasswordChange(w, r, p, c, true, newHash)
	integrationStatus(t, w, 401)
	m, err = f.store.AdminUserMetadata(f.ctx, c.Username)
	if err != nil || m.Revision != 2 {
		t.Fatal("stale verification changed reset password")
	}
}
