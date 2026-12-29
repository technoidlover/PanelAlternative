package control

import (
	"context"
	"encoding/json"
	"hostingnative/internal/node"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAdminDNSGlobalBoundaryWithoutDatabase(t *testing.T) {
	for _, tc := range []struct {
		role, account string
		scopes        []string
		method, path  string
	}{
		{"user", "acc_x", []string{"dns.read", "dns.manage"}, "GET", "/api/v1/admin/dns/zones"},
		{"admin", "acc_x", []string{"dns.read", "dns.manage"}, "GET", "/api/v1/admin/dns/zones"},
		{"admin", "", []string{"hosting.read"}, "GET", "/api/v1/admin/dns/zones"},
		{"admin", "", []string{"dns.read"}, "POST", "/api/v1/admin/dns/zones"},
		{"admin", "acc_x", []string{"dns.manage"}, "POST", "/api/v1/admin/dns/operations/dns_aaaaaaaaaaaaaaaaaaaaaaaa/recover"},
	} {
		s := &Server{Role: tc.role}
		mux := http.NewServeMux()
		s.RegisterAdminDNSRoutes(mux)
		r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{}`))
		r = r.WithContext(context.WithValue(r.Context(), principalContext{}, principal{AccountID: tc.account, Scopes: tc.scopes}))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatalf("%+v status=%d %s", tc, w.Code, w.Body.String())
		}
	}
}
func adminDNSFixture(t *testing.T) (*integrationFixture, http.Handler) {
	t.Helper()
	f := newIntegrationFixture(t)
	// Isolated test schema only; parent integrates migration 6 in production.
	var exists bool
	if err := f.store.DB.QueryRowContext(f.ctx, `SELECT to_regclass('admin_dns_zones') IS NOT NULL`).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if !exists {
		f.exec(AdminDNSSchemaSQL)
	}
	s := &Server{Store: f.store, Role: "admin"}
	mux := http.NewServeMux()
	s.RegisterAdminDNSRoutes(mux)
	return f, s.authorize(mux)
}

const adminDNSCreateBody = `{"name":"example.test","primary_ns":"ns.provider.test","hostmaster":"hostmaster.example.test","records":[{"name":"@","type":"NS","ttl":300,"value":"ns.provider.test"},{"name":"www","type":"A","ttl":300,"value":"192.0.2.4"}]}`

func TestIntegrationAdminDNSExtendedRecordsAndRemovalGuard(t *testing.T) {
	f, h := adminDNSFixture(t)
	var body map[string]any
	if err := json.Unmarshal([]byte(adminDNSCreateBody), &body); err != nil {
		t.Fatal(err)
	}
	records := body["records"].([]any)
	records = append(records, map[string]any{"name": "_sip._tcp", "type": "SRV", "ttl": 300, "value": "www.example.test", "priority": 10, "weight": 20, "port": 5060}, map[string]any{"name": "@", "type": "CAA", "ttl": 300, "value": "ca.example", "flags": 128, "tag": "issue"})
	body["records"] = records
	raw, _ := json.Marshal(body)
	path := "/api/v1/admin/dns/zones"
	f.request(h, "POST", path, f.root, "dns-extended-0001", string(raw), 202)
	worker := adminDNSWorker(f, "succeeded")
	if err := worker.dnsOperationStep(f.ctx); err != nil {
		t.Fatal(err)
	}
	z := integrationJSON[adminDNSZone](t, f.request(h, "GET", path+"/example.test", f.root, "", "", 200))
	if len(z.Zone.Records) != 4 || z.Status != "ready" {
		t.Fatal(z)
	}
	// Removing the last apex NS is invalid, even with a current version.
	body["records"] = records[1:]
	body["expected_version"] = z.Version
	raw, _ = json.Marshal(body)
	f.request(h, "PATCH", path+"/example.test", f.root, "dns-extended-bad01", string(raw), 400)
	// Remove only the owned SRV/CAA records and preserve the required NS/A.
	body["records"] = records[:2]
	raw, _ = json.Marshal(body)
	f.request(h, "PATCH", path+"/example.test", f.root, "dns-extended-0002", string(raw), 202)
	if err := worker.dnsOperationStep(f.ctx); err != nil {
		t.Fatal(err)
	}
	z = integrationJSON[adminDNSZone](t, f.request(h, "GET", path+"/example.test", f.root, "", "", 200))
	if len(z.Zone.Records) != 2 || z.Zone.Serial != 2 || z.Status != "ready" {
		t.Fatal(z)
	}
}

func adminDNSWorker(f *integrationFixture, status string) *Worker {
	return f.worker(integrationTransport(func(r *http.Request) (*http.Response, error) {
		var in node.DNSApplyRequest
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return nil, err
		}
		out := node.DNSOperationResult{ID: in.ID, Name: in.Zone.Name, Action: in.Action, Status: status}
		if status == "succeeded" && in.Action == "upsert" {
			out.Version = node.DNSZoneVersion(in.Zone)
		}
		b, _ := json.Marshal(out)
		return integrationAgentResponse(200, string(b))
	}))
}
func TestIntegrationAdminDNSCRUDIdempotencyAndAudit(t *testing.T) {
	f, h := adminDNSFixture(t)
	path := "/api/v1/admin/dns/zones"
	w := f.request(h, "POST", path, f.root, "dns-create-0001", adminDNSCreateBody, 202)
	result := integrationJSON[map[string]string](t, w)
	replay := f.request(h, "POST", path, f.root, "dns-create-0001", adminDNSCreateBody, 202)
	if replay.Body.String() != w.Body.String() {
		t.Fatal("idempotency replay differs")
	}
	f.request(h, "POST", path, f.root, "dns-create-0001", strings.ReplaceAll(adminDNSCreateBody, "192.0.2.4", "192.0.2.5"), 409)
	f.request(h, "POST", path, f.root, "dns-create-0002", adminDNSCreateBody, 409)
	worker := adminDNSWorker(f, "succeeded")
	if err := worker.dnsOperationStep(f.ctx); err != nil {
		t.Fatal(err)
	}
	z := integrationJSON[adminDNSZone](t, f.request(h, "GET", path+"/example.test", f.root, "", "", 200))
	if z.Status != "ready" || z.AppliedVersion != z.Version || z.Version != result["version"] {
		t.Fatal(z)
	}
	f.request(h, "PATCH", path+"/example.test", f.root, "dns-edit-stale01", strings.TrimSuffix(adminDNSCreateBody, "}")+`,"expected_version":"`+strings.Repeat("0", 64)+`"}`, 409)
	update := strings.TrimSuffix(strings.ReplaceAll(adminDNSCreateBody, "192.0.2.4", "192.0.2.5"), "}") + `,"expected_version":"` + z.Version + `"}`
	f.request(h, "PATCH", path+"/example.test", f.root, "dns-edit-0001", update, 202)
	if err := worker.dnsOperationStep(f.ctx); err != nil {
		t.Fatal(err)
	}
	z = integrationJSON[adminDNSZone](t, f.request(h, "GET", path+"/example.test", f.root, "", "", 200))
	if z.Zone.Serial != 2 || z.Status != "ready" {
		t.Fatal(z)
	}
	f.request(h, "DELETE", path+"/example.test", f.root, "dns-delete-bad01", `{"expected_version":"`+z.Version+`","confirmation":"wrong.test"}`, 400)
	f.request(h, "DELETE", path+"/example.test", f.root, "dns-delete-0001", `{"expected_version":"`+z.Version+`","confirmation":"example.test"}`, 202)
	if err := worker.dnsOperationStep(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.request(h, "GET", path+"/example.test", f.root, "", "", 404)
	if f.count(`SELECT count(*) FROM jobs WHERE account_id IS NULL`) != 0 {
		t.Fatal("manufactured global tenant job")
	}
	if f.count(`SELECT count(*) FROM audit WHERE action LIKE 'dns.zone.%'`) != 6 {
		t.Fatal("missing DNS mutation/completion audit")
	}
}
func TestIntegrationAdminDNSUncertainRecoveryAndScopes(t *testing.T) {
	f, h := adminDNSFixture(t)
	path := "/api/v1/admin/dns/zones"
	read := f.key([]string{"dns.read"}, "")
	write := f.key([]string{"dns.manage"}, "")
	f.request(h, "POST", path, read, "dns-scope-read01", adminDNSCreateBody, 403)
	f.request(h, "GET", path, write, "", "", 403)
	f.exec(`INSERT INTO accounts(id,username,email,hostname,plan_name,lifecycle) VALUES('acc_dns','dnsowner','dns@example.test','dns.example.test','basic','ready')`)
	bound := f.key([]string{"hosting.read"}, "acc_dns")
	// Public issuance denies DNS scopes on account-bound credentials. Seed a
	// legacy scope directly to exercise the handler's independent global guard.
	f.exec(`UPDATE api_keys SET scopes='["dns.read","dns.manage"]'::jsonb WHERE secret_hash=$1`, hash(bound))
	f.request(h, "GET", path, bound, "", "", 403)
	f.request(h, "POST", path, write, "dns-uncertain01", adminDNSCreateBody, 202)
	worker := adminDNSWorker(f, "uncertain")
	if err := worker.dnsOperationStep(f.ctx); err != nil {
		t.Fatal(err)
	}
	list := integrationJSON[struct {
		Data []adminDNSOperation `json:"data"`
	}](t, f.request(h, "GET", "/api/v1/admin/dns/operations", read, "", "", 200))
	if len(list.Data) != 1 || list.Data[0].Status != "uncertain" {
		t.Fatal(list)
	}
	recovery := "/api/v1/admin/dns/operations/" + list.Data[0].ID + "/recover"
	f.request(h, "POST", recovery, write, "dns-recover-0001", `{"confirmation":"example.test"}`, 202)
	worker = f.worker(integrationTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/v1/dns/recover" {
			t.Errorf("recovery used %s", r.URL.Path)
		}
		var in node.DNSApplyRequest
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return nil, err
		}
		if in.ID != list.Data[0].ID {
			t.Error("recovery created a new operation ID")
		}
		raw, _ := json.Marshal(node.DNSOperationResult{ID: in.ID, Name: in.Zone.Name, Action: in.Action, Status: "succeeded", Version: node.DNSZoneVersion(in.Zone)})
		return integrationAgentResponse(200, string(raw))
	}))
	if err := worker.dnsOperationStep(f.ctx); err != nil {
		t.Fatal(err)
	}
	z := integrationJSON[adminDNSZone](t, f.request(h, "GET", path+"/example.test", read, "", "", 200))
	if z.Status != "ready" {
		t.Fatal(z)
	}
	if f.count(`SELECT count(*) FROM admin_dns_operations`) != 1 {
		t.Fatal("recovery duplicated operation")
	}
	for _, q := range []string{"?limit=0", "?limit=01", "?limit=2&limit=3", "?q=x", "?limit=101"} {
		f.request(h, "GET", "/api/v1/admin/dns/operations"+q, read, "", "", 400)
	}
}

func TestIntegrationAdminDNSRejectsMismatchedNativeSuccess(t *testing.T) {
	f, h := adminDNSFixture(t)
	f.request(h, "POST", "/api/v1/admin/dns/zones", f.root, "dns-malformed01", adminDNSCreateBody, 202)
	worker := f.worker(integrationTransport(func(r *http.Request) (*http.Response, error) {
		var in node.DNSApplyRequest
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return nil, err
		}
		raw, _ := json.Marshal(node.DNSOperationResult{ID: in.ID, Name: in.Zone.Name, Action: in.Action, Status: "succeeded", Version: strings.Repeat("0", 64)})
		return integrationAgentResponse(200, string(raw))
	}))
	if err := worker.dnsOperationStep(f.ctx); err != nil {
		t.Fatal(err)
	}
	z := integrationJSON[adminDNSZone](t, f.request(h, "GET", "/api/v1/admin/dns/zones/example.test", f.root, "", "", 200))
	if z.Status != "uncertain" || z.AppliedVersion != "" {
		t.Fatal("unverified success was accepted", z)
	}
}
