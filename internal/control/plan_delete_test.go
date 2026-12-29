package control

import (
	"context"
	"fmt"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func planDeleteBody(name string, version int) string {
	return fmt.Sprintf(`{"expected_version":%d,"confirm_name":%q}`, version, name)
}

func TestPlanDeleteStrictInput(t *testing.T) {
	for _, body := range []string{
		"", `null`, `[]`, `{}`, `{"expected_version":1}`, `{"confirm_name":"unused"}`,
		`{"expected_version":0,"confirm_name":"unused"}`, `{"expected_version":-1,"confirm_name":"unused"}`,
		`{"expected_version":1.5,"confirm_name":"unused"}`, `{"expected_version":"1","confirm_name":"unused"}`,
		`{"expected_version":null,"confirm_name":"unused"}`, `{"expected_version":2147483648,"confirm_name":"unused"}`,
		`{"expected_version":1,"confirm_name":null}`, `{"expected_version":1,"confirm_name":"other"}`,
		`{"expected_version":1,"confirm_name":"unused","extra":true}`,
		`{"expected_version":1,"expected_version":1,"confirm_name":"unused"}`,
		`{"expected_version":1,"confirm_name":"unused","confirm_name":"unused"}`,
		`{"Expected_Version":1,"confirm_name":"unused"}`,
		`{"expected_version":1,"confirm_name":"unused"} {}`, strings.Repeat(" ", 16385),
	} {
		r := httptest.NewRequest("DELETE", "/api/v1/plans/unused", strings.NewReader(body))
		r.SetPathValue("name", "unused")
		w := httptest.NewRecorder()
		if _, ok := decodePlanDelete(w, r); ok || w.Code != 400 {
			t.Fatalf("accepted %q: %d %s", body, w.Code, w.Body.String())
		}
	}
	body := " {\n\"confirm_name\":\"unused\", \"expected_version\":1 } "
	r := httptest.NewRequest("DELETE", "/", strings.NewReader(body))
	r.SetPathValue("name", "unused")
	in, ok := decodePlanDelete(httptest.NewRecorder(), r)
	raw, _ := io.ReadAll(r.Body)
	if !ok || in.ExpectedVersion != 1 || in.ConfirmName != "unused" || string(raw) != body {
		t.Fatal("valid input or exact replay bytes changed", in, string(raw))
	}
}

func TestPlanDeleteGuardsBeforeDatabase(t *testing.T) {
	for _, tc := range []struct {
		role, account, query, name string
		scopes                     []string
		want                       int
	}{
		{"user", "", "", "unused", []string{"*"}, 403},
		{"admin", "tenant", "", "unused", []string{"*"}, 403},
		{"admin", "", "", "unused", []string{"plans.read"}, 403},
		{"admin", "", "?unexpected=1", "unused", []string{"plans.manage"}, 400},
		{"admin", "", "?", "unused", []string{"*"}, 400},
		{"admin", "", "", "invalid/name", []string{"*"}, 400},
	} {
		s := &Server{Role: tc.role}
		r := httptest.NewRequest("DELETE", "/api/v1/plans/unused"+tc.query, strings.NewReader(`{}`))
		r.SetPathValue("name", tc.name)
		r = r.WithContext(context.WithValue(r.Context(), principalContext{}, principal{AccountID: tc.account, Scopes: tc.scopes}))
		w := httptest.NewRecorder()
		require("plans.manage", s.deletePlan)(w, r)
		integrationStatus(t, w, tc.want)
	}
}

func planDeleteFixture(t *testing.T) (*integrationFixture, string) {
	t.Helper()
	f := newIntegrationFixture(t)
	p := testPlan()
	p.Name = "delete_fixture"
	f.request(f.admin, "POST", "/api/v1/plans", f.root, "create-delete-fixture", planBody(p, 0), 201)
	return f, "/api/v1/plans/" + p.Name
}

func TestIntegrationPlanDeleteAuthorization(t *testing.T) {
	f, ep := planDeleteFixture(t)
	body := planDeleteBody("delete_fixture", 1)
	f.request(f.admin, "DELETE", ep, "", "no-auth-delete", body, 401)
	f.request(f.admin, "DELETE", ep, f.key([]string{"plans.read"}, ""), "reader-delete", body, 403)
	aid, _ := f.create("deletescope")
	bound := f.key([]string{"hosting.read"}, aid)
	f.exec(`UPDATE api_keys SET scopes='["*"]' WHERE secret_hash=$1`, hash(bound))
	f.request(f.admin, "DELETE", ep, bound, "bound-delete", body, 403)
	f.request(f.user, "DELETE", ep, bound, "user-delete", body, 404)
	manager := f.key([]string{"plans.manage"}, "")
	f.request(f.user, "DELETE", ep, manager, "global-user-delete", body, 403)
	integrationStatus(t, integrationRequest(f.admin, "DELETE", ep, f.root, "ip-denied-delete", body, "203.0.113.10:1234"), 403)
	f.request(f.admin, "DELETE", ep, manager, "authorized-delete", body, 200)
}

func TestIntegrationPlanDeleteValidationAndReplay(t *testing.T) {
	f, ep := planDeleteFixture(t)
	body := planDeleteBody("delete_fixture", 1)
	f.request(f.admin, "DELETE", ep, f.root, "", body, 400)
	f.request(f.admin, "DELETE", ep+"?unused=1", f.root, "query-delete", body, 400)
	f.request(f.admin, "DELETE", ep, f.root, "bad-body-delete", `{"expected_version":1,"confirm_name":"delete_fixture","extra":1}`, 400)
	f.request(f.admin, "DELETE", ep, f.root, "bad-confirm-delete", planDeleteBody("other", 1), 400)
	w := f.request(f.admin, "DELETE", ep, f.root, "stale-delete", planDeleteBody("delete_fixture", 2), 409)
	assertPlanProblem(t, w, "version_conflict")
	f.request(f.admin, "DELETE", "/api/v1/plans/missing_package", f.root, "missing-delete", planDeleteBody("missing_package", 1), 404)
	if f.count(`SELECT count(*) FROM plan_idempotency WHERE request_key LIKE '%delete%'`) != 1 {
		t.Fatal("rejected delete persisted replay state") // Only fixture creation exists.
	}
	auditBefore := f.count(`SELECT count(*) FROM audit`)
	jobsBefore := f.count(`SELECT count(*) FROM jobs`)
	w = f.request(f.admin, "DELETE", ep, f.root, "success-delete", body, 200)
	result := integrationJSON[struct {
		Name    string `json:"name"`
		Deleted bool   `json:"deleted"`
		Version int    `json:"version"`
	}](t, w)
	if result.Name != "delete_fixture" || !result.Deleted || result.Version != 1 {
		t.Fatal(w.Body.String())
	}
	if f.count(`SELECT count(*) FROM plans WHERE name='delete_fixture'`) != 0 || f.count(`SELECT count(*) FROM plan_versions WHERE name='delete_fixture'`) != 1 {
		t.Fatal("catalog not removed or immutable history destroyed")
	}
	if f.count(`SELECT count(*) FROM audit`) != auditBefore+1 || f.count(`SELECT count(*) FROM audit WHERE action='plan.delete:delete_fixture:v1'`) != 1 || f.count(`SELECT count(*) FROM jobs`) != jobsBefore {
		t.Fatal("deletion audit/jobs mismatch")
	}
	replay := f.request(f.admin, "DELETE", ep, f.root, "success-delete", body, 200)
	if replay.Body.String() != w.Body.String() || f.count(`SELECT count(*) FROM audit`) != auditBefore+1 {
		t.Fatal("replay changed response or duplicated audit")
	}
	w = f.request(f.admin, "DELETE", ep, f.root, "success-delete", planDeleteBody("delete_fixture", 2), 409)
	assertPlanProblem(t, w, "idempotency_conflict")
	f.request(f.admin, "DELETE", ep, f.root, "fresh-repeat-delete", body, 404)
	f.request(f.admin, "GET", ep+"/versions", f.root, "", "", 404)
	for _, p := range integrationJSON[struct {
		Data []Plan `json:"data"`
	}](t, f.request(f.admin, "GET", "/api/v1/plans", f.root, "", "", 200)).Data {
		if p.Name == "delete_fixture" {
			t.Fatal("deleted package remains in catalog")
		}
	}
	p := testPlan()
	p.Name = "delete_fixture"
	f.request(f.admin, "POST", "/api/v1/plans", f.root, "reuse-deleted-name", planBody(p, 0), 409)
	if err := f.store.Migrate(f.ctx); err != nil {
		t.Fatal(err)
	}
	if f.count(`SELECT count(*) FROM plans WHERE name='delete_fixture'`) != 0 {
		t.Fatal("migration resurrected deleted package")
	}
}

func TestIntegrationPlanDeleteReferencesAndLastActive(t *testing.T) {
	f, ep := planDeleteFixture(t)
	aid, _ := f.create("deleteref")
	f.exec(`UPDATE accounts SET plan_name='delete_fixture',plan_version=1 WHERE id=$1`, aid)
	for _, state := range []string{"provisioning", "ready", "failed", "deleting", "deleted"} {
		f.exec(`UPDATE accounts SET lifecycle=$1 WHERE id=$2`, state, aid)
		w := f.request(f.admin, "DELETE", ep, f.root, "referenced-delete-"+state, planDeleteBody("delete_fixture", 1), 409)
		assertPlanProblem(t, w, "plan_in_use")
	}
	f.exec(`UPDATE accounts SET plan_name='basic',plan_version=1 WHERE id=$1`, aid)
	f.exec(`UPDATE plans SET active=false WHERE name<>'delete_fixture'`)
	w := f.request(f.admin, "DELETE", ep, f.root, "last-active-delete", planDeleteBody("delete_fixture", 1), 409)
	assertPlanProblem(t, w, "last_active_plan")
	// Inactive packages can be removed even when the existing catalog has no active plan.
	f.exec(`UPDATE plans SET active=false WHERE name='delete_fixture'`)
	f.request(f.admin, "DELETE", ep, f.root, "inactive-delete", planDeleteBody("delete_fixture", 1), 200)
}

func TestIntegrationPlanDeleteForeignKeyBackstop(t *testing.T) {
	f, ep := planDeleteFixture(t)
	f.exec(`CREATE TABLE package_reference_probe(name text REFERENCES plans(name))`)
	f.exec(`INSERT INTO package_reference_probe VALUES('delete_fixture')`)
	w := f.request(f.admin, "DELETE", ep, f.root, "foreign-reference-delete", planDeleteBody("delete_fixture", 1), 409)
	assertPlanProblem(t, w, "plan_in_use")
	if f.count(`SELECT count(*) FROM plans WHERE name='delete_fixture'`) != 1 || f.count(`SELECT count(*) FROM plan_idempotency WHERE request_key='foreign-reference-delete'`) != 0 {
		t.Fatal("foreign-key rejection changed state")
	}
}

func TestIntegrationPlanDeletePreservesAllRevisions(t *testing.T) {
	f, ep := planDeleteFixture(t)
	p := testPlan()
	p.Name = "delete_fixture"
	p.CPUPercent = 250
	p = publishTestPlan(f, p)
	f.request(f.admin, "DELETE", ep, f.root, "delete-published-package", planDeleteBody(p.Name, p.Version), 200)
	if f.count(`SELECT count(*) FROM plan_versions WHERE name='delete_fixture'`) != 2 || f.count(`SELECT count(*) FROM plans WHERE name='delete_fixture'`) != 0 {
		t.Fatal("deleting a published catalog entry damaged revision history")
	}
}

func TestIntegrationPlanDeleteCookieCSRF(t *testing.T) {
	f, ep := planDeleteFixture(t)
	cookie, session := browserIntegrationLogin(t, f, f.key([]string{"plans.manage", "panel.login"}, ""))
	body := planDeleteBody("delete_fixture", 1)
	for _, tc := range []struct{ origin, csrf string }{
		{browserAdminOrigin, ""}, {browserAdminOrigin, "wrong"}, {"", session.CSRF}, {browserUserOrigin, session.CSRF},
	} {
		w := browserIntegrationRequest(f.admin, "DELETE", browserAdminOrigin+ep, tc.origin, tc.csrf, body, cookie)
		integrationStatus(t, w, 403)
		assertPlanProblem(t, w, "csrf_failed")
	}
	integrationStatus(t, browserIntegrationRequest(f.admin, "DELETE", browserAdminOrigin+ep, browserAdminOrigin, session.CSRF, body, cookie), 200)
}

func awaitPlanDeleteBlocked(t *testing.T, f *integrationFixture, pid int, done <-chan *httptest.ResponseRecorder) {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case w := <-done:
			t.Fatalf("mutation crossed lock fence: %d %s", w.Code, w.Body.String())
		case <-deadline.C:
			t.Fatal("mutation did not block on expected catalog row")
		case <-ticker.C:
			if f.count(`SELECT count(*) FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid))`, pid) > 0 {
				return
			}
		}
	}
}

func TestIntegrationPlanDeleteAssignmentFences(t *testing.T) {
	for _, assignmentFirst := range []bool{true, false} {
		t.Run(fmt.Sprint(assignmentFirst), func(t *testing.T) {
			f, ep := planDeleteFixture(t)
			tx, err := f.store.DB.BeginTx(f.ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			var pid int
			if err := tx.QueryRowContext(f.ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
				t.Fatal(err)
			}
			if assignmentFirst {
				// Same FOR SHARE fence as selectActivePlan; deletion must observe the committed account.
				_, err = tx.ExecContext(f.ctx, `SELECT version FROM plans WHERE name='delete_fixture' FOR SHARE`)
			} else {
				// Same FOR UPDATE + DELETE fence as deletePlan; assignment must recheck existence.
				_, err = tx.ExecContext(f.ctx, `SELECT version FROM plans WHERE name='delete_fixture' FOR UPDATE`)
				if err == nil {
					_, err = tx.ExecContext(f.ctx, `DELETE FROM plans WHERE name='delete_fixture'`)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan *httptest.ResponseRecorder, 1)
			go func() {
				if assignmentFirst {
					done <- integrationRequest(f.admin, "DELETE", ep, f.root, "assignment-first-delete", planDeleteBody("delete_fixture", 1), "127.0.0.1:12345")
				} else {
					done <- integrationRequest(f.admin, "POST", "/api/v1/hosting-accounts", f.root, "delete-first-assignment", `{"username":"deletefence","email":"owner@example.com","hostname":"deletefence.example.com","plan_name":"delete_fixture"}`, "127.0.0.1:12345")
				}
			}()
			awaitPlanDeleteBlocked(t, f, pid, done)
			if assignmentFirst {
				_, err = tx.ExecContext(f.ctx, `INSERT INTO accounts(id,username,email,hostname,plan_name,plan_version,lifecycle) VALUES('delete_fence_account','deletefence','owner@example.com','deletefence.example.com','delete_fixture',1,'provisioning')`)
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := tx.Commit(); err != nil {
				t.Fatal(err)
			}
			select {
			case w := <-done:
				if assignmentFirst {
					integrationStatus(t, w, 409)
					assertPlanProblem(t, w, "plan_in_use")
				} else {
					integrationStatus(t, w, 400)
					assertPlanProblem(t, w, "invalid_plan")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("mutation did not finish after releasing catalog fence")
			}
		})
	}
}
