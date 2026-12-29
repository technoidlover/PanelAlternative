package control

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hostingnative/internal/node"
)

const tlsCSRControlBody = `{"hostname":"example.com","confirmation":"example.com"}`

func tlsCSRControlResult(t *testing.T, in node.TLSCSRRequest) node.TLSCSRResult {
	t.Helper()
	key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	der, e := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: in.Hostname}, DNSNames: []string{in.Hostname}}, key)
	if e != nil {
		t.Fatal(e)
	}
	sum := sha256.Sum256(der)
	return node.TLSCSRResult{ID: in.ID, Hostname: in.Hostname, Algorithm: "ECDSA-P256", CSRPEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der})), SHA256: hex.EncodeToString(sum[:]), CreatedAt: time.Now().UTC().Format(time.RFC3339)}
}

func TestAdminTLSCSRGlobalScopeAndInput(t *testing.T) {
	if !knownScopes["ssl.manage"] {
		t.Fatal("scope absent")
	}
	for _, tc := range []struct {
		role   string
		p      principal
		body   string
		status int
	}{
		{"user", principal{Scopes: []string{"*"}}, tlsCSRControlBody, 403},
		{"admin", principal{AccountID: "host_bound", Scopes: []string{"*"}}, tlsCSRControlBody, 403},
		{"admin", principal{Scopes: []string{"server.read"}}, tlsCSRControlBody, 403},
		{"admin", principal{Scopes: []string{"ssl.manage"}}, `{"hostname":"example.com","confirmation":"other.com"}`, 400},
		{"admin", principal{Scopes: []string{"ssl.manage"}}, `{"hostname":"example.com","hostname":"evil.com","confirmation":"evil.com"}`, 400},
		{"admin", principal{Scopes: []string{"ssl.manage"}}, `{"hostname":"127.0.0.1","confirmation":"127.0.0.1"}`, 400},
		{"admin", principal{Scopes: []string{"ssl.manage"}, Browser: true}, tlsCSRControlBody, 403},
	} {
		s := &Server{Role: tc.role}
		r := httptest.NewRequest("POST", "/api/v1/admin/tls/csr", strings.NewReader(tc.body))
		r = r.WithContext(context.WithValue(r.Context(), principalContext{}, tc.p))
		w := httptest.NewRecorder()
		s.createAdminTLSCSR(w, r)
		if w.Code != tc.status {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	a := tlsCSRNodeID("actor", "request-key", "fingerprint")
	if a != tlsCSRNodeID("actor", "request-key", "fingerprint") || a == tlsCSRNodeID("other", "request-key", "fingerprint") || a == tlsCSRNodeID("actor", "other-key", "fingerprint") || a == tlsCSRNodeID("actor", "request-key", "different") || len(a) != 28 {
		t.Fatal("unstable or unbound identity")
	}
}

func TestAdminTLSCSRProxyValidation(t *testing.T) {
	in := node.TLSCSRRequest{ID: tlsCSRNodeID("actor", "request-key", "fp"), Hostname: "example.com"}
	s := &Server{}
	if _, e := s.tlsCSRAgent(context.Background(), in); e == nil {
		t.Fatal("nil agent accepted")
	}
	valid := tlsCSRControlResult(t, in)
	for _, kind := range []string{"valid", "wrong-id", "wrong-hostname", "bad-fingerprint", "private-key", "oversized", "redirect", "conflict"} {
		t.Run(kind, func(t *testing.T) {
			s.AgentClient = &http.Client{Transport: integrationTransport(func(r *http.Request) (*http.Response, error) {
				var sent node.TLSCSRRequest
				if r.Method != "POST" || r.URL.String() != "http://agent/v1/tls/csr" || json.NewDecoder(r.Body).Decode(&sent) != nil || sent != in {
					t.Fatal("RPC identity mismatch")
				}
				out := valid
				status := 200
				switch kind {
				case "wrong-id":
					out.ID = tlsCSRNodeID("different", "request-key", "fp")
				case "wrong-hostname":
					out.Hostname = "other.com"
				case "bad-fingerprint":
					out.SHA256 = strings.Repeat("0", 64)
				case "oversized":
					return integrationAgentResponse(200, strings.Repeat("x", 16385))
				case "redirect":
					status = 302
				case "conflict":
					status = 409
				}
				raw, _ := json.Marshal(out)
				if kind == "private-key" {
					raw = append(raw[:len(raw)-1], []byte(`,"private_key":"SECRET"}`)...)
				}
				return integrationAgentResponse(status, string(raw))
			})}
			got, e := s.tlsCSRAgent(context.Background(), in)
			if kind == "valid" {
				if e != nil || got != valid {
					t.Fatal(e)
				}
			} else if e == nil {
				t.Fatal("invalid response accepted")
			}
		})
	}
}

func TestIntegrationAdminTLSCSRCacheAuditAndCrashIdentity(t *testing.T) {
	f := newIntegrationFixture(t)
	s := &Server{Store: f.store, Role: "admin"}
	mux := http.NewServeMux()
	s.RegisterAdminTLSCSRRoutes(mux)
	h := s.authorize(mux)
	var ids []string
	var stored node.TLSCSRResult
	s.AgentClient = &http.Client{Transport: integrationTransport(func(r *http.Request) (*http.Response, error) {
		var in node.TLSCSRRequest
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			t.Fatal("bad RPC")
		}
		ids = append(ids, in.ID)
		if stored.ID == "" {
			stored = tlsCSRControlResult(t, in)
			return integrationAgentResponse(503, `{}`)
		}
		raw, _ := json.Marshal(stored)
		return integrationAgentResponse(200, string(raw))
	})}
	f.request(h, "POST", "/api/v1/admin/tls/csr", f.root, "tls-csr-retry-01", tlsCSRControlBody, 503)
	first := f.request(h, "POST", "/api/v1/admin/tls/csr", f.root, "tls-csr-retry-01", tlsCSRControlBody, 200)
	if len(ids) != 2 || ids[0] != ids[1] {
		t.Fatal("native identity changed after rolled back control transaction", ids)
	}
	s.AgentClient = nil
	replay := f.request(h, "POST", "/api/v1/admin/tls/csr", f.root, "tls-csr-retry-01", tlsCSRControlBody, 200)
	if replay.Body.String() != first.Body.String() {
		t.Fatal("cache changed")
	}
	f.request(h, "POST", "/api/v1/admin/tls/csr", f.root, "tls-csr-retry-01", `{"hostname":"other.com","confirmation":"other.com"}`, 409)
	if f.count(`SELECT count(*) FROM audit WHERE action LIKE 'tls.csr.create:%'`) != 1 {
		t.Fatal("audit not committed exactly once")
	}
}
