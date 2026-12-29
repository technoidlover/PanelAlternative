package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func accountQuotaBody(revision int64, disk any) string {
	b, _ := json.Marshal(map[string]any{"expected_revision": revision, "disk_bytes": disk})
	return string(b)
}

func TestAccountQuotaStrictInputAndEffectivePlan(t *testing.T) {
	for _, disk := range []any{nil, int64(0), int64(8388608), int64(8589934592)} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(accountQuotaBody(0, disk)))
		if _, ok := decodeAccountQuota(httptest.NewRecorder(), r); !ok {
			t.Fatal("rejected valid quota", disk)
		}
	}
	for _, body := range []string{
		``, `null`, `[]`, `{}`, `{"expected_revision":0}`, `{"disk_bytes":null}`,
		`{"expected_revision":null,"disk_bytes":null}`, `{"expected_revision":-1,"disk_bytes":null}`,
		`{"expected_revision":0.5,"disk_bytes":null}`, `{"expected_revision":"0","disk_bytes":null}`,
		`{"expected_revision":9223372036854775808,"disk_bytes":null}`,
		`{"expected_revision":0,"disk_bytes":-1}`, `{"expected_revision":0,"disk_bytes":8388609}`,
		`{"expected_revision":0,"disk_bytes":8589935616}`, `{"expected_revision":0,"disk_bytes":"8388608"}`,
		`{"expected_revision":0,"disk_bytes":8388608.5}`, `{"expected_revision":0,"disk_bytes":null,"extra":true}`,
		`{"expected_revision":0,"disk_bytes":null,"disk_bytes":null}`,
		`{"expected_revision":0,"expected_revision":0,"disk_bytes":null}`,
		`{"Expected_revision":0,"disk_bytes":null}`, `{"expected_revision":0,"disk_bytes":null} {}`,
		strings.Repeat(" ", 16385),
	} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		w := httptest.NewRecorder()
		if _, ok := decodeAccountQuota(w, r); ok || w.Code != 400 {
			t.Fatalf("accepted %q: %d %s", body, w.Code, w.Body.String())
		}
	}
	a := Account{Plan: snapshotPlan(testPlan())}
	base := a.Plan
	if a.effectiveDisk() != base.DiskBytes || a.effectivePlan() != base {
		t.Fatal("default quota does not use pinned package")
	}
	disk := int64(8388608)
	a.DiskQuotaOverrideBytes = &disk
	p := a.effectivePlan()
	if p.DiskBytes != disk || a.Plan != base || p.Inodes != base.Inodes || p.CPUPercent != base.CPUPercent || p.MemoryBytes != base.MemoryBytes || p.TasksMax != base.TasksMax {
		t.Fatal("effective quota changed base or unrelated limits", a, p)
	}
	b, _ := json.Marshal(Account{})
	if !strings.Contains(string(b), `"disk_quota_override_bytes":null`) || !strings.Contains(string(b), `"quota_revision":0`) || !knownScopes["hosting.quota"] {
		t.Fatal("missing nullable quota metadata or scope", string(b))
	}
}

func TestAccountQuotaGlobalAdminGuards(t *testing.T) {
	for _, tc := range []struct {
		role, account string
		scopes        []string
	}{
		{"user", "", []string{"*"}}, {"admin", "tenant", []string{"*"}},
		{"admin", "", []string{"hosting.modify"}}, {"admin", "", []string{"hosting.runtime"}},
	} {
		r := httptest.NewRequest("POST", "/", nil)
		r = r.WithContext(context.WithValue(r.Context(), principalContext{}, principal{AccountID: tc.account, Scopes: tc.scopes}))
		w := httptest.NewRecorder()
		(&Server{Role: tc.role}).setAccountQuota(w, r)
		integrationStatus(t, w, 403)
	}
}

func accountQuotaFixture(t *testing.T) (*integrationFixture, string, string) {
	t.Helper()
	f := newIntegrationFixture(t)
	aid, _ := f.create("overridequota")
	f.step(f.successWorker())
	return f, aid, "/api/v1/hosting-accounts/" + aid + "/quota"
}

func quotaAccount(t *testing.T, f *integrationFixture, aid string) Account {
	t.Helper()
	a, err := f.store.account(f.ctx, aid)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestIntegrationAccountQuotaRevisionReplayResetAndPlanChange(t *testing.T) {
	f, aid, ep := accountQuotaFixture(t)
	base := quotaAccount(t, f, aid).Plan
	f.exec(`UPDATE accounts SET restrictions='["billing_suspended","admin_suspended"]' WHERE id=$1`, aid)
	f.request(f.admin, "POST", ep, f.root, "quota-override-one", accountQuotaBody(0, 33554432), 202)
	a := quotaAccount(t, f, aid)
	if a.QuotaRevision != 1 || a.DiskQuotaOverrideBytes == nil || *a.DiskQuotaOverrideBytes != 33554432 || a.Plan != base || a.Lifecycle != "provisioning" {
		t.Fatal(a)
	}
	var generation int64
	if err := f.store.DB.QueryRowContext(f.ctx, `SELECT node_generation FROM accounts WHERE id=$1`, aid).Scan(&generation); err != nil || generation != 2 {
		t.Fatal("quota mutation did not increment generation once", generation, err)
	}
	if f.count(`SELECT count(*) FROM jobs WHERE account_id=$1 AND generation=2 AND operation='apply'`, aid) != 1 || f.count(`SELECT count(*) FROM audit WHERE account_id=$1 AND action='hosting.quota'`, aid) != 1 {
		t.Fatal("missing quota job/audit")
	}
	w := f.request(f.admin, "POST", ep, f.root, "quota-override-one", accountQuotaBody(0, 33554432), 202)
	if integrationJSON[map[string]string](t, w)["replayed"] != "true" || quotaAccount(t, f, aid).QuotaRevision != 1 {
		t.Fatal("replay changed quota revision")
	}
	w = f.request(f.admin, "POST", ep, f.root, "quota-override-one", accountQuotaBody(0, nil), 409)
	assertPlanProblem(t, w, "idempotency_conflict")
	f.step(f.successWorker())
	w = f.request(f.admin, "POST", ep, f.root, "quota-stale-reset", accountQuotaBody(0, nil), 409)
	assertPlanProblem(t, w, "revision_conflict")
	f.request(f.admin, "POST", ep, f.root, "quota-reset-one", accountQuotaBody(1, nil), 202)
	f.step(f.successWorker())
	a = quotaAccount(t, f, aid)
	if a.QuotaRevision != 2 || a.DiskQuotaOverrideBytes != nil || a.effectiveDisk() != base.DiskBytes {
		t.Fatal("null did not restore package", a)
	}
	f.request(f.admin, "POST", ep, f.root, "quota-override-two", accountQuotaBody(2, 8388608), 202)
	f.step(f.successWorker())
	f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/change-plan", f.root, "quota-change-plan", `{"plan_name":"business"}`, 202)
	f.step(f.successWorker())
	a = quotaAccount(t, f, aid)
	if a.QuotaRevision != 4 || a.DiskQuotaOverrideBytes != nil || a.PlanName != "business" || !reflect.DeepEqual(a.Restrictions, []string{"billing_suspended", "admin_suspended"}) {
		t.Fatal("plan change did not reset quota or preserve independent restrictions", a)
	}
	// Even applying the same package revision explicitly resets quota and advances CAS.
	f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/change-plan", f.root, "quota-reapply-plan", `{"plan_name":"business"}`, 202)
	if quotaAccount(t, f, aid).QuotaRevision != 5 {
		t.Fatal("same-package selection did not advance quota revision")
	}
}

func TestIntegrationAccountQuotaAuthorizationValidationAndLifecycle(t *testing.T) {
	f, aid, ep := accountQuotaFixture(t)
	body := accountQuotaBody(0, 8388608)
	f.request(f.admin, "POST", ep, "", "quota-anonymous", body, 401)
	for _, scope := range []string{"hosting.read", "hosting.modify", "hosting.runtime", "hosting.change_plan"} {
		f.request(f.admin, "POST", ep, f.key([]string{scope}, ""), "quota-denied-"+scope, body, 403)
	}
	bound := f.key([]string{"hosting.read"}, aid)
	f.exec(`UPDATE api_keys SET scopes='["*"]' WHERE secret_hash=$1`, hash(bound))
	f.request(f.admin, "POST", ep, bound, "quota-bound", body, 403)
	f.request(f.user, "POST", ep, bound, "quota-user", body, 404)
	manager := f.key([]string{"hosting.quota"}, "")
	f.request(f.user, "POST", ep, manager, "quota-global-user", body, 403)
	f.request(f.admin, "POST", ep, manager, "", body, 400)
	f.request(f.admin, "POST", ep+"?unexpected=true", manager, "quota-query", body, 400)
	for i, raw := range []string{`{}`, `{"expected_revision":0}`, `{"expected_revision":0,"disk_bytes":8388609}`, `{"expected_revision":0,"disk_bytes":null,"runtime":"php"}`} {
		f.request(f.admin, "POST", ep, manager, fmt.Sprintf("quota-invalid-%d", i), raw, 400)
	}
	f.request(f.admin, "POST", "/api/v1/hosting-accounts/missing/quota", manager, "quota-missing", body, 404)
	for _, state := range []string{"provisioning", "deleting", "deleted"} {
		f.exec(`UPDATE accounts SET lifecycle=$1 WHERE id=$2`, state, aid)
		f.request(f.admin, "POST", ep, manager, "quota-state-"+state, body, 409)
	}
	f.exec(`UPDATE accounts SET lifecycle='ready' WHERE id=$1`, aid)
	f.request(f.admin, "POST", ep, manager, "quota-valid-manager", body, 202)
	f.request(f.admin, "POST", ep, manager, "quota-active-job", accountQuotaBody(1, nil), 409)
	if quotaAccount(t, f, aid).QuotaRevision != 1 || f.count(`SELECT count(*) FROM idempotency WHERE request_key LIKE 'quota-%'`) != 1 {
		t.Fatal("rejected requests changed quota or ledger")
	}
}

func TestIntegrationAccountQuotaCookieCSRF(t *testing.T) {
	f, _, ep := accountQuotaFixture(t)
	cookie, session := browserIntegrationLogin(t, f, f.key([]string{"hosting.quota", "panel.login"}, ""))
	body := accountQuotaBody(0, nil)
	for _, tc := range []struct{ origin, csrf string }{{browserAdminOrigin, ""}, {browserAdminOrigin, "wrong"}, {"", session.CSRF}, {browserUserOrigin, session.CSRF}} {
		w := browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+ep, tc.origin, tc.csrf, body, cookie)
		integrationStatus(t, w, 403)
		assertPlanProblem(t, w, "csrf_failed")
	}
	integrationStatus(t, browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+ep, browserAdminOrigin, session.CSRF, body, cookie), 202)
}

func TestIntegrationAccountQuotaWorkerAndUsageEffectiveWithoutRuntimeGate(t *testing.T) {
	f, aid, ep := accountQuotaFixture(t)
	base := quotaAccount(t, f, aid).Plan
	for i, runtime := range []string{"static", "php", "node", "java", "dotnet"} {
		f.exec(`UPDATE accounts SET runtime=$1,runtime_version='fixture',entrypoint='main',node_port=20001,restrictions='["billing_suspended","admin_suspended"]' WHERE id=$2`, runtime, aid)
		// A capability call would fail the test. Desired quota queues with no agent present.
		f.admin = (&Server{Store: f.store, Role: "admin"}).Handler()
		f.request(f.admin, "POST", ep, f.root, fmt.Sprintf("quota-runtime-%d", i), accountQuotaBody(int64(i), 8388608), 202)
		seen := false
		worker := f.worker(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path != "/v1/accounts/apply" {
				t.Fatalf("unexpected runtime/capability probe: %s", r.URL)
			}
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			if payload["disk_bytes"] != float64(8388608) || payload["inodes"] != float64(base.Inodes) || payload["cpu_percent"] != float64(base.CPUPercent) || payload["memory_bytes"] != float64(base.MemoryBytes) || payload["tasks_max"] != float64(base.TasksMax) || payload["suspended"] != true {
				t.Fatal("override changed unrelated desired state", payload)
			}
			if runtime != "static" && payload["runtime"] != runtime {
				t.Fatal("runtime changed", payload)
			}
			seen = true
			return integrationAgentResponse(200, `{"status":"applied","quota_over_limit":true}`)
		})
		f.step(worker)
		if !seen || quotaAccount(t, f, aid).Plan != base {
			t.Fatal("worker not called or base package changed")
		}
	}
	sample := quotaTestSample() // Native sample is still 128 MiB; desired override is 8 MiB.
	client := &http.Client{Transport: integrationTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/v1/quota" {
			t.Fatal(r.URL)
		}
		return quotaTestResponse(sample)
	})}
	f.user = (&Server{Store: f.store, Role: "user", AgentClient: client}).Handler()
	out := integrationJSON[map[string]any](t, f.request(f.user, "GET", strings.TrimSuffix(ep, "quota")+"usage", f.key([]string{"hosting.read"}, aid), "", "", 200))
	if out["plan_disk_limit_bytes"] != float64(base.DiskBytes) || out["disk_limit_bytes"] != float64(8388608) || out["applied_disk_limit_bytes"] != float64(sample.LimitBytes) || out["over_limit"] != true {
		t.Fatal("usage lost base/effective/applied distinction", out)
	}
	// The monitor compares consumption with the override, not the larger base package.
	f.exec(`UPDATE accounts SET restrictions='["billing_suspended","admin_suspended"]' WHERE id=$1`, aid)
	worker := f.successWorker()
	if err := worker.queueQuotaChange(f.ctx, aid, sample); err != nil {
		t.Fatal(err)
	}
	if f.count(`SELECT count(*) FROM jobs WHERE account_id=$1 AND status='queued'`, aid) != 1 {
		t.Fatal("quota monitor ignored effective disk limit")
	}
}

func TestIntegrationAccountQuotaConcurrentCASAndRollback(t *testing.T) {
	f, aid, ep := accountQuotaFixture(t)
	start := make(chan struct{})
	results := make(chan *httptest.ResponseRecorder, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			results <- integrationRequest(f.admin, "POST", ep, f.root, fmt.Sprintf("quota-concurrent-%d", i), accountQuotaBody(0, 8388608+1024*i), "127.0.0.1:12345")
		}(i)
	}
	close(start)
	wg.Wait()
	close(results)
	winners := 0
	for w := range results {
		if w.Code == 202 {
			winners++
		} else {
			integrationStatus(t, w, 409)
		}
	}
	if winners != 1 || quotaAccount(t, f, aid).QuotaRevision != 1 || f.count(`SELECT count(*) FROM jobs WHERE account_id=$1 AND status='queued'`, aid) != 1 {
		t.Fatal("concurrent updates did not serialize")
	}
	f.step(f.successWorker())
	before := quotaAccount(t, f, aid)
	jobs := f.count(`SELECT count(*) FROM jobs`)
	f.exec(`CREATE FUNCTION reject_quota_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.action='hosting.quota' THEN RAISE EXCEPTION 'quota audit failure' USING ERRCODE='23514'; END IF; RETURN NEW; END $$;
CREATE TRIGGER reject_quota_audit BEFORE INSERT ON audit FOR EACH ROW EXECUTE FUNCTION reject_quota_audit()`)
	f.request(f.admin, "POST", ep, f.root, "quota-atomic-rollback", accountQuotaBody(1, nil), 500)
	if after := quotaAccount(t, f, aid); !reflect.DeepEqual(after, before) || f.count(`SELECT count(*) FROM jobs`) != jobs || f.count(`SELECT count(*) FROM idempotency WHERE request_key='quota-atomic-rollback'`) != 0 {
		t.Fatal("audit failure retained quota, job or replay changes")
	}
	f.exec(`DROP TRIGGER reject_quota_audit ON audit`)
	f.exec(`UPDATE accounts SET quota_revision=$1 WHERE id=$2`, int64(math.MaxInt64), aid)
	w := f.request(f.admin, "POST", ep, f.root, "quota-exhausted", accountQuotaBody(math.MaxInt64, nil), 409)
	assertPlanProblem(t, w, "revision_exhausted")
}

func TestIntegrationAccountQuotaMigrationFromV3AndConstraints(t *testing.T) {
	f := newIntegrationFixture(t)
	s := emptyMigrationStore(t, f)
	if err := s.migrate(f.ctx, schemaMigrations()[:3]); err != nil {
		t.Fatal(err)
	}
	legacy := &integrationFixture{t: t, ctx: f.ctx, store: s}
	legacy.exec(`INSERT INTO accounts(id,username,email,hostname,plan_name,lifecycle,restrictions) VALUES('quota_upgrade','quotaupgrade','owner@example.com','quotaupgrade.example.com','basic','ready','["billing_suspended"]')`)
	const snapshot = `SELECT (to_jsonb(a)-'disk_quota_override_bytes'-'quota_revision')::text FROM accounts a WHERE id='quota_upgrade'`
	before := migrationJSONSnapshot(t, legacy, snapshot)
	status, err := s.SchemaStatus(f.ctx)
	if err != nil || status.CurrentVersion != 3 || status.RequiredVersion != len(schemaMigrations()) || !reflect.DeepEqual(status.Pending, func() []int {
		out := []int{}
		for _, m := range schemaMigrations()[3:] {
			out = append(out, m.Version)
		}
		return out
	}()) || status.Compatible {
		t.Fatal(status, err)
	}
	if err := s.migrate(f.ctx, schemaMigrations()[:4]); err != nil {
		t.Fatal(err)
	}
	if migrationJSONSnapshot(t, legacy, snapshot) != before {
		t.Fatal("upgrade changed existing account state")
	}
	a := quotaAccount(t, legacy, "quota_upgrade")
	if a.DiskQuotaOverrideBytes != nil || a.QuotaRevision != 0 || a.effectiveDisk() != a.Plan.DiskBytes {
		t.Fatal("wrong migrated quota defaults", a)
	}
	for _, value := range []int64{0, -1, 8388607, 8388609, 8589935616} {
		_, err := s.DB.ExecContext(f.ctx, `UPDATE accounts SET disk_quota_override_bytes=$1 WHERE id='quota_upgrade'`, value)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "23514" {
			t.Fatalf("database accepted invalid override %d: %v", value, err)
		}
	}
	legacy.exec(`UPDATE accounts SET disk_quota_override_bytes=8589934592,quota_revision=5 WHERE id='quota_upgrade'`)
	if err := s.Migrate(f.ctx); err != nil {
		t.Fatal(err)
	}
	a = quotaAccount(t, legacy, "quota_upgrade")
	if a.QuotaRevision != 5 || a.DiskQuotaOverrideBytes == nil || *a.DiskQuotaOverrideBytes != 8589934592 {
		t.Fatal("repeat migration reset quota override", a)
	}
	legacy.exec(`ALTER TABLE accounts DROP COLUMN disk_quota_override_bytes`)
	if err := s.CheckSchema(f.ctx); err == nil || !strings.Contains(err.Error(), "accounts.disk_quota_override_bytes") {
		t.Fatal("quota column drift passed schema check", err)
	}
}
