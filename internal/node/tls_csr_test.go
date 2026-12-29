package node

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
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func tlsCSRTestPublic(t *testing.T) TLSCSRResult {
	t.Helper()
	k, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	der, e := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: "example.com"}, DNSNames: []string{"example.com"}}, k)
	if e != nil {
		t.Fatal(e)
	}
	sum := sha256.Sum256(der)
	return TLSCSRResult{ID: "csr_0123456789abcdef01234567", Hostname: "example.com", Algorithm: "ECDSA-P256", CSRPEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der})), SHA256: hex.EncodeToString(sum[:]), CreatedAt: time.Now().UTC().Format(time.RFC3339)}
}

func TestTLSCSRValidation(t *testing.T) {
	for _, name := range []string{"Example.com", "127.0.0.1", "::1", "example.com.", "*.example.com", "a_b.com", "localhost", "é.com", "-a.com", strings.Repeat("a", 64) + ".com"} {
		if ValidTLSCSRHostname(name) {
			t.Fatalf("accepted %q", name)
		}
	}
	for _, name := range []string{"example.com", "www.example.com", "xn--bcher-kva.example"} {
		if !ValidTLSCSRHostname(name) {
			t.Fatal(name)
		}
	}
	v := tlsCSRTestPublic(t)
	if e := ValidateTLSCSRResult(v, v.ID, v.Hostname); e != nil {
		t.Fatal(e)
	}
	for _, mutate := range []func(*TLSCSRResult){func(v *TLSCSRResult) { v.SHA256 = strings.Repeat("0", 64) }, func(v *TLSCSRResult) { v.CSRPEM += "private material" }, func(v *TLSCSRResult) { v.Algorithm = "RSA" }, func(v *TLSCSRResult) { v.CreatedAt = "bad" }, func(v *TLSCSRResult) { v.Hostname = "other.com" }} {
		bad := v
		mutate(&bad)
		if ValidateTLSCSRResult(bad, v.ID, v.Hostname) == nil {
			t.Fatal("invalid CSR accepted")
		}
	}
	for _, raw := range []string{`null`, `{}`, `{"id":"a","id":"b","hostname":"example.com"}`, `{"ID":"a","hostname":"example.com"}`, `{"id":null,"hostname":"example.com"}`, `{"id":"a","hostname":"example.com","key":"secret"}`, `{"id":"a","hostname":"example.com"} {}`} {
		if _, e := DecodeTLSCSRObject([]byte(raw), "id", "hostname"); e == nil {
			t.Fatal(raw)
		}
	}
}

func tlsCSRRootFixture(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "linux" || os.Geteuid() != 0 {
		t.Skip("requires Linux root and a trusted /root ancestor")
	}
	root, e := os.MkdirTemp("/root", "hosting-tls-csr-test-")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	return root
}

func TestTLSCSRPersistenceReplayAndUncertain(t *testing.T) {
	root := tlsCSRRootFixture(t)
	m := newTLSCSRManager(root)
	in := TLSCSRRequest{ID: "csr_0123456789abcdef01234567", Hostname: "example.com"}
	first, e := m.generate(context.Background(), in)
	if e != nil {
		t.Fatal(e)
	}
	again, e := newTLSCSRManager(root).generate(context.Background(), in)
	if e != nil || again != first {
		t.Fatal("replay changed", e)
	}
	raw, _ := json.Marshal(first)
	if strings.Contains(string(raw), "PRIVATE") {
		t.Fatal("private key exported")
	}
	for _, suffix := range []string{".pending.json", ".key.pem", ".csr.pem", ".ready.json"} {
		st, e := os.Lstat(filepath.Join(root, in.ID+suffix))
		if e != nil || st.Mode().Perm() != 0600 {
			t.Fatal("unsafe artifact", suffix, e)
		}
	}
	wrong := in
	wrong.Hostname = "other.com"
	if _, e = m.generate(context.Background(), wrong); !errors.Is(e, errTLSCSRConflict) {
		t.Fatal("identity mismatch accepted", e)
	}
	if e = os.Remove(filepath.Join(root, in.ID+".ready.json")); e != nil {
		t.Fatal(e)
	}
	keyBefore, e := os.ReadFile(filepath.Join(root, in.ID+".key.pem"))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = m.generate(context.Background(), in); !errors.Is(e, errTLSCSRConflict) {
		t.Fatal("partial request regenerated", e)
	}
	keyAfter, _ := os.ReadFile(filepath.Join(root, in.ID+".key.pem"))
	if string(keyBefore) != string(keyAfter) {
		t.Fatal("private key replaced")
	}
}

func TestTLSCSRUnsafePathsAndTamper(t *testing.T) {
	for _, kind := range []string{"symlink", "hardlink", "world-writable", "corrupt-public", "corrupt-key"} {
		t.Run(kind, func(t *testing.T) {
			root := tlsCSRRootFixture(t)
			m := newTLSCSRManager(root)
			in := TLSCSRRequest{ID: "csr_0123456789abcdef01234567", Hostname: "example.com"}
			if _, e := m.generate(context.Background(), in); e != nil {
				t.Fatal(e)
			}
			path := filepath.Join(root, in.ID+".key.pem")
			switch kind {
			case "symlink":
				if e := os.Rename(path, path+".saved"); e != nil {
					t.Fatal(e)
				}
				if e := os.Symlink(path+".saved", path); e != nil {
					t.Fatal(e)
				}
			case "hardlink":
				if e := os.Link(path, path+".link"); e != nil {
					t.Fatal(e)
				}
			case "world-writable":
				if e := os.Chmod(root, 0777); e != nil {
					t.Fatal(e)
				}
			case "corrupt-public":
				if e := os.WriteFile(filepath.Join(root, in.ID+".csr.pem"), []byte("bad"), 0600); e != nil {
					t.Fatal(e)
				}
			case "corrupt-key":
				if e := os.WriteFile(path, []byte("bad"), 0600); e != nil {
					t.Fatal(e)
				}
			}
			if _, e := m.generate(context.Background(), in); e == nil {
				t.Fatal("unsafe replay accepted")
			}
		})
	}
}

func TestTLSCSRHTTPStrictInput(t *testing.T) {
	m := newTLSCSRManager("unused")
	for _, raw := range []string{`{"id":"csr_0123456789abcdef01234567","hostname":"127.0.0.1"}`, `{"id":"a","hostname":"example.com","private_key":"x"}`, `{"id":"a","id":"b","hostname":"example.com"}`, strings.Repeat("x", 65537)} {
		r := httptest.NewRequest("POST", "/v1/tls/csr", strings.NewReader(raw))
		w := httptest.NewRecorder()
		m.serve(w, r)
		if w.Code != 400 && w.Code != 413 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}
