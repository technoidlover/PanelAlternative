package control

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestStaticStyleNonceAndStrictCSP(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(`<!doctype html><html><head><title>Panel</title></head><body></body></html>`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "notice.txt"), []byte("MIT notice"), 0600); err != nil {
		t.Fatal(err)
	}
	h := (&Server{Role: "user", WebDir: dir}).Handler()
	seen := map[string]bool{}
	re := regexp.MustCompile(`<meta name="hosting-style-nonce" content="([A-Za-z0-9_-]+)">`)
	for _, path := range []string{"/", "/index.html", "/"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		matches := re.FindStringSubmatch(w.Body.String())
		if w.Code != 200 || len(matches) != 2 {
			t.Fatalf("missing nonce: %d %s", w.Code, w.Body.String())
		}
		nonce := matches[1]
		raw, err := base64.RawURLEncoding.DecodeString(nonce)
		if err != nil || len(raw) != 24 || seen[nonce] {
			t.Fatal("nonce not fresh 192-bit randomness")
		}
		seen[nonce] = true
		csp := w.Header().Get("Content-Security-Policy")
		if !strings.Contains(csp, "style-src 'self' 'nonce-"+nonce+"'") || !strings.Contains(csp, "script-src 'self';") || strings.Contains(csp, "unsafe-inline") || strings.Contains(csp, "unsafe-eval") {
			t.Fatalf("CSP broadened: %s", csp)
		}
		if w.Header().Get("Cache-Control") != "no-store" || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
			t.Fatal("nonce document cache/type")
		}
	}
	for _, method := range []string{"GET", "HEAD"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, "/assets/notice.txt", nil))
		if w.Code != 200 || w.Header().Get("Content-Security-Policy") != defaultPanelCSP || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
			t.Fatal("asset policy changed")
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("HEAD", "/", nil))
	if w.Code != 200 || w.Body.Len() != 0 || !strings.Contains(w.Header().Get("Content-Security-Policy"), "nonce-") {
		t.Fatal("HEAD nonce/body mismatch")
	}
	for _, path := range []string{"/private.env", "/assets/", "/assets/../index.html"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code == 200 {
			t.Fatalf("unexpected static access %s", path)
		}
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/", nil))
	if w.Code != 405 {
		t.Fatal("static accepted mutation")
	}
}

func TestStaticInvalidFrontendFailsClosed(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("no document head"), 0600); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	(&Server{Role: "user", WebDir: dir}).Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != 500 || strings.Contains(w.Header().Get("Content-Security-Policy"), "nonce-") {
		t.Fatal("invalid frontend did not fail closed")
	}
}
