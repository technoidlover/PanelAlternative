package control

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hostingnative/internal/node"
)

func TestAdminFileBackupGlobalBoundary(t *testing.T) {
	for _, tc := range []struct {
		role, account, method string
		scopes                []string
	}{{"user", "acc", "GET", []string{"hosting.read"}}, {"admin", "acc", "POST", []string{"*"}}, {"admin", "", "POST", []string{"hosting.read"}}, {"admin", "", "GET", []string{"server.read"}}} {
		r := httptest.NewRequest(tc.method, "/api/v1/hosting-accounts/host_x/file-backups", strings.NewReader(`{}`))
		r = r.WithContext(context.WithValue(r.Context(), principalContext{}, principal{AccountID: tc.account, Scopes: tc.scopes}))
		w := httptest.NewRecorder()
		(&Server{Role: tc.role}).adminFileBackups(w, r)
		if w.Code != 403 {
			t.Fatal(tc, w.Code)
		}
	}
}
func TestIntegrationAdminFileBackupReplayAndOwnership(t *testing.T) {
	f := newIntegrationFixture(t)
	aid := "host_" + strings.Repeat("a", 24)
	f.exec(`INSERT INTO accounts(id,username,email,hostname,plan_name,lifecycle) VALUES($1,'backupone','b@example.test','b.example.test','basic','ready')`, aid)
	calls := 0
	s := &Server{Store: f.store, Role: "admin", AgentClient: &http.Client{Transport: integrationTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		var q node.FileBackupRequest
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			t.Fatal("bad RPC")
		}
		if q.AccountID != aid || q.Username != "backupone" || !adminFileBackupOperationID.MatchString(q.ID) {
			t.Fatal(q)
		}
		result := node.FileBackupResult{OperationID: q.ID, Action: "create", Status: "ready", Backup: node.FileBackup{ID: "fbk_" + strings.TrimPrefix(q.ID, "fbop_"), AccountID: aid, Username: q.Username, Area: q.Area, Label: q.Label, Status: "ready", SizeBytes: 123, SHA256: strings.Repeat("a", 64), Entries: 2, UncompressedBytes: 20, CreatedAt: time.Now().UTC()}}
		raw, _ := json.Marshal(result)
		return integrationAgentResponse(200, string(raw))
	})}}
	h := s.Handler()
	path := "/api/v1/hosting-accounts/" + aid + "/file-backups"
	body := `{"area":"public_html","label":"before","confirmation":"backupone"}`
	first := f.request(h, "POST", path, f.root, "file-backup-create-01", body, 200)
	replay := f.request(h, "POST", path, f.root, "file-backup-create-01", body, 200)
	if calls != 1 || first.Body.String() != replay.Body.String() {
		t.Fatal("duplicate native action")
	}
	f.request(h, "POST", path, f.root, "file-backup-create-01", strings.Replace(body, "before", "other", 1), 409)
	f.request(h, "POST", path, f.root, "file-backup-invalid-01", strings.Replace(body, `"confirmation":"backupone"`, `"confirmation":"wrong"`, 1), 409)
	if f.count(`SELECT count(*) FROM audit WHERE action='hosting.file_backup.create'`) != 1 {
		t.Fatal("missing mutation audit")
	}
}
