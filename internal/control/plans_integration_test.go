package control

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func planBody(p Plan, expected int) string {
	in := map[string]any{"cpu_percent": p.CPUPercent, "memory_bytes": p.MemoryBytes, "tasks_max": p.TasksMax, "disk_bytes": p.DiskBytes, "inodes": p.Inodes}
	if expected == 0 {
		in["name"] = p.Name
	} else {
		in["expected_version"] = expected
	}
	b, _ := json.Marshal(in)
	return string(b)
}

func planResult(t *testing.T, w *httptest.ResponseRecorder) Plan {
	t.Helper()
	return integrationJSON[struct {
		Plan Plan `json:"plan"`
	}](t, w).Plan
}

func assertPlanProblem(t *testing.T, w *httptest.ResponseRecorder, code string) {
	t.Helper()
	if got := integrationJSON[map[string]string](t, w)["code"]; got != code {
		t.Fatalf("problem code=%q, want %q: %s", got, code, w.Body.String())
	}
}

func publishTestPlan(f *integrationFixture, p Plan) Plan {
	f.t.Helper()
	w := f.request(f.admin, "POST", "/api/v1/plans/"+p.Name+"/versions", f.root, id("publish_"), planBody(p, p.Version), 201)
	want := p
	want.Version++
	got := planResult(f.t, w)
	if got != want {
		f.t.Fatalf("published plan=%+v, want %+v", got, want)
	}
	return got
}

func catalogPlan(p PlanSnapshot) Plan {
	return Plan{Name: p.Name, Version: p.Version, Active: true, CPUPercent: p.CPUPercent, MemoryBytes: p.MemoryBytes, TasksMax: p.TasksMax, DiskBytes: p.DiskBytes, Inodes: p.Inodes}
}

func snapshotPlan(p Plan) PlanSnapshot {
	return PlanSnapshot{Name: p.Name, Version: p.Version, CPUPercent: p.CPUPercent, MemoryBytes: p.MemoryBytes, TasksMax: p.TasksMax, DiskBytes: p.DiskBytes, Inodes: p.Inodes}
}

func assertPinnedPlan(f *integrationFixture, aid string, want PlanSnapshot) {
	f.t.Helper()
	a, err := f.store.account(f.ctx, aid)
	if err != nil {
		f.t.Fatal(err)
	}
	if a.PlanName != want.Name || a.PlanVersion != want.Version || a.Plan != want {
		f.t.Fatalf("account %s pinned %+v v%d/%s, want %+v", aid, a.Plan, a.PlanVersion, a.PlanName, want)
	}
}

func TestIntegrationPlanMigrationRetainsSnapshots(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, _ := f.create("oldplan")
	old, err := f.store.account(f.ctx, aid)
	if err != nil {
		t.Fatal(err)
	}
	p := catalogPlan(old.Plan)
	p.CPUPercent, p.DiskBytes = 300, 268435456
	p = publishTestPlan(f, p)
	bid, _ := f.create("newplan")
	f.request(f.admin, "PATCH", "/api/v1/plans/basic", f.root, "retire-migration", `{"expected_version":2,"active":false}`, 200)
	snapshot := func() string {
		t.Helper()
		var out string
		if err := f.store.DB.QueryRowContext(f.ctx, `SELECT jsonb_build_object('plans',(SELECT jsonb_agg(p ORDER BY name) FROM plans p),'versions',(SELECT jsonb_agg(v ORDER BY name,version) FROM plan_versions v),'accounts',(SELECT jsonb_agg(a ORDER BY id) FROM accounts a))::text`).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	before := snapshot()
	for i := 0; i < 2; i++ {
		if err := f.store.Migrate(f.ctx); err != nil {
			t.Fatalf("repeat migration %d: %v", i, err)
		}
		if after := snapshot(); after != before {
			t.Fatalf("migration changed catalog, history or account pins: before=%s after=%s", before, after)
		}
	}
	assertPinnedPlan(f, aid, old.Plan)
	assertPinnedPlan(f, bid, snapshotPlan(p))
}

func TestIntegrationPlanAuthorizationAndLifecycle(t *testing.T) {
	f := newIntegrationFixture(t)
	reader := f.key([]string{"plans.read"}, "")
	manager := f.key([]string{"plans.manage"}, "")
	unrelated := f.key([]string{"hosting.read"}, "")
	aid, _ := f.create("scopeplan")
	bound := f.key([]string{"hosting.read"}, aid)
	// Exercise global-only checks independently of the scope middleware.
	f.exec(`UPDATE api_keys SET scopes='["plans.read","plans.manage"]' WHERE secret_hash=$1`, hash(bound))
	p := testPlan()
	ops := []struct{ method, path, body string }{
		{"GET", "/api/v1/plans", ""},
		{"GET", "/api/v1/plans/basic/versions", ""},
		{"POST", "/api/v1/plans", planBody(p, 0)},
		{"POST", "/api/v1/plans/basic/versions", planBody(p, 1)},
		{"PATCH", "/api/v1/plans/basic", `{"expected_version":1,"active":false}`},
	}
	for _, op := range ops {
		t.Run(op.method+op.path, func(t *testing.T) {
			f.request(f.admin, op.method, op.path, unrelated, "unrelated-scope", op.body, 403)
			f.request(f.admin, op.method, op.path, bound, "bound-credential", op.body, 403)
			f.request(f.user, op.method, op.path, bound, "user-port-plan", op.body, 404)
			f.request(f.user, op.method, op.path, manager, "global-user-port", op.body, 403)
			for _, remote := range []string{"203.0.113.1:1000", "[2001:db8::1]:1000"} {
				integrationStatus(t, integrationRequest(f.admin, op.method, op.path, f.root, "ip-denied-plan", op.body, remote), 403)
			}
			if op.method == "GET" {
				f.request(f.admin, op.method, op.path, reader, "", "", 200)
				f.request(f.admin, op.method, op.path, manager, "", "", 403)
			} else {
				f.request(f.admin, op.method, op.path, reader, "reader-mutation", op.body, 403)
			}
		})
	}
	created := planResult(t, f.request(f.admin, "POST", "/api/v1/plans", manager, "create-catalog-plan", planBody(p, 0), 201))
	if created != p {
		t.Fatalf("created=%+v want=%+v", created, p)
	}
	p.CPUPercent = 250
	p = planResult(t, f.request(f.admin, "POST", "/api/v1/plans/"+p.Name+"/versions", manager, "publish-catalog-plan", planBody(p, 1), 201))
	if p.Version != 2 || p.CPUPercent != 250 || !p.Active {
		t.Fatal(p)
	}
	for _, active := range []bool{false, true} {
		got := planResult(t, f.request(f.admin, "PATCH", "/api/v1/plans/"+p.Name, manager, id("availability_"), fmt.Sprintf(`{"expected_version":2,"active":%t}`, active), 200))
		p.Active = active
		if got != p {
			t.Fatalf("availability changed revision/limits: got=%+v want=%+v", got, p)
		}
	}
	if f.count(`SELECT count(*) FROM plan_versions WHERE name=$1`, p.Name) != 2 {
		t.Fatal("availability created a resource revision")
	}
	if f.count(`SELECT count(*) FROM jobs`) != 1 {
		t.Fatal("catalog mutations created hosting jobs")
	}
}

func TestIntegrationPlanAPIValidation(t *testing.T) {
	f := newIntegrationFixture(t)
	p := testPlan()
	f.request(f.admin, "POST", "/api/v1/plans", f.root, "validation-create", planBody(p, 0), 201)
	for _, field := range []string{"cpu_percent", "memory_bytes", "tasks_max", "disk_bytes", "inodes"} {
		for _, publish := range []bool{false, true} {
			expected, path := 0, "/api/v1/plans"
			if publish {
				expected, path = 1, path+"/"+p.Name+"/versions"
			}
			var body map[string]any
			if err := json.Unmarshal([]byte(planBody(p, expected)), &body); err != nil {
				t.Fatal(err)
			}
			body[field] = 0
			raw, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			w := f.request(f.admin, "POST", path, f.root, id("invalid_"), string(raw), 400)
			assertPlanProblem(t, w, "invalid_plan")
		}
	}
	for _, expected := range []any{nil, 0, -1} {
		var body map[string]any
		if err := json.Unmarshal([]byte(planBody(p, 1)), &body); err != nil {
			t.Fatal(err)
		}
		body["expected_version"] = expected
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		assertPlanProblem(t, f.request(f.admin, "POST", "/api/v1/plans/"+p.Name+"/versions", f.root, id("invalid_expected_"), string(raw), 400), "invalid_plan")
		patch := fmt.Sprintf(`{"expected_version":%v,"active":false}`, expected)
		if expected == nil {
			patch = `{"active":false}`
		}
		assertPlanProblem(t, f.request(f.admin, "PATCH", "/api/v1/plans/"+p.Name, f.root, id("invalid_expected_"), patch, 400), "invalid_plan")
	}
	for _, body := range []string{`{"expected_version":1}`, `{"expected_version":1,"active":null}`} {
		assertPlanProblem(t, f.request(f.admin, "PATCH", "/api/v1/plans/"+p.Name, f.root, id("missing_active_"), body, 400), "invalid_plan")
	}
	for _, key := range []string{"", "short", strings.Repeat("k", 129)} {
		f.request(f.admin, "POST", "/api/v1/plans", f.root, key, planBody(p, 0), 400)
	}
	if f.count(`SELECT count(*) FROM plan_versions WHERE name=$1`, p.Name) != 1 || f.count(`SELECT count(*) FROM plan_idempotency`) != 1 {
		t.Fatal("invalid requests changed history or consumed idempotency keys")
	}
}

func TestIntegrationPlanIdempotencyExactRequestAndNamespaces(t *testing.T) {
	f := newIntegrationFixture(t)
	p := testPlan()
	body := planBody(p, 0)
	first := f.request(f.admin, "POST", "/api/v1/plans", f.root, "plan-create-replay", body, 201)
	p.CPUPercent = 222
	p = publishTestPlan(f, p)
	for _, body := range []string{body, body + " "} {
		want := 201
		if strings.HasSuffix(body, " ") {
			want = 409
		}
		w := f.request(f.admin, "POST", "/api/v1/plans", f.root, "plan-create-replay", body, want)
		if want == 201 && w.Body.String() != first.Body.String() {
			t.Fatal("replay returned current catalog instead of original response")
		}
		if want == 409 {
			assertPlanProblem(t, w, "idempotency_conflict")
		}
	}
	assertPlanProblem(t, f.request(f.admin, "POST", "/api/v1/plans/basic/versions", f.root, "plan-create-replay", body, 409), "idempotency_conflict")
	f.request(f.admin, "POST", "/api/v1/plans/"+p.Name+"/versions", f.root, "plan-create-replay", planBody(p, 2), 409)
	f.request(f.admin, "PATCH", "/api/v1/plans/"+p.Name, f.root, "plan-create-replay", `{"expected_version":2,"active":false}`, 409)
	create := `{"username":"namespace","email":"owner@example.com","hostname":"namespace.example.com","plan_name":"basic"}`
	assertPlanProblem(t, f.request(f.admin, "POST", "/api/v1/hosting-accounts", f.root, "plan-create-replay", create, 409), "idempotency_conflict")
	f.request(f.admin, "POST", "/api/v1/hosting-accounts", f.root, "hosting-namespace", create, 202)
	unused := testPlan()
	unused.Name = "unused-plan"
	assertPlanProblem(t, f.request(f.admin, "POST", "/api/v1/plans", f.root, "hosting-namespace", planBody(unused, 0), 409), "idempotency_conflict")
	if f.count(`SELECT count(*) FROM plan_versions WHERE name=$1`, p.Name) != 2 || f.count(`SELECT count(*) FROM accounts`) != 1 {
		t.Fatal("replay/conflicts had side effects")
	}
	// Successful publish and availability replays retain their original status and body.
	for _, op := range []struct {
		method, path, body string
		status             int
	}{
		{"POST", "/api/v1/plans/" + p.Name + "/versions", planBody(p, 2), 201},
		{"PATCH", "/api/v1/plans/" + p.Name, `{"expected_version":3,"active":false}`, 200},
	} {
		key := id("replay_")
		w := f.request(f.admin, op.method, op.path, f.root, key, op.body, op.status)
		replayed := f.request(f.admin, op.method, op.path, f.root, key, op.body, op.status)
		if w.Body.String() != replayed.Body.String() {
			t.Fatal("mutation replay changed response")
		}
		f.request(f.admin, op.method, op.path, f.root, key, op.body+" ", 409)
	}
	if f.count(`SELECT count(*) FROM plan_versions WHERE name=$1`, p.Name) != 3 || f.count(`SELECT count(*) FROM plans WHERE name=$1 AND version=3 AND NOT active`, p.Name) != 1 {
		t.Fatal("publish/availability replay changed catalog history")
	}
}

func TestIntegrationPlanAccountPinsAndWorkerLimits(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, jid := f.create("pinnedold")
	a, err := f.store.account(f.ctx, aid)
	if err != nil {
		t.Fatal(err)
	}
	old := a.Plan
	latest := catalogPlan(old)
	latest.CPUPercent, latest.MemoryBytes, latest.TasksMax, latest.DiskBytes, latest.Inodes = 400, 536870912, 256, 268435456, 16384
	latest = publishTestPlan(f, latest)
	assertPinnedPlan(f, aid, old)
	view := integrationJSON[Account](t, f.request(f.admin, "GET", "/api/v1/hosting-accounts/"+aid, f.root, "", "", 200))
	if view.Plan != old || view.PlanVersion != 1 {
		t.Fatalf("API followed catalog instead of account pin: %+v", view)
	}
	bid, bjid := f.create("pinnednew")
	assertPinnedPlan(f, bid, snapshotPlan(latest))
	calls := map[string]int{}
	worker := f.worker(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/v1/accounts/apply" {
			t.Fatalf("unexpected agent URL: %s", r.URL)
		}
		var payload struct {
			Username string `json:"username"`
			CPU      int    `json:"cpu_percent"`
			Memory   int64  `json:"memory_bytes"`
			Tasks    int    `json:"tasks_max"`
			Disk     int64  `json:"disk_bytes"`
			Inodes   int64  `json:"inodes"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		want := snapshotPlan(latest)
		if payload.Username == "pinnedold" && calls[payload.Username] == 0 {
			want = old
		}
		if payload.Username != "pinnedold" && payload.Username != "pinnednew" {
			t.Fatal(payload.Username)
		}
		if payload.CPU != want.CPUPercent || payload.Memory != want.MemoryBytes || payload.Tasks != want.TasksMax || payload.Disk != want.DiskBytes || payload.Inodes != want.Inodes {
			t.Fatalf("agent limits=%+v, want %+v", payload, want)
		}
		calls[payload.Username]++
		return integrationAgentResponse(200, `{"status":"applied"}`)
	})
	f.step(worker)
	f.step(worker)
	f.state(aid, jid, "ready", "succeeded", 1)
	f.state(bid, bjid, "ready", "succeeded", 1)
	w := f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/change-plan", f.root, "same-name-upgrade", `{"plan_name":"basic"}`, 202)
	assertPinnedPlan(f, aid, snapshotPlan(latest))
	f.step(worker)
	f.state(aid, integrationJSON[map[string]string](t, w)["job_id"], "ready", "succeeded", 1)
	if calls["pinnedold"] != 2 || calls["pinnednew"] != 1 {
		t.Fatal(calls)
	}
	list := integrationJSON[struct {
		Data []Account `json:"data"`
	}](t, f.request(f.admin, "GET", "/api/v1/hosting-accounts", f.root, "", "", 200))
	if len(list.Data) != 2 {
		t.Fatal(list)
	}
	for _, a := range list.Data {
		if a.PlanVersion != 2 || a.Plan.CPUPercent != 400 {
			t.Fatalf("API did not expose pinned plan: %+v", a)
		}
	}
}

func TestIntegrationPlanInactiveAssignmentsAndReconcile(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, _ := f.create("retained")
	f.step(f.successWorker())
	a, err := f.store.account(f.ctx, aid)
	if err != nil {
		t.Fatal(err)
	}
	f.request(f.admin, "PATCH", "/api/v1/plans/basic", f.root, "retire-basic-plan", `{"expected_version":1,"active":false}`, 200)
	assertPlanProblem(t, f.request(f.admin, "POST", "/api/v1/hosting-accounts", f.root, "inactive-create", `{"username":"deniedplan","email":"owner@example.com","hostname":"deniedplan.example.com","plan_name":"basic"}`, 409), "inactive_plan")
	assertPlanProblem(t, f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/change-plan", f.root, "inactive-change", `{"plan_name":"basic"}`, 409), "inactive_plan")
	assertPinnedPlan(f, aid, a.Plan)
	if f.count(`SELECT count(*) FROM accounts`) != 1 || f.count(`SELECT count(*) FROM jobs`) != 1 {
		t.Fatal("denied assignment changed accounts/jobs")
	}
	w := f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/reconcile", f.root, "retired-reconcile", `{}`, 202)
	calls := 0
	f.step(f.worker(func(r *http.Request) (*http.Response, error) {
		var p map[string]any
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			t.Fatal(err)
		}
		if r.URL.Path != "/v1/accounts/apply" || p["disk_bytes"] != float64(a.Plan.DiskBytes) {
			t.Fatal(r.URL, p)
		}
		calls++
		return integrationAgentResponse(200, `{"status":"applied"}`)
	}))
	if calls != 1 {
		t.Fatal("retired account did not reconcile")
	}
	f.state(aid, integrationJSON[map[string]string](t, w)["job_id"], "ready", "succeeded", 1)
	assertPinnedPlan(f, aid, a.Plan)
	f.request(f.admin, "PATCH", "/api/v1/plans/basic", f.root, "reactivate-basic", `{"expected_version":1,"active":true}`, 200)
	bid, _ := f.create("reactivated")
	assertPinnedPlan(f, bid, a.Plan)
}

func TestIntegrationPlanQuotaUsesPinnedSnapshot(t *testing.T) {
	for _, counter := range []string{"bytes", "inodes"} {
		t.Run(counter, func(t *testing.T) {
			f := newIntegrationFixture(t)
			aid, _ := f.create("quotapinned")
			f.step(f.successWorker())
			a, err := f.store.account(f.ctx, aid)
			if err != nil {
				t.Fatal(err)
			}
			latest := catalogPlan(a.Plan)
			latest.DiskBytes, latest.Inodes = 8388608, 32
			publishTestPlan(f, latest)
			sample := quotaTestSample()
			if counter == "bytes" {
				sample.UsedBytes = 16 * 1024 * 1024
			} else {
				sample.UsedBytes, sample.UsedInodes = 0, 64
			}
			sample.LimitBytes, sample.LimitInodes = latest.DiskBytes, latest.Inodes
			calls := 0
			client := &http.Client{Transport: integrationTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path != "/v1/quota" || r.URL.Query().Get("username") != "quotapinned" {
					t.Fatal(r.URL)
				}
				calls++
				return quotaTestResponse(sample)
			})}
			handler := (&Server{Store: f.store, Role: "admin", AgentClient: client}).Handler()
			w := f.request(handler, "GET", "/api/v1/hosting-accounts/"+aid+"/usage", f.root, "", "", 200)
			out := integrationJSON[map[string]any](t, w)
			if out["plan_disk_limit_bytes"] != float64(a.Plan.DiskBytes) || out["plan_inodes_limit"] != float64(a.Plan.Inodes) || out["over_limit"] != false {
				t.Fatalf("usage followed catalog/agent limits: %v", out)
			}
			worker := &Worker{Store: f.store, Client: client}
			if err := worker.SweepQuota(f.ctx); err != nil {
				t.Fatal(err)
			}
			if f.count(`SELECT count(*) FROM jobs`) != 1 {
				t.Fatal("monitor applied latest catalog limits to old account")
			}
			// Above the pinned limit, the same monitor must enqueue reconciliation.
			if counter == "bytes" {
				sample.UsedBytes = a.Plan.DiskBytes + 1024
			} else {
				sample.UsedInodes = a.Plan.Inodes + 1
			}
			worker.quotaCursor = ""
			if err := worker.SweepQuota(f.ctx); err != nil {
				t.Fatal(err)
			}
			if calls != 3 || f.count(`SELECT count(*) FROM jobs WHERE account_id=$1 AND status='queued'`, aid) != 1 {
				t.Fatalf("monitor did not enforce pinned quota; calls=%d", calls)
			}
			assertPinnedPlan(f, aid, a.Plan)
		})
	}
}

func TestIntegrationPlanStaleVersionAndConcurrentPublish(t *testing.T) {
	f := newIntegrationFixture(t)
	p := testPlan()
	f.request(f.admin, "POST", "/api/v1/plans", f.root, "concurrent-plan", planBody(p, 0), 201)
	const contenders = 5
	responses := make([]*httptest.ResponseRecorder, contenders)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range responses {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			candidate := p
			candidate.CPUPercent = 200 + i
			<-start
			responses[i] = integrationRequest(f.admin, "POST", "/api/v1/plans/"+p.Name+"/versions", f.root, fmt.Sprintf("concurrent-publish-%d", i), planBody(candidate, 1), "127.0.0.1:12345")
		}(i)
	}
	close(start)
	wg.Wait()
	winners := 0
	var winner Plan
	for _, w := range responses {
		if w.Code == 201 {
			winners++
			winner = planResult(t, w)
		} else {
			integrationStatus(t, w, 409)
			assertPlanProblem(t, w, "version_conflict")
		}
	}
	if winners != 1 || winner.Version != 2 || f.count(`SELECT count(*) FROM plan_versions WHERE name=$1`, p.Name) != 2 {
		t.Fatalf("publish winners=%d winner=%+v", winners, winner)
	}
	catalog, err := scanPlan(f.store.DB.QueryRowContext(f.ctx, `SELECT `+planColumns+` FROM plans WHERE name=$1`, p.Name))
	if err != nil || catalog != winner {
		t.Fatalf("catalog=%+v winner=%+v error=%v", catalog, winner, err)
	}
	assertPlanProblem(t, f.request(f.admin, "POST", "/api/v1/plans/"+p.Name+"/versions", f.root, "stale-publish-plan", planBody(p, 1), 409), "version_conflict")
	assertPlanProblem(t, f.request(f.admin, "PATCH", "/api/v1/plans/"+p.Name, f.root, "stale-retire-plan", `{"expected_version":1,"active":false}`, 409), "version_conflict")
	if f.count(`SELECT count(*) FROM plans WHERE name=$1 AND version=2 AND active`, p.Name) != 1 {
		t.Fatal("stale availability changed catalog")
	}
}

func TestIntegrationPlanRevisionDatabaseGuards(t *testing.T) {
	f := newIntegrationFixture(t)
	for _, query := range []string{
		`UPDATE plan_versions SET cpu_percent=101 WHERE name='basic' AND version=1`,
		`DELETE FROM plan_versions WHERE name='basic' AND version=1`,
		`TRUNCATE plan_versions CASCADE`,
		`UPDATE plans SET cpu_percent=101 WHERE name='basic'`,
		`UPDATE plans SET memory_bytes=536870912 WHERE name='basic'`,
		`UPDATE plans SET tasks_max=128 WHERE name='basic'`,
		`UPDATE plans SET disk_bytes=268435456 WHERE name='basic'`,
		`UPDATE plans SET inodes=16384 WHERE name='basic'`,
		`UPDATE plans SET version=3 WHERE name='basic'`,
		`UPDATE plans SET version=0 WHERE name='basic'`,
		`UPDATE plans SET name='renamed' WHERE name='basic'`,
	} {
		t.Run(query, func(t *testing.T) {
			tx, err := f.store.DB.BeginTx(f.ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			_, err = tx.ExecContext(f.ctx, query)
			var pg *pgconn.PgError
			if !errors.As(err, &pg) || pg.Code != "23514" {
				t.Fatalf("want immutable/consecutive-version guard (23514), got %v", err)
			}
		})
	}
	f.exec(`UPDATE plans SET version=version+1,cpu_percent=321 WHERE name='basic'`)
	f.exec(`UPDATE plans SET active=false WHERE name='basic'`)
	if f.count(`SELECT count(*) FROM plan_versions WHERE name='basic' AND ((version=1 AND cpu_percent=100) OR (version=2 AND cpu_percent=321))`) != 2 {
		t.Fatal("catalog update did not preserve old/create new snapshot")
	}
	if f.count(`SELECT count(*) FROM plan_versions WHERE name='basic'`) != 2 {
		t.Fatal("availability update created revision")
	}
}

func TestIntegrationPlanHistoryBeforeVersionPages(t *testing.T) {
	f := newIntegrationFixture(t)
	p := testPlan()
	f.request(f.admin, "POST", "/api/v1/plans", f.root, "history-create-plan", planBody(p, 0), 201)
	want := []Plan{p}
	for i := 0; i < 4; i++ {
		p.CPUPercent++
		p = publishTestPlan(f, p)
		want = append(want, p)
	}
	type page struct {
		Data  []Plan  `json:"data"`
		Limit int     `json:"limit"`
		Next  *string `json:"next_cursor"`
	}
	path := "/api/v1/plans/" + p.Name + "/versions"
	query := "?limit=2"
	var versions []Plan
	for i := 0; i < 3; i++ {
		out := integrationJSON[page](t, f.request(f.admin, "GET", path+query, f.root, "", "", 200))
		wantLen := 2
		if i == 2 {
			wantLen = 1
		}
		if out.Limit != 2 || len(out.Data) != wantLen {
			t.Fatalf("page %d: %+v", i, out)
		}
		versions = append(versions, out.Data...)
		if i < 2 {
			expected := fmt.Sprint(4 - i*2)
			if out.Next == nil || *out.Next != expected {
				t.Fatalf("page %d cursor=%v want=%s", i, out.Next, expected)
			}
			query = "?limit=2&before_version=" + *out.Next
		} else if out.Next != nil {
			t.Fatal("last page has a cursor")
		}
	}
	for i, j := 0, len(want)-1; i < j; i, j = i+1, j-1 {
		want[i], want[j] = want[j], want[i]
	}
	if !reflect.DeepEqual(versions, want) {
		t.Fatalf("history=%+v want=%+v", versions, want)
	}
	empty := integrationJSON[page](t, f.request(f.admin, "GET", path+"?before_version=1", f.root, "", "", 200))
	if empty.Data == nil || len(empty.Data) != 0 || empty.Next != nil {
		t.Fatalf("empty page=%+v", empty)
	}
	f.request(f.admin, "GET", "/api/v1/plans/missing/versions", f.root, "", "", 404)
	for _, query := range []string{"?limit=0", "?limit=101", "?limit=no", "?limit=1&limit=2", "?before_version=0", "?before_version=-1", "?before_version=2147483648", "?before_version=2&before_version=3", "?unknown=1"} {
		f.request(f.admin, "GET", path+query, f.root, "", "", 400)
	}
}
