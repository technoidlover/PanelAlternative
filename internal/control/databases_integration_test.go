package control

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func (f *integrationFixture) databaseAdmin(installed bool) {
	f.admin = (&Server{Store: f.store, Role: "admin", AgentClient: &http.Client{Transport: integrationTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/v1/database-engines" {
			f.t.Fatalf("unexpected catalog path %s", r.URL.Path)
		}
		flag := "false"
		if installed {
			flag = "true"
		}
		return integrationAgentResponse(200, `{"data":[{"id":"postgresql","installed":`+flag+`},{"id":"mariadb","installed":`+flag+`}]}`)
	})}}).Handler()
}
func TestIntegrationDatabaseAuthorizationAndValidation(t *testing.T) {
	f := newIntegrationFixture(t)
	f.databaseAdmin(false)
	aid, _ := f.create("dbaccountone")
	bid, _ := f.create("dbaccounttwo")
	f.step(f.successWorker())
	f.step(f.successWorker())
	endpoint := "/api/v1/hosting-accounts/" + aid + "/databases"
	reader := f.key([]string{"hosting.read"}, aid)
	other := f.key([]string{"hosting.read"}, bid)
	f.request(f.admin, "POST", endpoint, reader, "database-forbidden", `{"engine":"postgresql","name":"app"}`, 403)
	f.request(f.admin, "POST", endpoint, other, "database-other-owner", `{"engine":"postgresql","name":"app"}`, 403)
	f.request(f.user, "GET", endpoint, other, "", "", 404)
	f.request(f.user, "POST", endpoint, reader, "database-user-post", `{"engine":"postgresql","name":"app"}`, 403)
	for i, body := range []string{`{"engine":"postgres","name":"app"}`, `{"engine":"postgresql","name":"../x"}`, `{"engine":"mariadb","name":"app%"}`, `{"engine":"mariadb","name":"app","password":"no"}`} {
		f.request(f.admin, "POST", endpoint, f.root, "database-invalid-"+string(rune('a'+i)), body, 400)
	}
	f.request(f.admin, "POST", endpoint, f.root, "database-missing-engine", `{"engine":"postgresql","name":"app"}`, 503)
	records, e := f.store.hostingDatabases(f.ctx, aid)
	if e != nil || len(records) != 0 {
		t.Fatal(records, e)
	}
	f.request(f.user, "GET", endpoint, reader, "", "", 200)
	f.databaseAdmin(true)
	f.request(f.admin, "POST", endpoint, f.root, "database-create-valid", `{"engine":"postgresql","name":"app_data"}`, 202)
	f.request(f.admin, "POST", endpoint, f.root, "database-concurrent-job", `{"engine":"mariadb","name":"another"}`, 409)
}
func TestIntegrationDatabaseDesiredStateAndDeletion(t *testing.T) {
	f := newIntegrationFixture(t)
	f.databaseAdmin(true)
	aid, _ := f.create("dbaccountone")
	bid, _ := f.create("dbaccounttwo")
	f.step(f.successWorker())
	f.step(f.successWorker())
	endpoint := "/api/v1/hosting-accounts/" + aid + "/databases"
	response := f.request(f.admin, "POST", endpoint, f.root, "database-first-create", `{"engine":"postgresql","name":"app_data"}`, 202)
	job := integrationJSON[map[string]string](t, response)["job_id"]
	replay := f.request(f.admin, "POST", endpoint, f.root, "database-first-create", `{"engine":"postgresql","name":"app_data"}`, 202)
	if integrationJSON[map[string]string](t, replay)["job_id"] != job {
		t.Fatal("replay created another job")
	}
	f.request(f.admin, "POST", endpoint, f.root, "database-first-create", `{"engine":"mariadb","name":"app_data"}`, 409)
	resources, e := f.store.hostingDatabases(f.ctx, aid)
	if e != nil || len(resources) != 1 {
		t.Fatal(resources, e)
	}
	db := resources[0]
	if db.DatabaseName != "hn_dbaccountone_app_data" || db.DBUser != "hp_dbaccountone" || db.State != "present" {
		t.Fatal(db)
	}
	expectedState := "present"
	worker := f.worker(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/v1/accounts/delete" {
			return integrationAgentResponse(200, `{"status":"deleted"}`)
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		var payload struct {
			Databases []struct{ ID, Engine, Name, State string } `json:"databases"`
		}
		if err = json.Unmarshal(raw, &payload); err != nil {
			t.Fatal(err)
		}
		if len(payload.Databases) == 0 || payload.Databases[0].ID != db.ID || payload.Databases[0].State != expectedState {
			t.Fatalf("missing desired database state: %s", raw)
		}
		return integrationAgentResponse(200, `{"status":"applied"}`)
	})
	f.step(worker)
	f.request(f.admin, "POST", endpoint, f.root, "database-duplicate-label", `{"engine":"postgresql","name":"app_data"}`, 409)
	f.request(f.admin, "POST", endpoint, f.root, "database-second-engine", `{"engine":"mariadb","name":"app_data"}`, 202)
	f.step(worker)
	reader := f.key([]string{"hosting.read"}, aid)
	view := f.request(f.user, "GET", endpoint, reader, "", "", 200)
	if !strings.Contains(view.Body.String(), `"authentication":"unix_socket"`) || !strings.Contains(view.Body.String(), `"password_auth":false`) {
		t.Fatal(view.Body.String())
	}
	f.request(f.admin, "DELETE", "/api/v1/hosting-accounts/"+bid+"/databases/"+db.ID, f.root, "database-cross-delete", "", 404)
	f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/suspend", f.root, "database-suspend-one", `{"reason":"billing_suspended"}`, 202)
	f.step(worker)
	f.request(f.admin, "POST", endpoint, f.root, "database-suspended-create", `{"engine":"mariadb","name":"blocked"}`, 409)
	f.request(f.admin, "DELETE", endpoint+"/"+db.ID, f.root, "database-delete-one", "", 202)
	expectedState = "absent"
	f.step(worker)
	resources, e = f.store.hostingDatabases(f.ctx, aid)
	if e != nil || len(resources) != 2 || resources[0].State != "absent" || resources[1].State != "present" {
		t.Fatal(resources, e)
	}
	f.request(f.admin, "DELETE", "/api/v1/hosting-accounts/"+aid, f.root, "database-delete-account", "", 202)
	f.step(worker)
	resources, e = f.store.hostingDatabases(f.ctx, aid)
	if e != nil || resources[0].State != "absent" || resources[1].State != "absent" {
		t.Fatal(resources, e)
	}
}
func TestIntegrationDatabaseTechnicalCapacity(t *testing.T) {
	f := newIntegrationFixture(t)
	f.databaseAdmin(true)
	aid, _ := f.create("dbcapacity")
	f.step(f.successWorker())
	_, e := f.store.DB.ExecContext(f.ctx, `INSERT INTO hosting_databases(id,account_id,engine,name,database_name,db_user) SELECT 'db_'||n,$1,'postgresql','item'||n,'hn_dbcapacity_item'||n,'hp_dbcapacity' FROM generate_series(1,20) n`, aid)
	if e != nil {
		t.Fatal(e)
	}
	f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/databases", f.root, "database-capacity-key", `{"engine":"mariadb","name":"extra"}`, 409)
}
func TestDatabaseCatalogRejectsMalformedAgent(t *testing.T) {
	for _, body := range []string{`{"data":[]}`, `{"data":[{"id":"shell","installed":true},{"id":"mariadb","installed":true}]}`, `{"data":[{"id":"mariadb","installed":true},{"id":"mariadb","installed":true}]}`, strings.Repeat("x", 4097)} {
		s := &Server{AgentClient: &http.Client{Transport: integrationTransport(func(*http.Request) (*http.Response, error) { return integrationAgentResponse(200, body) })}}
		if _, e := s.databaseCatalog(t.Context()); e == nil {
			t.Fatal("accepted malformed catalog")
		}
	}
}
