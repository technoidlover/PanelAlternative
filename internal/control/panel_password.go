package control

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"time"
)

type panelPasswordMetadata struct {
	Enabled      bool                      `json:"enabled"`
	Revision     int                       `json:"revision"`
	UpdatedAt    *time.Time                `json:"updated_at"`
	Capabilities panelPasswordCapabilities `json:"capabilities"`
}
type panelPasswordCapabilities struct {
	UserPasswordLogin   bool `json:"user_password_login"`
	AdminPasswordLogin  bool `json:"admin_password_login"`
	MFA                 bool `json:"mfa"`
	SelfServiceRecovery bool `json:"self_service_recovery"`
}

type panelPasswordCredential struct {
	Hash           string
	Enabled        bool
	Revision       int
	FailedAttempts int
	Blocked        bool
}

const panelCredentialColumns = `password_hash,enabled,revision,failed_attempts,COALESCE(blocked_until>clock_timestamp(),false)`

func scanPanelCredential(row scanner) (panelPasswordCredential, error) {
	var c panelPasswordCredential
	err := row.Scan(&c.Hash, &c.Enabled, &c.Revision, &c.FailedAttempts, &c.Blocked)
	return c, err
}

func panelMetadata(row scanner) (panelPasswordMetadata, error) {
	m := panelPasswordMetadata{Capabilities: panelPasswordCapabilities{UserPasswordLogin: true, AdminPasswordLogin: true}}
	err := row.Scan(&m.Enabled, &m.Revision, &m.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return m, err
}

func (s *Server) panelPassword(w http.ResponseWriter, r *http.Request) {
	p, aid := current(r), r.PathValue("id")
	if !hasScope(p.Scopes, "hosting.read") {
		problem(w, 403, "forbidden", "hosting.read required")
		return
	}
	if !canAccount(p, aid) {
		problem(w, 404, "not_found", "hosting not found")
		return
	}
	var exists bool
	err := s.Store.DB.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM accounts WHERE id=$1 AND lifecycle<>'deleted')`, aid).Scan(&exists)
	if err != nil {
		s.panelPasswordError(w, err)
		return
	}
	if !exists {
		problem(w, 404, "not_found", "hosting not found")
		return
	}
	m, err := panelMetadata(s.Store.DB.QueryRowContext(r.Context(), `SELECT enabled,revision,updated_at FROM panel_credentials WHERE account_id=$1`, aid))
	if err != nil {
		s.panelPasswordError(w, err)
		return
	}
	writeJSON(w, 200, m)
}

func (s *Server) mutatePanelPassword(w http.ResponseWriter, r *http.Request) {
	p := current(r)
	if s.Role != "admin" || p.AccountID != "" || !hasScope(p.Scopes, "hosting.panel_passwords") {
		problem(w, 403, "forbidden", "global hosting.panel_passwords required")
		return
	}
	if p.Browser && (!sameOrigin(r) || !validCSRF(p.CSRFToken, r.Header.Get("X-CSRF-Token"))) {
		problem(w, 403, "csrf_failed", "same-origin request and valid CSRF token required")
		return
	}
	if r.Method != http.MethodPost && r.Method != http.MethodDelete {
		problem(w, 405, "method_not_allowed", "POST or DELETE required")
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16384))
	if err != nil {
		problem(w, 400, "invalid_request", "body too large")
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	var in struct {
		ExpectedRevision *int    `json:"expected_revision"`
		Password         *string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.ExpectedRevision == nil || *in.ExpectedRevision < 0 || *in.ExpectedRevision >= 2147483646 {
		problem(w, 400, "invalid_request", "valid expected_revision required")
		return
	}
	encoded := ""
	if r.Method == http.MethodPost {
		if in.Password == nil || !panelPasswordValid(*in.Password) {
			problem(w, 400, "invalid_password", "password must be 16-128 non-space printable ASCII bytes")
			return
		}
		encoded, err = panelPasswordHash(r.Context(), *in.Password)
		in.Password = nil
		if err != nil {
			s.panelPasswordError(w, err)
			return
		}
	} else if in.Password != nil {
		problem(w, 400, "invalid_request", "password is not accepted for deletion")
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	tx, key, fp := s.syncMutationTxMode(w, r, r.Method == http.MethodPost)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	aid := r.PathValue("id")
	var lifecycle string
	err = tx.QueryRowContext(r.Context(), `SELECT lifecycle FROM accounts WHERE id=$1 FOR UPDATE`, aid).Scan(&lifecycle)
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, 404, "not_found", "hosting not found")
		return
	}
	if err != nil {
		s.panelPasswordError(w, err)
		return
	}
	if lifecycle == "deleting" || lifecycle == "deleted" {
		problem(w, 409, "conflict", "hosting unavailable")
		return
	}
	c, err := scanPanelCredential(tx.QueryRowContext(r.Context(), `SELECT `+panelCredentialColumns+` FROM panel_credentials WHERE account_id=$1 FOR UPDATE`, aid))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		s.panelPasswordError(w, err)
		return
	}
	if c.Revision != *in.ExpectedRevision || c.Revision >= 2147483646 {
		problem(w, 409, "revision_conflict", "password changed; refresh before retrying")
		return
	}
	enabled := r.Method == http.MethodPost
	m, err := panelMetadata(tx.QueryRowContext(r.Context(), `INSERT INTO panel_credentials(account_id,password_hash,enabled,revision) VALUES($1,$2,$3,1) ON CONFLICT(account_id) DO UPDATE SET password_hash=EXCLUDED.password_hash,enabled=EXCLUDED.enabled,revision=panel_credentials.revision+1,failed_attempts=0,blocked_until=NULL,updated_at=clock_timestamp() RETURNING enabled,revision,updated_at`, aid, encoded, enabled))
	if err == nil {
		err = revokePanelSessions(r.Context(), tx, aid)
	}
	if err != nil {
		s.panelPasswordError(w, err)
		return
	}
	action := "panel_password.set"
	if !enabled {
		action = "panel_password.disable"
	}
	s.finishSyncMutation(w, r, tx, key, fp, action, aid, 200, m)
}

func revokePanelSessions(ctx context.Context, tx *sql.Tx, aid string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE account_id=$1`, aid); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE login_tokens SET consumed_at=clock_timestamp() WHERE account_id=$1 AND consumed_at IS NULL`, aid)
	return err
}

func (s *Server) panelPasswordBrowserRequest(w http.ResponseWriter, r *http.Request) bool {
	if s.Role != "user" {
		problem(w, 404, "not_found", "not found")
		return false
	}
	if !s.browserRequest(w, r) {
		return false
	}
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	if !s.rate.allowN("panel-password:"+ip, 10) {
		w.Header().Set("Retry-After", "60")
		problem(w, 429, "rate_limited", "too many authentication requests")
		return false
	}
	return true
}

func (s *Server) passwordLogin(w http.ResponseWriter, r *http.Request) {
	if !s.panelPasswordBrowserRequest(w, r) {
		return
	}
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	var aid, lifecycle string
	var snapshot panelPasswordCredential
	err := sql.ErrNoRows
	if usernamePattern.MatchString(in.Username) {
		err = s.Store.DB.QueryRowContext(r.Context(), `SELECT a.id,a.lifecycle,c.password_hash,c.enabled,c.revision,c.failed_attempts,COALESCE(c.blocked_until>clock_timestamp(),false) FROM accounts a JOIN panel_credentials c ON c.account_id=a.id WHERE a.username=$1`, in.Username).Scan(&aid, &lifecycle, &snapshot.Hash, &snapshot.Enabled, &snapshot.Revision, &snapshot.FailedAttempts, &snapshot.Blocked)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		s.panelPasswordError(w, err)
		return
	}
	encoded := snapshot.Hash
	if err != nil || !snapshot.Enabled || snapshot.Blocked || lifecycle == "deleting" || lifecycle == "deleted" {
		encoded = ""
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
	s.finishPanelPasswordLogin(w, r, aid, snapshot, verified)
}

// Account then credential locks serialize verification snapshots with every reset.
func (s *Server) lockPanelCredential(r *http.Request, tx *sql.Tx, aid string, exclusive bool) (panelPasswordCredential, error) {
	lock := " FOR SHARE"
	if exclusive {
		lock = " FOR UPDATE"
	}
	var lifecycle string
	err := tx.QueryRowContext(r.Context(), `SELECT lifecycle FROM accounts WHERE id=$1`+lock, aid).Scan(&lifecycle)
	if err != nil {
		return panelPasswordCredential{}, err
	}
	if lifecycle == "deleted" || lifecycle == "deleting" {
		return panelPasswordCredential{}, sql.ErrNoRows
	}
	return scanPanelCredential(tx.QueryRowContext(r.Context(), `SELECT `+panelCredentialColumns+` FROM panel_credentials WHERE account_id=$1 FOR UPDATE`, aid))
}

func panelCredentialMatches(live, snapshot panelPasswordCredential) bool {
	return live.Enabled && !live.Blocked && live.Revision == snapshot.Revision && live.Hash == snapshot.Hash
}

func panelPasswordFailure(ctx context.Context, tx *sql.Tx, aid string) error {
	_, err := tx.ExecContext(ctx, `UPDATE panel_credentials SET failed_attempts=CASE WHEN blocked_until IS NOT NULL AND blocked_until<=clock_timestamp() THEN 1 ELSE LEAST(failed_attempts+1,5) END,blocked_until=CASE WHEN blocked_until IS NOT NULL AND blocked_until<=clock_timestamp() THEN NULL WHEN failed_attempts>=4 THEN clock_timestamp()+interval '60 seconds' ELSE NULL END WHERE account_id=$1`, aid)
	return err
}

func (s *Server) finishPanelPasswordLogin(w http.ResponseWriter, r *http.Request, aid string, snapshot panelPasswordCredential, verified bool) {
	tx, err := s.Store.DB.BeginTx(r.Context(), nil)
	if err != nil {
		s.panelPasswordError(w, err)
		return
	}
	defer tx.Rollback()
	live, err := s.lockPanelCredential(r, tx, aid, false)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !panelCredentialMatches(live, snapshot) {
		panelPasswordUnauthorized(w)
		return
	}
	if err != nil {
		s.panelPasswordError(w, err)
		return
	}
	if !verified {
		err = panelPasswordFailure(r.Context(), tx, aid)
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
	p := principal{ID: "session_" + hash(token)[:12], AccountID: aid, Scopes: passwordUserScopes(), Session: true, Browser: true, TokenHash: hash(token), CSRFToken: csrf, PasswordRevision: live.Revision}
	scopes, _ := json.Marshal(p.Scopes)
	_, err = tx.ExecContext(r.Context(), `UPDATE panel_credentials SET failed_attempts=0,blocked_until=NULL WHERE account_id=$1`, aid)
	if err == nil {
		_, err = tx.ExecContext(r.Context(), `INSERT INTO sessions(secret_hash,account_id,role,expires_at,browser,csrf_token,source_key_id,scopes,password_revision) VALUES($1,$2,'user',clock_timestamp()+interval '30 minutes',true,$3,NULL,$4,$5)`, hash(token), aid, csrf, scopes, live.Revision)
	}
	var out map[string]any
	if err == nil {
		var account Account
		account, err = scanAccount(tx.QueryRowContext(r.Context(), `SELECT `+accountColumns+` FROM accounts WHERE id=$1`, aid))
		if err == nil {
			var features featureFlags
			features, err = featurePolicyForAccount(r.Context(), tx, aid)
			if err == nil {
				// Store the original capability ceiling above. Filter the response,
				// so enabling a feature restores this same session on its next request.
				out = map[string]any{"role": s.Role, "scopes": filteredFeatureScopes(p.Scopes, features), "csrf_token": csrf, "hosting": account, "features": features}
			}
		}
	}
	if err == nil {
		err = s.Store.audit(r.Context(), tx, p.ID, "panel_password.login", aid, w.Header().Get("X-Request-ID"))
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		s.panelPasswordError(w, err)
		return
	}
	setSessionCookie(w, "user", token, false)
	writeJSON(w, 200, out)
}

func (s *Server) changePanelPassword(w http.ResponseWriter, r *http.Request) {
	p := current(r)
	if s.Role != "user" || !p.Browser || !p.Session || p.AccountID == "" || r.Header.Get("Authorization") != "" || !hasScope(p.Scopes, "hosting.read") {
		problem(w, 403, "forbidden", "user browser session required")
		return
	}
	if !validCSRF(p.CSRFToken, r.Header.Get("X-CSRF-Token")) {
		problem(w, 403, "csrf_failed", "valid CSRF token required")
		return
	}
	if !s.panelPasswordBrowserRequest(w, r) {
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
	snapshot, err := scanPanelCredential(s.Store.DB.QueryRowContext(r.Context(), `SELECT `+panelCredentialColumns+` FROM panel_credentials WHERE account_id=$1`, p.AccountID))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		s.panelPasswordError(w, err)
		return
	}
	encoded := snapshot.Hash
	if !snapshot.Enabled || snapshot.Blocked {
		encoded = ""
	}
	verified, err := panelPasswordVerify(r.Context(), encoded, in.Current)
	in.Current = ""
	if err != nil {
		s.panelPasswordError(w, err)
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
	if encoded == "" {
		panelPasswordUnauthorized(w)
		return
	}
	s.finishPanelPasswordChange(w, r, p, snapshot, verified, newHash)
}

func (s *Server) finishPanelPasswordChange(w http.ResponseWriter, r *http.Request, p principal, snapshot panelPasswordCredential, verified bool, newHash string) {
	tx, err := s.Store.DB.BeginTx(r.Context(), nil)
	if err != nil {
		s.panelPasswordError(w, err)
		return
	}
	defer tx.Rollback()
	live, err := s.lockPanelCredential(r, tx, p.AccountID, true)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !panelCredentialMatches(live, snapshot) {
		panelPasswordUnauthorized(w)
		return
	}
	if err != nil {
		s.panelPasswordError(w, err)
		return
	}
	// Lock the caller too: a concurrent logout must win before credential mutation.
	var source sql.NullString
	var revision sql.NullInt64
	var csrf string
	err = tx.QueryRowContext(r.Context(), `SELECT source_key_id,password_revision,csrf_token FROM sessions WHERE secret_hash=$1 AND account_id=$2 AND role='user' AND browser AND expires_at>clock_timestamp() FOR UPDATE`, p.TokenHash, p.AccountID).Scan(&source, &revision, &csrf)
	if errors.Is(err, sql.ErrNoRows) || err == nil && (!validCSRF(csrf, p.CSRFToken) || revision.Valid && int64(live.Revision) != revision.Int64) {
		panelPasswordUnauthorized(w)
		return
	}
	if err != nil {
		s.panelPasswordError(w, err)
		return
	}
	if source.Valid {
		var bound sql.NullString
		var scopes []byte
		err = tx.QueryRowContext(r.Context(), `SELECT account_id,scopes FROM api_keys WHERE id=$1 AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at>clock_timestamp()) FOR SHARE`, source.String).Scan(&bound, &scopes)
		var allowed []string
		if errors.Is(err, sql.ErrNoRows) || err == nil && (bound.Valid && bound.String != p.AccountID || json.Unmarshal(scopes, &allowed) != nil || !hasScope(allowed, "hosting.read")) {
			panelPasswordUnauthorized(w)
			return
		}
		if err != nil {
			s.panelPasswordError(w, err)
			return
		}
	}
	if !verified {
		err = panelPasswordFailure(r.Context(), tx, p.AccountID)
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
	_, err = tx.ExecContext(r.Context(), `UPDATE panel_credentials SET password_hash=$2,revision=revision+1,failed_attempts=0,blocked_until=NULL,updated_at=clock_timestamp() WHERE account_id=$1`, p.AccountID, newHash)
	if err == nil {
		err = revokePanelSessions(r.Context(), tx, p.AccountID)
	}
	if err == nil {
		err = s.Store.audit(r.Context(), tx, p.ID, "panel_password.change", p.AccountID, w.Header().Get("X-Request-ID"))
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		s.panelPasswordError(w, err)
		return
	}
	setSessionCookie(w, "user", "", true)
	w.WriteHeader(204)
}
