package control

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hostingnative/internal/systemview"
)

func TestAdminSystemGlobalBoundary(t *testing.T) {
	for _, tc := range []struct {
		role, account string
		scopes        []string
	}{{"user", "acc", []string{"server.read"}}, {"admin", "acc", []string{"server.read"}}, {"admin", "", []string{"hosting.read"}}} {
		s := Server{Role: tc.role}
		r := httptest.NewRequest("GET", "/api/v1/admin/system/time", nil)
		r.SetPathValue("kind", "time")
		r = r.WithContext(context.WithValue(r.Context(), principalContext{}, principal{AccountID: tc.account, Scopes: tc.scopes}))
		w := httptest.NewRecorder()
		s.adminSystem(w, r)
		if w.Code != 403 {
			t.Fatal(tc, w.Code)
		}
	}
}
func TestAdminSystemProxyValidation(t *testing.T) {
	snapshot := systemview.Snapshot{Kind: "time", CollectedAt: time.Now().UTC(), Sections: []systemview.Section{{ID: "clock", Title: "Clock", Status: "ok", Columns: []string{"Key", "Value"}, Rows: [][]string{{"UTC", "2026-12-13T00:00:00Z"}}, Note: "Read only"}}}
	good, _ := json.Marshal(snapshot)
	for _, tc := range []struct {
		name, body string
		status     int
	}{{"valid", string(good), 200}, {"wrong kind", strings.Replace(string(good), `"kind":"time"`, `"kind":"security"`, 1), 503}, {"extra secret field", strings.TrimSuffix(string(good), "}") + `,"private_key":"must-not-return"}`, 503}, {"trailing json", string(good) + "{}", 503}, {"invalid columns", strings.Replace(string(good), `"Key","Value"`, `"Key"`, 1), 503}, {"oversized", strings.Repeat("x", 1048577), 503}} {
		t.Run(tc.name, func(t *testing.T) {
			s := Server{Role: "admin", AgentClient: &http.Client{Transport: integrationTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path != "/v1/system/time" {
					t.Fatal(r.URL.Path)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}}
			r := httptest.NewRequest("GET", "/api/v1/admin/system/time", nil)
			r.SetPathValue("kind", "time")
			r = r.WithContext(context.WithValue(r.Context(), principalContext{}, principal{Scopes: []string{"server.read"}}))
			w := httptest.NewRecorder()
			s.adminSystem(w, r)
			if w.Code != tc.status || strings.Contains(w.Body.String(), "must-not-return") {
				t.Fatal(w.Code, w.Body.String())
			}
		})
	}
}

func TestAdminSystemRejectsParametersAndMissingAgent(t *testing.T) {
	for _, tc := range []struct {
		kind, query string
		status      int
	}{{"time", "", 503}, {"../etc/passwd", "", 400}, {"network", "?path=/etc/shadow", 400}, {"security", "?command=whoami", 400}} {
		r := httptest.NewRequest("GET", "/api/v1/admin/system/time"+tc.query, nil)
		r.SetPathValue("kind", tc.kind)
		r = r.WithContext(context.WithValue(r.Context(), principalContext{}, principal{Scopes: []string{"server.read"}}))
		w := httptest.NewRecorder()
		(&Server{Role: "admin"}).adminSystem(w, r)
		if w.Code != tc.status || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(tc, w.Code, w.Body.String())
		}
	}
}
