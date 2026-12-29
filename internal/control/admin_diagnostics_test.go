package control

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDiagnosticsGuardsInjection(t *testing.T) {
	for _, tc := range []struct {
		role, account string
		scopes        []string
		want          int
	}{
		{"admin", "", []string{"server.read"}, 200}, {"admin", "", []string{"*"}, 200}, {"admin", "tenant", []string{"*"}, 403}, {"user", "", []string{"*"}, 403}, {"admin", "", []string{"hosting.read"}, 403},
	} {
		t.Run(tc.role+tc.account+strings.Join(tc.scopes, ","), func(t *testing.T) {
			called := false
			s := &Server{Role: tc.role, AdminDiagnostics: func(ctx context.Context, kind string) (any, error) {
				called = true
				if kind != "processes" {
					t.Fatal(kind)
				}
				if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 4*time.Second {
					t.Fatal("unbounded collector")
				}
				return adminDiagnosticsResponse{Kind: kind, CollectedAt: time.Now().UTC(), Data: diagnosticProcesses{Status: "partial", Processes: []diagnosticProcess{}, CPUMeasurement: "sampled_percent_one_core"}}, nil
			}}
			r := httptest.NewRequest("GET", "/api/v1/admin/diagnostics/processes", nil)
			r.SetPathValue("kind", "processes")
			r = r.WithContext(context.WithValue(r.Context(), principalContext{}, principal{AccountID: tc.account, Scopes: tc.scopes}))
			w := httptest.NewRecorder()
			require("server.read", s.adminDiagnostics)(w, r)
			if w.Code != tc.want || called != (tc.want == 200) {
				t.Fatalf("%d called=%v: %s", w.Code, called, w.Body.String())
			}
			if tc.want == 200 && w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("cacheable diagnostics")
			}
		})
	}
}
func TestDiagnosticsErrorsRedacted(t *testing.T) {
	for _, tc := range []struct {
		kind string
		err  error
		want int
	}{{"restart", nil, 404}, {"disks", errDiagnosticsUnsupported, 501}, {"services", errors.New("SECRET"), 503}} {
		s := &Server{Role: "admin", AdminDiagnostics: func(context.Context, string) (any, error) { return nil, tc.err }}
		r := httptest.NewRequest("GET", "/", nil)
		r.SetPathValue("kind", tc.kind)
		r = r.WithContext(context.WithValue(r.Context(), principalContext{}, principal{}))
		w := httptest.NewRecorder()
		s.adminDiagnostics(w, r)
		if w.Code != tc.want || strings.Contains(w.Body.String(), "SECRET") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}
func TestIntegrationDiagnosticsScopes(t *testing.T) {
	f := newIntegrationFixture(t)
	endpoint := "/api/v1/admin/diagnostics/processes"
	f.admin = (&Server{Store: f.store, Role: "admin", AdminDiagnostics: func(_ context.Context, kind string) (any, error) {
		return adminDiagnosticsResponse{Kind: kind, CollectedAt: time.Now().UTC(), Data: diagnosticProcesses{Status: "partial", Processes: []diagnosticProcess{}, CPUMeasurement: "sampled_percent_one_core"}}, nil
	}}).Handler()
	f.request(f.admin, "GET", endpoint, "", "", "", 401)
	f.request(f.admin, "GET", endpoint, f.key([]string{"hosting.read"}, ""), "", "", 403)
	f.request(f.admin, "GET", endpoint, f.key([]string{"server.read"}, ""), "", "", 200)
	account, _ := f.create("diagtenant")
	tenant := f.key([]string{"hosting.read"}, account)
	if _, err := f.store.DB.ExecContext(f.ctx, `UPDATE api_keys SET scopes='["*"]' WHERE secret_hash=$1`, hash(tenant)); err != nil {
		t.Fatal(err)
	}
	f.request(f.admin, "GET", endpoint, tenant, "", "", 403)
	f.request(f.user, "GET", endpoint, tenant, "", "", 404)
}
