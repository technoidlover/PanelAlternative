package control

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func (f *integrationFixture) runtimeAdmin(installed bool) {
	client := &http.Client{Transport: integrationTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/v1/runtimes" {
			f.t.Fatalf("unexpected catalog request %s", r.URL.Path)
		}
		flag := "false"
		if installed {
			flag = "true"
		}
		return integrationAgentResponse(200, `{"data":[{"id":"static","version":"","installed":true},{"id":"php","version":"8.3","installed":`+flag+`},{"id":"node","version":"24","installed":`+flag+`},{"id":"java","version":"21","installed":`+flag+`},{"id":"dotnet","version":"10.0","installed":`+flag+`}]}`)
	})}
	f.admin = (&Server{Store: f.store, Role: "admin", AgentClient: client}).Handler()
	f.user = (&Server{Store: f.store, Role: "user", AgentClient: client}).Handler()
}
func TestIntegrationRuntimeScopesValidationAndMissingBinary(t *testing.T) {
	f := newIntegrationFixture(t)
	f.runtimeAdmin(false)
	aid, _ := f.create("runtimeone")
	f.step(f.successWorker())
	endpoint := "/api/v1/hosting-accounts/" + aid + "/runtime"
	readonly := f.key([]string{"hosting.read"}, "")
	f.request(f.admin, "POST", endpoint, readonly, "runtime-denied-key", `{"runtime":"node"}`, 403)
	f.request(f.admin, "POST", endpoint, f.root, "runtime-invalid-key", `{"runtime":"node","entrypoint":"../other.js"}`, 400)
	f.request(f.admin, "POST", endpoint, f.root, "runtime-absent-key", `{"runtime":"node"}`, 503)
	a, e := f.store.account(f.ctx, aid)
	if e != nil || a.Runtime != "static" || a.NodePort != 0 || a.Lifecycle != "ready" {
		t.Fatal("rejected mutation changed account", a, e)
	}
}
func TestIntegrationRuntimePortReservationSwitchAndDeletion(t *testing.T) {
	f := newIntegrationFixture(t)
	f.runtimeAdmin(true)
	aid, _ := f.create("runtimeone")
	bid, _ := f.create("runtimetwo")
	f.step(f.successWorker())
	f.step(f.successWorker())
	change := func(aid, key, body string) string {
		response := f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/runtime", f.root, key, body, 202)
		return integrationJSON[map[string]string](t, response)["job_id"]
	}
	job := change(aid, "runtime-node-one", `{"runtime":"node"}`)
	replay := change(aid, "runtime-node-one", `{"runtime":"node"}`)
	if replay != job {
		t.Fatal("runtime replay enqueued another job")
	}
	f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/runtime", f.root, "runtime-node-one", `{"runtime":"php"}`, 409)
	a, e := f.store.account(f.ctx, aid)
	if e != nil || a.Runtime != "node" || a.RuntimeVersion != "24" || a.Entrypoint != "server.js" || a.NodePort < 20000 {
		t.Fatal(a, e)
	}
	port := a.NodePort
	runtimeWorker := f.worker(func(r *http.Request) (*http.Response, error) {
		raw, e := io.ReadAll(r.Body)
		if e != nil {
			t.Fatal(e)
		}
		var payload map[string]any
		if e = json.Unmarshal(raw, &payload); e != nil {
			t.Fatal(e)
		}
		if r.URL.Path == "/v1/accounts/delete" {
			return integrationAgentResponse(200, `{"status":"deleted"}`)
		}
		if payload["runtime"] == "node" && payload["entrypoint"] != "server.js" {
			t.Fatalf("bad runtime payload %s", raw)
		}
		return integrationAgentResponse(200, `{"status":"applied"}`)
	})
	f.step(runtimeWorker)
	change(aid, "runtime-php-one", `{"runtime":"php"}`)
	f.step(runtimeWorker)
	a, _ = f.store.account(f.ctx, aid)
	if a.NodePort != port || a.Runtime != "php" {
		t.Fatal("switch released port before resource deletion", a)
	}
	change(bid, "runtime-node-two", `{"runtime":"node"}`)
	f.step(runtimeWorker)
	b, _ := f.store.account(f.ctx, bid)
	if b.NodePort == port {
		t.Fatal("reserved port reused")
	}
	f.request(f.admin, "DELETE", "/api/v1/hosting-accounts/"+aid, f.root, "runtime-delete-one", "", 202)
	f.step(runtimeWorker)
	a, _ = f.store.account(f.ctx, aid)
	if a.NodePort != 0 || a.Lifecycle != "deleted" {
		t.Fatal("port not released after deletion", a)
	}
}
func TestRuntimeCatalogRejectsUntrustedAgentResponse(t *testing.T) {
	for _, body := range []string{`{"data":[{"id":"shell","version":"","installed":true}]}`, `{"data":[{"id":"node","version":"18","installed":true}]}`, strings.Repeat("x", 16385)} {
		server := &Server{AgentClient: &http.Client{Transport: integrationTransport(func(_ *http.Request) (*http.Response, error) { return integrationAgentResponse(200, body) })}}
		if _, e := server.runtimeCatalog(t.Context()); e == nil {
			t.Fatal("accepted invalid runtime catalog")
		}
	}
}
