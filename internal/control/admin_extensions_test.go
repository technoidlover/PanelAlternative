package control

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hostingnative/internal/extensions"
	"hostingnative/internal/node"
)

const adminExtensionManifest = `{"id":"demo-api","name":"Demo","version":"1.0.0","description":"Declarative","operations":["list_accounts"]}`
const adminExtensionInstall = `{"manifest":` + adminExtensionManifest + `,"confirmation":"demo-api"}`

func adminExtensionPlugin() extensions.Plugin {
	var m extensions.Manifest
	json.Unmarshal([]byte(adminExtensionManifest), &m)
	now := time.Now().UTC()
	p := extensions.Plugin{Manifest: m, CreatedAt: now, UpdatedAt: now}
	return adminExtensionRevision(p)
}
func adminExtensionRevision(p extensions.Plugin) extensions.Plugin {
	p.Version = ""
	b, _ := json.Marshal(p)
	p.Version = hash(string(b))
	return p
}

func TestAdminExtensionBoundary(t *testing.T) {
	if !knownScopes["plugins.read"] || !knownScopes["plugins.manage"] {
		t.Fatal("missing scopes")
	}
	for _, tc := range []struct {
		role, method, path string
		p                  principal
		body               string
		status             int
	}{
		{"user", "GET", "/api/v1/admin/extensions", principal{Scopes: []string{"*"}}, "", 403},
		{"admin", "GET", "/api/v1/admin/extensions", principal{AccountID: "acc-bound", Scopes: []string{"*"}}, "", 403},
		{"admin", "GET", "/api/v1/admin/extensions", principal{Scopes: []string{"server.read"}}, "", 403},
		{"admin", "POST", "/api/v1/admin/extensions", principal{Scopes: []string{"plugins.read"}}, adminExtensionInstall, 403},
		{"admin", "POST", "/api/v1/admin/extensions", principal{Scopes: []string{"plugins.manage"}, Browser: true}, adminExtensionInstall, 403},
		{"admin", "POST", "/api/v1/admin/extensions", principal{Scopes: []string{"plugins.manage"}}, `{"manifest":` + adminExtensionManifest + `,"confirmation":"wrong"}`, 400},
		{"admin", "GET", "/api/v1/admin/extensions?x=1", principal{Scopes: []string{"plugins.read"}}, "", 400},
	} {
		s := &Server{Role: tc.role}
		mux := http.NewServeMux()
		s.RegisterAdminExtensionRoutes(mux)
		r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		r = r.WithContext(context.WithValue(r.Context(), principalContext{}, tc.p))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%+v: %d %s", tc, w.Code, w.Body.String())
		}
	}
	for _, body := range []string{`null`, `{"manifest":null,"confirmation":"demo-api"}`, `{"manifest":` + adminExtensionManifest + `,"confirmation":"demo-api","enabled":true}`, `{"manifest":` + adminExtensionManifest + `,"confirmation":"demo-api","confirmation":"demo-api"}`, `{"Manifest":` + adminExtensionManifest + `,"confirmation":"demo-api"}`, `{"manifest":{"id":"demo-api","name":"X","version":"1.0.0","operations":["shell"],"script":"run"},"confirmation":"demo-api"}`} {
		if _, _, e := decodeAdminExtension("POST", "", []byte(body)); e == nil {
			t.Fatal("accepted", body)
		}
	}
	for _, body := range []string{`{"enabled":null,"expected_version":"` + strings.Repeat("a", 64) + `","confirmation":"demo-api"}`, `{"expected_version":"` + strings.Repeat("a", 64) + `","confirmation":"demo-api"}`, `{"enabled":true,"expected_version":"stale","confirmation":"demo-api"}`} {
		if _, _, e := decodeAdminExtension("PATCH", "demo-api", []byte(body)); e == nil {
			t.Fatal("accepted", body)
		}
	}
	id := extensionNodeOperationID("actor", "key", "fp")
	if len(id) != 30 || id != extensionNodeOperationID("actor", "key", "fp") || id == extensionNodeOperationID("other", "key", "fp") {
		t.Fatal("operation identity")
	}
}

func TestAdminExtensionRPCValidation(t *testing.T) {
	p := adminExtensionPlugin()
	m := p.Manifest
	q := node.ExtensionRequest{ID: p.Manifest.ID, Manifest: &m}
	valid, _ := json.Marshal(map[string]any{"plugin": p})
	for _, kind := range []string{"valid", "enabled", "hash", "identity", "unknown", "oversized", "redirect", "conflict"} {
		t.Run(kind, func(t *testing.T) {
			s := &Server{AgentClient: &http.Client{Transport: integrationTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path != "/v1/extensions/install" || r.Method != "POST" {
					t.Fatal("RPC path")
				}
				out := p
				switch kind {
				case "enabled":
					out.Enabled = true
					out = adminExtensionRevision(out)
				case "hash":
					out.Version = strings.Repeat("0", 64)
				case "identity":
					out.Manifest.ID = "other-api"
					out = adminExtensionRevision(out)
				case "oversized":
					return integrationAgentResponse(200, strings.Repeat("x", 131073))
				case "redirect":
					return integrationAgentResponse(302, `{}`)
				case "conflict":
					return integrationAgentResponse(409, `{}`)
				}
				b, _ := json.Marshal(map[string]any{"plugin": out})
				if kind == "unknown" {
					b = append(b[:len(b)-1], []byte(`,"script":"bad"}`)...)
				}
				return integrationAgentResponse(200, string(b))
			})}}
			out, e := s.extensionRPC(context.Background(), "install", q)
			if kind == "valid" {
				if e != nil || string(out) != string(valid) {
					t.Fatal(e)
				}
			} else if e == nil {
				t.Fatal("invalid RPC receipt accepted")
			}
		})
	}
	s := &Server{AgentClient: &http.Client{Transport: integrationTransport(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		if string(b) != "{}" || r.URL.Path != "/v1/extensions/list" {
			t.Fatal("list must send {}")
		}
		b, _ = json.Marshal(ExtensionCatalog{Data: []extensions.Plugin{p}, Operations: extensions.Operations})
		return integrationAgentResponse(200, string(b))
	})}}
	if out, e := s.extensionCatalog(context.Background()); e != nil || len(out.Data) != 1 {
		t.Fatal(e)
	}
}

func TestIntegrationAdminExtensionLifecycleReplay(t *testing.T) {
	f := newIntegrationFixture(t)
	s := &Server{Store: f.store, Role: "admin"}
	mux := http.NewServeMux()
	s.RegisterAdminExtensionRoutes(mux)
	h := s.authorize(mux)
	var plugin *extensions.Plugin
	receipts := map[string]string{}
	calls := 0
	loseFirst := true
	s.AgentClient = &http.Client{Transport: integrationTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		var q node.ExtensionRequest
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			t.Fatal("invalid RPC")
		}
		if previous, ok := receipts[q.OperationID]; ok {
			return integrationAgentResponse(200, previous)
		}
		var out any
		switch strings.TrimPrefix(r.URL.Path, "/v1/extensions/") {
		case "install":
			if plugin != nil {
				return integrationAgentResponse(409, `{}`)
			}
			p := adminExtensionPlugin()
			plugin = &p
			out = map[string]any{"plugin": plugin}
		case "update":
			if plugin == nil || plugin.Version != q.ExpectedVersion {
				return integrationAgentResponse(409, `{}`)
			}
			plugin.Enabled = *q.Enabled
			plugin.UpdatedAt = plugin.UpdatedAt.Add(time.Second)
			p := adminExtensionRevision(*plugin)
			plugin = &p
			out = map[string]any{"plugin": plugin}
		case "delete":
			if plugin == nil || plugin.Enabled || plugin.Version != q.ExpectedVersion {
				return integrationAgentResponse(409, `{}`)
			}
			plugin = nil
			out = map[string]string{"id": q.ID, "status": "absent"}
		default:
			t.Fatal("unexpected RPC")
		}
		b, _ := json.Marshal(out)
		receipts[q.OperationID] = string(b)
		if loseFirst {
			loseFirst = false
			return integrationAgentResponse(503, `{}`)
		}
		return integrationAgentResponse(200, string(b))
	})}
	ep := "/api/v1/admin/extensions"
	f.request(h, "POST", ep, f.root, "extension-install-1", adminExtensionInstall, 503)
	installed := f.request(h, "POST", ep, f.root, "extension-install-1", adminExtensionInstall, 200)
	before := calls
	replayed := f.request(h, "POST", ep, f.root, "extension-install-1", adminExtensionInstall, 200)
	if calls != before || installed.Body.String() != replayed.Body.String() {
		t.Fatal("control replay changed")
	}
	f.request(h, "POST", ep, f.root, "extension-install-1", adminExtensionInstall+" ", 409)
	old := plugin.Version
	body := `{"enabled":true,"expected_version":"` + old + `","confirmation":"demo-api"}`
	f.request(h, "PATCH", ep+"/demo-api", f.root, "extension-enable-1", body, 200)
	f.request(h, "PATCH", ep+"/demo-api", f.root, "extension-stale-1", body, 409)
	del := `{"expected_version":"` + plugin.Version + `","confirmation":"demo-api"}`
	f.request(h, "DELETE", ep+"/demo-api", f.root, "extension-delete-enabled", del, 409)
	body = `{"enabled":false,"expected_version":"` + plugin.Version + `","confirmation":"demo-api"}`
	f.request(h, "PATCH", ep+"/demo-api", f.root, "extension-disable-1", body, 200)
	del = `{"expected_version":"` + plugin.Version + `","confirmation":"demo-api"}`
	f.request(h, "DELETE", ep+"/demo-api", f.root, "extension-delete-1", del, 200)
	readonly := f.key([]string{"plugins.read"}, "")
	f.request(h, "POST", ep, readonly, "extension-denied-1", adminExtensionInstall, 403)
	aid, _ := f.create("extbound")
	bound := f.key([]string{"hosting.read"}, aid)
	// Simulate a legacy/misissued bound credential: the manual global guard
	// must deny it even if its stored scopes include registry permissions.
	f.exec(`UPDATE api_keys SET scopes='["plugins.read","plugins.manage"]'::jsonb WHERE secret_hash=$1`, hash(bound))
	f.request(h, "GET", ep, bound, "", "", 403)
	if f.count(`SELECT count(*) FROM audit WHERE action LIKE 'extension.%'`) != 4 {
		t.Fatal("audit should contain four committed mutations")
	}
}
