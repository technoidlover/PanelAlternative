package control

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAdminKeyQuery(t *testing.T) {
	q, e := parseAdminKeyQuery("")
	if e != nil || q.Page != 1 || q.PerPage != 25 || q.Status != "all" {
		t.Fatal(q, e)
	}
	for _, raw := range []string{"page=0", "page=1000001", "page=%2B1", "page=", "per_page=101", "per_page=1e2", "q=%FF", "q=%00", "q=" + strings.Repeat("界", 101), "q=x&q=y", "status=", "status=ACTIVE", "unknown=1", "q=%ZZ"} {
		if _, e := parseAdminKeyQuery(raw); e == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	if _, e := parseAdminKeyQuery("q=" + strings.Repeat("界", 100) + "&per_page=100&page=1000000&status=expired"); e != nil {
		t.Fatal(e)
	}
}
func TestAdminKeyValidationAndVersion(t *testing.T) {
	p := principal{Scopes: []string{"*"}}
	base := updateAdminKeyInput{Name: "Operations", Scopes: []string{"hosting.read"}, CIDRs: []string{"127.0.0.1/32"}}
	if e := validateAdminKeyInput(base, p, false); e != nil {
		t.Fatal(e)
	}
	for _, change := range []func(*updateAdminKeyInput){func(i *updateAdminKeyInput) { i.Name = "a\n" }, func(i *updateAdminKeyInput) { i.Name = strings.Repeat("界", 34) }, func(i *updateAdminKeyInput) { i.Name = " " }, func(i *updateAdminKeyInput) { i.Scopes = []string{"hosting.read", "hosting.read"} }, func(i *updateAdminKeyInput) { i.Scopes = []string{"made.up"} }, func(i *updateAdminKeyInput) { i.CIDRs = []string{"127.0.0.1"} }, func(i *updateAdminKeyInput) { x := time.Now().Add(-time.Minute); i.ExpiresAt = &x }} {
		v := base
		change(&v)
		if validateAdminKeyInput(v, p, false) == nil {
			t.Fatalf("accepted %+v", v)
		}
	}
	if validateAdminKeyInput(base, principal{Scopes: []string{"keys.manage"}}, false) == nil {
		t.Fatal("scope escalation")
	}
	bound := base
	bound.Scopes = []string{"keys.manage"}
	if validateAdminKeyInput(bound, p, true) == nil {
		t.Fatal("bound escalation")
	}
	a := adminKeyMetadata{ID: "key_1", Name: "a", Scopes: []string{"hosting.read", "plans.read"}, CIDRs: []string{"::1/128", "127.0.0.1/32"}, CreatedAt: time.Now().UTC()}
	v := adminKeyVersion(a)
	if len(v) != 64 {
		t.Fatal(v)
	}
	b := a
	b.Status = "expired"
	b.Scopes = []string{"plans.read", "hosting.read"}
	if adminKeyVersion(b) != v {
		t.Fatal("status or array order changed version")
	}
	b.Name = "b"
	if adminKeyVersion(b) == v {
		t.Fatal("name ignored")
	}
	b.Name = a.Name
	if adminKeyVersion(b) != v {
		t.Fatal("ABA content validator changed")
	}
	aid := "host_1"
	b.AccountID = &aid
	if adminKeyVersion(b) == v {
		t.Fatal("binding ignored")
	}
}
func TestAdminKeyHandlerBoundary(t *testing.T) {
	for _, role := range []string{"user", "admin"} {
		for _, p := range []principal{{Scopes: []string{"hosting.read"}}, {AccountID: "host_1", Scopes: []string{"*"}}} {
			s := &Server{Role: role}
			r := httptest.NewRequest("GET", "/api/v1/admin/api-keys", nil)
			r = r.WithContext(context.WithValue(r.Context(), principalContext{}, p))
			w := httptest.NewRecorder()
			s.adminKeys(w, r)
			if w.Code != 403 {
				t.Fatal(w.Code)
			}
		}
	}
}

// Mount just this batch's handlers with the real auth/CSRF middleware so these
// SQL tests run independently of the parent's route-registration work.
func adminKeyTestHandler(f *integrationFixture) http.Handler {
	s := &Server{Store: f.store, Role: "admin"}
	m := http.NewServeMux()
	m.HandleFunc("GET /api/v1/admin/api-keys", require("keys.manage", s.adminKeys))
	m.HandleFunc("PATCH /api/v1/admin/api-keys/{id}", require("keys.manage", s.updateAdminKey))
	return s.authorize(m)
}
func TestIntegrationAdminKeysLifecycleAndConcurrency(t *testing.T) {
	f := newIntegrationFixture(t)
	h := adminKeyTestHandler(f)
	f.exec(`INSERT INTO api_keys(id,name,secret_hash,scopes,cidrs) VALUES('key_target','Target',$1,'["hosting.read","plans.read"]','["127.0.0.1/32"]'),('keyXhidden','Hidden',$2,'["hosting.read"]','["127.0.0.1/32"]'),('admkey_hidden','Private',$3,'["*"]','["127.0.0.1/32"]')`, hash("target-secret"), hash("hidden-secret"), hash("private-secret"))
	list := func() adminKeyMetadata {
		w := f.request(h, "GET", "/api/v1/admin/api-keys", f.root, "", "", 200)
		raw := w.Body.String()
		if strings.Contains(raw, "secret") || strings.Contains(raw, "bootstrap") || strings.Contains(raw, "Hidden") || strings.Contains(raw, "Private") {
			t.Fatal(raw)
		}
		var out struct {
			Data []adminKeyMetadata `json:"data"`
		}
		if e := json.Unmarshal(w.Body.Bytes(), &out); e != nil || len(out.Data) != 1 {
			t.Fatal(raw, e)
		}
		return out.Data[0]
	}
	k := list()
	body := func(name, version string) string {
		return fmt.Sprintf(`{"name":%q,"scopes":["hosting.read"],"cidrs":["127.0.0.1/32"],"expires_at":null,"expected_version":%q}`, name, version)
	}
	f.request(f.admin, "GET", "/api/v1/plans", "target-secret", "", "", 200)
	f.request(h, "PATCH", "/api/v1/admin/api-keys/key_target", f.root, "", body("Changed", k.Version), 200)
	f.request(f.admin, "GET", "/api/v1/plans", "target-secret", "", "", 403)
	f.request(h, "PATCH", "/api/v1/admin/api-keys/key_target", f.root, "", body("Stale", k.Version), 409)
	k = list()
	var wg sync.WaitGroup
	results := make(chan int, 2)
	for _, name := range []string{"First", "Second"} {
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			w := integrationRequest(h, "PATCH", "/api/v1/admin/api-keys/key_target", f.root, "", body(name, k.Version), "127.0.0.1:12345")
			results <- w.Code
		}(name)
	}
	wg.Wait()
	close(results)
	counts := map[int]int{}
	for c := range results {
		counts[c]++
	}
	if counts[200] != 1 || counts[409] != 1 {
		t.Fatal(counts)
	}
	k = list()
	in := updateAdminKeyInput{Name: k.Name, Scopes: []string{"hosting.read"}, CIDRs: []string{"192.0.2.0/24"}, ExpectedVersion: k.Version}
	raw, _ := json.Marshal(in)
	f.request(h, "PATCH", "/api/v1/admin/api-keys/key_target", f.root, "", string(raw), 200)
	f.request(f.admin, "GET", "/api/v1/me", "target-secret", "", "", 403)
	f.exec(`UPDATE api_keys SET expires_at=now()-interval '1 hour' WHERE id='key_target'`)
	k = list()
	if k.Status != "expired" {
		t.Fatal(k)
	}
	f.request(h, "PATCH", "/api/v1/admin/api-keys/key_target", f.root, "", body("Renewed", k.Version), 200)
	f.request(f.admin, "GET", "/api/v1/me", "target-secret", "", "", 200)
	f.request(f.admin, "DELETE", "/api/v1/api-keys/key_target", f.root, "", "", 204)
	k = list()
	if k.Status != "revoked" {
		t.Fatal(k)
	}
	f.request(h, "PATCH", "/api/v1/admin/api-keys/key_target", f.root, "", body("Forbidden", k.Version), 409)
	f.request(f.admin, "GET", "/api/v1/me", "target-secret", "", "", 401)
	if n := f.count(`SELECT count(*) FROM audit WHERE action='key.update:key_target'`); n != 4 {
		t.Fatalf("audit count %d", n)
	}
}
func TestIntegrationAdminKeysAuthorizationAndFilters(t *testing.T) {
	f := newIntegrationFixture(t)
	h := adminKeyTestHandler(f)
	f.exec(`INSERT INTO api_keys(id,name,secret_hash,scopes,cidrs) VALUES('key_limited','Limited',$1,'["keys.manage"]','["127.0.0.1/32"]'),('key_read','Read',$2,'["hosting.read"]','["127.0.0.1/32"]')`, hash("limited"), hash("read"))
	f.request(h, "GET", "/api/v1/admin/api-keys", "read", "", "", 403)
	f.request(f.user, "GET", "/api/v1/me", f.root, "", "", 403)
	w := f.request(h, "GET", "/api/v1/admin/api-keys?q=Limited&status=active&per_page=1", f.root, "", "", 200)
	var out struct {
		Data []adminKeyMetadata `json:"data"`
	}
	json.Unmarshal(w.Body.Bytes(), &out)
	if len(out.Data) != 1 {
		t.Fatal(w.Body.String())
	}
	k := out.Data[0]
	in := updateAdminKeyInput{Name: "Escalate", Scopes: []string{"*"}, CIDRs: []string{"127.0.0.1/32"}, ExpectedVersion: k.Version}
	raw, _ := json.Marshal(in)
	f.request(h, "PATCH", "/api/v1/admin/api-keys/key_limited", f.root, "", string(raw), 200)
	f.request(h, "PATCH", "/api/v1/admin/api-keys/key_limited", "limited", "", string(raw), 400)
	for _, id := range []string{"bootstrap", "boot_aaaaaaaaaaaaaaaaaaaaaaaa", "admkey_private"} {
		f.request(h, "PATCH", "/api/v1/admin/api-keys/"+id, f.root, "", string(raw), 400)
	}
	f.request(h, "GET", "/api/v1/admin/api-keys?per_page=101", f.root, "", "", 400)
}

func TestIntegrationAdminKeysBrowserCSRFAndRole(t *testing.T) {
	f := newIntegrationFixture(t)
	cookie, session := browserIntegrationLogin(t, f, f.root)
	endpoint := browserAdminOrigin + "/api/v1/admin/api-keys"
	integrationStatus(t, browserIntegrationRequest(f.admin, "GET", endpoint, browserAdminOrigin, "", "", cookie), 200)
	createBody := `{"name":"Browser token","scopes":["hosting.read"],"cidrs":["127.0.0.1/32"],"expires_at":null}`
	integrationStatus(t, browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+"/api/v1/api-keys", browserAdminOrigin, "", createBody, cookie), 403)
	created := browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+"/api/v1/api-keys", browserAdminOrigin, session.CSRF, createBody, cookie)
	integrationStatus(t, created, 201)
	id := integrationJSON[map[string]string](t, created)["id"]
	listed := browserIntegrationRequest(f.admin, "GET", endpoint, browserAdminOrigin, "", "", cookie)
	var out struct {
		Data []adminKeyMetadata `json:"data"`
	}
	if e := json.Unmarshal(listed.Body.Bytes(), &out); e != nil || len(out.Data) != 1 {
		t.Fatal(listed.Body.String(), e)
	}
	k := out.Data[0]
	body := fmt.Sprintf(`{"name":"Updated","scopes":["hosting.read"],"cidrs":["127.0.0.1/32"],"expires_at":null,"expected_version":%q}`, k.Version)
	integrationStatus(t, browserIntegrationRequest(f.admin, "PATCH", endpoint+"/"+id, browserAdminOrigin, "", body, cookie), 403)
	integrationStatus(t, browserIntegrationRequest(f.admin, "PATCH", endpoint+"/"+id, "https://attacker.test", session.CSRF, body, cookie), 403)
	integrationStatus(t, browserIntegrationRequest(f.admin, "PATCH", endpoint+"/"+id, browserAdminOrigin, session.CSRF, body, cookie), 200)
	integrationStatus(t, browserIntegrationRequest(f.admin, "DELETE", browserAdminOrigin+"/api/v1/api-keys/"+id, browserAdminOrigin, session.CSRF, "", cookie), 204)
	limited := f.key([]string{"panel.login", "hosting.read"}, "")
	limitedCookie, _ := browserIntegrationLogin(t, f, limited)
	integrationStatus(t, browserIntegrationRequest(f.admin, "GET", endpoint, browserAdminOrigin, "", "", limitedCookie), 403)
	account, _ := f.create("keytenant")
	bound := f.key([]string{"hosting.read"}, account)
	f.exec(`UPDATE api_keys SET scopes='["*"]' WHERE secret_hash=$1`, hash(bound))
	f.request(f.admin, "GET", "/api/v1/admin/api-keys", bound, "", "", 403)
	f.request(f.admin, "PATCH", "/api/v1/admin/api-keys/"+id, bound, "", body, 403)
	f.request(f.user, "GET", "/api/v1/admin/api-keys", bound, "", "", 404)
}

func TestIntegrationAdminKeysLiveSourceAndBoundScopes(t *testing.T) {
	f := newIntegrationFixture(t)
	token := f.key([]string{"panel.login", "hosting.read", "plans.read"}, "")
	cookie, _ := browserIntegrationLogin(t, f, token)
	limited := f.key([]string{"keys.manage"}, "")
	endpoint := "/api/v1/admin/api-keys"
	getKey := func(token string) adminKeyMetadata {
		w := f.request(f.admin, "GET", endpoint, f.root, "", "", 200)
		var out struct {
			Data []adminKeyMetadata `json:"data"`
		}
		if e := json.Unmarshal(w.Body.Bytes(), &out); e != nil {
			t.Fatal(e)
		}
		var id string
		if e := f.store.DB.QueryRowContext(f.ctx, `SELECT id FROM api_keys WHERE secret_hash=$1`, hash(token)).Scan(&id); e != nil {
			t.Fatal(e)
		}
		for _, k := range out.Data {
			if k.ID == id {
				return k
			}
		}
		t.Fatal("key absent")
		return adminKeyMetadata{}
	}
	target := getKey(token)
	change := func(k adminKeyMetadata, scopes, cidrs []string, actor string, status int) adminKeyMetadata {
		input := updateAdminKeyInput{Name: k.Name, Scopes: scopes, CIDRs: cidrs, ExpectedVersion: k.Version}
		raw, _ := json.Marshal(input)
		w := f.request(f.admin, "PATCH", endpoint+"/"+k.ID, actor, "", string(raw), status)
		if status != 200 {
			return k
		}
		return integrationJSON[adminKeyMetadata](t, w)
	}
	// keys.manage alone cannot delegate another principal's plans.read capability.
	change(target, []string{"plans.read"}, target.CIDRs, limited, 403)
	integrationStatus(t, browserIntegrationRequest(f.admin, "GET", browserAdminOrigin+"/api/v1/plans", browserAdminOrigin, "", "", cookie), 200)
	target = change(target, []string{"panel.login", "hosting.read"}, target.CIDRs, f.root, 200)
	integrationStatus(t, browserIntegrationRequest(f.admin, "GET", browserAdminOrigin+"/api/v1/plans", browserAdminOrigin, "", "", cookie), 403)
	target = change(target, target.Scopes, []string{"192.0.2.0/24"}, f.root, 200)
	integrationStatus(t, browserIntegrationRequest(f.admin, "GET", browserAdminOrigin+"/api/v1/me", browserAdminOrigin, "", "", cookie), 403)
	target = change(target, target.Scopes, []string{"127.0.0.1/32"}, f.root, 200)
	integrationStatus(t, browserIntegrationRequest(f.admin, "GET", browserAdminOrigin+"/api/v1/me", browserAdminOrigin, "", "", cookie), 200)
	f.request(f.admin, "DELETE", "/api/v1/api-keys/"+target.ID, f.root, "", "", 204)
	integrationStatus(t, browserIntegrationRequest(f.admin, "GET", browserAdminOrigin+"/api/v1/me", browserAdminOrigin, "", "", cookie), 401)
	account, _ := f.create("boundtoken")
	boundToken := f.key([]string{"hosting.read"}, account)
	bound := getKey(boundToken)
	change(bound, []string{"plans.read"}, bound.CIDRs, f.root, 400)
	changed := change(bound, []string{"hosting.read", "hosting.runtime"}, bound.CIDRs, f.root, 200)
	if changed.AccountID == nil || *changed.AccountID != account {
		t.Fatal("binding changed")
	}
	// Account binding is immutable even when the supplied value equals the old one.
	raw := fmt.Sprintf(`{"name":"Immutable","scopes":["hosting.read"],"cidrs":["127.0.0.1/32"],"expires_at":null,"expected_version":%q,"account_id":%q}`, changed.Version, account)
	f.request(f.admin, "PATCH", endpoint+"/"+changed.ID, f.root, "", raw, 400)
}
