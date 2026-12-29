package control

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

type integrationFixture struct {
	t           *testing.T
	ctx         context.Context
	store       *Store
	admin, user http.Handler
	root        string
}

func newIntegrationFixture(t *testing.T) *integrationFixture {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse TEST_DATABASE_URL: %v", err)
	}
	cfg.ConnectTimeout = 5 * time.Second
	baseName := stdlib.RegisterConnConfig(cfg)
	t.Cleanup(func() { stdlib.UnregisterConnConfig(baseName) })
	base, err := sql.Open("pgx", baseName)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := base.Close(); err != nil {
			t.Errorf("close schema connection: %v", err)
		}
	})
	if err := base.PingContext(ctx); err != nil {
		t.Fatalf("connect to test PostgreSQL: %v", err)
	}
	schemaName := "control_it_" + secret()[:24]
	quoted := pgx.Identifier{schemaName}.Sanitize()
	if _, err := base.ExecContext(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatalf("create isolated schema: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		// Never drop a database or a schema supplied by the caller.
		if _, err := base.ExecContext(cleanupCtx, "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Errorf("drop test schema %s: %v", schemaName, err)
		}
	})
	isolated := cfg.Copy()
	isolated.RuntimeParams["search_path"] = schemaName
	connName := stdlib.RegisterConnConfig(isolated)
	t.Cleanup(func() { stdlib.UnregisterConnConfig(connName) })
	db, err := sql.Open("pgx", connName)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(8)
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close test pool: %v", err)
		}
	})
	var actual string
	if err := db.QueryRowContext(ctx, "SELECT current_schema()").Scan(&actual); err != nil {
		t.Fatal(err)
	}
	if actual != schemaName {
		t.Fatalf("unsafe search_path: current schema %q, want %q", actual, schemaName)
	}
	f := &integrationFixture{t: t, ctx: ctx, store: &Store{DB: db}, root: secret()}
	if err := f.store.Migrate(ctx); err != nil {
		t.Fatalf("migrate isolated schema: %v", err)
	}
	if err := f.store.Bootstrap(ctx, f.root); err != nil {
		t.Fatal(err)
	}
	f.admin = (&Server{Store: f.store, Role: "admin"}).Handler()
	f.user = (&Server{Store: f.store, Role: "user"}).Handler()
	return f
}

func integrationRequest(h http.Handler, method, path, token, key, body, remote string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = remote
	r.Header.Set("Content-Type", "application/json")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	if key != "" {
		r.Header.Set("Idempotency-Key", key)
	}
	// Forwarded headers must not let a caller bypass the socket IP policy.
	r.Header.Set("X-Forwarded-For", "127.0.0.1")
	r.Header.Set("X-Real-IP", "127.0.0.1")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func (f *integrationFixture) request(h http.Handler, method, path, token, key, body string, status int) *httptest.ResponseRecorder {
	f.t.Helper()
	w := integrationRequest(h, method, path, token, key, body, "127.0.0.1:12345")
	integrationStatus(f.t, w, status)
	return w
}
func integrationStatus(t *testing.T, w *httptest.ResponseRecorder, status int) {
	t.Helper()
	if w.Code != status {
		t.Fatalf("HTTP %d, want %d: %s", w.Code, status, w.Body.String())
	}
}
func integrationJSON[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode response: %v; body=%s", err, w.Body.String())
	}
	return v
}
func (f *integrationFixture) exec(query string, args ...any) {
	f.t.Helper()
	if _, err := f.store.DB.ExecContext(f.ctx, query, args...); err != nil {
		f.t.Fatal(err)
	}
}
func (f *integrationFixture) count(query string, args ...any) int {
	f.t.Helper()
	var n int
	if err := f.store.DB.QueryRowContext(f.ctx, query, args...).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}
func (f *integrationFixture) create(name string) (string, string) {
	f.t.Helper()
	body := `{"username":"` + name + `","email":"owner@example.com","hostname":"` + name + `.example.com","plan_name":"basic"}`
	w := f.request(f.admin, "POST", "/api/v1/hosting-accounts", f.root, "create-"+name, body, 202)
	v := integrationJSON[map[string]string](f.t, w)
	if v["account_id"] == "" || v["job_id"] == "" {
		f.t.Fatalf("missing create IDs: %v", v)
	}
	return v["account_id"], v["job_id"]
}
func (f *integrationFixture) key(scopes []string, account string) string {
	f.t.Helper()
	body, _ := json.Marshal(map[string]any{"name": "integration", "scopes": scopes, "cidrs": []string{"127.0.0.0/8"}, "account_id": account})
	w := f.request(f.admin, "POST", "/api/v1/api-keys", f.root, "", string(body), 201)
	v := integrationJSON[map[string]string](f.t, w)
	if len(v["secret"]) != 64 {
		f.t.Fatal("missing API key secret")
	}
	var stored string
	if err := f.store.DB.QueryRowContext(f.ctx, "SELECT secret_hash FROM api_keys WHERE id=$1", v["id"]).Scan(&stored); err != nil {
		f.t.Fatal(err)
	}
	if stored != hash(v["secret"]) || stored == v["secret"] {
		f.t.Fatal("API key was not stored as its hash")
	}
	return v["secret"]
}

type integrationTransport func(*http.Request) (*http.Response, error)

func (fn integrationTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }
func (f *integrationFixture) worker(fn integrationTransport) *Worker {
	return &Worker{Store: f.store, Client: &http.Client{Transport: fn, Timeout: time.Second}}
}
func integrationAgentResponse(code int, body string) (*http.Response, error) {
	return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
}
func (f *integrationFixture) successWorker() *Worker {
	return f.worker(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/v1/accounts/delete" {
			return integrationAgentResponse(200, `{"status":"deleted"}`)
		}
		return integrationAgentResponse(200, `{"status":"applied"}`)
	})
}
func (f *integrationFixture) step(w *Worker) {
	f.t.Helper()
	if err := w.Step(f.ctx); err != nil {
		f.t.Fatalf("worker Step: %v", err)
	}
}
func (f *integrationFixture) state(aid, jid, lifecycle, status string, attempts int) Job {
	f.t.Helper()
	a, err := f.store.account(f.ctx, aid)
	if err != nil {
		f.t.Fatal(err)
	}
	j, err := scanJob(f.store.DB.QueryRowContext(f.ctx, `SELECT `+jobColumns+` FROM jobs WHERE id=$1`, jid))
	if err != nil {
		f.t.Fatal(err)
	}
	if a.Lifecycle != lifecycle || j.Status != status || j.Attempts != attempts {
		f.t.Fatalf("account=%+v job=%+v; want lifecycle=%s status=%s attempts=%d", a, j, lifecycle, status, attempts)
	}
	if f.count(`SELECT count(*) FROM jobs WHERE id=$1 AND lease_until IS NOT NULL`, jid) != 0 {
		f.t.Fatal("completed/requeued job retained its lease")
	}
	return j
}

func TestIntegrationCreateIdempotency(t *testing.T) {
	f := newIntegrationFixture(t)
	body := `{"username":"replay","email":"owner@example.com","hostname":"replay.example.com","plan_name":"basic"}`
	const concurrent = 6
	responses := make([]*httptest.ResponseRecorder, concurrent)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range responses {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			responses[i] = integrationRequest(f.admin, "POST", "/api/v1/hosting-accounts", f.root, "same-request-key", body, "127.0.0.1:12345")
		}(i)
	}
	close(start)
	wg.Wait()
	job, account, fresh := "", "", 0
	for _, w := range responses {
		integrationStatus(t, w, 202)
		v := integrationJSON[map[string]string](t, w)
		if job == "" {
			job = v["job_id"]
		}
		if job == "" || job != v["job_id"] {
			t.Fatalf("replay created a different job: %v", v)
		}
		if v["replayed"] != "true" {
			fresh++
			account = v["account_id"]
		}
	}
	if fresh != 1 || account == "" {
		t.Fatalf("fresh responses=%d account=%q", fresh, account)
	}
	w := f.request(f.admin, "POST", "/api/v1/hosting-accounts", f.root, "same-request-key", strings.Replace(body, "basic", "business", 1), 409)
	if integrationJSON[map[string]string](t, w)["code"] != "idempotency_conflict" {
		t.Fatal("wrong conflict code")
	}
	// The fingerprint includes the endpoint as well as the payload.
	f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+account+"/reconcile", f.root, "same-request-key", body, 409)
	for _, table := range []string{"accounts", "jobs", "idempotency", "audit"} {
		if n := f.count("SELECT count(*) FROM " + table); n != 1 {
			t.Fatalf("%s rows=%d, want 1", table, n)
		}
	}
}

func TestIntegrationSameEmailMultipleHosting(t *testing.T) {
	f := newIntegrationFixture(t)
	a, ja := f.create("alpha")
	b, jb := f.create("bravo")
	if a == b || ja == jb {
		t.Fatal("distinct hosting requests shared identity")
	}
	if n := f.count(`SELECT count(*) FROM accounts WHERE email='owner@example.com'`); n != 2 {
		t.Fatalf("same-email hosting count=%d", n)
	}
	f.step(f.successWorker())
	f.step(f.successWorker())
	f.state(a, ja, "ready", "succeeded", 1)
	f.state(b, jb, "ready", "succeeded", 1)
}

func TestIntegrationAPIKeyIsolation(t *testing.T) {
	f := newIntegrationFixture(t)
	a, ja := f.create("alpha")
	b, jb := f.create("bravo")
	key := f.key([]string{"hosting.read"}, a)
	f.request(f.user, "GET", "/api/v1/hosting-accounts/"+a, key, "", "", 200)
	f.request(f.admin, "GET", "/api/v1/hosting-accounts/"+b, key, "", "", 404)
	f.request(f.admin, "GET", "/api/v1/jobs/"+ja, key, "", "", 200)
	f.request(f.admin, "GET", "/api/v1/jobs/"+jb, key, "", "", 404)
	w := f.request(f.admin, "GET", "/api/v1/hosting-accounts", key, "", "", 200)
	list := integrationJSON[struct {
		Data []Account `json:"data"`
	}](t, w)
	if len(list.Data) != 1 || list.Data[0].ID != a {
		t.Fatalf("tenant list leaked: %+v", list.Data)
	}
	f.request(f.admin, "POST", "/api/v1/hosting-accounts", key, "scope-denied", `{}`, 403)
	f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+a+"/login-links", key, "", `{}`, 403)
	f.request(f.admin, "POST", "/api/v1/api-keys", key, "", `{}`, 403)
	f.request(f.user, "GET", "/api/v1/me", f.root, "", "", 403)
	for _, remote := range []string{"203.0.113.9:8080", "[2001:db8::1]:8080"} {
		integrationStatus(t, integrationRequest(f.user, "GET", "/api/v1/me", key, "", "", remote), 403)
	}
	f.exec(`UPDATE api_keys SET expires_at=now()-interval '1 second' WHERE secret_hash=$1`, hash(key))
	f.request(f.user, "GET", "/api/v1/me", key, "", "", 401)
	revoked := f.key([]string{"hosting.read"}, a)
	var kid string
	if err := f.store.DB.QueryRowContext(f.ctx, `SELECT id FROM api_keys WHERE secret_hash=$1`, hash(revoked)).Scan(&kid); err != nil {
		t.Fatal(err)
	}
	f.request(f.admin, "DELETE", "/api/v1/api-keys/"+kid, f.root, "", "", 204)
	f.request(f.user, "GET", "/api/v1/me", revoked, "", "", 401)
}

func TestIntegrationOneTimeUserTokenAndTenantIsolation(t *testing.T) {
	f := newIntegrationFixture(t)
	a, ja := f.create("alpha")
	b, jb := f.create("bravo")
	mint := func() string {
		t.Helper()
		w := f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+a+"/login-links", f.root, "", `{}`, 201)
		v := integrationJSON[struct {
			Token string `json:"login_token"`
			Role  string `json:"role"`
		}](t, w)
		if len(v.Token) != 64 || v.Role != "user" {
			t.Fatal("invalid user login token")
		}
		if f.count(`SELECT count(*) FROM login_tokens WHERE secret_hash=$1 AND account_id=$2 AND role='user' AND consumed_at IS NULL`, hash(v.Token), a) != 1 {
			t.Fatal("login token not stored hashed and tenant-bound")
		}
		return v.Token
	}
	token := mint()
	responses := make([]*httptest.ResponseRecorder, 4)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range responses {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			responses[i] = integrationRequest(f.user, "POST", "/api/v1/sessions/exchange", "", "", `{"token":"`+token+`"}`, "127.0.0.1:12345")
		}(i)
	}
	close(start)
	wg.Wait()
	session, winners := "", 0
	for _, w := range responses {
		if w.Code == 201 {
			winners++
			v := integrationJSON[map[string]any](t, w)
			session, _ = v["access_token"].(string)
			if v["account_id"] != a {
				t.Fatal("exchange changed tenant")
			}
		} else {
			integrationStatus(t, w, 401)
		}
	}
	if winners != 1 || len(session) != 64 || f.count(`SELECT count(*) FROM sessions`) != 1 {
		t.Fatalf("exchange winners=%d", winners)
	}
	if f.count(`SELECT count(*) FROM sessions WHERE secret_hash=$1 AND account_id=$2 AND role='user'`, hash(session), a) != 1 {
		t.Fatal("session not stored hashed and tenant-bound")
	}
	f.request(f.user, "GET", "/api/v1/hosting-accounts/"+a, session, "", "", 200)
	f.request(f.user, "GET", "/api/v1/jobs/"+ja, session, "", "", 200)
	f.request(f.user, "GET", "/api/v1/hosting-accounts/"+b, session, "", "", 404)
	f.request(f.user, "GET", "/api/v1/jobs/"+jb, session, "", "", 404)
	f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+a+"/login-links", session, "", `{}`, 403)
	f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+a+"/suspend", session, "session-denied", `{"reason":"billing_suspended"}`, 403)
	expired := mint()
	f.exec(`UPDATE login_tokens SET expires_at=now()-interval '1 second' WHERE secret_hash=$1`, hash(expired))
	f.request(f.user, "POST", "/api/v1/sessions/exchange", "", "", `{"token":"`+expired+`"}`, 401)
	f.request(f.user, "DELETE", "/api/v1/session", session, "", "", 204)
	f.request(f.user, "GET", "/api/v1/me", session, "", "", 401)
	if f.count(`SELECT count(*) FROM sessions`) != 0 {
		t.Fatal("logout retained session")
	}
}

func TestIntegrationIndependentRestrictions(t *testing.T) {
	f := newIntegrationFixture(t)
	a, _ := f.create("alpha")
	f.step(f.successWorker())
	billing := f.key([]string{"hosting.suspend"}, "")
	change := func(token, action, reason string, status int) {
		t.Helper()
		f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+a+"/"+action, token, id("restriction_"), `{"reason":"`+reason+`"}`, status)
		if status == 202 {
			f.step(f.successWorker())
		}
	}
	check := func(want []string) {
		t.Helper()
		got, err := f.store.account(f.ctx, a)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.Restrictions, want) {
			t.Fatalf("restrictions=%v, want %v", got.Restrictions, want)
		}
	}
	change(f.root, "suspend", "admin_suspended", 202)
	change(billing, "suspend", "billing_suspended", 202)
	check([]string{"admin_suspended", "billing_suspended"})
	change(billing, "unsuspend", "admin_suspended", 403)
	check([]string{"admin_suspended", "billing_suspended"})
	change(billing, "unsuspend", "billing_suspended", 202)
	check([]string{"admin_suspended"})
	change(billing, "suspend", "admin_suspended", 403)
	change(billing, "suspend", "billing_suspended", 202)
	change(f.root, "unsuspend", "admin_suspended", 202)
	check([]string{"billing_suspended"})
	change(billing, "unsuspend", "billing_suspended", 202)
	check([]string{})
}

func TestIntegrationWorkerApplyDelete(t *testing.T) {
	for _, operation := range []string{"apply", "delete"} {
		t.Run(operation, func(t *testing.T) {
			f := newIntegrationFixture(t)
			a, j := f.create("alpha")
			b, jb := f.create("bravo")
			f.step(f.successWorker())
			f.step(f.successWorker())
			if operation == "delete" {
				w := f.request(f.admin, "DELETE", "/api/v1/hosting-accounts/"+a, f.root, "delete-alpha", "", 202)
				j = integrationJSON[map[string]string](t, w)["job_id"]
			} else {
				w := f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+a+"/suspend", f.root, "suspend-alpha", `{"reason":"billing_suspended"}`, 202)
				j = integrationJSON[map[string]string](t, w)["job_id"]
			}
			calls := 0
			w := f.worker(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != "POST" || r.URL.Host != "agent" || r.URL.Path != "/v1/accounts/"+operation || r.Header.Get("Content-Type") != "application/json" {
					t.Fatalf("unexpected agent request: %s %s", r.Method, r.URL)
				}
				var payload map[string]any
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Fatal(err)
				}
				expected := map[string]any{"username": "alpha", "account_id": a, "generation": float64(2)}
				result := "deleted"
				if operation == "apply" {
					expected = map[string]any{"username": "alpha", "account_id": a, "generation": float64(2), "hostname": "alpha.example.com", "suspended": true, "cpu_percent": float64(100), "memory_bytes": float64(268435456), "tasks_max": float64(64), "disk_bytes": float64(134217728), "inodes": float64(8192)}
					result = "applied"
				}
				if !reflect.DeepEqual(payload, expected) {
					t.Fatalf("agent payload=%v, want %v", payload, expected)
				}
				return integrationAgentResponse(200, `{"status":"`+result+`"}`)
			})
			f.step(w)
			lifecycle := "ready"
			if operation == "delete" {
				lifecycle = "deleted"
			}
			job := f.state(a, j, lifecycle, "succeeded", 1)
			if job.Error != "" {
				t.Fatal("success retained job error")
			}
			f.state(b, jb, "ready", "succeeded", 1)
			f.step(w)
			if calls != 1 {
				t.Fatalf("completed job executed %d times", calls)
			}
		})
	}
}

func TestIntegrationWorkerFailureRetry(t *testing.T) {
	failures := []struct {
		name     string
		response integrationTransport
	}{
		{"http_error", func(*http.Request) (*http.Response, error) {
			return integrationAgentResponse(503, `sensitive node detail`)
		}},
		{"transport_error", func(*http.Request) (*http.Response, error) { return nil, errors.New("private socket detail") }},
		{"malformed_success", func(*http.Request) (*http.Response, error) { return integrationAgentResponse(200, `not json`) }},
		{"wrong_success_status", func(*http.Request) (*http.Response, error) { return integrationAgentResponse(200, `{"status":"ok"}`) }},
	}
	for _, operation := range []string{"apply", "delete"} {
		for _, failure := range failures {
			t.Run(operation+"/"+failure.name, func(t *testing.T) {
				f := newIntegrationFixture(t)
				a, j := f.create("alpha")
				lifecycle := "provisioning"
				if operation == "delete" {
					f.step(f.successWorker())
					w := f.request(f.admin, "DELETE", "/api/v1/hosting-accounts/"+a, f.root, "delete-alpha", "", 202)
					j = integrationJSON[map[string]string](t, w)["job_id"]
					lifecycle = "deleting"
				}
				calls := 0
				worker := f.worker(func(r *http.Request) (*http.Response, error) { calls++; return failure.response(r) })
				f.step(worker)
				job := f.state(a, j, lifecycle, "queued", 1)
				if job.Error == "" || strings.Contains(job.Error, "private") || strings.Contains(job.Error, "sensitive") {
					t.Fatalf("unsafe/missing failure message: %q", job.Error)
				}
				if f.count(`SELECT count(*) FROM jobs WHERE id=$1 AND run_after>now()`, j) != 1 {
					t.Fatal("failure did not schedule backoff")
				}
				f.step(worker)
				if calls != 1 {
					t.Fatal("worker ignored retry backoff")
				}
				// Move only this test job's clock; avoid sleeps and real agent calls.
				f.exec(`UPDATE jobs SET run_after=now()-interval '1 second' WHERE id=$1`, j)
				f.step(f.successWorker())
				done := "ready"
				if operation == "delete" {
					done = "deleted"
				}
				job = f.state(a, j, done, "succeeded", 2)
				if job.Error != "" {
					t.Fatal("retry success retained previous failure")
				}
			})
		}
	}
}

func TestIntegrationWorkerExhaustsRetries(t *testing.T) {
	for _, operation := range []string{"apply", "delete"} {
		t.Run(operation, func(t *testing.T) {
			f := newIntegrationFixture(t)
			a, j := f.create("alpha")
			lifecycle := "provisioning"
			if operation == "delete" {
				f.step(f.successWorker())
				w := f.request(f.admin, "DELETE", "/api/v1/hosting-accounts/"+a, f.root, "delete-alpha", "", 202)
				j = integrationJSON[map[string]string](t, w)["job_id"]
				lifecycle = "deleting"
			}
			calls := 0
			worker := f.worker(func(*http.Request) (*http.Response, error) { calls++; return integrationAgentResponse(500, `{}`) })
			for attempt := 1; attempt <= 5; attempt++ {
				f.exec(`UPDATE jobs SET run_after=now()-interval '1 second' WHERE id=$1`, j)
				f.step(worker)
				status, accountState := "queued", lifecycle
				if attempt == 5 {
					status, accountState = "failed", "failed"
					if operation == "delete" {
						accountState = "deleting"
					}
				}
				f.state(a, j, accountState, status, attempt)
			}
			f.exec(`UPDATE jobs SET run_after=now()-interval '1 second' WHERE id=$1`, j)
			f.step(worker)
			if calls != 5 {
				t.Fatalf("terminal job executed %d times", calls)
			}
			path, method, body := "/api/v1/hosting-accounts/"+a+"/reconcile", "POST", `{}`
			done := "ready"
			if operation == "delete" {
				f.request(f.admin, "POST", path, f.root, "reconcile-deleting", body, 409)
				path, method, body = "/api/v1/hosting-accounts/"+a, "DELETE", ""
				done = "deleted"
			}
			w := f.request(f.admin, method, path, f.root, "recover-failed-job", body, 202)
			next := integrationJSON[map[string]string](t, w)["job_id"]
			if next == "" || next == j {
				t.Fatal("recovery must enqueue a new job")
			}
			f.step(f.successWorker())
			f.state(a, next, done, "succeeded", 1)
		})
	}
}

func TestIntegrationDeleteRevokesOnlyTargetTenant(t *testing.T) {
	f := newIntegrationFixture(t)
	a, _ := f.create("alpha")
	b, _ := f.create("bravo")
	f.step(f.successWorker())
	f.step(f.successWorker())
	keyA := f.key([]string{"hosting.read"}, a)
	keyB := f.key([]string{"hosting.read"}, b)
	mint := func(aid string) string {
		t.Helper()
		w := f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/login-links", f.root, "", `{}`, 201)
		return integrationJSON[map[string]any](t, w)["login_token"].(string)
	}
	exchange := func(token string) string {
		t.Helper()
		w := f.request(f.user, "POST", "/api/v1/sessions/exchange", "", "", `{"token":"`+token+`"}`, 201)
		return integrationJSON[map[string]any](t, w)["access_token"].(string)
	}
	sessionA, sessionB := exchange(mint(a)), exchange(mint(b))
	pendingA, pendingB := mint(a), mint(b)
	f.request(f.admin, "DELETE", "/api/v1/hosting-accounts/"+a, f.root, "delete-target", "", 202)
	for _, credential := range []string{keyA, sessionA} {
		f.request(f.user, "GET", "/api/v1/me", credential, "", "", 401)
	}
	f.request(f.user, "POST", "/api/v1/sessions/exchange", "", "", `{"token":"`+pendingA+`"}`, 401)
	f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+a+"/login-links", f.root, "", `{}`, 404)
	if f.count(`SELECT count(*) FROM sessions WHERE account_id=$1`, a) != 0 || f.count(`SELECT count(*) FROM login_tokens WHERE account_id=$1`, a) != 0 {
		t.Fatal("deleted tenant retained sessions/login tokens")
	}
	for _, credential := range []string{keyB, sessionB} {
		f.request(f.user, "GET", "/api/v1/me", credential, "", "", 200)
	}
	exchange(pendingB)
	f.step(f.successWorker())
	other, err := f.store.account(f.ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	if other.Lifecycle != "ready" {
		t.Fatalf("deletion changed other tenant: %+v", other)
	}
}
