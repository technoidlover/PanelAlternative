package control

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hostingnative/internal/extensions"
)

func TestExtensionGatewaySelectorBoundary(t *testing.T) {
	for _, tc := range []struct{ operation, query string }{{"get_account", "account_id=../../etc/passwd"}, {"get_account", "account_id=host_" + strings.Repeat("a", 24) + "&account_id=host_" + strings.Repeat("b", 24)}, {"get_job", "job_id=bad"}, {"list_accounts", "url=https://attacker.test"}, {"list_plans", "account_id=host_" + strings.Repeat("a", 24)}} {
		op, _ := extensions.Lookup(tc.operation)
		if _, _, _, e := gatewayTarget(op, tc.query); e == nil {
			t.Fatal("invalid selector accepted", tc)
		}
	}
	op, _ := extensions.Lookup("change_plan")
	path, query, aid, e := gatewayTarget(op, "account_id=host_"+strings.Repeat("a", 24))
	if e != nil || query != "" || aid == "" || path != "/api/v1/hosting-accounts/"+aid+"/change-plan" {
		t.Fatal(path, query, aid, e)
	}
}

func TestDeveloperCatalogAndOpenAPIDocumentBoundaries(t *testing.T) {
	s := &Server{Role: "admin"}
	for _, fn := range []http.HandlerFunc{s.adminDeveloperCatalog, s.adminDeveloperOpenAPI} {
		r := httptest.NewRequest("GET", "/api/v1/admin/developer/catalog", nil)
		r = r.WithContext(context.WithValue(r.Context(), principalContext{}, principal{Scopes: []string{"server.read"}}))
		w := httptest.NewRecorder()
		fn(w, r)
		if w.Code != 200 || !json.Valid(w.Body.Bytes()) || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(w.Code, w.Body.String())
		}
		r = r.WithContext(context.WithValue(r.Context(), principalContext{}, principal{AccountID: "host_bound", Scopes: []string{"*"}}))
		w = httptest.NewRecorder()
		fn(w, r)
		if w.Code != 403 {
			t.Fatal("bound developer access accepted")
		}
	}
	r := httptest.NewRequest("GET", "/api/v1/admin/developer/openapi", nil)
	r = r.WithContext(context.WithValue(r.Context(), principalContext{}, principal{Scopes: []string{"server.read"}}))
	w := httptest.NewRecorder()
	s.adminDeveloperOpenAPI(w, r)
	var doc struct {
		OpenAPI string                    `json:"openapi"`
		Paths   map[string]map[string]any `json:"paths"`
	}
	if json.Unmarshal(w.Body.Bytes(), &doc) != nil || doc.OpenAPI != "3.1.0" {
		t.Fatal("invalid spec")
	}
	for _, op := range extensions.Operations {
		if _, ok := doc.Paths[op.Path][strings.ToLower(op.Method)]; !ok {
			t.Fatal("operation missing from OpenAPI", op.ID)
		}
	}
}
func TestExtensionGatewayRequiresActualGlobalAPIKey(t *testing.T) {
	for _, p := range []principal{{Browser: true, Scopes: []string{"*"}}, {Session: true, Scopes: []string{"*"}}, {AccountID: "host_x", Scopes: []string{"*"}}, {Scopes: []string{"plans.read"}}} {
		r := httptest.NewRequest("GET", "/api/v1/extensions/billing-test/gateway/list_accounts", nil)
		r.SetPathValue("plugin_id", "billing-test")
		r.SetPathValue("operation", "list_accounts")
		r = r.WithContext(context.WithValue(r.Context(), principalContext{}, p))
		w := httptest.NewRecorder()
		(&Server{Role: "admin"}).extensionGateway(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("dispatched without admission") }))(w, r)
		if w.Code != 403 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}
func TestIntegrationExtensionGatewayAdmissionReplayAndAudit(t *testing.T) {
	f := newIntegrationFixture(t)
	enabled := true
	plugin := extensions.Plugin{Manifest: extensions.Manifest{ID: "billing-test", Name: "Billing test", Version: "1.0.0", Description: "Fixture", Operations: []string{"list_accounts", "create_account", "get_job"}}, Enabled: true, Version: strings.Repeat("a", 64), CreatedAt: time.Now(), UpdatedAt: time.Now()}
	s := &Server{Store: f.store, Role: "admin", AgentClient: &http.Client{Transport: integrationTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/v1/extensions/list" {
			t.Fatal("unexpected node operation", r.URL.Path)
		}
		plugin.Enabled = enabled
		b, _ := json.Marshal(map[string]any{"data": []extensions.Plugin{plugin}, "operations": extensions.Operations})
		return integrationAgentResponse(200, string(b))
	})}}
	h := s.Handler()
	read := f.key([]string{"hosting.read"}, "")
	f.request(h, "GET", "/api/v1/extensions/billing-test/gateway/list_accounts", read, "", "", 200)
	f.request(h, "GET", "/api/v1/extensions/billing-test/gateway/list_plans", f.root, "", "", 403)
	f.request(h, "POST", "/api/v1/extensions/billing-test/gateway/create_account", read, "gateway-create-denied01", `{}`, 403)
	enabled = false
	f.request(h, "GET", "/api/v1/extensions/billing-test/gateway/list_accounts", read, "", "", 403)
	enabled = true
	body := `{"username":"gatewayone","email":"fixture@example.test","hostname":"gatewayone.example.test","plan_name":"basic"}`
	first := f.request(h, "POST", "/api/v1/extensions/billing-test/gateway/create_account", f.root, "gateway-create-0001", body, 202)
	replay := f.request(h, "POST", "/api/v1/extensions/billing-test/gateway/create_account", f.root, "gateway-create-0001", body, 202)
	firstResult := integrationJSON[map[string]string](t, first)
	replayResult := integrationJSON[map[string]string](t, replay)
	if firstResult["account_id"] == "" || firstResult["job_id"] == "" || replayResult["account_id"] != "" && firstResult["account_id"] != replayResult["account_id"] || firstResult["job_id"] != replayResult["job_id"] || first.Header().Get("X-Hosting-Extension") != "billing-test" {
		t.Fatalf("gateway receipt mismatch: first=%v replay=%v extension=%q", firstResult, replayResult, first.Header().Get("X-Hosting-Extension"))
	}
	if f.count(`SELECT count(*) FROM accounts WHERE username='gatewayone'`) != 1 || f.count(`SELECT count(*) FROM audit WHERE action='extension.gateway.attempt:billing-test:create_account'`) != 2 {
		t.Fatal("gateway attempt audit or canonical replay missing")
	}
	f.request(h, "GET", "/api/v1/extensions/billing-test/gateway/get_account?account_id=host_"+strings.Repeat("a", 24), f.root, "", "", 403)
}
