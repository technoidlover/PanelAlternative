package control

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestDomainProbeChecksAppliedAndRemovedAliases(t *testing.T) {
	var calls []string
	w := Worker{Probe: func(ctx context.Context, a Account, deleted bool) error {
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("unbounded alias probes")
		}
		calls = append(calls, fmt.Sprintf("%s:%v", a.Hostname, deleted))
		return nil
	}}
	domains := []HostingDomain{{Hostname: "primary.example", Kind: "primary", State: "present"}, {Hostname: "a.example", Kind: "alias", State: "present"}, {Hostname: "old.example", Kind: "alias", State: "absent"}}
	if err := w.probeDomains(t.Context(), Account{Hostname: "primary.example"}, false, domains); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(calls, []string{"primary.example:false", "a.example:false", "old.example:true"}) {
		t.Fatal(calls)
	}
	calls = nil
	if err := w.probeDomains(t.Context(), Account{Hostname: "primary.example"}, true, domains); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(calls, []string{"primary.example:true", "a.example:true", "old.example:true"}) {
		t.Fatal(calls)
	}
}

func TestDomainHostnameNormalization(t *testing.T) {
	for _, name := range []string{"WWW.Example.TEST", "xn--bcher-kva.example"} {
		got, err := normalizedAlias(name)
		if err != nil || got != strings.ToLower(name) {
			t.Fatal(got, err)
		}
	}
	for _, name := range []string{"", " example.test", "example.test ", "*.example.test", "example.test.", "127.0.0.1", "a.123", "https://example.test", "x.example:80", "a_b.example", "x;return.example", "K.example", "x\n.example", "-x.example", strings.Repeat("a", 64) + ".example"} {
		if _, err := normalizedAlias(name); err == nil {
			t.Fatalf("accepted %q", name)
		}
	}
}

func TestIntegrationDomainsLifecycleScopesAndPayload(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, _ := f.create("domainone")
	bid, _ := f.create("domaintwo")
	f.step(f.successWorker())
	f.step(f.successWorker())
	endpoint := "/api/v1/hosting-accounts/" + aid + "/domains"
	reader := f.key([]string{"hosting.read"}, aid)
	other := f.key([]string{"hosting.read"}, bid)
	f.request(f.user, "GET", endpoint, other, "", "", 404)
	f.request(f.admin, "POST", endpoint, reader, "domains-no-scope", `{"hostname":"www.example.test"}`, 403)
	f.request(f.admin, "POST", endpoint, other, "domains-wrong-owner", `{"hostname":"www.example.test"}`, 403)
	f.request(f.user, "POST", endpoint, reader, "domains-user-write", `{"hostname":"www.example.test"}`, 405)
	list := integrationJSON[struct {
		Data []HostingDomain `json:"data"`
	}](t, f.request(f.user, "GET", endpoint, reader, "", "", 200))
	if len(list.Data) != 1 || list.Data[0].Kind != "primary" {
		t.Fatal(list)
	}
	f.request(f.admin, "DELETE", endpoint+"/"+list.Data[0].ID, f.root, "domains-primary-delete", "", 400)
	f.request(f.admin, "POST", endpoint, f.root, "domains-bad-fields", `{"hostname":"www.example.test","docroot":"/etc"}`, 400)
	accepted := f.request(f.admin, "POST", endpoint, f.root, "domains-add-first", `{"hostname":"WWW.Example.TEST"}`, 202)
	replay := f.request(f.admin, "POST", endpoint, f.root, "domains-add-first", `{"hostname":"WWW.Example.TEST"}`, 202)
	if integrationJSON[map[string]string](t, accepted)["job_id"] != integrationJSON[map[string]string](t, replay)["job_id"] {
		t.Fatal("duplicate domain job")
	}
	f.request(f.admin, "POST", endpoint, f.root, "domains-add-first", `{"hostname":"different.example.test"}`, 409)
	checkAliases := func(want []string) *Worker {
		return f.worker(func(r *http.Request) (*http.Response, error) {
			var payload struct {
				Aliases []string `json:"aliases"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(payload.Aliases, want) {
				t.Fatalf("aliases %v, want %v", payload.Aliases, want)
			}
			return integrationAgentResponse(200, `{"status":"applied","quota_over_limit":false}`)
		})
	}
	f.step(checkAliases([]string{"www.example.test"}))
	domains, err := f.store.hostingDomains(f.ctx, aid)
	if err != nil || len(domains) != 2 {
		t.Fatal(domains, err)
	}
	var aliasID string
	for _, d := range domains {
		if d.Kind == "alias" {
			aliasID = d.ID
		}
	}
	f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+bid+"/domains", f.root, "domains-alias-collision", `{"hostname":"www.example.test"}`, 409)
	f.request(f.admin, "DELETE", "/api/v1/hosting-accounts/"+bid+"/domains/"+aliasID, f.root, "domains-delete-cross", "", 404)
	f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/suspend", f.root, "domains-suspend-first", `{"reason":"billing_suspended"}`, 202)
	f.step(checkAliases([]string{"www.example.test"}))
	f.request(f.admin, "POST", endpoint, f.root, "domains-locked-create", `{"hostname":"blocked.example.test"}`, 409)
	f.request(f.admin, "DELETE", endpoint+"/"+aliasID, f.root, "domains-remove-alias", "", 202)
	f.step(checkAliases(nil))
	domains, _ = f.store.hostingDomains(f.ctx, aid)
	for _, d := range domains {
		if d.ID == aliasID && d.State != "absent" {
			t.Fatal(d)
		}
	}
	f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+bid+"/domains", f.root, "domains-tombstone-reuse", `{"hostname":"www.example.test"}`, 409)
	f.request(f.admin, "DELETE", "/api/v1/hosting-accounts/"+aid, f.root, "domains-delete-account", "", 202)
	f.step(f.successWorker())
	f.request(f.user, "GET", endpoint, reader, "", "", 401)
	f.request(f.admin, "GET", endpoint, f.root, "", "", 404)
	domains, _ = f.store.hostingDomains(f.ctx, aid)
	for _, d := range domains {
		if d.State != "absent" {
			t.Fatal("deletion kept present domain", d)
		}
	}
	f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+bid+"/domains", f.root, "domains-after-delete-reuse", `{"hostname":"domainone.example.com"}`, 409)
}

func TestIntegrationDomainGlobalNamespaceConcurrentCreation(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, _ := f.create("reserveone")
	bid, _ := f.create("reservetwo")
	f.step(f.successWorker())
	f.step(f.successWorker())
	requests := []struct{ path, body string }{
		{"/api/v1/hosting-accounts/" + aid + "/domains", `{"hostname":"shared.example.test"}`},
		{"/api/v1/hosting-accounts", `{"username":"reservethree","email":"x@example.test","hostname":"shared.example.test","plan_name":"basic"}`},
	}
	statuses := make(chan int, 2)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, req := range requests {
		wg.Add(1)
		go func(i int, path, body string) {
			defer wg.Done()
			<-start
			response := integrationRequest(f.admin, "POST", path, f.root, fmt.Sprintf("domain-race-%d", i), body, "127.0.0.1:12345")
			statuses <- response.Code
		}(i, req.path, req.body)
	}
	close(start)
	wg.Wait()
	close(statuses)
	counts := map[int]int{}
	for status := range statuses {
		counts[status]++
	}
	if counts[202] != 1 || counts[409] != 1 {
		t.Fatal("alias/primary race", counts)
	}
	var reserved int
	if err := f.store.DB.QueryRowContext(f.ctx, `SELECT count(*) FROM hosting_domains WHERE hostname='shared.example.test'`).Scan(&reserved); err != nil || reserved != 1 {
		t.Fatal(reserved, err)
	}
	// Existing primary names are reserved in the same namespace.
	f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+bid+"/domains", f.root, "domain-primary-collision", `{"hostname":"reserveone.example.com"}`, 409)
}

func TestIntegrationDomainBackfillAndCollisionAbort(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, _ := f.create("backfillone")
	bid, _ := f.create("backfilltwo")
	// Simulate a pre-ledger database whose primary reservations need adoption.
	if _, err := f.store.DB.ExecContext(f.ctx, `DROP TABLE schema_migrations`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.DB.ExecContext(f.ctx, `DELETE FROM hosting_domains WHERE account_id=$1`, aid); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := f.store.Migrate(f.ctx); err != nil {
			t.Fatal(err)
		}
	}
	domains, err := f.store.hostingDomains(f.ctx, aid)
	if err != nil || len(domains) != 1 || domains[0].Kind != "primary" {
		t.Fatal(domains, err)
	}
	if _, err := f.store.DB.ExecContext(f.ctx, `DELETE FROM hosting_domains WHERE account_id=$1;`, aid); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.DB.ExecContext(f.ctx, `INSERT INTO hosting_domains(id,account_id,hostname,kind) VALUES('dom_collision',$1,'backfillone.example.com','alias')`, bid); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.DB.ExecContext(f.ctx, `DROP TABLE schema_migrations`); err != nil {
		t.Fatal(err)
	}
	if err := f.store.Migrate(f.ctx); err == nil {
		t.Fatal("migration stole an alias reserved by another account")
	}
	var owner string
	if err := f.store.DB.QueryRowContext(f.ctx, `SELECT account_id FROM hosting_domains WHERE hostname='backfillone.example.com'`).Scan(&owner); err != nil || owner != bid {
		t.Fatal(owner, err)
	}
}

func TestIntegrationDomainTechnicalLimits(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, _ := f.create("domainlimit")
	f.step(f.successWorker())
	_, err := f.store.DB.ExecContext(f.ctx, `INSERT INTO hosting_domains(id,account_id,hostname,kind) SELECT 'dom_limit_'||n,$1,'limit'||n||'.example.test','alias' FROM generate_series(1,20) n`, aid)
	if err != nil {
		t.Fatal(err)
	}
	endpoint := "/api/v1/hosting-accounts/" + aid + "/domains"
	f.request(f.admin, "POST", endpoint, f.root, "domains-cap-present", `{"hostname":"extra.example.test"}`, 409)
	if _, err := f.store.DB.ExecContext(f.ctx, `UPDATE hosting_domains SET state='absent' WHERE account_id=$1 AND kind='alias'`, aid); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.DB.ExecContext(f.ctx, `INSERT INTO hosting_domains(id,account_id,hostname,kind,state) SELECT 'dom_old_'||n,$1,'old'||n||'.example.test','alias','absent' FROM generate_series(1,20) n`, aid); err != nil {
		t.Fatal(err)
	}
	f.request(f.admin, "POST", endpoint, f.root, "domains-cap-history", `{"hostname":"extra.example.test"}`, 409)
}
