package control

import (
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func cookieName(role string) string {
	if role == "admin" {
		return "__Host-hn_admin"
	}
	return "__Host-hn_user"
}
func safeMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}
func sameOrigin(r *http.Request) bool {
	if r.TLS == nil || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return false
	}
	origin, e := url.Parse(r.Header.Get("Origin"))
	return e == nil && origin.Scheme == "https" && origin.Host == r.Host && origin.User == nil && origin.RawQuery == "" && origin.Fragment == "" && origin.Path == ""
}
func validCSRF(expected, actual string) bool {
	return len(expected) == 64 && len(actual) == 64 && subtle.ConstantTimeCompare([]byte(expected), []byte(actual)) == 1
}
func (s *Server) browserRequest(w http.ResponseWriter, r *http.Request) bool {
	if !sameOrigin(r) {
		problem(w, 403, "csrf_failed", "same-origin HTTPS request required")
		return false
	}
	ct, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if e != nil || ct != "application/json" {
		problem(w, 415, "invalid_content_type", "application/json required")
		return false
	}
	if !s.rate.allow("browser-auth:" + r.RemoteAddr[:stringsLastColon(r.RemoteAddr)]) {
		problem(w, 429, "rate_limited", "too many authentication requests")
		return false
	}
	return true
}
func setSessionCookie(w http.ResponseWriter, role, token string, clear bool) {
	cookie := &http.Cookie{Name: cookieName(role), Value: token, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: 1800, Expires: time.Now().Add(30 * time.Minute)}
	if clear {
		cookie.Value = ""
		cookie.MaxAge = -1
		cookie.Expires = time.Unix(1, 0)
	}
	http.SetCookie(w, cookie)
}
func (s *Server) sessionPayload(r *http.Request, p principal) (map[string]any, error) {
	if err := s.applyFeaturePolicy(r.Context(), &p); err != nil {
		return nil, err
	}
	out := map[string]any{"role": s.Role, "scopes": p.Scopes, "csrf_token": p.CSRFToken}
	if p.AccountID != "" {
		out["features"] = p.Features
	}
	if s.Role == "admin" && p.AdminUserID != "" {
		var username string
		if err := s.Store.DB.QueryRowContext(r.Context(), `SELECT username FROM admin_users WHERE id=$1 AND enabled AND revision=$2`, p.AdminUserID, p.AdminRevision).Scan(&username); err != nil {
			return nil, err
		}
		out["admin"] = map[string]string{"username": username}
	}
	if p.AccountID != "" {
		a, e := s.Store.account(r.Context(), p.AccountID)
		if e != nil {
			return nil, e
		}
		out["hosting"] = a
	}
	return out, nil
}
func (s *Server) browserSession(w http.ResponseWriter, r *http.Request) {
	p := current(r)
	if !p.Browser {
		problem(w, 401, "unauthorized", "browser session required")
		return
	}
	out, e := s.sessionPayload(r, p)
	if e != nil {
		s.internal(w, e)
		return
	}
	writeJSON(w, 200, out)
}
func (s *Server) browserLogin(w http.ResponseWriter, r *http.Request) {
	if !s.browserRequest(w, r) {
		return
	}
	var in struct {
		APIKey string `json:"api_key"`
	}
	if !decode(w, r, &in) {
		return
	}
	if len(in.APIKey) < 48 || len(in.APIKey) > 256 {
		problem(w, 401, "unauthorized", "invalid API key")
		return
	}
	p, e := s.lookupKey(r.Context(), in.APIKey, r.RemoteAddr)
	if errors.Is(e, errIPDenied) {
		problem(w, 403, "forbidden", "key not allowed from this address")
		return
	}
	if errors.Is(e, sql.ErrNoRows) {
		problem(w, 401, "unauthorized", "invalid API key")
		return
	}
	if e != nil {
		s.internal(w, e)
		return
	}
	if p.AccountID != "" || !hasScope(p.Scopes, "panel.login") {
		problem(w, 403, "forbidden", "global key with panel.login required")
		return
	}
	token, csrf := secret(), secret()
	scopes, _ := json.Marshal(p.Scopes)
	tx, e := s.Store.DB.BeginTx(r.Context(), nil)
	if e != nil {
		s.internal(w, e)
		return
	}
	defer tx.Rollback()
	_, e = tx.ExecContext(r.Context(), `INSERT INTO sessions(secret_hash,role,expires_at,browser,csrf_token,source_key_id,scopes) VALUES($1,'admin',now()+interval '30 minutes',true,$2,$3,$4)`, hash(token), csrf, p.ID, scopes)
	if e == nil {
		e = s.Store.audit(r.Context(), tx, p.ID, "browser.login", "", w.Header().Get("X-Request-ID"))
	}
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		s.internal(w, e)
		return
	}
	p.Browser = true
	p.Session = true
	p.CSRFToken = csrf
	out, _ := s.sessionPayload(r, p)
	setSessionCookie(w, s.Role, token, false)
	writeJSON(w, 200, out)
}
func (s *Server) browserExchange(w http.ResponseWriter, r *http.Request) {
	if !s.browserRequest(w, r) {
		return
	}
	var in struct {
		Token string `json:"token"`
	}
	if !decode(w, r, &in) {
		return
	}
	if len(in.Token) != 64 {
		problem(w, 401, "unauthorized", "invalid login token")
		return
	}
	tx, e := s.Store.DB.BeginTx(r.Context(), nil)
	if e != nil {
		s.internal(w, e)
		return
	}
	defer tx.Rollback()
	var aid, source sql.NullString
	var adminIdentity sql.NullString
	var adminRevision sql.NullInt64
	var tokenScopes []byte
	e = tx.QueryRowContext(r.Context(), `UPDATE login_tokens SET consumed_at=now() WHERE secret_hash=$1 AND role=$2 AND consumed_at IS NULL AND expires_at>now() AND (role='admin' OR EXISTS(SELECT 1 FROM accounts WHERE accounts.id=login_tokens.account_id AND lifecycle NOT IN ('deleted','deleting'))) RETURNING account_id,source_key_id,scopes,admin_user_id,admin_revision`, hash(in.Token), s.Role).Scan(&aid, &source, &tokenScopes, &adminIdentity, &adminRevision)
	if e == sql.ErrNoRows {
		problem(w, 401, "unauthorized", "expired, consumed or wrong-role login token")
		return
	}
	if e != nil {
		s.internal(w, e)
		return
	}
	scopes := []string{"hosting.read"}
	p := principal{ID: "autologin", AccountID: aid.String, Scopes: scopes}
	validLineage, lineageErr := adminLineageValid(r.Context(), tx, adminIdentity, adminRevision, source)
	if lineageErr != nil {
		s.internal(w, lineageErr)
		return
	}
	if !validLineage {
		problem(w, 401, "unauthorized", "issuer credential expired or revoked")
		return
	}
	if adminIdentity.Valid {
		p.AdminUserID, p.AdminRevision = adminIdentity.String, int(adminRevision.Int64)
	}
	if source.Valid {
		var raw, cidrs []byte
		var bound sql.NullString
		e = tx.QueryRowContext(r.Context(), `SELECT scopes,cidrs,account_id FROM api_keys WHERE id=$1 AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at>now())`, source.String).Scan(&raw, &cidrs, &bound)
		if e == sql.ErrNoRows {
			problem(w, 401, "unauthorized", "issuer credential expired or revoked")
			return
		}
		if e != nil {
			s.internal(w, e)
			return
		}
		if s.Role == "admin" {
			var allowed []string
			if json.Unmarshal(raw, &scopes) != nil || json.Unmarshal(cidrs, &allowed) != nil || bound.Valid || !hasScope(scopes, "admin.autologin") {
				problem(w, 403, "forbidden", "admin auto-login no longer permitted")
				return
			}
			if !allowedIP(allowed, r.RemoteAddr) {
				problem(w, 403, "forbidden", "issuer key not allowed from this address")
				return
			}
			var original []string
			if e = json.Unmarshal(tokenScopes, &original); e != nil {
				s.internal(w, e)
				return
			}
			p.ID = source.String
			p.Scopes = intersectScopes(original, scopes)
		} else {
			if bound.Valid && bound.String != aid.String {
				problem(w, 401, "unauthorized", "issuer credential no longer matches hosting")
				return
			}
			var original, live []string
			if json.Unmarshal(tokenScopes, &original) != nil || json.Unmarshal(raw, &live) != nil {
				problem(w, 500, "internal_error", "invalid credential scopes")
				return
			}
			p.Scopes = userFileScopes(original, live)
		}
	} else if s.Role == "admin" {
		problem(w, 403, "forbidden", "admin token must have a source key")
		return
	}
	token, csrf := secret(), secret()
	raw, _ := json.Marshal(p.Scopes)
	_, e = tx.ExecContext(r.Context(), `INSERT INTO sessions(secret_hash,account_id,role,expires_at,browser,csrf_token,source_key_id,scopes,admin_user_id,admin_revision) VALUES($1,$2,$3,now()+interval '30 minutes',true,$4,$5,$6,$7,$8)`, hash(token), aid, s.Role, csrf, source, raw, adminIdentity, adminRevision)
	if e == nil {
		e = s.Store.audit(r.Context(), tx, p.ID, "browser.exchange", aid.String, w.Header().Get("X-Request-ID"))
	}
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		s.internal(w, e)
		return
	}
	p.CSRFToken = csrf
	out, e := s.sessionPayload(r, p)
	if e != nil {
		s.internal(w, e)
		return
	}
	setSessionCookie(w, s.Role, token, false)
	writeJSON(w, 200, out)
}
func (s *Server) adminLoginToken(w http.ResponseWriter, r *http.Request) {
	p := current(r)
	if p.AccountID != "" {
		problem(w, 403, "forbidden", "global credentials required")
		return
	}
	tx, e := s.Store.DB.BeginTx(r.Context(), nil)
	if e != nil {
		s.internal(w, e)
		return
	}
	defer tx.Rollback()
	token := secret()
	scopes, _ := json.Marshal(p.Scopes)
	adminID, adminRev := adminLineageValues(p)
	_, e = tx.ExecContext(r.Context(), `INSERT INTO login_tokens(secret_hash,role,expires_at,source_key_id,scopes,admin_user_id,admin_revision) VALUES($1,'admin',now()+interval '60 seconds',$2,$3,$4,$5)`, hash(token), p.ID, scopes, adminID, adminRev)
	if e == nil {
		e = s.Store.audit(r.Context(), tx, p.ID, "admin.autologin", "", w.Header().Get("X-Request-ID"))
	}
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		s.internal(w, e)
		return
	}
	writeJSON(w, 201, map[string]any{"login_token": token, "login_url": s.panelURL("admin") + "/#login_token=" + token, "expires_in": 60, "role": "admin", "port": 2087})
}
func (s *Server) panelURL(role string) string {
	base := s.UserURL
	if role == "admin" {
		base = s.AdminURL
	}
	if base == "" {
		if role == "admin" {
			return "https://localhost:2087"
		}
		return "https://localhost:2083"
	}
	return strings.TrimRight(base, "/")
}
