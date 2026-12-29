package control

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
)

type Server struct {
	Store            *Store
	Role             string
	WebDir           string
	UserURL          string
	AdminURL         string
	AgentClient      *http.Client
	LookupTXT        func(context.Context, string) ([]string, error)
	DNSLookup        func(context.Context, string, string) (DNSLookupResult, error)
	AdminDiagnostics func(context.Context, string) (any, error)
	rate             limiter
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func problem(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"code": code, "error": message})
}
func (s *Server) internal(w http.ResponseWriter, err error) {
	slog.Error("request failed", "error", err)
	problem(w, 500, "internal_error", "internal server error")
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 16384)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if e := d.Decode(v); e != nil {
		problem(w, 400, "invalid_json", "invalid JSON body or unknown field")
		return false
	}
	if e := d.Decode(new(any)); e != io.EOF {
		problem(w, 400, "invalid_json", "one JSON object required")
		return false
	}
	return true
}
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if e := s.Store.DB.PingContext(r.Context()); e != nil {
			problem(w, 503, "unavailable", "database unavailable")
			return
		}
		writeJSON(w, 200, map[string]string{"status": "ok", "role": s.Role, "milestone": "mailbox-foundation"})
	})
	if s.Role == "user" {
		mux.HandleFunc("POST /api/v1/sessions/exchange", s.exchange)
		mux.HandleFunc("POST /api/v1/browser/password-login", s.passwordLogin)
	}
	protected := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/browser/exchange", s.browserExchange)
	if s.Role == "admin" {
		s.RegisterAdminExtensionRoutes(protected)
		protected.HandleFunc("/api/v1/extensions/{plugin_id}/gateway/{operation}", s.extensionGateway(protected))
		protected.HandleFunc("GET /api/v1/admin/developer/catalog", s.adminDeveloperCatalog)
		protected.HandleFunc("GET /api/v1/admin/developer/openapi", s.adminDeveloperOpenAPI)
		s.RegisterAdminTLSCSRRoutes(protected)
		protected.HandleFunc("GET /api/v1/hosting-accounts/{id}/file-backups", s.adminFileBackups)
		protected.HandleFunc("POST /api/v1/hosting-accounts/{id}/file-backups", s.adminFileBackups)
		protected.HandleFunc("POST /api/v1/hosting-accounts/{id}/file-backups/{backup_id}/restore", s.adminFileBackups)
		protected.HandleFunc("DELETE /api/v1/hosting-accounts/{id}/file-backups/{backup_id}", s.adminFileBackups)
		protected.HandleFunc("GET /api/v1/admin/system/{kind}", require("server.read", s.adminSystem))
		s.RegisterAdminDNSRoutes(protected)
		protected.HandleFunc("POST /api/v1/admin/process-actions", require("server.processes.kill", s.createAdminProcessAction))
		protected.HandleFunc("GET /api/v1/admin/feature-lists", require("features.manage", s.featureLists))
		protected.HandleFunc("POST /api/v1/admin/feature-lists", require("features.manage", s.mutateFeatureList))
		protected.HandleFunc("PATCH /api/v1/admin/feature-lists/{id}", require("features.manage", s.mutateFeatureList))
		protected.HandleFunc("DELETE /api/v1/admin/feature-lists/{id}", require("features.manage", s.mutateFeatureList))
		protected.HandleFunc("GET /api/v1/admin/feature-list-bindings", require("features.manage", s.featureListBindings))
		protected.HandleFunc("POST /api/v1/admin/feature-list-bindings", require("features.manage", s.mutateFeatureListBinding))
		protected.HandleFunc("GET /api/v1/admin/services", require("server.read", s.adminServices))
		protected.HandleFunc("POST /api/v1/admin/service-actions", require("server.manage", s.createAdminServiceAction))
		protected.HandleFunc("GET /api/v1/admin/service-actions", require("server.read", s.adminServiceActions))
		protected.HandleFunc("GET /api/v1/admin/service-actions/{id}", require("server.read", s.adminServiceAction))
		protected.HandleFunc("GET /api/v1/admin/inventory/{kind}", require("hosting.read", s.adminInventory))
		protected.HandleFunc("GET /api/v1/admin/accounts/export", require("hosting.read", s.exportAdminAccounts))
		protected.HandleFunc("DELETE /api/v1/plans/{name}", require("plans.manage", s.deletePlan))
		protected.HandleFunc("POST /api/v1/hosting-accounts/{id}/quota", require("hosting.quota", s.setAccountQuota))
		protected.HandleFunc("GET /api/v1/admin/diagnostics/{kind}", require("server.read", s.adminDiagnostics))
		protected.HandleFunc("GET /api/v1/admin/jobs", require("server.read", s.adminJobs))
		protected.HandleFunc("GET /api/v1/admin/jobs/{id}", require("server.read", s.adminJob))
		protected.HandleFunc("GET /api/v1/admin/api-keys", require("keys.manage", s.adminKeys))
		protected.HandleFunc("PATCH /api/v1/admin/api-keys/{id}", require("keys.manage", s.updateAdminKey))
		protected.HandleFunc("PATCH /api/v1/hosting-accounts/{id}/contact", require("hosting.modify", s.updateAccountContact))
		mux.HandleFunc("POST /api/v1/browser/admin-password-login", s.adminPasswordLogin)
		protected.HandleFunc("GET /api/v1/browser/admin-password", s.adminPasswordMetadata)
		protected.HandleFunc("POST /api/v1/browser/admin-password", s.changeAdminPassword)
		protected.HandleFunc("GET /api/v1/server/status", require("server.read", s.serverStatus))
		mux.HandleFunc("POST /api/v1/browser/login", s.browserLogin)
	}
	protected.HandleFunc("GET /api/v1/browser/session", s.browserSession)
	if s.Role == "user" {
		protected.HandleFunc("POST /api/v1/browser/password", require("hosting.read", s.changePanelPassword))
	}
	protected.HandleFunc("GET /api/v1/me", require("hosting.read", s.me))
	protected.HandleFunc("GET /api/v1/runtimes", require("hosting.read", s.runtimes))
	protected.HandleFunc("GET /api/v1/database-engines", require("hosting.read", s.databaseEngines))
	protected.HandleFunc("POST /api/v1/hosting-accounts/{id}/databases", require("hosting.databases", s.mutateDatabase))
	protected.HandleFunc("DELETE /api/v1/hosting-accounts/{id}/databases/{database_id}", require("hosting.databases", s.mutateDatabase))
	protected.HandleFunc("POST /api/v1/hosting-accounts/{id}/database-users", require("hosting.database_users", s.mutateDatabaseUser))
	protected.HandleFunc("POST /api/v1/hosting-accounts/{id}/database-users/{user_id}/password", require("hosting.database_users", s.mutateDatabaseUser))
	protected.HandleFunc("DELETE /api/v1/hosting-accounts/{id}/database-users/{user_id}", require("hosting.database_users", s.mutateDatabaseUser))
	protected.HandleFunc("POST /api/v1/hosting-accounts/{id}/runtime", require("hosting.runtime", s.mutate))
	protected.HandleFunc("DELETE /api/v1/session", s.logout)
	protected.HandleFunc("GET /api/v1/hosting-accounts/{id}", require("hosting.read", s.getAccount))
	protected.HandleFunc("GET /api/v1/hosting-accounts/{id}/usage", require("hosting.read", s.usage))
	protected.HandleFunc("GET /api/v1/hosting-accounts/{id}/databases", require("hosting.read", s.databases))
	protected.HandleFunc("GET /api/v1/hosting-accounts/{id}/database-users", require("hosting.read", s.databaseUsers))
	protected.HandleFunc("GET /api/v1/hosting-accounts/{id}/panel-password", require("hosting.read", s.panelPassword))
	protected.HandleFunc("GET /api/v1/hosting-accounts/{id}/database-backups", require("hosting.read", s.databaseBackups))
	protected.HandleFunc("GET /api/v1/hosting-accounts/{id}/domains", require("hosting.read", s.domains))
	protected.HandleFunc("GET /api/v1/hosting-accounts/{id}/mail-domains", require("hosting.read", s.mailDomains))
	protected.HandleFunc("GET /api/v1/hosting-accounts/{id}/mailboxes", require("hosting.read", s.mailboxes))
	protected.HandleFunc("GET /api/v1/hosting-accounts/{id}/sftp", require("hosting.read", s.sftp))
	protected.HandleFunc("GET /api/v1/hosting-accounts/{id}/files", require("hosting.files.read", s.files))
	protected.HandleFunc("GET /api/v1/hosting-accounts/{id}/dns/lookup", require("hosting.read", s.dnsLookup))
	protected.HandleFunc("GET /api/v1/hosting-accounts/{id}/files/content", require("hosting.files.read", s.files))
	protected.HandleFunc("GET /api/v1/hosting-accounts/{id}/files/archive", require("hosting.files.read", s.files))
	protected.HandleFunc("PUT /api/v1/hosting-accounts/{id}/files/content", require("hosting.files.write", s.files))
	protected.HandleFunc("POST /api/v1/hosting-accounts/{id}/files/directories", require("hosting.files.write", s.files))
	protected.HandleFunc("POST /api/v1/hosting-accounts/{id}/files/operations", require("hosting.files.write", s.files))
	protected.HandleFunc("DELETE /api/v1/hosting-accounts/{id}/files", require("hosting.files.write", s.files))
	protected.HandleFunc("GET /api/v1/jobs/{id}", require("hosting.read", s.getJob))
	if s.Role == "admin" {
		protected.HandleFunc("POST /api/v1/hosting-accounts/{id}/panel-password", require("hosting.panel_passwords", s.mutatePanelPassword))
		protected.HandleFunc("DELETE /api/v1/hosting-accounts/{id}/panel-password", require("hosting.panel_passwords", s.mutatePanelPassword))
		protected.HandleFunc("POST /api/v1/hosting-accounts/{id}/mail-domains", require("hosting.mail_domains", s.mutateMailDomain))
		protected.HandleFunc("POST /api/v1/hosting-accounts/{id}/mailboxes", require("hosting.mailboxes", s.mutateMailbox))
		protected.HandleFunc("POST /api/v1/hosting-accounts/{id}/mailboxes/{mailbox_id}/password", require("hosting.mailboxes", s.mutateMailbox))
		protected.HandleFunc("DELETE /api/v1/hosting-accounts/{id}/mailboxes/{mailbox_id}", require("hosting.mailboxes", s.mutateMailbox))
		protected.HandleFunc("POST /api/v1/hosting-accounts/{id}/mail-domains/{mail_domain_id}/challenge", require("hosting.mail_domains", s.mutateMailDomain))
		protected.HandleFunc("POST /api/v1/hosting-accounts/{id}/mail-domains/{mail_domain_id}/verify", require("hosting.mail_domains", s.mutateMailDomain))
		protected.HandleFunc("DELETE /api/v1/hosting-accounts/{id}/mail-domains/{mail_domain_id}", require("hosting.mail_domains", s.mutateMailDomain))
		protected.HandleFunc("POST /api/v1/hosting-accounts/{id}/domains", require("hosting.domains", s.mutateDomain))
		protected.HandleFunc("POST /api/v1/hosting-accounts/{id}/sftp", require("hosting.sftp", s.mutateSFTP))
		protected.HandleFunc("POST /api/v1/hosting-accounts/{id}/sftp/keys", require("hosting.sftp", s.mutateSFTP))
		protected.HandleFunc("DELETE /api/v1/hosting-accounts/{id}/sftp/keys/{key_id}", require("hosting.sftp", s.mutateSFTP))
		protected.HandleFunc("DELETE /api/v1/hosting-accounts/{id}/domains/{domain_id}", require("hosting.domains", s.mutateDomain))
		protected.HandleFunc("POST /api/v1/hosting-accounts/{id}/database-backups", require("hosting.database_backups", s.mutateDatabaseBackup))
		protected.HandleFunc("POST /api/v1/hosting-accounts/{id}/database-backups/{backup_id}/restore", require("hosting.database_backups", s.mutateDatabaseBackup))
		protected.HandleFunc("DELETE /api/v1/hosting-accounts/{id}/database-backups/{backup_id}", require("hosting.database_backups", s.mutateDatabaseBackup))
		protected.HandleFunc("GET /api/v1/jobs", require("hosting.read", s.jobs))
		protected.HandleFunc("POST /api/v1/admin/login-links", require("admin.autologin", s.adminLoginToken))
		protected.HandleFunc("GET /api/v1/plans", require("plans.read", s.plans))
		protected.HandleFunc("GET /api/v1/plans/{name}/versions", require("plans.read", s.planVersions))
		protected.HandleFunc("POST /api/v1/plans", require("plans.manage", s.mutatePlan))
		protected.HandleFunc("POST /api/v1/plans/{name}/versions", require("plans.manage", s.mutatePlan))
		protected.HandleFunc("PATCH /api/v1/plans/{name}", require("plans.manage", s.mutatePlan))
		protected.HandleFunc("GET /api/v1/hosting-accounts", require("hosting.read", s.accounts))
		protected.HandleFunc("POST /api/v1/hosting-accounts", require("hosting.create", s.create))
		protected.HandleFunc("POST /api/v1/hosting-accounts/{id}/change-plan", require("hosting.change_plan", s.mutate))
		protected.HandleFunc("POST /api/v1/hosting-accounts/{id}/suspend", require("hosting.suspend", s.mutate))
		protected.HandleFunc("POST /api/v1/hosting-accounts/{id}/unsuspend", require("hosting.suspend", s.mutate))
		protected.HandleFunc("POST /api/v1/hosting-accounts/{id}/reconcile", require("hosting.create", s.mutate))
		protected.HandleFunc("DELETE /api/v1/hosting-accounts/{id}", require("hosting.delete", s.mutate))
		protected.HandleFunc("POST /api/v1/hosting-accounts/{id}/login-links", require("hosting.autologin", s.loginToken))
		protected.HandleFunc("POST /api/v1/api-keys", require("keys.manage", s.createKey))
		protected.HandleFunc("DELETE /api/v1/api-keys/{id}", require("keys.manage", s.revokeKey))
	}
	mux.Handle("/api/", s.authorize(protected))
	if s.WebDir != "" {
		mux.Handle("/", s.staticHandler())
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-ID", id("req_"))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", defaultPanelCSP)
		w.Header().Set("X-Frame-Options", "DENY")
		mux.ServeHTTP(w, r)
	})
}
func (s *Server) plans(w http.ResponseWriter, r *http.Request) {
	if current(r).AccountID != "" {
		problem(w, 403, "forbidden", "global credentials required")
		return
	}
	rows, e := s.Store.DB.QueryContext(r.Context(), `SELECT `+planColumns+` FROM plans ORDER BY name`)
	if e != nil {
		s.internal(w, e)
		return
	}
	defer rows.Close()
	out := []Plan{}
	for rows.Next() {
		p, err := scanPlan(rows)
		if err != nil {
			s.internal(w, err)
			return
		}
		out = append(out, p)
	}
	if e = rows.Err(); e != nil {
		s.internal(w, e)
		return
	}
	rows.Close()
	writeJSON(w, 200, map[string]any{"data": out, "enforcement": map[string]any{"static_nginx_per_account_cpu": false, "disk_quota": s.quotaCapability(r.Context()), "runtime_slice_limits": true, "quota_scope": "account_volume", "db_accounting": false, "mail_accounting": false}})
}
func (s *Server) accounts(w http.ResponseWriter, r *http.Request) {
	s.listAccounts(w, r)
}
func (s *Server) getAccount(w http.ResponseWriter, r *http.Request) {
	if !canAccount(current(r), r.PathValue("id")) {
		problem(w, 404, "not_found", "hosting not found")
		return
	}
	a, e := s.Store.account(r.Context(), r.PathValue("id"))
	if errors.Is(e, sql.ErrNoRows) {
		problem(w, 404, "not_found", "hosting not found")
		return
	}
	if e != nil {
		s.internal(w, e)
		return
	}
	writeJSON(w, 200, a)
}
func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	p := current(r)
	if p.AccountID == "" {
		writeJSON(w, 200, map[string]any{"role": "admin", "scopes": p.Scopes})
		return
	}
	a, e := s.Store.account(r.Context(), p.AccountID)
	if e != nil || a.Lifecycle == "deleted" {
		problem(w, 401, "unauthorized", "hosting no longer available")
		return
	}
	writeJSON(w, 200, map[string]any{"role": "user", "hosting": a})
}
func (s *Server) getJob(w http.ResponseWriter, r *http.Request) {
	j, e := scanJob(s.Store.DB.QueryRowContext(r.Context(), `SELECT `+jobColumns+` FROM jobs WHERE id=$1`, r.PathValue("id")))
	if e == sql.ErrNoRows || e == nil && !canAccount(current(r), j.AccountID) {
		problem(w, 404, "not_found", "job not found")
		return
	}
	if e != nil {
		s.internal(w, e)
		return
	}
	writeJSON(w, 200, j)
}
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	p := current(r)
	if !p.Session {
		problem(w, 400, "invalid_request", "use API key revocation for API keys")
		return
	}
	_, e := s.Store.DB.ExecContext(r.Context(), `DELETE FROM sessions WHERE secret_hash=$1`, p.TokenHash)
	if e != nil {
		s.internal(w, e)
		return
	}
	if p.Browser {
		setSessionCookie(w, s.Role, "", true)
	}
	w.WriteHeader(204)
}
func (s *Server) loginToken(w http.ResponseWriter, r *http.Request) {
	aid := r.PathValue("id")
	if !canAccount(current(r), aid) {
		problem(w, 404, "not_found", "hosting not found")
		return
	}
	a, e := s.Store.account(r.Context(), aid)
	if e != nil || a.Lifecycle == "deleted" || a.Lifecycle == "deleting" {
		problem(w, 404, "not_found", "hosting not found")
		return
	}
	tx, e := s.Store.DB.BeginTx(r.Context(), nil)
	if e != nil {
		s.internal(w, e)
		return
	}
	defer tx.Rollback()
	token := secret()
	scopes, _ := json.Marshal(issueUserScopes(current(r).Scopes))
	adminID, adminRev := adminLineageValues(current(r))
	_, e = tx.ExecContext(r.Context(), `INSERT INTO login_tokens(secret_hash,account_id,role,expires_at,source_key_id,scopes,admin_user_id,admin_revision) VALUES($1,$2,'user',now()+interval '60 seconds',$3,$4,$5,$6)`, hash(token), aid, current(r).ID, scopes, adminID, adminRev)
	if e == nil {
		e = s.Store.audit(r.Context(), tx, current(r).ID, "hosting.autologin", aid, w.Header().Get("X-Request-ID"))
	}
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		s.internal(w, e)
		return
	}
	writeJSON(w, 201, map[string]any{"login_token": token, "login_url": s.panelURL("user") + "/#login_token=" + token, "expires_in": 60, "exchange_path": "/api/v1/sessions/exchange", "port": 2083, "role": "user"})
}
func (s *Server) exchange(w http.ResponseWriter, r *http.Request) {
	if !s.rate.allow("exchange:" + r.RemoteAddr[:stringsLastColon(r.RemoteAddr)]) {
		problem(w, 429, "rate_limited", "too many requests")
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
	var aid string
	var source sql.NullString
	var adminIdentity sql.NullString
	var adminRevision sql.NullInt64
	var snapshot []byte
	e = tx.QueryRowContext(r.Context(), `UPDATE login_tokens SET consumed_at=now() WHERE secret_hash=$1 AND role='user' AND consumed_at IS NULL AND expires_at>now() AND EXISTS(SELECT 1 FROM accounts WHERE accounts.id=login_tokens.account_id AND lifecycle NOT IN ('deleted','deleting')) RETURNING account_id,source_key_id,scopes,admin_user_id,admin_revision`, hash(in.Token)).Scan(&aid, &source, &snapshot, &adminIdentity, &adminRevision)
	if e == sql.ErrNoRows {
		problem(w, 401, "unauthorized", "expired or consumed login token")
		return
	}
	if e != nil {
		s.internal(w, e)
		return
	}
	userScopes := []string{"hosting.read"}
	validLineage, lineageErr := adminLineageValid(r.Context(), tx, adminIdentity, adminRevision, source)
	if lineageErr != nil {
		s.internal(w, lineageErr)
		return
	}
	if !validLineage {
		problem(w, 401, "unauthorized", "issuer credential expired or revoked")
		return
	}
	if source.Valid {
		var live []byte
		var bound sql.NullString
		e = tx.QueryRowContext(r.Context(), `SELECT scopes,account_id FROM api_keys WHERE id=$1 AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at>now())`, source.String).Scan(&live, &bound)
		if e != nil && e != sql.ErrNoRows {
			s.internal(w, e)
			return
		}
		if e == sql.ErrNoRows {
			problem(w, 401, "unauthorized", "issuer credential expired or revoked")
			return
		}
		if bound.Valid && bound.String != aid {
			problem(w, 401, "unauthorized", "issuer credential no longer matches hosting")
			return
		}
		var original, currentScopes []string
		if json.Unmarshal(snapshot, &original) != nil || json.Unmarshal(live, &currentScopes) != nil {
			problem(w, 500, "internal_error", "invalid credential scopes")
			return
		}
		userScopes = userFileScopes(original, currentScopes)
	}
	token := secret()
	granted, _ := json.Marshal(userScopes)
	_, e = tx.ExecContext(r.Context(), `INSERT INTO sessions(secret_hash,account_id,role,expires_at,source_key_id,scopes,admin_user_id,admin_revision) VALUES($1,$2,'user',now()+interval '30 minutes',$3,$4,$5,$6)`, hash(token), aid, source, granted, adminIdentity, adminRevision)
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		s.internal(w, e)
		return
	}
	writeJSON(w, 201, map[string]any{"access_token": token, "token_type": "Bearer", "expires_in": 1800, "account_id": aid})
}
func stringsLastColon(s string) int {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == ':' {
			return i
		}
	}
	return len(s)
}
