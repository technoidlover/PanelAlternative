package control

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func createPasswordBody(username string, include bool, password any) string {
	in := map[string]any{"username": username, "email": "owner@example.com", "hostname": username + ".example.com", "plan_name": "basic"}
	if include {
		in["password"] = password
	}
	b, _ := json.Marshal(in)
	return string(b)
}

func createPasswordFingerprint(credential, body string) string {
	mac := hmac.New(sha256.New, []byte(credential))
	mac.Write([]byte("POST /api/v1/hosting-accounts\n" + body))
	return "hmac-sha256:" + hex.EncodeToString(mac.Sum(nil))
}

func TestCreatePasswordPresenceUsesDecodedKeysAndPreservesBytes(t *testing.T) {
	for _, tc := range []struct {
		body          string
		present, good bool
	}{
		{` {"username":"legacy"} `, false, true},
		{`{"password":"Initial-Panel-Password!123"}`, true, true},
		{`{"PASSWORD":"Initial-Panel-Password!123"}`, true, true},
		{`{"pa\u0073sword":"Initial-Panel-Password!123"}`, true, true},
		{`{"paſſword":"Initial-Panel-Password!123"}`, true, true},
		{`{"password":null}`, true, true},
		{`{"password":42}`, true, true},
		{`{"password":"a","password":"b"}`, true, false},
		{`{"PASSWORD":null,"passw\u006frd":"b"}`, true, false},
		{`{"unknown":{"password":"nested"}}`, false, true},
		{`null`, false, false}, {`[]`, false, false}, {`{`, false, false},
		{`{"password":"x"} {}`, true, false}, {strings.Repeat(" ", 16385), false, false},
	} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(tc.body))
		w := httptest.NewRecorder()
		present, good := readCreatePasswordPresence(w, r)
		if present != tc.present || good != tc.good {
			t.Fatalf("presence detection: got %t,%t want %t,%t", present, good, tc.present, tc.good)
		}
		if good {
			raw, _ := io.ReadAll(r.Body)
			if string(raw) != tc.body {
				t.Fatal("pre-read changed original fingerprint bytes")
			}
		} else if w.Code != 400 || strings.Contains(w.Body.String(), "Initial-Panel-Password") {
			t.Fatal("invalid request not rejected safely")
		}
	}
	// The envelope decoder must recognize exactly the same case-folded password keys.
	for _, field := range []string{`password`, `PASSWORD`, `passw\u006frd`, `paſſword`} {
		body := strings.Replace(createPasswordBody("decodeinitial", true, testPanelPassword), `"password"`, `"`+field+`"`, 1)
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		var in createPasswordInput
		if !decode(httptest.NewRecorder(), r, &in) || in.Password == nil || *in.Password != testPanelPassword || in.Username != "decodeinitial" || in.validate() != nil {
			t.Fatal("decoder/presence field mismatch", field)
		}
	}
}

func TestCreatePasswordBoundaryBeforeRead(t *testing.T) {
	for _, tc := range []struct{ role, account string }{{"user", ""}, {"admin", "tenant"}} {
		r := httptest.NewRequest("POST", "/", nil)
		r = r.WithContext(context.WithValue(r.Context(), principalContext{}, principal{AccountID: tc.account, Scopes: []string{"*"}}))
		w := httptest.NewRecorder()
		(&Server{Role: tc.role}).create(w, r)
		integrationStatus(t, w, 403)
	}
}

func TestIntegrationCreatePasswordLegacyAbsenceAndReplay(t *testing.T) {
	f := newIntegrationFixture(t)
	body := createPasswordBody("initiallegacy", false, nil)
	first := f.request(f.admin, "POST", "/api/v1/hosting-accounts", f.root, "create-password-legacy", body, 202)
	result := integrationJSON[map[string]string](t, first)
	var fingerprint string
	if err := f.store.DB.QueryRowContext(f.ctx, `SELECT fingerprint FROM idempotency WHERE request_key='create-password-legacy'`).Scan(&fingerprint); err != nil || fingerprint != hash("POST /api/v1/hosting-accounts\n"+body) {
		t.Fatal("legacy request fingerprint changed", err)
	}
	if f.count(`SELECT count(*) FROM panel_credentials WHERE account_id=$1`, result["account_id"]) != 0 {
		t.Fatal("legacy create initialized a password")
	}
	replay := integrationJSON[map[string]string](t, f.request(f.admin, "POST", "/api/v1/hosting-accounts", f.root, "create-password-legacy", body, 202))
	if replay["job_id"] != result["job_id"] || replay["replayed"] != "true" || f.count(`SELECT count(*) FROM accounts`) != 1 || f.count(`SELECT count(*) FROM jobs`) != 1 {
		t.Fatal("legacy replay changed account/job state")
	}
}

func TestIntegrationCreatePasswordHashLoginReplayAndSecretIsolation(t *testing.T) {
	f := newIntegrationFixture(t)
	// Initial credentials are authorized by hosting.create, without rotation scope.
	creator := f.key([]string{"hosting.create"}, "")
	body := createPasswordBody("initialsecret", true, testPanelPassword)
	w := f.request(f.admin, "POST", "/api/v1/hosting-accounts", creator, "create-initial-password", body, 202)
	result := integrationJSON[map[string]string](t, w)
	aid := result["account_id"]
	var encoded, fingerprint string
	var revision int
	var enabled bool
	if err := f.store.DB.QueryRowContext(f.ctx, `SELECT password_hash,enabled,revision FROM panel_credentials WHERE account_id=$1`, aid).Scan(&encoded, &enabled, &revision); err != nil || !enabled || revision != 1 || !strings.HasPrefix(encoded, panelPasswordPrefix) {
		t.Fatal("initial credential not enabled at revision 1", err)
	}
	verified, err := panelPasswordVerify(f.ctx, encoded, testPanelPassword)
	if err != nil || !verified {
		t.Fatal("initial credential cannot verify", err)
	}
	if err := f.store.DB.QueryRowContext(f.ctx, `SELECT fingerprint FROM idempotency WHERE request_key='create-initial-password'`).Scan(&fingerprint); err != nil || fingerprint != createPasswordFingerprint(creator, body) || fingerprint == hash("POST /api/v1/hosting-accounts\n"+body) {
		t.Fatal("password creation retained unkeyed offline oracle", err)
	}
	// Hold both KDF slots: exact replay must not hash again or touch credentials.
	replay := func() *httptest.ResponseRecorder {
		mailboxHashSlots <- struct{}{}
		mailboxHashSlots <- struct{}{}
		defer func() { <-mailboxHashSlots; <-mailboxHashSlots }()
		return f.request(f.admin, "POST", "/api/v1/hosting-accounts", creator, "create-initial-password", body, 202)
	}()
	if integrationJSON[map[string]string](t, replay)["job_id"] != result["job_id"] || f.count(`SELECT count(*) FROM panel_credentials WHERE account_id=$1 AND revision=1 AND password_hash=$2`, aid, encoded) != 1 || f.count(`SELECT count(*) FROM jobs WHERE account_id=$1`, aid) != 1 || f.count(`SELECT count(*) FROM audit WHERE account_id=$1 AND action='hosting.create'`, aid) != 1 {
		t.Fatal("password replay changed credential/job/audit")
	}
	f.request(f.admin, "POST", "/api/v1/hosting-accounts", creator, "create-initial-password", strings.Replace(body, testPanelPassword, testPanelNewPassword, 1), 409)
	f.request(f.admin, "POST", "/api/v1/hosting-accounts", creator, "create-initial-password", createPasswordBody("initialsecret", false, nil), 409)
	for _, table := range []string{"accounts", "jobs", "idempotency", "audit", "panel_credentials"} {
		var stored string
		if err := f.store.DB.QueryRowContext(f.ctx, `SELECT COALESCE(jsonb_agg(to_jsonb(r)),'[]'::jsonb)::text FROM `+table+` r`).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(stored, testPanelPassword) || table != "panel_credentials" && strings.Contains(stored, encoded) {
			t.Fatal("secret escaped credential storage", table)
		}
	}
	worker := f.worker(func(r *http.Request) (*http.Response, error) {
		raw, err := io.ReadAll(r.Body)
		if err != nil || strings.Contains(string(raw), testPanelPassword) || strings.Contains(string(raw), encoded) || strings.Contains(string(raw), `"password"`) {
			t.Fatal("initial panel password entered queued native payload")
		}
		return integrationAgentResponse(200, `{"status":"applied"}`)
	})
	f.step(worker)
	login := panelLoginRequest(f, "initialsecret", testPanelPassword)
	integrationStatus(t, login, 200)
	session := integrationJSON[browserIntegrationSession](t, login)
	if session.Hosting == nil || session.Hosting.ID != aid || strings.Contains(login.Body.String(), testPanelPassword) || strings.Contains(login.Body.String(), encoded) {
		t.Fatal("initial password login did not produce isolated tenant session")
	}
}

func TestIntegrationCreatePasswordInvalidInputAndCaseFoldedFingerprints(t *testing.T) {
	f := newIntegrationFixture(t)
	for i, value := range []any{nil, false, 42, []string{"secret"}, "", strings.Repeat("a", 15), strings.Repeat("a", 129), "Has spaces password!123", "Line-break-secret!123\n", "Unicode-password-é123"} {
		body := createPasswordBody("initialinvalid", true, value)
		w := f.request(f.admin, "POST", "/api/v1/hosting-accounts", f.root, fmt.Sprintf("create-invalid-password-%d", i), body, 400)
		if strings.Contains(w.Body.String(), "Has spaces") || strings.Contains(w.Body.String(), "Line-break-secret") || strings.Contains(w.Body.String(), "Unicode-password") {
			t.Fatal("invalid password echoed in error")
		}
	}
	body := createPasswordBody("initialinvalid", true, testPanelPassword)
	for i, raw := range []string{
		strings.TrimSuffix(body, "}") + `,"password":null}`,
		strings.TrimSuffix(body, "}") + `,"PASSWORD":"` + testPanelNewPassword + `"}`,
		strings.TrimSuffix(body, "}") + `,"unknown":"` + testPanelNewPassword + `"}`,
	} {
		f.request(f.admin, "POST", "/api/v1/hosting-accounts", f.root, fmt.Sprintf("create-unknown-password-%d", i), raw, 400)
	}
	if f.count(`SELECT count(*) FROM accounts`) != 0 || f.count(`SELECT count(*) FROM jobs`) != 0 || f.count(`SELECT count(*) FROM panel_credentials`) != 0 || f.count(`SELECT count(*) FROM idempotency`) != 0 {
		t.Fatal("invalid password requests persisted state")
	}
	for i, key := range []string{`PASSWORD`, `pa\u0073sword`, `paſſword`} {
		body := strings.Replace(createPasswordBody(fmt.Sprintf("initialcase%d", i), true, testPanelPassword), `"password"`, `"`+key+`"`, 1)
		requestKey := fmt.Sprintf("create-case-password-%d", i)
		f.request(f.admin, "POST", "/api/v1/hosting-accounts", f.root, requestKey, body, 202)
		var fingerprint string
		if err := f.store.DB.QueryRowContext(f.ctx, `SELECT fingerprint FROM idempotency WHERE request_key=$1`, requestKey).Scan(&fingerprint); err != nil || fingerprint != createPasswordFingerprint(f.root, body) {
			t.Fatal("case/escaped password bypassed sensitive fingerprint", err)
		}
	}
}

func TestIntegrationCreatePasswordAuthorizationAndCookieHMAC(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, _ := f.create("initialbound")
	f.step(f.successWorker())
	body := createPasswordBody("initialcookie", true, testPanelPassword)
	f.request(f.admin, "POST", "/api/v1/hosting-accounts", "", "create-pw-noauth", body, 401)
	f.request(f.admin, "POST", "/api/v1/hosting-accounts", f.key([]string{"hosting.read"}, ""), "create-pw-reader", body, 403)
	bound := f.key([]string{"hosting.read"}, aid)
	f.exec(`UPDATE api_keys SET scopes='["*"]' WHERE secret_hash=$1`, hash(bound))
	f.request(f.admin, "POST", "/api/v1/hosting-accounts", bound, "create-pw-bound", body, 403)
	f.request(f.user, "POST", "/api/v1/hosting-accounts", bound, "create-pw-user", body, 404)
	creator := f.key([]string{"hosting.create", "panel.login"}, "")
	f.request(f.user, "POST", "/api/v1/hosting-accounts", creator, "create-pw-global-user", body, 403)
	cookie, session := browserIntegrationLogin(t, f, creator)
	for _, tc := range []struct{ origin, csrf string }{{browserAdminOrigin, ""}, {browserAdminOrigin, "wrong"}, {"", session.CSRF}, {browserUserOrigin, session.CSRF}} {
		w := browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+"/api/v1/hosting-accounts", tc.origin, tc.csrf, body, cookie)
		integrationStatus(t, w, 403)
		assertPlanProblem(t, w, "csrf_failed")
	}
	w := browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+"/api/v1/hosting-accounts", browserAdminOrigin, session.CSRF, body, cookie)
	integrationStatus(t, w, 202)
	var fingerprint string
	if err := f.store.DB.QueryRowContext(f.ctx, `SELECT fingerprint FROM idempotency WHERE request_key='browser-integration-mutation'`).Scan(&fingerprint); err != nil || fingerprint != createPasswordFingerprint(cookie.Value, body) {
		t.Fatal("cookie creation fingerprint did not use cookie credential", err)
	}
}

func TestIntegrationCreatePasswordTransactionRollback(t *testing.T) {
	for _, table := range []string{"panel_credentials", "jobs", "idempotency", "audit"} {
		t.Run(table, func(t *testing.T) {
			f := newIntegrationFixture(t)
			f.exec(`CREATE FUNCTION reject_initial_password_create() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'initial create fixture failure'; END $$`)
			f.exec(`CREATE TRIGGER reject_initial_password_create BEFORE INSERT ON ` + table + ` FOR EACH ROW EXECUTE FUNCTION reject_initial_password_create()`)
			body := createPasswordBody("initialrollback", true, testPanelPassword)
			f.request(f.admin, "POST", "/api/v1/hosting-accounts", f.root, "create-pw-atomic-rollback", body, 500)
			if f.count(`SELECT count(*) FROM accounts`) != 0 || f.count(`SELECT count(*) FROM panel_credentials`) != 0 || f.count(`SELECT count(*) FROM jobs`) != 0 || f.count(`SELECT count(*) FROM idempotency`) != 0 || f.count(`SELECT count(*) FROM hosting_domains`) != 0 {
				t.Fatal("failed create retained account/credential/domain/job/replay state")
			}
			f.exec(`DROP TRIGGER reject_initial_password_create ON ` + table)
			f.request(f.admin, "POST", "/api/v1/hosting-accounts", f.root, "create-pw-atomic-rollback", body, 202)
			if f.count(`SELECT count(*) FROM panel_credentials WHERE enabled AND revision=1`) != 1 {
				t.Fatal("retry did not initialize exactly one credential")
			}
		})
	}
}
