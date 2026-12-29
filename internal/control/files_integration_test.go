package control

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func (f *integrationFixture) fileServer(call func(map[string]string) (int, string)) {
	client := &http.Client{Transport: integrationTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/v1/files" || r.Method != "POST" {
			f.t.Fatal("unsafe agent endpoint", r.URL)
		}
		raw, e := io.ReadAll(r.Body)
		if e != nil {
			f.t.Fatal(e)
		}
		var payload map[string]string
		if json.Unmarshal(raw, &payload) != nil {
			f.t.Fatal("bad payload")
		}
		status, body := call(payload)
		return integrationAgentResponse(status, body)
	})}
	f.admin = (&Server{Store: f.store, Role: "admin", AgentClient: client}).Handler()
	f.user = (&Server{Store: f.store, Role: "user", AgentClient: client}).Handler()
}
func TestIntegrationFileAuthorizationLifecycleAndAudit(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, _ := f.create("filesone")
	bid, _ := f.create("filestwo")
	f.step(f.successWorker())
	f.step(f.successWorker())
	calls := 0
	f.fileServer(func(p map[string]string) (int, string) {
		calls++
		if p["username"] != "filesone" {
			t.Fatal("wrong account", p)
		}
		if p["operation"] == "list" {
			return 200, `{"area":"public_html","path":"","data":[],"limits":{"filesystem_quota":false}}`
		}
		if p["operation"] == "write" {
			return 200, `{"status":"written","size":2,"sha256":"` + hash("ok") + `"}`
		}
		return 409, `{"code":"conflict","error":"/etc/private-secret MUST NOT LEAK"}`
	})
	endpoint := "/api/v1/hosting-accounts/" + aid + "/files"
	reader := f.key([]string{"hosting.read", "hosting.files.read"}, aid)
	writer := f.key([]string{"hosting.read", "hosting.files.read", "hosting.files.write"}, aid)
	metadata := f.key([]string{"hosting.read"}, aid)
	other := f.key([]string{"hosting.files.read"}, bid)
	body := `{"area":"public_html","path":"index.html","content_base64":"b2s="}`
	f.request(f.user, "GET", endpoint+"?area=public_html", metadata, "", "", 403)
	f.request(f.user, "GET", endpoint+"?area=public_html", other, "", "", 404)
	f.request(f.user, "GET", endpoint+"?area=public_html", reader, "", "", 200)
	f.request(f.user, "PUT", endpoint+"/content", reader, "", body, 403)
	f.request(f.user, "PUT", endpoint+"/content", writer, "", body, 200)
	f.request(f.user, "PUT", endpoint+"/content", writer, "", `{"area":"public_html","path":"index.html","username":"filestwo"}`, 400)
	f.request(f.user, "GET", endpoint+"?area=public_html&area=private", reader, "", "", 400)
	var auditCount int
	if e := f.store.DB.QueryRowContext(f.ctx, `SELECT count(*) FROM audit WHERE account_id=$1 AND action='files.write'`, aid).Scan(&auditCount); e != nil || auditCount != 1 {
		t.Fatal(auditCount, e)
	}
	f.request(f.user, "PUT", endpoint+"/content", writer, "", `{"area":"tmp","path":"recovery.txt","content_base64":"b2s="}`, 200)
	f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/suspend", f.root, "files-suspend-test", `{"reason":"billing_suspended"}`, 202)
	before := calls
	f.request(f.user, "PUT", endpoint+"/content", writer, "", body, 409)
	if calls != before {
		t.Fatal("active job reached file helper")
	}
	f.step(f.successWorker())
	f.request(f.user, "PUT", endpoint+"/content", writer, "", body, 200)
	failure := f.request(f.user, "DELETE", endpoint+"?area=public_html&path=index.html&expected_sha256="+hash("ok"), writer, "", "", 409)
	if strings.Contains(failure.Body.String(), "private-secret") {
		t.Fatal("agent error exposed")
	}
}
func TestIntegrationUserFileScopeSnapshotAndLiveNarrowing(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, _ := f.create("filesuser")
	f.step(f.successWorker())
	f.fileServer(func(p map[string]string) (int, string) {
		return 200, `{"area":"public_html","path":"","data":[],"limits":{}}`
	})
	issuer := f.key([]string{"hosting.autologin", "hosting.files.read"}, "")
	issued := f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/login-links", issuer, "", `{}`, 201)
	token := integrationJSON[map[string]any](t, issued)["login_token"].(string)
	exchange := browserIntegrationRequest(f.user, "POST", browserUserOrigin+"/api/v1/browser/exchange", browserUserOrigin, "", browserIntegrationPayload("token", token), nil)
	session := browserIntegrationSessionBody(t, exchange, "user")
	cookie := browserIntegrationCookie(t, exchange, "user", false)
	if !hasScope(session.Scopes, "hosting.files.read") || hasScope(session.Scopes, "hosting.files.write") || hasScope(session.Scopes, "*") {
		t.Fatal(session.Scopes)
	}
	endpoint := browserUserOrigin + "/api/v1/hosting-accounts/" + aid + "/files?area=public_html"
	integrationStatus(t, browserIntegrationRequest(f.user, "GET", endpoint, "", "", "", cookie), 200)
	integrationStatus(t, browserIntegrationRequest(f.user, "PUT", browserUserOrigin+"/api/v1/hosting-accounts/"+aid+"/files/content", browserUserOrigin, session.CSRF, `{"area":"public_html","path":"a","content_base64":""}`, cookie), 403)
	if _, e := f.store.DB.ExecContext(f.ctx, `UPDATE api_keys SET scopes='["hosting.autologin"]' WHERE secret_hash=$1`, hash(issuer)); e != nil {
		t.Fatal(e)
	}
	integrationStatus(t, browserIntegrationRequest(f.user, "GET", endpoint, "", "", "", cookie), 403)
	if _, e := f.store.DB.ExecContext(f.ctx, `UPDATE api_keys SET scopes='["hosting.autologin","hosting.files.read","hosting.files.write"]' WHERE secret_hash=$1`, hash(issuer)); e != nil {
		t.Fatal(e)
	}
	current := browserIntegrationRequest(f.user, "GET", browserUserOrigin+"/api/v1/browser/session", "", "", "", cookie)
	scopes := browserIntegrationSessionBody(t, current, "user").Scopes
	if hasScope(scopes, "hosting.files.write") {
		t.Fatal("live scope expansion escalated old session")
	}
}
func TestUserFileScopesNeverGrantWildcard(t *testing.T) {
	if got := userFileScopes([]string{"*"}, []string{"*"}); len(got) != 1 {
		t.Fatal(got)
	}
	if got := userFileScopes([]string{"hosting.files.read"}, []string{"hosting.files.write"}); len(got) != 1 {
		t.Fatal(got)
	}
}

func TestIntegrationFileCookieCSRFAndLegacyScopeSnapshot(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, _ := f.create("filecookie")
	f.step(f.successWorker())
	f.fileServer(func(map[string]string) (int, string) {
		return 200, `{"status":"written","size":2,"sha256":"` + hash("ok") + `"}`
	})
	issuer := f.key([]string{"hosting.autologin", "hosting.files.read", "hosting.files.write"}, "")
	mint := func() string {
		w := f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/login-links", issuer, "", `{}`, 201)
		return integrationJSON[map[string]any](t, w)["login_token"].(string)
	}
	exchange := browserIntegrationRequest(f.user, "POST", browserUserOrigin+"/api/v1/browser/exchange", browserUserOrigin, "", browserIntegrationPayload("token", mint()), nil)
	state := browserIntegrationSessionBody(t, exchange, "user")
	cookie := browserIntegrationCookie(t, exchange, "user", false)
	target := browserUserOrigin + "/api/v1/hosting-accounts/" + aid + "/files/content"
	body := `{"area":"public_html","path":"index.html","content_base64":"b2s="}`
	integrationStatus(t, browserIntegrationRequest(f.user, "PUT", target, browserUserOrigin, "", body, cookie), 403)
	integrationStatus(t, browserIntegrationRequest(f.user, "PUT", target, browserAdminOrigin, state.CSRF, body, cookie), 403)
	integrationStatus(t, browserIntegrationRequest(f.user, "PUT", target, browserUserOrigin, state.CSRF, body, cookie), 200)
	legacy := f.request(f.user, "POST", "/api/v1/sessions/exchange", "", "", browserIntegrationPayload("token", mint()), 201)
	access := integrationJSON[map[string]any](t, legacy)["access_token"].(string)
	f.request(f.user, "PUT", "/api/v1/hosting-accounts/"+aid+"/files/content", access, "", body, 200)
	if _, e := f.store.DB.ExecContext(f.ctx, `UPDATE api_keys SET scopes='["hosting.autologin","hosting.files.read"]' WHERE secret_hash=$1`, hash(issuer)); e != nil {
		t.Fatal(e)
	}
	f.request(f.user, "PUT", "/api/v1/hosting-accounts/"+aid+"/files/content", access, "", body, 403)
}

func TestFileResponseRejectsCorruptContentOrHash(t *testing.T) {
	in := fileRequest{Area: "public_html", Path: "index.html", Content: "b2s="}
	if validFileResponse([]byte(`{"status":"written","size":2,"sha256":"`+hash("wrong")+`"}`), "write", in) {
		t.Fatal("accepted wrong write digest")
	}
	if validFileResponse([]byte(`{"area":"public_html","path":"index.html","size":2,"content_base64":"b2s=","sha256":"`+hash("wrong")+`"}`), "read", in) {
		t.Fatal("accepted corrupt read digest")
	}
}
