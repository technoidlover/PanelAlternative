package control

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func backupFixture(t *testing.T) (*integrationFixture, string, string, string) {
	t.Helper()
	f, aid, did := databaseUserFixture(t)
	return f, aid, did, "/api/v1/hosting-accounts/" + aid + "/database-backups"
}

func backupResponse(t *testing.T, r *http.Request, status string) *http.Response {
	t.Helper()
	var in backupNodeRequest
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		t.Fatal(err)
	}
	if in.AccountID == "" || in.Generation < 1 || !strings.HasPrefix(in.BackupID, "bkp_") || !strings.HasPrefix(in.DatabaseID, "db_") || in.Name == "" {
		t.Fatal("missing fenced backup request")
	}
	result := backupNodeResult{Status: status, ID: in.BackupID, Engine: in.Engine}
	if status != "absent" {
		result.SizeBytes = 42
		result.SHA256 = strings.Repeat("a", 64)
	}
	raw, _ := json.Marshal(result)
	response, err := integrationAgentResponse(200, string(raw))
	if err != nil {
		t.Fatal(err)
	}
	return response
}

func TestIntegrationDatabaseBackupLifecycleRestoreAndDeletion(t *testing.T) {
	f, aid, did, ep := backupFixture(t)
	body := `{"database_id":"` + did + `","label":"before_change"}`
	response := f.request(f.admin, "POST", ep, f.root, "create-first-backup", body, 202)
	job := integrationJSON[map[string]string](t, response)["job_id"]
	replay := f.request(f.admin, "POST", ep, f.root, "create-first-backup", body, 202)
	if integrationJSON[map[string]string](t, replay)["job_id"] != job {
		t.Fatal("backup replay created extra job")
	}
	f.request(f.admin, "POST", ep, f.root, "create-first-backup", strings.Replace(body, "before_change", "other", 1), 409)
	rows, err := f.store.hostingDatabaseBackups(f.ctx, aid)
	if err != nil || len(rows) != 1 || rows[0].Status != "queued" {
		t.Fatal("missing queued backup")
	}
	bid := rows[0].ID
	f.step(f.worker(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/v1/database-backups/create" {
			t.Fatal("backup incorrectly applied hosting")
		}
		return backupResponse(t, r, "ready"), nil
	}))
	account, err := f.store.account(f.ctx, aid)
	if err != nil || account.Lifecycle != "ready" {
		t.Fatal("backup changed hosting lifecycle")
	}
	reader := f.key([]string{"hosting.read"}, aid)
	view := f.request(f.user, "GET", ep, reader, "", "", 200)
	if !strings.Contains(view.Body.String(), `"status":"ready"`) || strings.Contains(view.Body.String(), "/var/lib/") {
		t.Fatal("backup metadata invalid or private path leaked")
	}
	// A ready backup remains usable after its source is deleted.
	f.request(f.admin, "DELETE", "/api/v1/hosting-accounts/"+aid+"/databases/"+did, f.root, "delete-backup-source", "", 202)
	f.step(f.successWorker())
	f.request(f.admin, "POST", ep+"/"+bid+"/restore", f.root, "restore-backup-clone", `{"name":"restored"}`, 202)
	f.request(f.admin, "DELETE", ep+"/"+bid, f.root, "delete-busy-backup", "", 409)
	calls := 0
	f.step(f.worker(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			if r.URL.Path != "/v1/accounts/apply" {
				t.Fatal("clone not provisioned before restore")
			}
			return integrationAgentResponse(200, `{"status":"applied"}`)
		}
		if r.URL.Path != "/v1/database-backups/restore" {
			t.Fatal("unexpected restore endpoint")
		}
		return backupResponse(t, r, "restored"), nil
	}))
	if calls != 2 {
		t.Fatal("restore omitted apply/import step")
	}
	dbs, err := f.store.hostingDatabases(f.ctx, aid)
	if err != nil || len(dbs) != 2 || dbs[0].State != "absent" || dbs[1].Name != "restored" {
		t.Fatal("restore overwrote source or lost target")
	}
	f.request(f.admin, "POST", ep+"/"+bid+"/restore", f.root, "restore-existing-name", `{"name":"restored"}`, 409)
	f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/suspend", f.root, "suspend-with-backup", `{"reason":"billing_suspended"}`, 202)
	f.step(f.successWorker())
	f.request(f.admin, "POST", ep+"/"+bid+"/restore", f.root, "restore-suspended", `{"name":"blocked"}`, 409)
	f.request(f.admin, "DELETE", ep+"/"+bid, f.root, "delete-suspended-backup", "", 202)
	f.step(f.worker(func(r *http.Request) (*http.Response, error) { return backupResponse(t, r, "absent"), nil }))
	if f.count(`SELECT count(*) FROM hosting_database_backups WHERE id=$1 AND status='absent' AND size_bytes=0 AND sha256=''`, bid) != 1 {
		t.Fatal("backup delete retained artifact metadata")
	}
	f.request(f.admin, "POST", ep+"/"+bid+"/restore", f.root, "restore-deleted-backup", `{"name":"missing"}`, 409)
}

func TestIntegrationDatabaseBackupAuthorizationAndValidation(t *testing.T) {
	f, aid, did, ep := backupFixture(t)
	bid, _ := f.create("backupother")
	f.step(f.successWorker())
	body := `{"database_id":"` + did + `","label":"snapshot"}`
	for _, scope := range []string{"hosting.databases", "hosting.database_users", "hosting.read"} {
		f.request(f.admin, "POST", ep, f.key([]string{scope}, ""), "scope-check-"+scope, body, 403)
	}
	f.request(f.user, "POST", ep, f.key([]string{"hosting.read"}, aid), "backup-user-mutation", body, 405)
	f.request(f.user, "GET", ep, f.key([]string{"hosting.read"}, bid), "", "", 404)
	f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+bid+"/database-backups", f.root, "cross-backup-source", body, 404)
	for i, b := range []string{strings.Replace(body, "snapshot", "../escape", 1), strings.TrimSuffix(body, "}") + `,"path":"/etc/passwd"}`, `{"database_id":"missing","label":"snapshot"}`} {
		want := 400
		if i == 2 {
			want = 404
		}
		f.request(f.admin, "POST", ep, f.root, "invalid-backup-"+string(rune('a'+i)), b, want)
	}
	f.request(f.admin, "POST", ep, f.key([]string{"hosting.database_backups"}, ""), "scoped-valid-backup", body, 202)
	f.step(f.worker(func(r *http.Request) (*http.Response, error) { return backupResponse(t, r, "ready"), nil }))
	f.request(f.admin, "POST", ep, f.root, "backup-label-reuse", body, 409)
	f.request(f.admin, "DELETE", "/api/v1/hosting-accounts/"+aid, f.root, "delete-backup-hosting", "", 202)
	f.step(f.successWorker())
	if f.count(`SELECT count(*) FROM hosting_database_backups WHERE account_id=$1 AND status='absent' AND size_bytes=0 AND sha256=''`, aid) != 1 {
		t.Fatal("hosting delete retained backup")
	}
}

func TestIntegrationDatabaseBackupFailureDoesNotFailHosting(t *testing.T) {
	f, aid, did, ep := backupFixture(t)
	response := f.request(f.admin, "POST", ep, f.root, "failing-backup-job", `{"database_id":"`+did+`","label":"failure"}`, 202)
	jid := integrationJSON[map[string]string](t, response)["job_id"]
	f.exec(`UPDATE jobs SET attempts=4 WHERE id=$1`, jid)
	f.step(f.worker(func(r *http.Request) (*http.Response, error) {
		return integrationAgentResponse(200, `{"status":"ready","id":"wrong","engine":"postgresql","size_bytes":42,"sha256":"`+strings.Repeat("a", 64)+`"}`)
	}))
	a, err := f.store.account(f.ctx, aid)
	if err != nil || a.Lifecycle != "ready" {
		t.Fatal("backup failure altered running hosting")
	}
	if f.count(`SELECT count(*) FROM hosting_database_backups WHERE account_id=$1 AND status='failed' AND size_bytes=0 AND sha256=''`, aid) != 1 {
		t.Fatal("failed backup reported ready")
	}
}
