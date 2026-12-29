package control

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type adminKeyMetadata struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Scopes    []string   `json:"scopes"`
	CIDRs     []string   `json:"cidrs"`
	AccountID *string    `json:"account_id"`
	ExpiresAt *time.Time `json:"expires_at"`
	RevokedAt *time.Time `json:"revoked_at"`
	CreatedAt time.Time  `json:"created_at"`
	Status    string     `json:"status"`
	Version   string     `json:"version"`
}
type adminKeyQuery struct {
	Q, Status     string
	Page, PerPage int
}

func parseAdminKeyQuery(raw string) (adminKeyQuery, error) {
	q := adminKeyQuery{Status: "all", Page: 1, PerPage: 25}
	bad := errors.New("invalid query parameters")
	v, e := url.ParseQuery(raw)
	if e != nil {
		return q, bad
	}
	for k, values := range v {
		if len(values) != 1 {
			return q, bad
		}
		switch k {
		case "q", "status", "page", "per_page":
		default:
			return q, bad
		}
	}
	q.Q = v.Get("q")
	if !utf8.ValidString(q.Q) || utf8.RuneCountInString(q.Q) > 100 || strings.IndexFunc(q.Q, unicode.IsControl) >= 0 {
		return q, bad
	}
	if v.Has("status") {
		q.Status = v.Get("status")
	}
	switch q.Status {
	case "all", "active", "expired", "revoked":
	default:
		return q, bad
	}
	for _, f := range []struct {
		k   string
		p   *int
		max int
	}{{"page", &q.Page, 1000000}, {"per_page", &q.PerPage, 100}} {
		if !v.Has(f.k) {
			continue
		}
		x := v.Get(f.k)
		if x == "" || strings.IndexFunc(x, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
			return q, bad
		}
		n, e := strconv.Atoi(x)
		if e != nil || n < 1 || n > f.max {
			return q, bad
		}
		*f.p = n
	}
	return q, nil
}

const adminKeyColumns = `id,name,scopes,cidrs,account_id,expires_at,revoked_at,created_at`
const adminKeyStatusSQL = `CASE WHEN revoked_at IS NOT NULL THEN 'revoked' WHEN expires_at<=now() THEN 'expired' ELSE 'active' END`
const adminKeyWhere = ` WHERE left(id,4)='key_' AND NOT ` + bootstrapIdentitySQL + ` AND ($1='' OR strpos(lower(name),lower($1))>0) AND ($2='all' OR ` + adminKeyStatusSQL + `=$2)`

func scanAdminKey(row interface{ Scan(...any) error }, now time.Time) (adminKeyMetadata, error) {
	var k adminKeyMetadata
	var scopes, cidrs []byte
	e := row.Scan(&k.ID, &k.Name, &scopes, &cidrs, &k.AccountID, &k.ExpiresAt, &k.RevokedAt, &k.CreatedAt)
	if e != nil {
		return k, e
	}
	if e = json.Unmarshal(scopes, &k.Scopes); e != nil {
		return k, e
	}
	if e = json.Unmarshal(cidrs, &k.CIDRs); e != nil {
		return k, e
	}
	k.CreatedAt = k.CreatedAt.UTC()
	if k.ExpiresAt != nil {
		x := k.ExpiresAt.UTC()
		k.ExpiresAt = &x
	}
	if k.RevokedAt != nil {
		x := k.RevokedAt.UTC()
		k.RevokedAt = &x
	}
	if k.Scopes == nil {
		k.Scopes = []string{}
	}
	if k.CIDRs == nil {
		k.CIDRs = []string{}
	}
	k.Status = "active"
	if k.ExpiresAt != nil && !k.ExpiresAt.After(now) {
		k.Status = "expired"
	}
	if k.RevokedAt != nil {
		k.Status = "revoked"
	}
	k.Version = adminKeyVersion(k)
	return k, nil
}

// Content validator, not a revision counter: A -> B -> A intentionally has the
// same validator (ABA). Time-derived status is excluded; stored timestamps are included.
func adminKeyVersion(k adminKeyMetadata) string {
	k.Version = ""
	k.Status = ""
	k.Scopes = append([]string{}, k.Scopes...)
	k.CIDRs = append([]string{}, k.CIDRs...)
	sort.Strings(k.Scopes)
	sort.Strings(k.CIDRs)
	b, _ := json.Marshal(k)
	return hash(string(b))
}
func (s *Server) adminKeysAllowed(w http.ResponseWriter, r *http.Request) bool {
	p := current(r)
	if s.Role != "admin" || p.AccountID != "" || !hasScope(p.Scopes, "keys.manage") {
		problem(w, 403, "forbidden", "global admin keys.manage required")
		return false
	}
	return true
}
func (s *Server) adminKeys(w http.ResponseWriter, r *http.Request) {
	if !s.adminKeysAllowed(w, r) {
		return
	}
	q, e := parseAdminKeyQuery(r.URL.RawQuery)
	if e != nil {
		problem(w, 400, "invalid_query", e.Error())
		return
	}
	tx, e := s.Store.DB.BeginTx(r.Context(), &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if e != nil {
		s.internal(w, e)
		return
	}
	defer tx.Rollback()
	out := struct {
		Data       []adminKeyMetadata    `json:"data"`
		Pagination accountListPagination `json:"pagination"`
	}{Data: []adminKeyMetadata{}, Pagination: accountListPagination{Page: q.Page, PerPage: q.PerPage}}
	var now time.Time
	if e = tx.QueryRowContext(r.Context(), `SELECT now()`).Scan(&now); e != nil {
		s.internal(w, e)
		return
	}
	if e = tx.QueryRowContext(r.Context(), `SELECT count(*) FROM api_keys`+adminKeyWhere, q.Q, q.Status).Scan(&out.Pagination.Total); e != nil {
		s.internal(w, e)
		return
	}
	out.Pagination.TotalPages = (out.Pagination.Total + int64(q.PerPage) - 1) / int64(q.PerPage)
	rows, e := tx.QueryContext(r.Context(), `SELECT `+adminKeyColumns+` FROM api_keys`+adminKeyWhere+` ORDER BY created_at DESC,id DESC LIMIT $3 OFFSET $4`, q.Q, q.Status, q.PerPage, int64(q.Page-1)*int64(q.PerPage))
	if e != nil {
		s.internal(w, e)
		return
	}
	defer rows.Close()
	for rows.Next() {
		k, e := scanAdminKey(rows, now)
		if e != nil {
			s.internal(w, e)
			return
		}
		out.Data = append(out.Data, k)
	}
	if e = rows.Err(); e != nil {
		s.internal(w, e)
		return
	}
	if e = rows.Close(); e != nil {
		s.internal(w, e)
		return
	}
	if e = tx.Commit(); e != nil {
		s.internal(w, e)
		return
	}
	writeJSON(w, 200, out)
}

type updateAdminKeyInput struct {
	Name            string     `json:"name"`
	Scopes          []string   `json:"scopes"`
	CIDRs           []string   `json:"cidrs"`
	ExpiresAt       *time.Time `json:"expires_at"`
	ExpectedVersion string     `json:"expected_version"`
}

func validateAdminKeyInput(in updateAdminKeyInput, p principal, bound bool) error {
	if !utf8.ValidString(in.Name) || strings.TrimSpace(in.Name) == "" || len(in.Name) > 100 || strings.IndexFunc(in.Name, unicode.IsControl) >= 0 {
		return errors.New("name must be 1-100 bytes without controls")
	}
	if len(in.Scopes) < 1 || len(in.Scopes) > 20 || len(in.CIDRs) < 1 || len(in.CIDRs) > 32 {
		return errors.New("1-20 scopes and 1-32 CIDRs required")
	}
	seen := map[string]bool{}
	for _, v := range in.Scopes {
		if seen[v] {
			return errors.New("duplicate scope")
		}
		seen[v] = true
		if !knownScopes[v] || !hasScope(p.Scopes, v) {
			return errors.New("cannot grant requested scope")
		}
		if bound && v != "hosting.read" && v != "hosting.runtime" && v != "hosting.databases" && v != "hosting.database_users" && v != "hosting.files.read" && v != "hosting.files.write" {
			return errors.New("scope unavailable for hosting-bound key")
		}
	}
	for _, v := range in.CIDRs {
		if _, _, e := net.ParseCIDR(v); e != nil {
			return errors.New("invalid CIDR")
		}
	}
	if in.ExpiresAt != nil && !in.ExpiresAt.After(time.Now()) {
		return errors.New("expiry must be in the future")
	}
	return nil
}
func (s *Server) updateAdminKey(w http.ResponseWriter, r *http.Request) {
	if !s.adminKeysAllowed(w, r) {
		return
	}
	kid := r.PathValue("id")
	if reservedBootstrapID(kid) || !strings.HasPrefix(kid, "key_") || kid == current(r).ID {
		problem(w, 400, "invalid_request", "reserved or current credential cannot be edited")
		return
	}
	var in updateAdminKeyInput
	if !decode(w, r, &in) {
		return
	}
	if len(in.ExpectedVersion) != 64 || strings.IndexFunc(in.ExpectedVersion, func(r rune) bool { return !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') }) >= 0 {
		problem(w, 400, "invalid_request", "expected_version must be 64 lowercase hex characters")
		return
	}
	tx, e := s.Store.DB.BeginTx(r.Context(), nil)
	if e != nil {
		s.internal(w, e)
		return
	}
	defer tx.Rollback()
	k, e := scanAdminKey(tx.QueryRowContext(r.Context(), `SELECT `+adminKeyColumns+` FROM api_keys WHERE id=$1 FOR UPDATE`, kid), time.Now())
	if errors.Is(e, sql.ErrNoRows) {
		problem(w, 404, "not_found", "key not found")
		return
	}
	if e != nil {
		s.internal(w, e)
		return
	}
	if k.RevokedAt != nil {
		problem(w, 409, "conflict", "revoked keys are read-only")
		return
	}
	if k.Version != in.ExpectedVersion {
		problem(w, 409, "version_conflict", "key changed; reload before editing")
		return
	}
	if e = validateAdminKeyInput(in, current(r), k.AccountID != nil); e != nil {
		code := 400
		if e.Error() == "cannot grant requested scope" {
			code = 403
		}
		problem(w, code, "invalid_request", e.Error())
		return
	}
	scopes, _ := json.Marshal(in.Scopes)
	cidrs, _ := json.Marshal(in.CIDRs)
	k, e = scanAdminKey(tx.QueryRowContext(r.Context(), `UPDATE api_keys SET name=$2,scopes=$3,cidrs=$4,expires_at=$5 WHERE id=$1 RETURNING `+adminKeyColumns, kid, in.Name, scopes, cidrs, in.ExpiresAt), time.Now())
	if e == nil {
		aid := ""
		if k.AccountID != nil {
			aid = *k.AccountID
		}
		e = s.Store.audit(r.Context(), tx, current(r).ID, "key.update:"+kid, aid, w.Header().Get("X-Request-ID"))
	}
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		s.internal(w, e)
		return
	}
	writeJSON(w, 200, k)
}
