package control

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type adminInventoryQuery struct {
	Q, Status     string
	Page, PerPage int
}

func parseAdminInventoryQuery(raw string) (adminInventoryQuery, error) {
	out := adminInventoryQuery{Status: "all", Page: 1, PerPage: 25}
	invalid := errors.New("invalid inventory query")
	v, err := url.ParseQuery(raw)
	if err != nil {
		return out, invalid
	}
	for key, values := range v {
		if len(values) != 1 {
			return out, invalid
		}
		value := values[0]
		switch key {
		case "q":
			if !utf8.ValidString(value) || utf8.RuneCountInString(value) > 128 || strings.IndexFunc(value, unicode.IsControl) >= 0 {
				return out, invalid
			}
			out.Q = value
		case "status":
			if value != "all" && value != "present" && value != "absent" && value != "fresh" && value != "stale" {
				return out, invalid
			}
			out.Status = value
		case "page", "per_page":
			if value == "" || strings.IndexFunc(value, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
				return out, invalid
			}
			n, e := strconv.Atoi(value)
			max := 1000000
			if key == "per_page" {
				max = 100
			}
			if e != nil || n < 1 || n > max {
				return out, invalid
			}
			if key == "page" {
				out.Page = n
			} else {
				out.PerPage = n
			}
		default:
			return out, invalid
		}
	}
	return out, nil
}

type AdminInventoryDomain struct {
	HostingDomain
	AccountID       string `json:"account_id"`
	Username        string `json:"username"`
	AccountHostname string `json:"account_hostname"`
	Lifecycle       string `json:"lifecycle"`
}

type adminInventoryResponse struct {
	Kind       string                 `json:"kind"`
	Available  bool                   `json:"available"`
	Note       string                 `json:"note"`
	Data       []AdminInventoryDomain `json:"data"`
	Pagination accountListPagination  `json:"pagination"`
}

// Only stored domain kinds are listed. In particular a dotted alias is not a
// distinct subdomain website, and policy restrictions are not current usage.
func adminInventoryAvailability(kind string) (bool, string, bool) {
	switch kind {
	case "domains":
		return true, "Stored primary domains and aliases; separate addon and subdomain websites are not supported.", true
	case "aliases":
		return true, "Stored aliases share their owning account's website; no separate addon websites are implied.", true
	case "subdomains":
		return false, "Separate subdomain websites are unavailable: hosting_domains supports only primary and alias records.", true
	case "over-quota":
		return true, "Latest measured account-volume bytes and inodes compared with current desired limits; stale samples are marked. Database and mail storage are excluded.", true
	case "bandwidth":
		return false, "Bandwidth inventory is unavailable: no measured transfer counter is implemented.", true
	default:
		return false, "", false
	}
}

const adminInventoryFrom = ` FROM hosting_domains d JOIN accounts a ON a.id=d.account_id`
const adminInventoryWhere = ` WHERE ($1='domains' OR d.kind='alias')
 AND ($2='all' OR d.state=$2)
 AND ($3='' OR strpos(lower(d.hostname),lower($3))>0 OR strpos(lower(a.username),lower($3))>0 OR strpos(lower(a.id),lower($3))>0 OR strpos(lower(a.hostname),lower($3))>0)`

// adminInventory is registered on the admin listener only by the route owner.
// The independent guard also rejects account-bound credentials with wildcard scopes.
func (s *Server) adminInventory(w http.ResponseWriter, r *http.Request) {
	if s.Role != "admin" {
		problem(w, 404, "not_found", "not found")
		return
	}
	p := current(r)
	if p.AccountID != "" || !hasScope(p.Scopes, "hosting.read") {
		problem(w, 403, "forbidden", "global admin credentials with hosting.read required")
		return
	}
	kind := r.PathValue("kind")
	available, note, known := adminInventoryAvailability(kind)
	if !known {
		problem(w, 404, "not_found", "inventory not found")
		return
	}
	q, err := parseAdminInventoryQuery(r.URL.RawQuery)
	if err != nil || r.URL.ForceQuery {
		problem(w, 400, "invalid_query", "invalid query parameters")
		return
	}
	if (kind == "over-quota" && q.Status != "all" && q.Status != "fresh" && q.Status != "stale") || (kind != "over-quota" && q.Status != "all" && q.Status != "present" && q.Status != "absent") {
		problem(w, 400, "invalid_query", "invalid status for inventory kind")
		return
	}
	if kind == "over-quota" {
		s.adminOverQuota(w, r, q, note)
		return
	}
	out := adminInventoryResponse{Kind: kind, Available: available, Note: note, Data: []AdminInventoryDomain{}, Pagination: accountListPagination{Page: q.Page, PerPage: q.PerPage}}
	if !available {
		writeJSON(w, 200, out)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	tx, err := s.Store.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		s.internal(w, err)
		return
	}
	defer tx.Rollback()
	args := []any{kind, q.Status, q.Q}
	if err = tx.QueryRowContext(ctx, `SELECT count(*)`+adminInventoryFrom+adminInventoryWhere, args...).Scan(&out.Pagination.Total); err != nil {
		s.internal(w, err)
		return
	}
	out.Pagination.TotalPages = (out.Pagination.Total + int64(q.PerPage) - 1) / int64(q.PerPage)
	args = append(args, q.PerPage, int64(q.Page-1)*int64(q.PerPage))
	rows, err := tx.QueryContext(ctx, `SELECT d.id,d.hostname,d.kind,d.state,d.created_at,a.id,a.username,a.hostname,a.lifecycle`+adminInventoryFrom+adminInventoryWhere+` ORDER BY d.hostname,d.id LIMIT $4 OFFSET $5`, args...)
	if err != nil {
		s.internal(w, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var row AdminInventoryDomain
		if err = rows.Scan(&row.ID, &row.Hostname, &row.Kind, &row.State, &row.CreatedAt, &row.AccountID, &row.Username, &row.AccountHostname, &row.Lifecycle); err != nil {
			s.internal(w, err)
			return
		}
		out.Data = append(out.Data, row)
	}
	if err = rows.Err(); err != nil {
		s.internal(w, err)
		return
	}
	if err = rows.Close(); err != nil {
		s.internal(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		s.internal(w, err)
		return
	}
	writeJSON(w, 200, out)
}
