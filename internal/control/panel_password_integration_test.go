package control

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

const testPanelPassword = "Initial-Panel-Password!123"
const testPanelNewPassword = "Rotated-Panel-Password!123"

func panelPasswordFixture(t *testing.T) (*integrationFixture, string, string) {
	t.Helper()
	f := newIntegrationFixture(t)
	aid, _ := f.create("passwordone")
	f.step(f.successWorker())
	return f, aid, "/api/v1/hosting-accounts/" + aid + "/panel-password"
}
func setTestPanelPassword(f *integrationFixture, ep, password, key string, revision int) {
	f.t.Helper()
	b, _ := json.Marshal(map[string]any{"expected_revision": revision, "password": password})
	f.request(f.admin, "POST", ep, f.root, key, string(b), 200)
}
func panelLoginRequest(f *integrationFixture, username, password string) *httptest.ResponseRecorder {
	f.t.Helper()
	b, _ := json.Marshal(map[string]string{"username": username, "password": password})
	return browserIntegrationRequest(f.user, "POST", browserUserOrigin+"/api/v1/browser/password-login", browserUserOrigin, "", string(b), nil)
}

func TestIntegrationPanelPasswordLifecycleAndRevocation(t *testing.T) {
	f, aid, ep := panelPasswordFixture(t)
	view := f.request(f.admin, "GET", ep, f.root, "", "", 200)
	m := integrationJSON[panelPasswordMetadata](t, view)
	if m.Enabled || m.Revision != 0 || m.UpdatedAt != nil {
		t.Fatal("unconfigured metadata fabricated")
	}
	setTestPanelPassword(f, ep, testPanelPassword, "set-first-panel-password", 0)
	login := panelLoginRequest(f, "passwordone", testPanelPassword)
	cookie := browserIntegrationCookie(t, login, "user", false)
	session := browserIntegrationSessionBody(t, login, "user", testPanelPassword, cookie.Value)
	if session.Hosting == nil || session.Hosting.ID != aid || !reflect.DeepEqual(session.Scopes, []string{"hosting.read", "hosting.files.read", "hosting.files.write", "hosting.runtime", "hosting.databases", "hosting.database_users"}) {
		t.Fatal("password login exceeded tenant boundary")
	}
	w := browserIntegrationRequest(f.user, "GET", browserUserOrigin+"/api/v1/browser/session", browserUserOrigin, "", "", cookie)
	integrationStatus(t, w, 200)
	f.request(f.admin, "GET", "/api/v1/hosting-accounts/"+aid, cookie.Value, "", "", 401)
	f.request(f.user, "GET", "/api/v1/me", cookie.Value, "", "", 401)
	adminCookie := *cookie
	adminCookie.Name = cookieName("admin")
	integrationStatus(t, browserIntegrationRequest(f.admin, "GET", browserAdminOrigin+"/api/v1/browser/session", browserAdminOrigin, "", "", &adminCookie), 401)
	// Even a corrupted scope snapshot cannot promote password sessions.
	f.exec(`UPDATE sessions SET scopes='["*"]'::jsonb WHERE secret_hash=$1`, hash(cookie.Value))
	p, e := (&Server{Store: f.store, Role: "user"}).lookupSession(f.ctx, cookie.Value, "127.0.0.1:1", true)
	if e != nil || !reflect.DeepEqual(p.Scopes, session.Scopes) {
		t.Fatal("stored wildcard promoted password session")
	}
	// Admin set revokes cookies and pending links, while preserving independent API keys.
	link := f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/login-links", f.root, "", `{}`, 201)
	token := integrationJSON[map[string]any](t, link)["login_token"].(string)
	setTestPanelPassword(f, ep, testPanelNewPassword, "reset-panel-password", 1)
	integrationStatus(t, browserIntegrationRequest(f.user, "GET", browserUserOrigin+"/api/v1/browser/session", browserUserOrigin, "", "", cookie), 401)
	integrationStatus(t, panelLoginRequest(f, "passwordone", testPanelPassword), 401)
	b, _ := json.Marshal(map[string]string{"token": token})
	integrationStatus(t, browserIntegrationRequest(f.user, "POST", browserUserOrigin+"/api/v1/browser/exchange", browserUserOrigin, "", string(b), nil), 401)
	login = panelLoginRequest(f, "passwordone", testPanelNewPassword)
	cookie = browserIntegrationCookie(t, login, "user", false)
	session = browserIntegrationSessionBody(t, login, "user", testPanelNewPassword)
	body, _ := json.Marshal(map[string]string{"current_password": testPanelNewPassword, "new_password": testPanelPassword})
	integrationStatus(t, browserIntegrationRequest(f.user, "POST", browserUserOrigin+"/api/v1/browser/password", browserUserOrigin, "bad", string(body), cookie), 403)
	changed := browserIntegrationRequest(f.user, "POST", browserUserOrigin+"/api/v1/browser/password", browserUserOrigin, session.CSRF, string(body), cookie)
	integrationStatus(t, changed, 204)
	browserIntegrationCookie(t, changed, "user", true)
	integrationStatus(t, browserIntegrationRequest(f.user, "GET", browserUserOrigin+"/api/v1/browser/session", browserUserOrigin, "", "", cookie), 401)
	integrationStatus(t, panelLoginRequest(f, "passwordone", testPanelPassword), 200)
	f.request(f.admin, "DELETE", ep, f.root, "disable-panel-password", `{"expected_revision":3}`, 200)
	integrationStatus(t, panelLoginRequest(f, "passwordone", testPanelPassword), 401)
	if f.count(`SELECT count(*) FROM panel_credentials WHERE account_id=$1 AND NOT enabled AND password_hash='' AND revision=4`, aid) != 1 {
		t.Fatal("disable retained secret")
	}
}

func TestIntegrationPanelPasswordAuthorizationIdempotencyAndIsolation(t *testing.T) {
	f, aid, ep := panelPasswordFixture(t)
	other, _ := f.create("passwordtwo")
	f.step(f.successWorker())
	key := f.key([]string{"hosting.read"}, aid)
	f.request(f.user, "GET", ep, key, "", "", 200)
	f.request(f.user, "GET", ep, f.key([]string{"hosting.read"}, other), "", "", 404)
	body := `{"expected_revision":0,"password":"` + testPanelPassword + `"}`
	f.request(f.admin, "POST", ep, key, "denied-password-scope", body, 403)
	scoped := f.key([]string{"hosting.panel_passwords"}, "")
	first := f.request(f.admin, "POST", ep, scoped, "sync-password-replay", body, 200)
	replay := f.request(f.admin, "POST", ep, scoped, "sync-password-replay", body, 200)
	if first.Body.String() != replay.Body.String() {
		t.Fatal("idempotent response changed")
	}
	f.request(f.admin, "POST", ep, scoped, "sync-password-replay", strings.Replace(body, testPanelPassword, testPanelNewPassword, 1), 409)
	f.request(f.admin, "POST", ep, scoped, "stale-password-revision", body, 409)
	var fp string
	if e := f.store.DB.QueryRowContext(f.ctx, `SELECT fingerprint FROM plan_idempotency WHERE request_key='sync-password-replay'`).Scan(&fp); e != nil || !strings.HasPrefix(fp, "hmac-sha256:") {
		t.Fatal("password request retained offline oracle")
	}
	if strings.Contains(first.Body.String(), "argon2") || strings.Contains(first.Body.String(), testPanelPassword) {
		t.Fatal("secret in metadata")
	}
	// Shared idempotency namespace must not turn this sync mutation into a job mutation.
	f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/suspend", f.root, "root-password-key", `{"reason":"billing_suspended"}`, 202)
	f.step(f.successWorker())
	integrationStatus(t, panelLoginRequest(f, "passwordone", testPanelPassword), 200)
	setTestPanelPassword(f, "/api/v1/hosting-accounts/"+other+"/panel-password", testPanelNewPassword, "set-second-panel", 0)
	otherLogin := panelLoginRequest(f, "passwordtwo", testPanelNewPassword)
	otherCookie := browserIntegrationCookie(t, otherLogin, "user", false)
	f.request(f.admin, "DELETE", ep, f.root, "disable-first-only", `{"expected_revision":1}`, 200)
	integrationStatus(t, browserIntegrationRequest(f.user, "GET", browserUserOrigin+"/api/v1/browser/session", browserUserOrigin, "", "", otherCookie), 200)
	f.request(f.admin, "GET", "/api/v1/hosting-accounts/"+aid, key, "", "", 200)
}

func TestIntegrationPanelPasswordLockoutAndGenericFailures(t *testing.T) {
	f, aid, ep := panelPasswordFixture(t)
	setTestPanelPassword(f, ep, testPanelPassword, "lockout-password-setup", 0)
	unknown := panelLoginRequest(f, "unknownhosting", testPanelPassword)
	integrationStatus(t, unknown, 401)
	for range 5 {
		w := panelLoginRequest(f, "passwordone", testPanelNewPassword)
		integrationStatus(t, w, 401)
		if w.Body.String() != unknown.Body.String() {
			t.Fatal("username enumeration response")
		}
	}
	var blocked string
	if e := f.store.DB.QueryRowContext(f.ctx, `SELECT blocked_until::text FROM panel_credentials WHERE account_id=$1 AND failed_attempts=5`, aid).Scan(&blocked); e != nil {
		t.Fatal(e)
	}
	integrationStatus(t, panelLoginRequest(f, "passwordone", testPanelPassword), 401)
	var after string
	f.store.DB.QueryRowContext(f.ctx, `SELECT blocked_until::text FROM panel_credentials WHERE account_id=$1`, aid).Scan(&after)
	if blocked != after {
		t.Fatal("blocked request extended lock")
	}
	setTestPanelPassword(f, ep, testPanelPassword, "operator-clears-lockout", 1)
	integrationStatus(t, panelLoginRequest(f, "passwordone", testPanelPassword), 200)
	// HTTPS origin is mandatory, including the exact port.
	body := `{"username":"passwordone","password":"` + testPanelPassword + `"}`
	for _, origin := range []string{"", browserAdminOrigin, "http://localhost:2083"} {
		integrationStatus(t, browserIntegrationRequest(f.user, "POST", browserUserOrigin+"/api/v1/browser/password-login", origin, "", body, nil), 403)
	}
}

func TestIntegrationPanelPasswordStaleVerificationAndDeletion(t *testing.T) {
	f, aid, ep := panelPasswordFixture(t)
	setTestPanelPassword(f, ep, testPanelPassword, "race-password-setup", 0)
	snapshot, e := scanPanelCredential(f.store.DB.QueryRowContext(f.ctx, `SELECT `+panelCredentialColumns+` FROM panel_credentials WHERE account_id=$1`, aid))
	if e != nil {
		t.Fatal(e)
	}
	setTestPanelPassword(f, ep, testPanelNewPassword, "race-password-reset", 1)
	r := httptest.NewRequest("POST", browserUserOrigin+"/api/v1/browser/password-login", nil)
	r.RemoteAddr = "127.0.0.1:1"
	w := httptest.NewRecorder()
	(&Server{Store: f.store, Role: "user"}).finishPanelPasswordLogin(w, r, aid, snapshot, true)
	integrationStatus(t, w, 401)
	if f.count(`SELECT count(*) FROM sessions WHERE account_id=$1`, aid) != 0 {
		t.Fatal("stale verified password created session")
	}
	login := panelLoginRequest(f, "passwordone", testPanelNewPassword)
	cookie := browserIntegrationCookie(t, login, "user", false)
	f.request(f.admin, "DELETE", "/api/v1/hosting-accounts/"+aid, f.root, "delete-password-hosting", "", 202)
	integrationStatus(t, panelLoginRequest(f, "passwordone", testPanelNewPassword), 401)
	integrationStatus(t, browserIntegrationRequest(f.user, "GET", browserUserOrigin+"/api/v1/browser/session", browserUserOrigin, "", "", cookie), 401)
	f.step(f.successWorker())
	if f.count(`SELECT count(*) FROM panel_credentials WHERE account_id=$1 AND NOT enabled AND password_hash=''`, aid) != 1 {
		t.Fatal("hosting deletion retained hash")
	}
}
