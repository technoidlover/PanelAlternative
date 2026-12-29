package node

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHealthzEndpoint(t *testing.T) {
	rec, _, _, _ := newTestReconciler(t, &fakeRunner{}, newFakeBackend())
	h := NewHandler(rec)

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("GET /healthz status = %d, want 200", w.Code)
	}
	var resp HealthResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid healthz JSON: %v", err)
	}
	if resp.Status != "ok" {
		t.Errorf("status = %q, want ok", resp.Status)
	}
	if resp.Capabilities.DiskQuotaEnforced {
		t.Errorf("disk_quota_enforced must be false")
	}
	if resp.Capabilities.PerTenantStaticCgroupAccounting {
		t.Errorf("per_tenant_static_cgroup_accounting must be false")
	}
	if len(resp.SupportedRuntimes) != 5 ||
		resp.SupportedRuntimes[0] != RuntimeStatic ||
		resp.SupportedRuntimes[1] != RuntimePHP ||
		resp.SupportedRuntimes[2] != RuntimeNode || resp.SupportedRuntimes[3] != RuntimeJava || resp.SupportedRuntimes[4] != RuntimeDotnet {
		t.Errorf("supported_runtimes = %v, want [static php node java dotnet]", resp.SupportedRuntimes)
	}

	postReq := httptest.NewRequest(http.MethodPost, "/healthz", nil)
	postW := httptest.NewRecorder()
	h.ServeHTTP(postW, postReq)
	if postW.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /healthz status = %d, want 405", postW.Code)
	}
}

func TestApplyEndpointStrictValidation(t *testing.T) {
	rec, _, _, _ := newTestReconciler(t, &fakeRunner{}, newFakeBackend())
	h := NewHandler(rec)

	cases := []struct {
		name        string
		method      string
		contentType string
		body        string
		wantCode    int
		wantStatus  string
	}{
		{
			name:        "valid_contract_example",
			method:      http.MethodPost,
			contentType: "application/json",
			body:        `{"username":"example01","hostname":"example.test","suspended":false,"cpu_percent":100,"memory_bytes":268435456,"tasks_max":64}`,
			wantCode:    http.StatusOK,
			wantStatus:  "applied",
		},
		{
			name:        "unknown_field_rejected",
			method:      http.MethodPost,
			contentType: "application/json",
			body:        `{"username":"example01","hostname":"example.test","suspended":false,"cpu_percent":100,"memory_bytes":268435456,"tasks_max":64,"shell_cmd":"id"}`,
			wantCode:    http.StatusBadRequest,
		},
		{
			name:        "trailing_json_rejected",
			method:      http.MethodPost,
			contentType: "application/json",
			body:        `{"username":"example01","hostname":"example.test","suspended":false,"cpu_percent":100,"memory_bytes":268435456,"tasks_max":64}{"extra":1}`,
			wantCode:    http.StatusBadRequest,
		},
		{
			name:        "empty_body_rejected",
			method:      http.MethodPost,
			contentType: "application/json",
			body:        "",
			wantCode:    http.StatusBadRequest,
		},
		{
			name:        "unsupported_runtime_rejected",
			method:      http.MethodPost,
			contentType: "application/json",
			body:        `{"username":"example01","hostname":"example.test","suspended":false,"cpu_percent":100,"memory_bytes":268435456,"tasks_max":64,"runtime":"python"}`,
			wantCode:    http.StatusBadRequest,
		},
		{
			name:        "wildcard_hostname_rejected",
			method:      http.MethodPost,
			contentType: "application/json",
			body:        `{"username":"example01","hostname":"*.example.test","suspended":false,"cpu_percent":100,"memory_bytes":268435456,"tasks_max":64}`,
			wantCode:    http.StatusBadRequest,
		},
		{
			name:        "wrong_content_type",
			method:      http.MethodPost,
			contentType: "text/plain",
			body:        `{"username":"example01"}`,
			wantCode:    http.StatusUnsupportedMediaType,
		},
		{
			name:        "oversized_body",
			method:      http.MethodPost,
			contentType: "application/json",
			body:        `{"username":"` + strings.Repeat("a", MaxRequestBodyBytes+100) + `"}`,
			wantCode:    http.StatusRequestEntityTooLarge,
		},
		{
			name:     "wrong_method",
			method:   http.MethodGet,
			wantCode: http.StatusMethodNotAllowed,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "/v1/accounts/apply", bytes.NewBufferString(tc.body))
			if tc.contentType != "" {
				req.Header.Set("Content-Type", tc.contentType)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)

			if w.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d (body=%s)", w.Code, tc.wantCode, w.Body.String())
			}
			if tc.wantStatus != "" {
				var okResp StatusResponse
				if err := json.Unmarshal(w.Body.Bytes(), &okResp); err != nil {
					t.Fatalf("decode success JSON: %v", err)
				}
				if okResp.Status != tc.wantStatus {
					t.Errorf("status = %q, want %q", okResp.Status, tc.wantStatus)
				}
			} else {
				var errResp ErrorResponse
				if err := json.Unmarshal(w.Body.Bytes(), &errResp); err != nil {
					t.Fatalf("decode error JSON: %v", err)
				}
				if errResp.Error == "" {
					t.Errorf("expected non-empty error field")
				}
			}
		})
	}
}

func TestDeleteEndpoint(t *testing.T) {
	rec, root, _, _ := newTestReconciler(t, &fakeRunner{}, newFakeBackend())
	h := NewHandler(rec)

	// Apply first
	applyReq := httptest.NewRequest(http.MethodPost, "/v1/accounts/apply", bytes.NewBufferString(
		`{"username":"example01","hostname":"example.test","suspended":false,"cpu_percent":100,"memory_bytes":268435456,"tasks_max":64}`,
	))
	applyW := httptest.NewRecorder()
	h.ServeHTTP(applyW, applyReq)
	if applyW.Code != http.StatusOK {
		t.Fatalf("apply failed: %d %s", applyW.Code, applyW.Body.String())
	}

	// Delete succeeds
	delReq := httptest.NewRequest(http.MethodPost, "/v1/accounts/delete", bytes.NewBufferString(`{"username":"example01"}`))
	delW := httptest.NewRecorder()
	h.ServeHTTP(delW, delReq)
	if delW.Code != http.StatusOK {
		t.Fatalf("delete status = %d, want 200 (%s)", delW.Code, delW.Body.String())
	}
	var resp StatusResponse
	if err := json.Unmarshal(delW.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Status != "deleted" {
		t.Errorf("status = %q, want deleted", resp.Status)
	}

	// Unowned directory returns 409 Conflict
	if err := os.MkdirAll(filepath.Join(root, "foreign01"), 0o755); err != nil {
		t.Fatal(err)
	}
	foreignReq := httptest.NewRequest(http.MethodPost, "/v1/accounts/delete", bytes.NewBufferString(`{"username":"foreign01"}`))
	foreignW := httptest.NewRecorder()
	h.ServeHTTP(foreignW, foreignReq)
	if foreignW.Code != http.StatusConflict {
		t.Fatalf("foreign delete status = %d, want 409 (%s)", foreignW.Code, foreignW.Body.String())
	}

	// Unknown field rejected
	unknownReq := httptest.NewRequest(http.MethodPost, "/v1/accounts/delete", bytes.NewBufferString(`{"username":"example01","force":true}`))
	unknownW := httptest.NewRecorder()
	h.ServeHTTP(unknownW, unknownReq)
	if unknownW.Code != http.StatusBadRequest {
		t.Fatalf("unknown field delete status = %d, want 400", unknownW.Code)
	}
}

func TestRuntimesEndpoint(t *testing.T) {
	backend := newFakeBackend()
	backend.nodeInstalled = false
	rec, _, _, _ := newTestReconciler(t, &fakeRunner{}, backend)
	h := NewHandler(rec)

	req := httptest.NewRequest(http.MethodGet, "/v1/runtimes", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("GET /v1/runtimes status = %d, want 200", w.Code)
	}
	var resp RuntimesResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid runtimes JSON: %v", err)
	}
	if len(resp.Data) != 3 {
		t.Fatalf("expected 3 runtimes, got %d", len(resp.Data))
	}
	if resp.Data[0] != (RuntimeInfo{ID: RuntimeStatic, Version: "", Installed: true}) ||
		resp.Data[1] != (RuntimeInfo{ID: RuntimePHP, Version: PHPVersion83, Installed: true}) ||
		resp.Data[2] != (RuntimeInfo{ID: RuntimeNode, Version: NodeVersion24, Installed: false}) {
		t.Fatalf("unexpected runtimes catalog: %+v", resp.Data)
	}

	postReq := httptest.NewRequest(http.MethodPost, "/v1/runtimes", nil)
	postW := httptest.NewRecorder()
	h.ServeHTTP(postW, postReq)
	if postW.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /v1/runtimes status = %d, want 405", postW.Code)
	}
}

func TestHTTPServerTimeouts(t *testing.T) {
	rec, _, _, _ := newTestReconciler(t, &fakeRunner{}, newFakeBackend())
	srv := NewHTTPServer(NewHandler(rec))
	if srv.ReadHeaderTimeout <= 0 || srv.ReadTimeout <= 0 || srv.WriteTimeout <= 0 || srv.IdleTimeout <= 0 {
		t.Fatalf("HTTP server timeouts must all be configured: %+v", srv)
	}
}
