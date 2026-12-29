package control

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestStatusProcParsing(t *testing.T) {
	u := parseStatusUptime("123.50 999.25\n")
	if u.Value == nil || *u.Value != 123.5 {
		t.Fatal(u)
	}
	l := parseStatusLoad("0.12 1.25 2.50 2/123 456\n")
	if l.Value == nil || *l.Value != [3]float64{0.12, 1.25, 2.5} {
		t.Fatal(l)
	}
	m := parseStatusMemory("MemTotal: 4096 kB\nMemFree: 1 kB\nMemAvailable: 1024 kB\n")
	if m.Value == nil || m.Value.TotalBytes != 4194304 || m.Value.AvailableBytes != 1048576 {
		t.Fatal(m)
	}
	for _, raw := range []string{"", "1", "-1 2", "NaN 0", "1 +Inf", "1e999 0", "1 2 3"} {
		if parseStatusUptime(raw).Value != nil {
			t.Fatalf("accepted uptime %q", raw)
		}
	}
	for _, raw := range []string{"", "1 2", "1 2 NaN 1/1 1", "1 -2 3 1/1 1", "1 2 Inf 1/1 1", "1 2 3 garbage 1", "1 2 3 2/1 1", "1 2 3 1/1 garbage"} {
		if parseStatusLoad(raw).Value != nil {
			t.Fatalf("accepted load %q", raw)
		}
	}
	for _, raw := range []string{"", "MemTotal: 100 kB", "MemTotal: 100 kB\nMemAvailable: 101 kB", "MemTotal: -1 kB\nMemAvailable: 0 kB", "MemTotal: 18446744073709551615 kB\nMemAvailable: 0 kB", "MemTotal: 100 MB\nMemAvailable: 1 kB", "MemTotal: 100 kB\nMemAvailable: 1 kB\nMemAvailable: 2 kB", "MemTotal: 0 kB\nMemAvailable: 0 kB"} {
		if parseStatusMemory(raw).Value != nil {
			t.Fatalf("accepted memory %q", raw)
		}
	}
	if m := parseStatusMemory("MemTotal: 100 kB\nMemAvailable: 0 kB"); m.Value == nil || m.Value.AvailableBytes != 0 {
		t.Fatal("genuine zero must remain available")
	}
}

func TestStatusPlatformMeasurements(t *testing.T) {
	var host statusHost
	collectStatusPlatform(&host)
	if runtime.GOOS != "linux" {
		if host.UptimeSeconds.Value != nil || host.LoadAverage.Value != nil || host.Memory.Value != nil || host.RootFilesystem.Value != nil || host.Memory.Status != "unavailable" {
			t.Fatal(host)
		}
		return
	}
	if host.UptimeSeconds.Value == nil || host.LoadAverage.Value == nil || host.Memory.Value == nil || host.RootFilesystem.Value == nil {
		t.Fatal("Linux measurements unavailable", host)
	}
	if host.Memory.Value.TotalBytes == 0 || host.Memory.Value.AvailableBytes > host.Memory.Value.TotalBytes || host.RootFilesystem.Value.TotalBytes == 0 || host.RootFilesystem.Value.AvailableBytes > host.RootFilesystem.Value.FreeBytes {
		t.Fatal(host)
	}
}

func TestStatusGuardsAndUnavailable(t *testing.T) {
	for _, tc := range []struct {
		role, account string
		scopes        []string
		want          int
	}{
		{"admin", "", []string{"hosting.read"}, 403},
		{"admin", "tenant", []string{"server.read"}, 403},
		{"admin", "tenant", []string{"*"}, 403},
		{"user", "", []string{"*"}, 403},
		{"admin", "", []string{"server.read"}, 200},
		{"admin", "", []string{"*"}, 200},
	} {
		s := &Server{Role: tc.role}
		r := httptest.NewRequest("GET", "/api/v1/server/status", nil)
		r = r.WithContext(context.WithValue(r.Context(), principalContext{}, principal{AccountID: tc.account, Scopes: tc.scopes}))
		w := httptest.NewRecorder()
		require("server.read", s.serverStatus)(w, r)
		if w.Code != tc.want {
			t.Fatalf("%+v: %d %s", tc, w.Code, w.Body.String())
		}
		if tc.want == 200 {
			out := integrationJSON[serverStatusResponse](t, w)
			if out.Accounts.Value != nil || out.Jobs.Value != nil || out.Database.Status != "unavailable" || out.Database.Connections != nil || out.Agent.Status != "unconfigured" || out.Host.LogicalCPUs < 1 || out.Process.GoHeapSysBytes == 0 {
				t.Fatal(out)
			}
			if w.Body.Len() > 8192 {
				t.Fatal("unbounded response")
			}
		}
	}
	if !knownScopes["server.read"] {
		t.Fatal("scope cannot be delegated")
	}
}

func TestStatusAgentHealthBoundedAndRedacted(t *testing.T) {
	for _, tc := range []struct {
		code int
		fail bool
		want string
	}{{200, false, "available"}, {503, false, "unavailable"}, {302, false, "unavailable"}, {0, true, "unavailable"}} {
		calls := 0
		s := &Server{AgentClient: &http.Client{Transport: integrationTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			deadline, ok := r.Context().Deadline()
			if r.URL.String() != "http://agent/healthz" || r.Method != "GET" || !ok || time.Until(deadline) > 2*time.Second {
				t.Fatal("unsafe probe", r.URL)
			}
			if tc.fail {
				return nil, errors.New("postgres://user:SECRET@host/db")
			}
			res, err := integrationAgentResponse(tc.code, `{"secret":"SECRET"}`)
			res.Header = http.Header{"Location": []string{"http://external.invalid/secret"}}
			return res, err
		})}}
		if got := s.serverAgentHealth(t.Context()); got != tc.want || calls != 1 {
			t.Fatal(got, calls)
		}
	}
	s := &Server{AgentClient: &http.Client{Transport: integrationTransport(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got := s.serverAgentHealth(ctx); got != "unavailable" {
		t.Fatal(got)
	}
}

func TestIntegrationServerStatusScopesAndCounts(t *testing.T) {
	f := newIntegrationFixture(t)
	a, aj := f.create("statusactive")
	b, bj := f.create("statussuspended")
	c, cj := f.create("statusdeleted")
	for _, stmt := range []struct {
		query string
		args  []any
	}{
		{`UPDATE accounts SET lifecycle='ready' WHERE id=$1`, []any{a}},
		{`UPDATE accounts SET lifecycle='ready',restrictions='["admin_suspended"]' WHERE id=$1`, []any{b}},
		{`UPDATE accounts SET lifecycle='deleted',restrictions='["admin_suspended"]' WHERE id=$1`, []any{c}},
		{`UPDATE jobs SET status='running' WHERE id=$1`, []any{bj}},
		{`UPDATE jobs SET status='failed',error='SECRET-in-job-error' WHERE id=$1`, []any{cj}},
	} {
		if _, err := f.store.DB.ExecContext(f.ctx, stmt.query, stmt.args...); err != nil {
			t.Fatal(err)
		}
	}
	_ = aj // The first account's job remains queued.
	endpoint := "/api/v1/server/status"
	f.request(f.admin, "GET", endpoint, "", "", "", 401)
	f.request(f.admin, "GET", endpoint, f.key([]string{"hosting.read"}, ""), "", "", 403)
	tenant := f.key([]string{"hosting.read"}, a)
	// A legacy or forged tenant credential must still be rejected even with wildcard scope.
	if _, err := f.store.DB.ExecContext(f.ctx, `UPDATE api_keys SET scopes='["*"]' WHERE secret_hash=$1`, hash(tenant)); err != nil {
		t.Fatal(err)
	}
	f.request(f.admin, "GET", endpoint, tenant, "", "", 403)
	f.request(f.user, "GET", endpoint, tenant, "", "", 404)
	reader := f.key([]string{"server.read"}, "")
	w := f.request(f.admin, "GET", endpoint, reader, "", "", 200)
	out := integrationJSON[serverStatusResponse](t, w)
	if out.Accounts.Value == nil || *out.Accounts.Value != (statusAccounts{Active: 1, Suspended: 1, Deleted: 1}) || out.Jobs.Value == nil || *out.Jobs.Value != (statusJobs{Queued: 1, Running: 1, Failed: 1}) || out.Database.Status != "available" || out.Database.Connections == nil {
		t.Fatal(w.Body.String())
	}
	for _, secret := range []string{reader, tenant, f.root, "SECRET-in-job-error", "statusactive", "secret_hash", "postgres://"} {
		if strings.Contains(w.Body.String(), secret) {
			t.Fatal("status disclosed private metadata")
		}
	}
}
