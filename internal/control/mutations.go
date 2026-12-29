package control

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
)

func (s *Server) mutationTx(w http.ResponseWriter, r *http.Request) (*sql.Tx, string, string) {
	return s.mutationTxMode(w, r, false)
}

func (s *Server) mutationTxMode(w http.ResponseWriter, r *http.Request, sensitive bool) (*sql.Tx, string, string) {
	key := r.Header.Get("Idempotency-Key")
	if len(key) < 8 || len(key) > 128 {
		problem(w, 400, "invalid_request", "Idempotency-Key must be 8-128 characters")
		return nil, "", ""
	}
	raw, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 16384))
	if e != nil {
		problem(w, 400, "invalid_request", "body too large")
		return nil, "", ""
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	fingerprint := hash(r.Method + " " + r.URL.Path + "\n" + string(raw))
	if sensitive {
		credential := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if r.Header.Get("Authorization") == "" {
			if c, err := r.Cookie(cookieName(s.Role)); err == nil {
				credential = c.Value
			}
		}
		if credential == "" {
			problem(w, 401, "unauthorized", "authenticated credential required")
			return nil, "", ""
		}
		// A database snapshot must not provide an offline password oracle.
		mac := hmac.New(sha256.New, []byte(credential))
		mac.Write([]byte(r.Method + " " + r.URL.Path + "\n"))
		mac.Write(raw)
		fingerprint = "hmac-sha256:" + hex.EncodeToString(mac.Sum(nil))
	}
	p := current(r)
	tx, e := s.Store.DB.BeginTx(r.Context(), nil)
	if e != nil {
		s.internal(w, e)
		return nil, "", ""
	}
	if _, e = tx.ExecContext(r.Context(), `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, p.ID+":"+key); e != nil {
		tx.Rollback()
		s.internal(w, e)
		return nil, "", ""
	}
	var prior, job string
	e = tx.QueryRowContext(r.Context(), `SELECT fingerprint,job_id FROM idempotency WHERE key_id=$1 AND request_key=$2`, p.ID, key).Scan(&prior, &job)
	if e == nil {
		tx.Rollback()
		if prior != fingerprint {
			problem(w, 409, "idempotency_conflict", "key already used for a different request")
		} else {
			writeJSON(w, 202, map[string]string{"job_id": job, "status": "accepted", "replayed": "true"})
		}
		return nil, "", ""
	}
	if !errors.Is(e, sql.ErrNoRows) {
		tx.Rollback()
		s.internal(w, e)
		return nil, "", ""
	}
	var used bool
	if e = tx.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM plan_idempotency WHERE key_id=$1 AND request_key=$2)`, p.ID, key).Scan(&used); e != nil {
		tx.Rollback()
		s.internal(w, e)
		return nil, "", ""
	}
	if used {
		tx.Rollback()
		problem(w, 409, "idempotency_conflict", "key already used for a different request")
		return nil, "", ""
	}
	return tx, key, fingerprint
}
func (s *Server) finishMutation(w http.ResponseWriter, r *http.Request, tx *sql.Tx, key, fp, job, aid, action string) {
	_, e := tx.ExecContext(r.Context(), `INSERT INTO idempotency(key_id,request_key,fingerprint,job_id) VALUES($1,$2,$3,$4)`, current(r).ID, key, fp, job)
	if e == nil {
		e = s.Store.audit(r.Context(), tx, current(r).ID, action, aid, w.Header().Get("X-Request-ID"))
	}
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		s.mutationError(w, e)
		return
	}
	writeJSON(w, 202, map[string]string{"job_id": job, "account_id": aid, "status": "accepted"})
}
func (s *Server) mutationError(w http.ResponseWriter, e error) {
	var pg *pgconn.PgError
	if errors.As(e, &pg) {
		if pg.Code == "23505" {
			problem(w, 409, "conflict", "resource name or active operation already exists")
			return
		}
		if pg.Code == "23503" {
			problem(w, 400, "invalid_plan", "unknown plan")
			return
		}
	}
	if errors.Is(e, errConflict) {
		problem(w, 409, "conflict", e.Error())
		return
	}
	s.internal(w, e)
}
func (s *Server) create(w http.ResponseWriter, r *http.Request) {
	if s.Role != "admin" || current(r).AccountID != "" {
		problem(w, 403, "forbidden", "global credentials required")
		return
	}
	passwordPresent, ok := readCreatePasswordPresence(w, r)
	if !ok {
		return
	}
	tx, key, fp := s.mutationTxMode(w, r, passwordPresent)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	var in createPasswordInput
	if !decode(w, r, &in) {
		return
	}
	if e := in.validate(); e != nil {
		problem(w, 400, "invalid_request", e.Error())
		return
	}
	if passwordPresent && (in.Password == nil || !panelPasswordValid(*in.Password)) {
		problem(w, 400, "invalid_password", "password must be 16-128 non-space printable ASCII bytes")
		return
	}
	aid := id("host_")
	version, ok := s.selectActivePlan(w, r, tx, in.PlanName)
	if !ok {
		return
	}
	encoded := ""
	if passwordPresent {
		var err error
		encoded, err = panelPasswordHash(r.Context(), *in.Password)
		in.Password = nil
		if err != nil {
			s.panelPasswordError(w, err)
			return
		}
	}
	_, e := tx.ExecContext(r.Context(), `INSERT INTO accounts(id,username,email,hostname,plan_name,plan_version,lifecycle) VALUES($1,$2,$3,$4,$5,$6,'provisioning')`, aid, in.Username, in.Email, in.Hostname, in.PlanName, version)
	if e != nil {
		s.mutationError(w, e)
		return
	}
	if passwordPresent {
		if e = s.insertCreatePassword(r.Context(), tx, aid, encoded); e != nil {
			s.panelPasswordError(w, e)
			return
		}
	}
	if _, e = tx.ExecContext(r.Context(), `INSERT INTO hosting_domains(id,account_id,hostname,kind) VALUES($1,$2,$3,'primary')`, id("dom_"), aid, in.Hostname); e != nil {
		s.mutationError(w, e)
		return
	}
	job, e := enqueue(r.Context(), tx, aid, "apply")
	if e != nil {
		s.mutationError(w, e)
		return
	}
	s.finishMutation(w, r, tx, key, fp, job, aid, "hosting.create")
}
func (s *Server) mutate(w http.ResponseWriter, r *http.Request) {
	aid := r.PathValue("id")
	if !canAccount(current(r), aid) {
		problem(w, 404, "not_found", "hosting not found")
		return
	}
	tx, key, fp := s.mutationTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	a, e := scanAccount(tx.QueryRowContext(r.Context(), `SELECT `+accountColumns+` FROM accounts WHERE id=$1 FOR UPDATE`, aid))
	if e == sql.ErrNoRows {
		problem(w, 404, "not_found", "hosting not found")
		return
	}
	if e != nil {
		s.internal(w, e)
		return
	}
	if e = ensureIdle(r.Context(), tx, a); e != nil {
		s.mutationError(w, e)
		return
	}
	if a.Lifecycle == "deleting" && r.Method != "DELETE" {
		problem(w, 409, "conflict", "deletion pending; only retry deletion is permitted")
		return
	}
	action := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	op := "apply"
	switch {
	case r.Method == "DELETE":
		op = "delete"
		action = "delete"
		_, e = tx.ExecContext(r.Context(), `UPDATE accounts SET lifecycle='deleting' WHERE id=$1`, aid)
		if e == nil {
			_, e = tx.ExecContext(r.Context(), `DELETE FROM sessions WHERE account_id=$1`, aid)
		}
		if e == nil {
			_, e = tx.ExecContext(r.Context(), `DELETE FROM login_tokens WHERE account_id=$1`, aid)
		}
		if e == nil {
			_, e = tx.ExecContext(r.Context(), `UPDATE api_keys SET revoked_at=now() WHERE account_id=$1`, aid)
		}
	case action == "change-plan":
		// Changing or reapplying a package explicitly restores its disk limit.
		// Keep independent suspension restrictions; normal apply resolves quota policy.
		if a.QuotaRevision == math.MaxInt64 {
			problem(w, 409, "revision_exhausted", "quota revision limit reached")
			return
		}
		var in changePlanInput
		if !decode(w, r, &in) {
			return
		}
		if in.PlanName == "" {
			problem(w, 400, "invalid_request", "plan_name required")
			return
		}
		version, ok := s.selectActivePlan(w, r, tx, in.PlanName)
		if !ok {
			return
		}
		if status, code, message := in.guard(a, version); status != 0 {
			problem(w, status, code, message)
			return
		}
		_, e = tx.ExecContext(r.Context(), `UPDATE accounts SET plan_name=$2,plan_version=$3,disk_quota_override_bytes=NULL,quota_revision=quota_revision+1,lifecycle='provisioning' WHERE id=$1`, aid, in.PlanName, version)
	case action == "runtime":
		var in runtimeConfig
		if !decode(w, r, &in) {
			return
		}
		if e = in.normalize(); e != nil {
			problem(w, 400, "invalid_runtime", e.Error())
			return
		}
		if e = s.checkRuntimeAvailable(r.Context(), in.Runtime, in.Version); e != nil {
			problem(w, 503, "runtime_unavailable", e.Error())
			return
		}
		var port any
		if a.NodePort > 0 {
			port = a.NodePort
		}
		if usesAppPort(in.Runtime) && a.NodePort == 0 {
			if _, e = tx.ExecContext(r.Context(), `SELECT pg_advisory_xact_lock(20870002)`); e != nil {
				s.internal(w, e)
				return
			}
			var allocated int
			e = tx.QueryRowContext(r.Context(), `SELECT p FROM generate_series(20000,29999) AS p WHERE NOT EXISTS(SELECT 1 FROM accounts WHERE node_port=p) ORDER BY p LIMIT 1`).Scan(&allocated)
			if e == sql.ErrNoRows {
				problem(w, 409, "capacity_exhausted", "no application port capacity available")
				return
			}
			if e != nil {
				s.internal(w, e)
				return
			}
			port = allocated
		}
		_, e = tx.ExecContext(r.Context(), `UPDATE accounts SET runtime=$2,runtime_version=$3,entrypoint=$4,node_port=$5,lifecycle='provisioning' WHERE id=$1`, aid, in.Runtime, in.Version, in.Entrypoint, port)
	case action == "suspend" || action == "unsuspend":
		var in struct {
			Reason string `json:"reason"`
		}
		if !decode(w, r, &in) {
			return
		}
		if in.Reason != "admin_suspended" && in.Reason != "billing_suspended" {
			problem(w, 400, "invalid_request", "reason must be admin_suspended or billing_suspended")
			return
		}
		if in.Reason == "admin_suspended" && !hasScope(current(r).Scopes, "hosting.admin_suspend") {
			problem(w, 403, "forbidden", "admin suspension requires hosting.admin_suspend")
			return
		}
		restrictions := setRestriction(a.Restrictions, in.Reason, action == "suspend")
		b, _ := json.Marshal(restrictions)
		_, e = tx.ExecContext(r.Context(), `UPDATE accounts SET restrictions=$2,lifecycle='provisioning' WHERE id=$1`, aid, b)
	case action == "reconcile":
		_, e = tx.ExecContext(r.Context(), `UPDATE accounts SET lifecycle='provisioning' WHERE id=$1`, aid)
	default:
		problem(w, 400, "invalid_request", "unsupported operation")
		return
	}
	if e != nil {
		s.mutationError(w, e)
		return
	}
	job, e := enqueue(r.Context(), tx, aid, op)
	if e != nil {
		s.mutationError(w, e)
		return
	}
	s.finishMutation(w, r, tx, key, fp, job, aid, "hosting."+action)
}

var knownScopes = map[string]bool{"*": true, "panel.login": true, "admin.autologin": true, "server.read": true, "plans.read": true, "plans.manage": true, "hosting.read": true, "hosting.create": true, "hosting.modify": true, "hosting.runtime": true, "hosting.databases": true, "hosting.database_users": true, "hosting.database_backups": true, "hosting.panel_passwords": true, "hosting.domains": true, "hosting.mail_domains": true, "hosting.mailboxes": true, "hosting.sftp": true, "hosting.files.read": true, "hosting.files.write": true, "hosting.quota": true, "hosting.change_plan": true, "hosting.suspend": true, "hosting.admin_suspend": true, "hosting.delete": true, "hosting.autologin": true, "keys.manage": true}

func (s *Server) createKey(w http.ResponseWriter, r *http.Request) {
	p := current(r)
	if s.Role != "admin" || p.AccountID != "" {
		problem(w, 403, "forbidden", "global admin credentials required")
		return
	}
	var in struct {
		Name      string     `json:"name"`
		Scopes    []string   `json:"scopes"`
		CIDRs     []string   `json:"cidrs"`
		AccountID string     `json:"account_id"`
		ExpiresAt *time.Time `json:"expires_at"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !utf8.ValidString(in.Name) || strings.TrimSpace(in.Name) == "" || len(in.Name) > 100 || strings.IndexFunc(in.Name, unicode.IsControl) >= 0 || len(in.Scopes) < 1 || len(in.Scopes) > 20 || len(in.CIDRs) < 1 || len(in.CIDRs) > 32 {
		problem(w, 400, "invalid_request", "name, scopes and nonempty CIDR allowlist required")
		return
	}
	seenScopes := map[string]bool{}
	for _, v := range in.Scopes {
		if seenScopes[v] {
			problem(w, 400, "invalid_request", "duplicate scopes are not allowed")
			return
		}
		seenScopes[v] = true
		if !knownScopes[v] || !hasScope(p.Scopes, v) {
			problem(w, 403, "forbidden", "cannot grant requested scope")
			return
		}
	}
	if in.AccountID != "" {
		for _, v := range in.Scopes {
			if v != "hosting.read" && v != "hosting.files.read" && v != "hosting.files.write" && v != "hosting.runtime" && v != "hosting.databases" && v != "hosting.database_users" {
				problem(w, 400, "invalid_request", "hosting-bound keys support hosting.read, hosting.runtime, hosting.databases, hosting.database_users and file scopes only")
				return
			}
		}
	}
	for _, v := range in.CIDRs {
		if _, _, e := net.ParseCIDR(v); e != nil {
			problem(w, 400, "invalid_request", "invalid CIDR")
			return
		}
	}
	if in.ExpiresAt != nil && !in.ExpiresAt.After(time.Now()) {
		problem(w, 400, "invalid_request", "expiry must be in the future")
		return
	}
	tx, e := s.Store.DB.BeginTx(r.Context(), nil)
	if e != nil {
		s.internal(w, e)
		return
	}
	defer tx.Rollback()
	key := secret()
	kid := id("key_")
	scopes, _ := json.Marshal(in.Scopes)
	cidrs, _ := json.Marshal(in.CIDRs)
	var aid any
	if in.AccountID != "" {
		aid = in.AccountID
	}
	_, e = tx.ExecContext(r.Context(), `INSERT INTO api_keys(id,name,secret_hash,scopes,cidrs,account_id,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7)`, kid, in.Name, hash(key), scopes, cidrs, aid, in.ExpiresAt)
	if e == nil {
		e = s.Store.audit(r.Context(), tx, p.ID, "key.create:"+kid, in.AccountID, w.Header().Get("X-Request-ID"))
	}
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		s.mutationError(w, e)
		return
	}
	writeJSON(w, 201, map[string]string{"id": kid, "secret": key})
}
func (s *Server) revokeKey(w http.ResponseWriter, r *http.Request) {
	if current(r).AccountID != "" {
		problem(w, 403, "forbidden", "global credentials required")
		return
	}
	kid := r.PathValue("id")
	if reservedBootstrapID(kid) || strings.HasPrefix(kid, "admkey_") {
		problem(w, 400, "invalid_request", "reserved credential requires operator procedure")
		return
	}
	tx, e := s.Store.DB.BeginTx(r.Context(), nil)
	if e != nil {
		s.internal(w, e)
		return
	}
	defer tx.Rollback()
	res, e := tx.ExecContext(r.Context(), `UPDATE api_keys SET revoked_at=now() WHERE id=$1 AND revoked_at IS NULL`, kid)
	if e != nil {
		s.internal(w, e)
		return
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		problem(w, 404, "not_found", "key not found")
		return
	}
	e = s.Store.audit(r.Context(), tx, current(r).ID, "key.revoke:"+kid, "", w.Header().Get("X-Request-ID"))
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		s.internal(w, e)
		return
	}
	w.WriteHeader(204)
}
