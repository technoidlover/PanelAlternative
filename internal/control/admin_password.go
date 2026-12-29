package control

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"net/http"
)

type adminPasswordCredential struct {
	ID, Username, SourceKeyID string
	panelPasswordCredential
}

const adminCredentialColumns = `id,username,source_key_id,` + panelCredentialColumns

func scanAdminCredential(row scanner) (adminPasswordCredential, error) {
	var c adminPasswordCredential
	err := row.Scan(&c.ID, &c.Username, &c.SourceKeyID, &c.Hash, &c.Enabled, &c.Revision, &c.FailedAttempts, &c.Blocked)
	return c, err
}

type adminPasswordQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func adminPasswordSource(ctx context.Context, q adminPasswordQuerier, keyID, remote, lock string) ([]string, error) {
	var scopes, cidrs []byte
	var account sql.NullString
	err := q.QueryRowContext(ctx, `SELECT scopes,cidrs,account_id FROM api_keys WHERE id=$1 AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at>clock_timestamp())`+lock, keyID).Scan(&scopes, &cidrs, &account)
	if err != nil {
		return nil, err
	}
	var allowed, networks []string
	if account.Valid || json.Unmarshal(scopes, &allowed) != nil || json.Unmarshal(cidrs, &networks) != nil || !hasScope(allowed, "panel.login") || !allowedIP(networks, remote) {
		return nil, sql.ErrNoRows
	}
	return allowed, nil
}

func (s *Server) adminPasswordBrowserRequest(w http.ResponseWriter, r *http.Request) bool {
	if s.Role != "admin" {
		problem(w, 404, "not_found", "not found")
		return false
	}
	if r.Method != http.MethodPost {
		problem(w, 405, "method_not_allowed", "POST required")
		return false
	}
	if !s.browserRequest(w, r) {
		return false
	}
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	if !s.rate.allowN("admin-password:"+ip, 10) {
		w.Header().Set("Retry-After", "60")
		problem(w, 429, "rate_limited", "too many authentication requests")
		return false
	}
	return true
}

func (s *Server) adminPasswordLogin(w http.ResponseWriter, r *http.Request) {
	if !s.adminPasswordBrowserRequest(w, r) {
		return
	}
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	var snapshot adminPasswordCredential
	err := sql.ErrNoRows
	if adminUsernamePattern.MatchString(in.Username) {
		snapshot, err = scanAdminCredential(s.Store.DB.QueryRowContext(r.Context(), `SELECT `+adminCredentialColumns+` FROM admin_users WHERE username=$1`, in.Username))
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		s.panelPasswordError(w, err)
		return
	}
	encoded := snapshot.Hash
	if err != nil || !snapshot.Enabled || snapshot.Blocked {
		encoded = ""
	}
	if encoded != "" {
		_, err = adminPasswordSource(r.Context(), s.Store.DB, snapshot.SourceKeyID, r.RemoteAddr, "")
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			s.panelPasswordError(w, err)
			return
		}
		if err != nil {
			encoded = ""
		}
	}
	verified, err := panelPasswordVerify(r.Context(), encoded, in.Password)
	in.Password = ""
	if err != nil {
		s.panelPasswordError(w, err)
		return
	}
	if encoded == "" {
		panelPasswordUnauthorized(w)
		return
	}
	s.finishAdminPasswordLogin(w, r, snapshot, verified)
}

func lockAdminCredential(ctx context.Context, tx *sql.Tx, snapshot adminPasswordCredential) (adminPasswordCredential, error) {
	live, err := scanAdminCredential(tx.QueryRowContext(ctx, `SELECT `+adminCredentialColumns+` FROM admin_users WHERE id=$1 FOR UPDATE`, snapshot.ID))
	if err == nil && (live.SourceKeyID != snapshot.SourceKeyID || !panelCredentialMatches(live.panelPasswordCredential, snapshot.panelPasswordCredential)) {
		return live, sql.ErrNoRows
	}
	return live, err
}

func adminPasswordFailure(ctx context.Context, tx *sql.Tx, uid string) error {
	_, err := tx.ExecContext(ctx, `UPDATE admin_users SET failed_attempts=CASE WHEN blocked_until IS NOT NULL AND blocked_until<=clock_timestamp() THEN 1 ELSE LEAST(failed_attempts+1,5) END,blocked_until=CASE WHEN blocked_until IS NOT NULL AND blocked_until<=clock_timestamp() THEN NULL WHEN failed_attempts>=4 THEN clock_timestamp()+interval '60 seconds' ELSE NULL END WHERE id=$1`, uid)
	return err
}

func (s *Server) finishAdminPasswordLogin(w http.ResponseWriter, r *http.Request, snapshot adminPasswordCredential, verified bool) {
	tx, err := s.Store.DB.BeginTx(r.Context(), nil)
	if err != nil {
		s.panelPasswordError(w, err)
		return
	}
	defer tx.Rollback()
	live, err := lockAdminCredential(r.Context(), tx, snapshot)
	var scopes []string
	if err == nil {
		scopes, err = adminPasswordSource(r.Context(), tx, live.SourceKeyID, r.RemoteAddr, " FOR SHARE")
	}
	if errors.Is(err, sql.ErrNoRows) {
		panelPasswordUnauthorized(w)
		return
	}
	if err != nil {
		s.panelPasswordError(w, err)
		return
	}
	if !verified {
		err = adminPasswordFailure(r.Context(), tx, live.ID)
		if err == nil {
			err = tx.Commit()
		}
		if err != nil {
			s.panelPasswordError(w, err)
			return
		}
		panelPasswordUnauthorized(w)
		return
	}
	token, csrf := secret(), secret()
	encodedScopes, _ := json.Marshal(scopes)
	_, err = tx.ExecContext(r.Context(), `UPDATE admin_users SET failed_attempts=0,blocked_until=NULL WHERE id=$1`, live.ID)
	if err == nil {
		_, err = tx.ExecContext(r.Context(), `INSERT INTO sessions(secret_hash,account_id,role,expires_at,browser,csrf_token,source_key_id,scopes,admin_user_id,admin_revision) VALUES($1,NULL,'admin',clock_timestamp()+interval '30 minutes',true,$2,$3,$4,$5,$6)`, hash(token), csrf, live.SourceKeyID, encodedScopes, live.ID, live.Revision)
	}
	if err == nil {
		err = s.Store.audit(r.Context(), tx, live.SourceKeyID, "admin_password.login", live.ID, w.Header().Get("X-Request-ID"))
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		s.panelPasswordError(w, err)
		return
	}
	setSessionCookie(w, "admin", token, false)
	writeJSON(w, 200, map[string]any{"role": "admin", "scopes": scopes, "csrf_token": csrf, "admin": map[string]string{"username": live.Username}})
}

func (s *Server) ownAdminPassword(w http.ResponseWriter, r *http.Request) (principal, bool) {
	p := current(r)
	if s.Role != "admin" || !p.Browser || !p.Session || p.AccountID != "" || p.AdminUserID == "" || p.AdminRevision < 1 || r.Header.Get("Authorization") != "" {
		problem(w, 403, "forbidden", "admin password browser session required")
		return p, false
	}
	return p, true
}

func (s *Server) adminPasswordMetadata(w http.ResponseWriter, r *http.Request) {
	p, ok := s.ownAdminPassword(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodGet {
		problem(w, 405, "method_not_allowed", "GET required")
		return
	}
	m, err := scanAdminMetadata(s.Store.DB.QueryRowContext(r.Context(), `SELECT `+adminMetadataColumns+` FROM admin_users WHERE id=$1 AND source_key_id=$2 AND enabled AND revision=$3`, p.AdminUserID, p.ID, p.AdminRevision))
	if errors.Is(err, ErrAdminUserNotFound) {
		panelPasswordUnauthorized(w)
		return
	}
	if err != nil {
		s.panelPasswordError(w, err)
		return
	}
	writeJSON(w, 200, m)
}

func (s *Server) changeAdminPassword(w http.ResponseWriter, r *http.Request) {
	p, ok := s.ownAdminPassword(w, r)
	if !ok {
		return
	}
	if !validCSRF(p.CSRFToken, r.Header.Get("X-CSRF-Token")) {
		problem(w, 403, "csrf_failed", "valid CSRF token required")
		return
	}
	if !s.adminPasswordBrowserRequest(w, r) {
		return
	}
	var in struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !panelPasswordValid(in.New) {
		problem(w, 400, "invalid_password", "password must be 16-128 non-space printable ASCII bytes")
		return
	}
	snapshot, err := scanAdminCredential(s.Store.DB.QueryRowContext(r.Context(), `SELECT `+adminCredentialColumns+` FROM admin_users WHERE id=$1`, p.AdminUserID))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		s.panelPasswordError(w, err)
		return
	}
	encoded := snapshot.Hash
	if err != nil || !snapshot.Enabled || snapshot.Blocked || snapshot.Revision != p.AdminRevision || snapshot.SourceKeyID != p.ID {
		encoded = ""
	}
	if encoded != "" {
		_, err = adminPasswordSource(r.Context(), s.Store.DB, snapshot.SourceKeyID, r.RemoteAddr, "")
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			s.panelPasswordError(w, err)
			return
		}
		if err != nil {
			encoded = ""
		}
	}
	verified, err := panelPasswordVerify(r.Context(), encoded, in.Current)
	in.Current = ""
	if err != nil {
		s.panelPasswordError(w, err)
		return
	}
	if encoded == "" {
		panelPasswordUnauthorized(w)
		return
	}
	newHash := ""
	if verified {
		newHash, err = panelPasswordHash(r.Context(), in.New)
	}
	in.New = ""
	if err != nil {
		s.panelPasswordError(w, err)
		return
	}
	s.finishAdminPasswordChange(w, r, p, snapshot, verified, newHash)
}

func (s *Server) finishAdminPasswordChange(w http.ResponseWriter, r *http.Request, p principal, snapshot adminPasswordCredential, verified bool, newHash string) {
	tx, err := s.Store.DB.BeginTx(r.Context(), nil)
	if err != nil {
		s.panelPasswordError(w, err)
		return
	}
	defer tx.Rollback()
	live, err := lockAdminCredential(r.Context(), tx, snapshot)
	if err == nil {
		_, err = adminPasswordSource(r.Context(), tx, live.SourceKeyID, r.RemoteAddr, " FOR SHARE")
	}
	if errors.Is(err, sql.ErrNoRows) {
		panelPasswordUnauthorized(w)
		return
	}
	if err != nil {
		s.panelPasswordError(w, err)
		return
	}
	var csrf string
	err = tx.QueryRowContext(r.Context(), `SELECT csrf_token FROM sessions WHERE secret_hash=$1 AND admin_user_id=$2 AND admin_revision=$3 AND source_key_id=$4 AND role='admin' AND account_id IS NULL AND password_revision IS NULL AND browser AND expires_at>clock_timestamp() FOR UPDATE`, p.TokenHash, live.ID, live.Revision, live.SourceKeyID).Scan(&csrf)
	if errors.Is(err, sql.ErrNoRows) || err == nil && (p.AdminRevision != live.Revision || p.AdminUserID != live.ID || p.ID != live.SourceKeyID || !validCSRF(csrf, p.CSRFToken)) {
		panelPasswordUnauthorized(w)
		return
	}
	if err != nil {
		s.panelPasswordError(w, err)
		return
	}
	if !verified {
		err = adminPasswordFailure(r.Context(), tx, live.ID)
		if err == nil {
			err = tx.Commit()
		}
		if err != nil {
			s.panelPasswordError(w, err)
			return
		}
		panelPasswordUnauthorized(w)
		return
	}
	if live.Revision >= 2147483646 {
		problem(w, 409, "revision_conflict", "password revision exhausted")
		return
	}
	_, err = tx.ExecContext(r.Context(), `UPDATE admin_users SET password_hash=$2,revision=revision+1,failed_attempts=0,blocked_until=NULL,updated_at=clock_timestamp() WHERE id=$1`, live.ID, newHash)
	if err == nil {
		err = revokeAdminSessions(r.Context(), tx, live.ID)
	}
	if err == nil {
		err = s.Store.audit(r.Context(), tx, live.SourceKeyID, "admin_password.change", live.ID, w.Header().Get("X-Request-ID"))
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		s.panelPasswordError(w, err)
		return
	}
	setSessionCookie(w, "admin", "", true)
	w.WriteHeader(204)
}
