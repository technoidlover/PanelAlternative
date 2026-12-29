package control

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const defaultPanelCSP = "default-src 'self'; script-src 'self'; style-src 'self'; font-src 'self'; img-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

func (s *Server) staticHandler() http.Handler {
	files := http.FileServer(http.Dir(s.WebDir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			problem(w, 405, "method_not_allowed", "read-only static assets")
			return
		}
		if r.URL.Path != "/" && r.URL.Path != "/index.html" && (!strings.HasPrefix(r.URL.Path, "/assets/") || strings.HasSuffix(r.URL.Path, "/")) {
			http.NotFound(w, r)
			return
		}
		if strings.Contains(r.URL.Path, "..") || strings.Contains(r.URL.Path, "\\") {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			body, err := os.ReadFile(filepath.Join(s.WebDir, "index.html"))
			if err != nil {
				http.NotFound(w, r)
				return
			}
			if !bytes.Contains(body, []byte("</head>")) {
				problem(w, 500, "invalid_frontend", "frontend document missing head")
				return
			}
			var random [24]byte
			if _, err := rand.Read(random[:]); err != nil {
				problem(w, 500, "internal_error", "could not initialize frontend")
				return
			}
			nonce := base64.RawURLEncoding.EncodeToString(random[:])
			meta := []byte(`<meta name="hosting-style-nonce" content="` + nonce + `"></head>`)
			body = bytes.Replace(body, []byte("</head>"), meta, 1)
			w.Header().Set("Content-Security-Policy", strings.Replace(defaultPanelCSP, "style-src 'self'", "style-src 'self' 'nonce-"+nonce+"'", 1))
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(body))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		files.ServeHTTP(w, r)
	})
}
func (s *Server) jobs(w http.ResponseWriter, r *http.Request) {
	aid := r.URL.Query().Get("account_id")
	p := current(r)
	if p.AccountID != "" {
		if aid != "" && aid != p.AccountID {
			problem(w, 404, "not_found", "hosting not found")
			return
		}
		aid = p.AccountID
	}
	rows, e := s.Store.DB.QueryContext(r.Context(), `SELECT `+jobColumns+` FROM jobs WHERE ($1='' OR account_id=$1) ORDER BY created_at DESC LIMIT 50`, aid)
	if e != nil {
		s.internal(w, e)
		return
	}
	defer rows.Close()
	out := []Job{}
	for rows.Next() {
		j, e := scanJob(rows)
		if e != nil {
			s.internal(w, e)
			return
		}
		out = append(out, j)
	}
	if e = rows.Err(); e != nil {
		s.internal(w, e)
		return
	}
	writeJSON(w, 200, map[string]any{"data": out, "limit": 50})
}
