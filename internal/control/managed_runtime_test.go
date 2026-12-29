package control

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestManagedRuntimeValidation(t *testing.T) {
	for _, tc := range []struct{ runtime, version, entry string }{{"java", "21", "app.jar"}, {"dotnet", "10.0", "App.dll"}} {
		c := runtimeConfig{Runtime: tc.runtime}
		if err := c.normalize(); err != nil || c.Version != tc.version || c.Entrypoint != tc.entry {
			t.Fatalf("defaults %+v: %v", c, err)
		}
		c.Entrypoint = "publish/" + tc.entry
		if err := c.normalize(); err != nil {
			t.Fatal(err)
		}
		for _, entry := range []string{"../" + tc.entry, "/" + tc.entry, "a..b/" + tc.entry, "foo\\" + tc.entry, "%n/" + tc.entry, "x;" + tc.entry, "-" + tc.entry, "file.txt", "publish//" + tc.entry, strings.Repeat("a", 129) + tc.entry} {
			c.Entrypoint = entry
			if c.normalize() == nil {
				t.Fatalf("accepted %s entrypoint %q", tc.runtime, entry)
			}
		}
		c.Entrypoint, c.Version = tc.entry, "6.0"
		if c.normalize() == nil {
			t.Fatalf("accepted wrong %s version", tc.runtime)
		}
	}
}

func TestIntegrationManagedRuntimePortsPayloadAndMigration(t *testing.T) {
	f := newIntegrationFixture(t)
	// Exercise the upgrade from the existing three-runtime constraint.
	if _, err := f.store.DB.ExecContext(f.ctx, `DROP TABLE schema_migrations`); err != nil {
		t.Fatal(err)
	}
	_, err := f.store.DB.ExecContext(f.ctx, `ALTER TABLE accounts DROP CONSTRAINT accounts_runtime_check; ALTER TABLE accounts ADD CONSTRAINT accounts_runtime_check CHECK(runtime IN ('static','php','node'))`)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.store.Migrate(f.ctx); err != nil {
		t.Fatal(err)
	}
	if err = f.store.Migrate(f.ctx); err != nil {
		t.Fatal("migration replay", err)
	}
	f.runtimeAdmin(true)
	aid, _ := f.create("managedone")
	bid, _ := f.create("managedtwo")
	f.step(f.successWorker())
	f.step(f.successWorker())
	path := "/api/v1/hosting-accounts/" + aid + "/runtime"
	f.request(f.admin, "POST", path, f.key([]string{"hosting.read"}, ""), "managed-no-scope", `{"runtime":"java"}`, 403)
	f.request(f.admin, "POST", path, f.root, "managed-bad-version", `{"runtime":"dotnet","runtime_version":"6.0"}`, 400)
	f.request(f.admin, "POST", path, f.root, "managed-java-one", `{"runtime":"java","entrypoint":"publish/Main.jar"}`, 202)
	a, err := f.store.account(f.ctx, aid)
	if err != nil || a.NodePort < 20000 {
		t.Fatal(a, err)
	}
	port := a.NodePort
	checkPayload := func(runtime, version, entry string) *Worker {
		return f.worker(func(r *http.Request) (*http.Response, error) {
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			if payload["runtime"] != runtime || payload["runtime_version"] != version || payload["entrypoint"] != entry || payload["node_port"] != float64(port) {
				t.Fatalf("bad managed payload %+v", payload)
			}
			return integrationAgentResponse(200, `{"status":"applied","quota_over_limit":false}`)
		})
	}
	f.step(checkPayload("java", "21", "publish/Main.jar"))
	f.request(f.admin, "POST", path, f.root, "managed-dotnet-one", `{"runtime":"dotnet"}`, 202)
	f.step(checkPayload("dotnet", "10.0", "App.dll"))
	f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+bid+"/runtime", f.root, "managed-java-two", `{"runtime":"java"}`, 202)
	f.step(f.successWorker())
	b, _ := f.store.account(f.ctx, bid)
	if b.NodePort == port || b.NodePort < 20000 {
		t.Fatal("application port reused", b)
	}
	f.runtimeAdmin(false)
	f.request(f.admin, "POST", path, f.root, "managed-unavailable", `{"runtime":"java"}`, 503)
	a, _ = f.store.account(f.ctx, aid)
	if a.Runtime != "dotnet" || a.NodePort != port || a.Lifecycle != "ready" {
		t.Fatal("unavailable runtime changed account", a)
	}
}
