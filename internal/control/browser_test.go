package control

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBrowserOriginIncludesPort(t *testing.T) {
	for _, v := range []struct {
		url, origin, site string
		want              bool
	}{
		{"https://localhost:2087/api", "https://localhost:2087", "same-origin", true},
		{"https://localhost:2087/api", "https://localhost:2083", "same-site", false},
		{"https://localhost:2087/api", "https://evil.example", "cross-site", false},
		{"https://localhost:2087/api", "https://localhost:2087/path", "same-origin", false},
		{"https://localhost:2087/api", "null", "", false},
		{"http://localhost:2087/api", "http://localhost:2087", "same-origin", false},
	} {
		r := httptest.NewRequest("POST", v.url, nil)
		r.Header.Set("Origin", v.origin)
		r.Header.Set("Sec-Fetch-Site", v.site)
		if got := sameOrigin(r); got != v.want {
			t.Errorf("%s / %s: got %v", v.url, v.origin, got)
		}
	}
}
func TestRoleCookiesAreHostOnlyAndHTTPOnly(t *testing.T) {
	for _, role := range []string{"admin", "user"} {
		w := httptest.NewRecorder()
		setSessionCookie(w, role, secret(), false)
		cookies := w.Result().Cookies()
		if len(cookies) != 1 {
			t.Fatal(cookies)
		}
		c := cookies[0]
		if !c.Secure || !c.HttpOnly || c.Domain != "" || c.Path != "/" || c.SameSite != http.SameSiteStrictMode || c.Name != cookieName(role) {
			t.Fatalf("unsafe cookie: %+v", c)
		}
	}
	if cookieName("admin") == cookieName("user") {
		t.Fatal("roles share cookie names")
	}
}
func TestCSRFValidation(t *testing.T) {
	token := secret()
	if !validCSRF(token, token) || validCSRF(token, secret()) || validCSRF("", "") || validCSRF(token, strings.Repeat("a", 10000)) {
		t.Fatal("CSRF validation failed")
	}
}
