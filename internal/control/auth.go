package control

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
)

type principal struct {
	Features         featureFlags
	ID               string
	Scopes           []string
	AccountID        string
	Session          bool
	Browser          bool
	TokenHash        string
	CSRFToken        string
	PasswordRevision int
	AdminUserID      string
	AdminRevision    int
}
type principalContext struct{}

func current(r *http.Request) principal { return r.Context().Value(principalContext{}).(principal) }

type rateWindow struct {
	Start time.Time
	Count int
}
type limiter struct {
	mu      sync.Mutex
	windows map[string]rateWindow
}

func (l *limiter) allow(key string) bool {
	return l.allowN(key, 120)
}
func (l *limiter) allowN(key string, limit int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if l.windows == nil {
		l.windows = map[string]rateWindow{}
	}
	if len(l.windows) > 4096 {
		for k, v := range l.windows {
			if now.Sub(v.Start) > time.Minute {
				delete(l.windows, k)
			}
		}
		if len(l.windows) > 4096 {
			return false
		}
	}
	w := l.windows[key]
	if now.Sub(w.Start) > time.Minute {
		w = rateWindow{Start: now}
	}
	w.Count++
	l.windows[key] = w
	return w.Count <= limit
}
func (s *Server) authorize(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.rate.allow(r.RemoteAddr[:stringsLastColon(r.RemoteAddr)]) {
			problem(w, 429, "rate_limited", "too many requests")
			return
		}
		var p principal
		var token string
		var e error
		if header := r.Header.Get("Authorization"); header != "" {
			token = strings.TrimPrefix(header, "Bearer ")
			if token == header || len(token) < 1 || len(token) > 256 {
				problem(w, 401, "unauthorized", "Bearer token required")
				return
			}
			p, e = s.lookupKey(r.Context(), token, r.RemoteAddr)
			if e == sql.ErrNoRows {
				p, e = s.lookupSession(r.Context(), token, r.RemoteAddr, false)
			}
		} else {
			c, err := r.Cookie(cookieName(s.Role))
			if err != nil || len(c.Value) != 64 {
				problem(w, 401, "unauthorized", "authentication required")
				return
			}
			token = c.Value
			p, e = s.lookupSession(r.Context(), token, r.RemoteAddr, true)
		}
		if errors.Is(e, errIPDenied) {
			problem(w, 403, "forbidden", "credential not allowed from this address")
			return
		}
		if errors.Is(e, sql.ErrNoRows) {
			problem(w, 401, "unauthorized", "invalid or expired credential")
			return
		}
		if e != nil {
			s.internal(w, e)
			return
		}
		if p.Browser && !safeMethod(r.Method) {
			if !sameOrigin(r) || !validCSRF(p.CSRFToken, r.Header.Get("X-CSRF-Token")) {
				problem(w, 403, "csrf_failed", "same-origin request and valid CSRF token required")
				return
			}
		}
		if s.Role == "user" && p.AccountID == "" {
			problem(w, 403, "forbidden", "hosting-bound credentials required on user port")
			return
		}
		if !s.rate.allow("key:" + hash(token)) {
			problem(w, 429, "rate_limited", "credential rate limit exceeded")
			return
		}
		if !s.featurePolicyRequest(w, r, &p) {
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalContext{}, p)))
	})
}

var errIPDenied = errors.New("credential IP denied")

func (s *Server) lookupKey(ctx context.Context, token, remote string) (principal, error) {
	var p principal
	var scopes, cidrs []byte
	var account sql.NullString
	e := s.Store.DB.QueryRowContext(ctx, `SELECT id,scopes,cidrs,account_id FROM api_keys WHERE secret_hash=$1 AND left(id,7)<>'admkey_' AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at>now())`, hash(token)).Scan(&p.ID, &scopes, &cidrs, &account)
	if e != nil {
		return p, e
	}
	var allowed []string
	if e = json.Unmarshal(scopes, &p.Scopes); e != nil {
		return p, e
	}
	if e = json.Unmarshal(cidrs, &allowed); e != nil {
		return p, e
	}
	if !allowedIP(allowed, remote) {
		return p, errIPDenied
	}
	p.AccountID = account.String
	p.TokenHash = hash(token)
	return p, nil
}
func (s *Server) lookupSession(ctx context.Context, token, remote string, browser bool) (principal, error) {
	var p principal
	var role string
	var account, source sql.NullString
	var scopes []byte
	var passwordRevision sql.NullInt64
	var adminIdentity sql.NullString
	var adminRevision sql.NullInt64
	e := s.Store.DB.QueryRowContext(ctx, `SELECT role,account_id,source_key_id,scopes,csrf_token,password_revision,admin_user_id,admin_revision FROM sessions WHERE secret_hash=$1 AND browser=$2 AND expires_at>now()`, hash(token), browser).Scan(&role, &account, &source, &scopes, &p.CSRFToken, &passwordRevision, &adminIdentity, &adminRevision)
	if e != nil {
		return p, e
	}
	if role != "user" && role != "admin" || browser && role != s.Role || role == "admin" && !browser {
		return p, sql.ErrNoRows
	}
	validLineage, lineageErr := adminLineageValid(ctx, s.Store.DB, adminIdentity, adminRevision, source)
	if lineageErr != nil {
		return p, lineageErr
	}
	if !validLineage || adminIdentity.Valid && passwordRevision.Valid {
		return p, sql.ErrNoRows
	}
	if adminIdentity.Valid {
		p.AdminUserID, p.AdminRevision = adminIdentity.String, int(adminRevision.Int64)
	}
	if account.Valid {
		var available bool
		e = s.Store.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM accounts WHERE id=$1 AND lifecycle NOT IN ('deleted','deleting'))`, account.String).Scan(&available)
		if e != nil {
			return p, e
		}
		if !available {
			return p, sql.ErrNoRows
		}
	} else if role != "admin" {
		return p, sql.ErrNoRows
	}
	if passwordRevision.Valid {
		if !browser || role != "user" || !account.Valid || source.Valid || passwordRevision.Int64 < 1 {
			return p, sql.ErrNoRows
		}
		var available bool
		e = s.Store.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM panel_credentials WHERE account_id=$1 AND enabled AND revision=$2)`, account.String, passwordRevision.Int64).Scan(&available)
		if e != nil {
			return p, e
		}
		if !available {
			return p, sql.ErrNoRows
		}
		p.PasswordRevision = int(passwordRevision.Int64)
		// Password sessions have a fixed tenant capability set, including sessions
		// issued before runtime/database self-service. Revision/enabled checks above still
		// revoke them; stored scopes can never promote them to admin capabilities.
		scopes, e = json.Marshal(passwordUserScopes())
		if e != nil {
			return p, e
		}
	} else if source.Valid {
		var liveScopes, cidrs []byte
		var bound sql.NullString
		e = s.Store.DB.QueryRowContext(ctx, `SELECT scopes,cidrs,account_id FROM api_keys WHERE id=$1 AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at>now())`, source.String).Scan(&liveScopes, &cidrs, &bound)
		if e != nil {
			return p, e
		}
		if role == "admin" {
			if bound.Valid {
				return p, sql.ErrNoRows
			}
			var original, current []string
			if e = json.Unmarshal(scopes, &original); e != nil {
				return p, e
			}
			if e = json.Unmarshal(liveScopes, &current); e != nil {
				return p, e
			}
			scopes, e = json.Marshal(intersectScopes(original, current))
			if e != nil {
				return p, e
			}
			var allowed []string
			if e = json.Unmarshal(cidrs, &allowed); e != nil {
				return p, e
			}
			if !allowedIP(allowed, remote) {
				return p, errIPDenied
			}
			p.ID = source.String
		} else {
			if bound.Valid && bound.String != account.String {
				return p, sql.ErrNoRows
			}
			var original, live []string
			if json.Unmarshal(scopes, &original) != nil || json.Unmarshal(liveScopes, &live) != nil {
				return p, errors.New("invalid user scopes")
			}
			scopes, e = json.Marshal(userFileScopes(original, live))
			if e != nil {
				return p, e
			}
		}
	} else if role == "admin" {
		return p, sql.ErrNoRows
	}
	if e = json.Unmarshal(scopes, &p.Scopes); e != nil {
		return p, e
	}
	if role == "user" {
		if passwordRevision.Valid || source.Valid {
			p.Scopes = userFileScopes(p.Scopes, p.Scopes)
		} else {
			p.Scopes = []string{"hosting.read"}
		}
		p.ID = "session_" + hash(token)[:12]
	}
	p.Session = true
	p.Browser = browser
	p.TokenHash = hash(token)
	p.AccountID = account.String
	return p, nil
}
func require(scope string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p := current(r)
		if !hasScope(p.Scopes, scope) {
			problem(w, 403, "forbidden", "missing scope: "+scope)
			return
		}
		next(w, r)
	}
}
func canAccount(p principal, accountID string) bool {
	return p.AccountID == "" || p.AccountID == accountID
}
