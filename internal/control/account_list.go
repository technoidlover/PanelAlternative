package control

import (
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
)

type accountListQuery struct {
	Q, Status     string
	Page, PerPage int
}

func parseAccountListQuery(raw string) (accountListQuery, error) {
	out := accountListQuery{Page: 1, PerPage: 200}
	invalid := errors.New("invalid account list query")
	v, err := url.ParseQuery(raw)
	if err != nil {
		return out, invalid
	}
	for _, key := range []string{"q", "status", "page", "per_page"} {
		if len(v[key]) > 1 {
			return out, invalid
		}
	}
	out.Q, out.Status = v.Get("q"), v.Get("status")
	if out.Status == "all" {
		out.Status = ""
	}
	if !utf8.ValidString(out.Q) || utf8.RuneCountInString(out.Q) > 128 || strings.ContainsRune(out.Q, 0) {
		return out, invalid
	}
	switch out.Status {
	case "", "ready", "provisioning", "failed", "deleted", "suspended":
	default:
		return out, invalid
	}
	for _, field := range []struct {
		key    string
		target *int
		max    int
	}{
		{"page", &out.Page, 1000000}, {"per_page", &out.PerPage, 200},
	} {
		if !v.Has(field.key) {
			continue
		}
		raw := v.Get(field.key)
		if raw == "" || strings.IndexFunc(raw, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
			return out, invalid
		}
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > field.max {
			return out, invalid
		}
		*field.target = n
	}
	return out, nil
}

// Keep this precedence aligned with accountFilterState in web/src/utils/format.ts.
const accountListWhere = ` WHERE ($1='' OR id=$1)
 AND ($2='' OR strpos(lower(username),lower($2))>0 OR strpos(lower(email),lower($2))>0
      OR strpos(lower(hostname),lower($2))>0 OR strpos(lower(id),lower($2))>0)
 AND ($3='' OR CASE
      WHEN lifecycle='deleted' THEN 'deleted'
      WHEN lifecycle IN ('deleting','provisioning') THEN 'provisioning'
      WHEN lifecycle='failed' THEN 'failed'
      WHEN jsonb_array_length(restrictions)>0 THEN 'suspended'
      ELSE 'ready' END=$3)`

type accountListResponse struct {
	Data       []Account             `json:"data"`
	Limit      int                   `json:"limit"`
	Pagination accountListPagination `json:"pagination"`
}

type accountListPagination struct {
	Page       int   `json:"page"`
	PerPage    int   `json:"per_page"`
	Total      int64 `json:"total"`
	TotalPages int64 `json:"total_pages"`
}

func (s *Server) listAccounts(w http.ResponseWriter, r *http.Request) {
	q, err := parseAccountListQuery(r.URL.RawQuery)
	if err != nil {
		problem(w, http.StatusBadRequest, "invalid_query", "invalid query parameters")
		return
	}
	tx, err := s.Store.DB.BeginTx(r.Context(), &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		s.internal(w, err)
		return
	}
	defer tx.Rollback()
	args := []any{current(r).AccountID, q.Q, q.Status}
	out := accountListResponse{Data: []Account{}, Limit: q.PerPage, Pagination: accountListPagination{Page: q.Page, PerPage: q.PerPage}}
	if err := tx.QueryRowContext(r.Context(), `SELECT count(*) FROM accounts`+accountListWhere, args...).Scan(&out.Pagination.Total); err != nil {
		s.internal(w, err)
		return
	}
	out.Pagination.TotalPages = (out.Pagination.Total + int64(q.PerPage) - 1) / int64(q.PerPage)
	args = append(args, q.PerPage, int64(q.Page-1)*int64(q.PerPage))
	rows, err := tx.QueryContext(r.Context(), `SELECT `+accountColumns+` FROM accounts`+accountListWhere+` ORDER BY created_at DESC,id DESC LIMIT $4 OFFSET $5`, args...)
	if err != nil {
		s.internal(w, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			s.internal(w, err)
			return
		}
		out.Data = append(out.Data, a)
	}
	if err := rows.Err(); err != nil {
		s.internal(w, err)
		return
	}
	if err := rows.Close(); err != nil {
		s.internal(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		s.internal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
