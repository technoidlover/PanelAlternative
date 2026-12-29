package control

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	browserAdminOrigin = "https://localhost:2087"
	browserUserOrigin  = "https://localhost:2083"
)

type browserIntegrationSession struct {
	Role     string       `json:"role"`
	Scopes   []string     `json:"scopes"`
	CSRF     string       `json:"csrf_token"`
	Hosting  *Account     `json:"hosting"`
	Features featureFlags `json:"features"`
}

func browserIntegrationRequest(h http.Handler, method, target, origin, csrf, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:12345"
	r.Header.Set("Origin", origin)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-CSRF-Token", csrf)
	r.Header.Set("Idempotency-Key", "browser-integration-mutation")
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func browserIntegrationPayload(field, value string) string {
	body, _ := json.Marshal(map[string]string{field: value})
	return string(body)
}

func browserIntegrationCookie(t *testing.T, w *httptest.ResponseRecorder, role string, clear bool) *http.Cookie {
	t.Helper()
	wantName := "__Host-hn_admin"
	if role == "user" {
		wantName = "__Host-hn_user"
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("got %d cookies, want exactly one role cookie", len(cookies))
	}
	c := cookies[0]
	if c.Name != wantName || !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.Domain != "" {
		t.Fatalf("incorrect cookie attributes: %+v", c)
	}
	if clear {
		if c.Value != "" || c.MaxAge >= 0 || !c.Expires.Before(time.Now()) {
			t.Fatal("logout did not expire the cookie")
		}
	} else if len(c.Value) != 64 || c.MaxAge != 1800 || !c.Expires.After(time.Now()) {
		t.Fatal("invalid session cookie value or lifetime")
	}
	return c
}

func browserIntegrationFeatureShape(role string, fields map[string]json.RawMessage) error {
	raw, present := fields["features"]
	if role != "user" {
		if present {
			return errors.New("admin session must omit features")
		}
		return nil
	}
	if !present {
		return errors.New("user session must include features")
	}
	_, err := parseFeatureFlags(raw)
	return err
}

func TestBrowserIntegrationSessionFeaturesShape(t *testing.T) {
	valid := `{"file_manager":true,"databases":false,"database_backups":true,"domains":true,"mail":false,"sftp":true}`
	if err := browserIntegrationFeatureShape("user", map[string]json.RawMessage{"features": json.RawMessage(valid)}); err != nil {
		t.Fatal(err)
	}
	if err := browserIntegrationFeatureShape("admin", map[string]json.RawMessage{}); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{`null`, `[]`, `{}`, strings.Replace(valid, `"file_manager":true`, `"file_manager":null`, 1), strings.Replace(valid, `"mail":false`, `"mail":"false"`, 1), strings.Replace(valid, `"sftp":true`, `"sftp":1`, 1), strings.Replace(valid, `"sftp":true`, `"sftp":true,"runtime":false`, 1), strings.Replace(valid, `"sftp":true`, `"sftp":true,"sftp":false`, 1)} {
		if err := browserIntegrationFeatureShape("user", map[string]json.RawMessage{"features": json.RawMessage(raw)}); err == nil {
			t.Fatalf("accepted invalid user features: %s", raw)
		}
	}
	if err := browserIntegrationFeatureShape("user", map[string]json.RawMessage{}); err == nil {
		t.Fatal("accepted missing user features")
	}
	for _, raw := range []string{`null`, valid} {
		if err := browserIntegrationFeatureShape("admin", map[string]json.RawMessage{"features": json.RawMessage(raw)}); err == nil {
			t.Fatal("accepted admin features field")
		}
	}
}

func browserIntegrationSessionBody(t *testing.T, w *httptest.ResponseRecorder, role string, secrets ...string) browserIntegrationSession {
	t.Helper()
	integrationStatus(t, w, http.StatusOK)
	p := integrationJSON[browserIntegrationSession](t, w)
	if p.Role != role || len(p.CSRF) != 64 || len(p.Scopes) == 0 {
		t.Fatalf("incomplete browser session: %+v", p)
	}
	fields := integrationJSON[map[string]json.RawMessage](t, w)
	for name := range fields {
		if name != "role" && name != "scopes" && name != "csrf_token" && name != "hosting" && !(name == "features" && role == "user") {
			t.Errorf("unexpected session response field %q (credentials must stay out of JSON)", name)
		}
	}
	if err := browserIntegrationFeatureShape(role, fields); err != nil {
		t.Errorf("invalid session feature policy: %v", err)
	}
	for _, value := range secrets {
		if value != "" && strings.Contains(w.Body.String(), value) {
			t.Error("session JSON exposed an API key, exchange token, or cookie secret")
		}
	}
	return p
}

func browserIntegrationLogin(t *testing.T, f *integrationFixture, key string) (*http.Cookie, browserIntegrationSession) {
	t.Helper()
	w := browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+"/api/v1/browser/login", browserAdminOrigin, "", browserIntegrationPayload("api_key", key), nil)
	integrationStatus(t, w, 200)
	c := browserIntegrationCookie(t, w, "admin", false)
	p := browserIntegrationSessionBody(t, w, "admin", key, c.Value)
	return c, p
}

func browserIntegrationMintUser(t *testing.T, f *integrationFixture, account string) string {
	t.Helper()
	w := f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+account+"/login-links", f.root, "", `{}`, 201)
	v := integrationJSON[map[string]any](t, w)
	token, _ := v["login_token"].(string)
	if len(token) != 64 || v["role"] != "user" || v["login_url"] != browserUserOrigin+"/#login_token="+token {
		t.Fatal("invalid user browser login link")
	}
	return token
}

func TestIntegrationBrowserAdminLoginContract(t *testing.T) {
	f := newIntegrationFixture(t)
	for _, tc := range []struct {
		name, target, origin, contentType, fetchSite string
		status                                       int
	}{
		{"http", "http://localhost:2087", browserAdminOrigin, "application/json", "", 403},
		{"missing_origin", browserAdminOrigin, "", "application/json", "", 403},
		{"other_port", browserAdminOrigin, browserUserOrigin, "application/json", "", 403},
		{"other_host", browserAdminOrigin, "https://attacker.example:2087", "application/json", "", 403},
		{"null_origin", browserAdminOrigin, "null", "application/json", "", 403},
		{"origin_path", browserAdminOrigin, browserAdminOrigin + "/", "application/json", "", 403},
		{"cross_site_metadata", browserAdminOrigin, browserAdminOrigin, "application/json", "cross-site", 403},
		{"form", browserAdminOrigin, browserAdminOrigin, "application/x-www-form-urlencoded", "", 415},
		{"missing_content_type", browserAdminOrigin, browserAdminOrigin, "", "", 415},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", tc.target+"/api/v1/browser/login", strings.NewReader(browserIntegrationPayload("api_key", f.root)))
			r.RemoteAddr = "127.0.0.1:12345"
			r.Header.Set("Origin", tc.origin)
			r.Header.Set("Content-Type", tc.contentType)
			r.Header.Set("Sec-Fetch-Site", tc.fetchSite)
			w := httptest.NewRecorder()
			f.admin.ServeHTTP(w, r)
			integrationStatus(t, w, tc.status)
			if len(w.Result().Cookies()) != 0 || f.count(`SELECT count(*) FROM sessions`) != 0 {
				t.Fatal("rejected login created a browser session")
			}
		})
	}
	a, _ := f.create("alpha")
	boundKey := f.key([]string{"hosting.read"}, a)
	// The public key API prevents this combination; exercise login's own boundary too.
	f.exec(`UPDATE api_keys SET scopes='["panel.login"]'::jsonb WHERE secret_hash=$1`, hash(boundKey))
	for _, key := range []string{f.key([]string{"hosting.read"}, ""), f.key([]string{"admin.autologin"}, ""), boundKey} {
		w := browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+"/api/v1/browser/login", browserAdminOrigin, "", browserIntegrationPayload("api_key", key), nil)
		integrationStatus(t, w, 403)
		if len(w.Result().Cookies()) != 0 {
			t.Fatal("forbidden key received a session cookie")
		}
	}
	if f.count(`SELECT count(*) FROM sessions`) != 0 {
		t.Fatal("forbidden key created a session")
	}
	c, p := browserIntegrationLogin(t, f, f.root)
	if p.Hosting != nil || !reflect.DeepEqual(p.Scopes, []string{"*"}) {
		t.Fatalf("incorrect bootstrap session: %+v", p)
	}
	if f.count(`SELECT count(*) FROM sessions s JOIN api_keys k ON k.id=s.source_key_id WHERE s.secret_hash=$1 AND k.secret_hash=$2 AND s.role='admin' AND s.browser AND s.account_id IS NULL AND s.csrf_token=$3 AND s.expires_at>now()`, hash(c.Value), hash(f.root), p.CSRF) != 1 {
		t.Fatal("admin session was not stored hashed and source-key bound")
	}
	w := browserIntegrationRequest(f.admin, "GET", browserAdminOrigin+"/api/v1/browser/session", browserAdminOrigin, "", "", c)
	reloaded := browserIntegrationSessionBody(t, w, "admin", f.root, c.Value)
	if !reflect.DeepEqual(reloaded, p) {
		t.Fatal("reload changed session scopes or CSRF token")
	}
	f.request(f.admin, "GET", "/api/v1/browser/session", f.root, "", "", 401)
}

func TestIntegrationBrowserCookieCSRF(t *testing.T) {
	for _, operation := range []string{"mutation", "logout"} {
		t.Run(operation, func(t *testing.T) {
			f := newIntegrationFixture(t)
			c, p := browserIntegrationLogin(t, f, f.root)
			method, path, body, success := "POST", "/api/v1/hosting-accounts", `{"username":"csrf","email":"owner@example.com","hostname":"csrf.example.com","plan_name":"basic"}`, 202
			if operation == "logout" {
				method, path, body, success = "DELETE", "/api/v1/session", "", 204
			}
			for _, tc := range []struct{ name, origin, csrf, target string }{
				{"missing_both", "", "", browserAdminOrigin},
				{"missing_origin", "", p.CSRF, browserAdminOrigin},
				{"missing_csrf", browserAdminOrigin, "", browserAdminOrigin},
				{"wrong_csrf", browserAdminOrigin, strings.Repeat("z", 64), browserAdminOrigin},
				{"short_csrf", browserAdminOrigin, p.CSRF[:63], browserAdminOrigin},
				{"same_host_other_port", browserUserOrigin, p.CSRF, browserAdminOrigin},
				{"other_host", "https://attacker.example:2087", p.CSRF, browserAdminOrigin},
				{"http", browserAdminOrigin, p.CSRF, "http://localhost:2087"},
			} {
				t.Run(tc.name, func(t *testing.T) {
					w := browserIntegrationRequest(f.admin, method, tc.target+path, tc.origin, tc.csrf, body, c)
					integrationStatus(t, w, 403)
					if integrationJSON[map[string]string](t, w)["code"] != "csrf_failed" {
						t.Fatal("request was not rejected by CSRF protection")
					}
					if f.count(`SELECT count(*) FROM accounts`) != 0 || f.count(`SELECT count(*) FROM sessions WHERE secret_hash=$1`, hash(c.Value)) != 1 {
						t.Fatal("rejected request changed account or session state")
					}
				})
			}
			w := browserIntegrationRequest(f.admin, method, browserAdminOrigin+path, browserAdminOrigin, p.CSRF, body, c)
			integrationStatus(t, w, success)
			if operation == "mutation" {
				if f.count(`SELECT count(*) FROM accounts WHERE username='csrf'`) != 1 || f.count(`SELECT count(*) FROM jobs`) != 1 {
					t.Fatal("valid CSRF mutation did not enqueue exactly one account")
				}
			} else {
				browserIntegrationCookie(t, w, "admin", true)
				if f.count(`SELECT count(*) FROM sessions WHERE secret_hash=$1`, hash(c.Value)) != 0 {
					t.Fatal("logout retained server session")
				}
				integrationStatus(t, browserIntegrationRequest(f.admin, "GET", browserAdminOrigin+"/api/v1/browser/session", browserAdminOrigin, "", "", c), 401)
			}
		})
	}
}

func TestIntegrationBrowserAdminScopesDoNotEscalate(t *testing.T) {
	f := newIntegrationFixture(t)
	scopes := []string{"panel.login", "hosting.read"}
	key := f.key(scopes, "")
	c, p := browserIntegrationLogin(t, f, key)
	if !reflect.DeepEqual(p.Scopes, scopes) {
		t.Fatalf("session scopes=%v, want %v", p.Scopes, scopes)
	}
	mutation := func() *httptest.ResponseRecorder {
		return browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+"/api/v1/hosting-accounts", browserAdminOrigin, p.CSRF, `{"username":"escalated","email":"owner@example.com","hostname":"escalated.example.com","plan_name":"basic"}`, c)
	}
	integrationStatus(t, mutation(), 403)
	// A later key grant must not silently upgrade a previously issued session.
	f.exec(`UPDATE api_keys SET scopes='["*"]'::jsonb WHERE secret_hash=$1`, hash(key))
	w := browserIntegrationRequest(f.admin, "GET", browserAdminOrigin+"/api/v1/browser/session", browserAdminOrigin, "", "", c)
	reloaded := browserIntegrationSessionBody(t, w, "admin", key, c.Value)
	if !reflect.DeepEqual(reloaded.Scopes, scopes) {
		t.Errorf("existing session escalated from %v to %v after source key grant", scopes, reloaded.Scopes)
	}
	integrationStatus(t, mutation(), 403)
}

func TestIntegrationBrowserAdminSourceKeyInvalidation(t *testing.T) {
	for _, invalidation := range []string{"revoked", "expired", "cidr_changed", "tenant_bound"} {
		t.Run(invalidation, func(t *testing.T) {
			f := newIntegrationFixture(t)
			key := f.key([]string{"panel.login", "hosting.read"}, "")
			c, _ := browserIntegrationLogin(t, f, key)
			status := 401
			switch invalidation {
			case "revoked":
				var kid string
				if err := f.store.DB.QueryRowContext(f.ctx, `SELECT id FROM api_keys WHERE secret_hash=$1`, hash(key)).Scan(&kid); err != nil {
					t.Fatal(err)
				}
				f.request(f.admin, "DELETE", "/api/v1/api-keys/"+kid, f.root, "", "", 204)
			case "expired":
				f.exec(`UPDATE api_keys SET expires_at=now()-interval '1 second' WHERE secret_hash=$1`, hash(key))
			case "cidr_changed":
				f.exec(`UPDATE api_keys SET cidrs='["203.0.113.0/24"]'::jsonb WHERE secret_hash=$1`, hash(key))
				status = 403
			case "tenant_bound":
				a, _ := f.create("alpha")
				f.exec(`UPDATE api_keys SET account_id=$1 WHERE secret_hash=$2`, a, hash(key))
			}
			integrationStatus(t, browserIntegrationRequest(f.admin, "GET", browserAdminOrigin+"/api/v1/browser/session", browserAdminOrigin, "", "", c), status)
			integrationStatus(t, browserIntegrationRequest(f.admin, "GET", browserAdminOrigin+"/api/v1/hosting-accounts", browserAdminOrigin, "", "", c), status)
		})
	}
}

func TestIntegrationBrowserUserExchangeAndIsolation(t *testing.T) {
	f := newIntegrationFixture(t)
	a, ja := f.create("alpha")
	b, jb := f.create("bravo")
	token := browserIntegrationMintUser(t, f, a)
	body := browserIntegrationPayload("token", token)
	// A wrong listener must not consume the token before the right listener sees it.
	w := browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+"/api/v1/browser/exchange", browserAdminOrigin, "", body, nil)
	integrationStatus(t, w, 401)
	if len(w.Result().Cookies()) != 0 || f.count(`SELECT count(*) FROM login_tokens WHERE secret_hash=$1 AND consumed_at IS NULL`, hash(token)) != 1 {
		t.Fatal("wrong-role exchange consumed the token or issued a cookie")
	}
	for _, tc := range []struct {
		target, origin string
		status         int
	}{
		{browserUserOrigin, browserAdminOrigin, 403},
		{browserUserOrigin, "", 403},
		{"http://localhost:2083", browserUserOrigin, 403},
	} {
		integrationStatus(t, browserIntegrationRequest(f.user, "POST", tc.target+"/api/v1/browser/exchange", tc.origin, "", body, nil), tc.status)
	}
	r := httptest.NewRequest("POST", browserUserOrigin+"/api/v1/browser/exchange", strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:12345"
	r.Header.Set("Origin", browserUserOrigin)
	r.Header.Set("Content-Type", "text/plain")
	w = httptest.NewRecorder()
	f.user.ServeHTTP(w, r)
	integrationStatus(t, w, 415)
	responses := make([]*httptest.ResponseRecorder, 4)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range responses {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			responses[i] = browserIntegrationRequest(f.user, "POST", browserUserOrigin+"/api/v1/browser/exchange", browserUserOrigin, "", body, nil)
		}(i)
	}
	close(start)
	wg.Wait()
	var c *http.Cookie
	var p browserIntegrationSession
	winners := 0
	for _, result := range responses {
		if result.Code == 200 {
			winners++
			c = browserIntegrationCookie(t, result, "user", false)
			p = browserIntegrationSessionBody(t, result, "user", f.root, token, c.Value)
		} else {
			integrationStatus(t, result, 401)
			if len(result.Result().Cookies()) != 0 {
				t.Fatal("losing exchange issued a cookie")
			}
		}
	}
	if winners != 1 || c == nil || p.Hosting == nil || p.Hosting.ID != a || !reflect.DeepEqual(p.Scopes, []string{"hosting.read", "hosting.files.read", "hosting.files.write", "hosting.runtime", "hosting.databases", "hosting.database_users"}) {
		t.Fatalf("exchange winners=%d session=%+v", winners, p)
	}
	if f.count(`SELECT count(*) FROM sessions`) != 1 || f.count(`SELECT count(*) FROM sessions WHERE secret_hash=$1 AND account_id=$2 AND role='user' AND browser AND csrf_token=$3`, hash(c.Value), a, p.CSRF) != 1 {
		t.Fatal("exchange did not create exactly one hashed, tenant-bound browser session")
	}
	for _, tc := range []struct {
		path   string
		status int
	}{
		{"/api/v1/me", 200},
		{"/api/v1/hosting-accounts/" + a, 200},
		{"/api/v1/jobs/" + ja, 200},
		{"/api/v1/hosting-accounts/" + b, 404},
		{"/api/v1/jobs/" + jb, 404},
	} {
		integrationStatus(t, browserIntegrationRequest(f.user, "GET", browserUserOrigin+tc.path, browserUserOrigin, "", "", c), tc.status)
	}
	w = browserIntegrationRequest(f.user, "GET", browserUserOrigin+"/api/v1/browser/session", browserUserOrigin, "", "", c)
	reloaded := browserIntegrationSessionBody(t, w, "user", f.root, token, c.Value)
	if !reflect.DeepEqual(reloaded, p) {
		t.Fatal("user reload changed tenant, scopes, or CSRF")
	}
	integrationStatus(t, browserIntegrationRequest(f.admin, "GET", browserAdminOrigin+"/api/v1/browser/session", browserAdminOrigin, "", "", c), 401)
	// Even renaming a user cookie cannot bypass the server-side role binding.
	forged := &http.Cookie{Name: "__Host-hn_admin", Value: c.Value}
	integrationStatus(t, browserIntegrationRequest(f.admin, "GET", browserAdminOrigin+"/api/v1/browser/session", browserAdminOrigin, "", "", forged), 401)
	f.request(f.user, "GET", "/api/v1/me", c.Value, "", "", 401)
	integrationStatus(t, browserIntegrationRequest(f.user, "DELETE", browserUserOrigin+"/api/v1/session", browserAdminOrigin, p.CSRF, "", c), 403)
	integrationStatus(t, browserIntegrationRequest(f.user, "DELETE", browserUserOrigin+"/api/v1/session", browserUserOrigin, "", "", c), 403)
	w = browserIntegrationRequest(f.user, "DELETE", browserUserOrigin+"/api/v1/session", browserUserOrigin, p.CSRF, "", c)
	integrationStatus(t, w, 204)
	browserIntegrationCookie(t, w, "user", true)
	if f.count(`SELECT count(*) FROM sessions WHERE secret_hash=$1`, hash(c.Value)) != 0 {
		t.Fatal("user logout retained server session")
	}
	integrationStatus(t, browserIntegrationRequest(f.user, "GET", browserUserOrigin+"/api/v1/me", browserUserOrigin, "", "", c), 401)
	integrationStatus(t, browserIntegrationRequest(f.user, "POST", browserUserOrigin+"/api/v1/browser/exchange", browserUserOrigin, "", body, nil), 401)
}

func TestIntegrationBrowserAdminAutologinSeparateScope(t *testing.T) {
	f := newIntegrationFixture(t)
	panelKey := f.key([]string{"panel.login", "hosting.read"}, "")
	c, p := browserIntegrationLogin(t, f, panelKey)
	f.request(f.admin, "POST", "/api/v1/admin/login-links", panelKey, "", `{}`, 403)
	integrationStatus(t, browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+"/api/v1/admin/login-links", browserAdminOrigin, p.CSRF, `{}`, c), 403)
	autoKey := f.key([]string{"admin.autologin", "hosting.read"}, "")
	integrationStatus(t, browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+"/api/v1/browser/login", browserAdminOrigin, "", browserIntegrationPayload("api_key", autoKey), nil), 403)
	w := f.request(f.admin, "POST", "/api/v1/admin/login-links", autoKey, "", `{}`, 201)
	v := integrationJSON[map[string]any](t, w)
	token, _ := v["login_token"].(string)
	if len(token) != 64 || v["role"] != "admin" || v["login_url"] != browserAdminOrigin+"/#login_token="+token {
		t.Fatal("invalid admin login link")
	}
	if f.count(`SELECT count(*) FROM login_tokens l JOIN api_keys k ON k.id=l.source_key_id WHERE l.secret_hash=$1 AND k.secret_hash=$2 AND l.role='admin' AND l.account_id IS NULL AND l.consumed_at IS NULL`, hash(token), hash(autoKey)) != 1 {
		t.Fatal("admin login token missing issuer or role binding")
	}
	body := browserIntegrationPayload("token", token)
	integrationStatus(t, browserIntegrationRequest(f.user, "POST", browserUserOrigin+"/api/v1/browser/exchange", browserUserOrigin, "", body, nil), 401)
	w = browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+"/api/v1/browser/exchange", browserAdminOrigin, "", body, nil)
	integrationStatus(t, w, 200)
	autoCookie := browserIntegrationCookie(t, w, "admin", false)
	autoSession := browserIntegrationSessionBody(t, w, "admin", autoKey, token, autoCookie.Value)
	if autoSession.Hosting != nil || !reflect.DeepEqual(autoSession.Scopes, []string{"admin.autologin", "hosting.read"}) {
		t.Fatalf("admin auto-login changed privileges: %+v", autoSession)
	}
	integrationStatus(t, browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+"/api/v1/browser/exchange", browserAdminOrigin, "", body, nil), 401)
	integrationStatus(t, browserIntegrationRequest(f.user, "GET", browserUserOrigin+"/api/v1/me", browserUserOrigin, "", "", &http.Cookie{Name: "__Host-hn_user", Value: autoCookie.Value}), 401)
	integrationStatus(t, browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+"/api/v1/api-keys", browserAdminOrigin, autoSession.CSRF, `{}`, autoCookie), 403)
	f.request(f.admin, "GET", "/api/v1/hosting-accounts", autoCookie.Value, "", "", 401)
	f.exec(`UPDATE api_keys SET revoked_at=now() WHERE secret_hash=$1`, hash(autoKey))
	integrationStatus(t, browserIntegrationRequest(f.admin, "GET", browserAdminOrigin+"/api/v1/browser/session", browserAdminOrigin, "", "", autoCookie), 401)
}

func TestIntegrationBrowserPreservesBearerFlow(t *testing.T) {
	f := newIntegrationFixture(t)
	// Bearer integrations still work over their existing transport without Origin/CSRF.
	a, _ := f.create("alpha")
	key := f.key([]string{"hosting.read"}, a)
	f.request(f.user, "GET", "/api/v1/me", key, "", "", 200)
	token := browserIntegrationMintUser(t, f, a)
	w := f.request(f.user, "POST", "/api/v1/sessions/exchange", "", "", browserIntegrationPayload("token", token), 201)
	v := integrationJSON[map[string]any](t, w)
	access, _ := v["access_token"].(string)
	if len(access) != 64 || v["token_type"] != "Bearer" || v["account_id"] != a || len(w.Result().Cookies()) != 0 {
		t.Fatal("legacy exchange no longer returns a Bearer-only session")
	}
	if f.count(`SELECT count(*) FROM sessions WHERE secret_hash=$1 AND NOT browser AND account_id=$2`, hash(access), a) != 1 {
		t.Fatal("legacy session was not stored independently of browser sessions")
	}
	f.request(f.user, "GET", "/api/v1/me", access, "", "", 200)
	f.request(f.user, "GET", "/api/v1/browser/session", access, "", "", 401)
	integrationStatus(t, browserIntegrationRequest(f.user, "GET", browserUserOrigin+"/api/v1/me", browserUserOrigin, "", "", &http.Cookie{Name: "__Host-hn_user", Value: access}), 401)
	integrationStatus(t, browserIntegrationRequest(f.user, "POST", browserUserOrigin+"/api/v1/browser/exchange", browserUserOrigin, "", browserIntegrationPayload("token", token), nil), 401)
	f.request(f.user, "DELETE", "/api/v1/session", access, "", "", 204)
	f.request(f.user, "GET", "/api/v1/me", access, "", "", 401)
	if f.count(`SELECT count(*) FROM sessions WHERE secret_hash=$1`, hash(access)) != 0 {
		t.Fatal("Bearer logout retained server session")
	}
}
