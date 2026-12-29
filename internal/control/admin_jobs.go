package control

import (
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// AdminJob contains stored queue metadata only; timestamps do not imply a start time.
type AdminJob struct {
	Job
	Username   *string    `json:"username"`
	Hostname   *string    `json:"hostname"`
	UpdatedAt  time.Time  `json:"updated_at"`
	RunAfter   time.Time  `json:"run_after"`
	LeaseUntil *time.Time `json:"lease_until"`
}

type adminJobsQuery struct {
	Status, Operation, Q string
	Page, PerPage        int
}

var adminJobOperationPattern = regexp.MustCompile(`^[a-z_]{1,64}$`)

func parseAdminJobsQuery(raw string) (adminJobsQuery, error) {
	out := adminJobsQuery{Status: "all", Page: 1, PerPage: 25}
	invalid := errors.New("invalid job list query")
	v, err := url.ParseQuery(raw)
	if err != nil {
		return out, invalid
	}
	for key, values := range v {
		if len(values) != 1 {
			return out, invalid
		}
		switch key {
		case "status":
			switch values[0] {
			case "all", "queued", "running", "succeeded", "failed":
				out.Status = values[0]
			default:
				return out, invalid
			}
		case "operation":
			if !adminJobOperationPattern.MatchString(values[0]) {
				return out, invalid
			}
			out.Operation = values[0]
		case "q":
			out.Q = values[0]
			if !utf8.ValidString(out.Q) || utf8.RuneCountInString(out.Q) > 128 || strings.ContainsRune(out.Q, 0) {
				return out, invalid
			}
		case "page", "per_page":
			value := values[0]
			if value == "" || strings.IndexFunc(value, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
				return out, invalid
			}
			n, err := strconv.Atoi(value)
			max := 1000000
			if key == "per_page" {
				max = 100
			}
			if err != nil || n < 1 || n > max {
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

const adminJobsFrom = ` FROM jobs j LEFT JOIN accounts a ON a.id=j.account_id`
const adminJobsWhere = ` WHERE ($1='all' OR j.status=$1) AND ($2='' OR j.operation=$2)
 AND ($3='' OR strpos(lower(a.username),lower($3))>0 OR strpos(lower(j.id),lower($3))>0 OR strpos(lower(j.account_id),lower($3))>0)`
const adminJobColumns = `j.id,j.account_id,j.operation,j.status,j.attempts,j.error,j.created_at,j.generation,a.username,a.hostname,j.updated_at,j.run_after,j.lease_until`

type adminJobsResponse struct {
	Data       []AdminJob            `json:"data"`
	Pagination accountListPagination `json:"pagination"`
}

func scanAdminJob(row scanner, detail bool) (AdminJob, error) {
	var j AdminJob
	err := row.Scan(&j.ID, &j.AccountID, &j.Operation, &j.Status, &j.Attempts, &j.Error, &j.CreatedAt, &j.Generation, &j.Username, &j.Hostname, &j.UpdatedAt, &j.RunAfter, &j.LeaseUntil)
	if err == nil && j.Error != "" {
		if detail {
			j.Error = boundedAdminJobError(j.Error)
		} else {
			j.Error = "Stored job error; open job details."
		}
	}
	return j, err
}

// The detail endpoint exposes the existing stored error, never worker logs or environment.
// Remove control/format characters and bound by Unicode code points, including the marker.
func boundedAdminJobError(raw string) string {
	runes := []rune(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, raw))
	if len(runes) > 4096 {
		runes = append(runes[:4095], '…')
	}
	return string(runes)
}

func (s *Server) allowAdminJobs(w http.ResponseWriter, r *http.Request) bool {
	if s.Role != "admin" || current(r).AccountID != "" || !hasScope(current(r).Scopes, "server.read") {
		problem(w, http.StatusForbidden, "forbidden", "global admin credentials with server.read required")
		return false
	}
	return true
}

func (s *Server) adminJobs(w http.ResponseWriter, r *http.Request) {
	if !s.allowAdminJobs(w, r) {
		return
	}
	q, err := parseAdminJobsQuery(r.URL.RawQuery)
	if err != nil {
		problem(w, 400, "invalid_query", "invalid query parameters")
		return
	}
	tx, err := s.Store.DB.BeginTx(r.Context(), &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		s.internal(w, err)
		return
	}
	defer tx.Rollback()
	out := adminJobsResponse{Data: []AdminJob{}, Pagination: accountListPagination{Page: q.Page, PerPage: q.PerPage}}
	args := []any{q.Status, q.Operation, q.Q}
	if err = tx.QueryRowContext(r.Context(), `SELECT count(*)`+adminJobsFrom+adminJobsWhere, args...).Scan(&out.Pagination.Total); err != nil {
		s.internal(w, err)
		return
	}
	out.Pagination.TotalPages = (out.Pagination.Total + int64(q.PerPage) - 1) / int64(q.PerPage)
	args = append(args, q.PerPage, int64(q.Page-1)*int64(q.PerPage))
	rows, err := tx.QueryContext(r.Context(), `SELECT `+adminJobColumns+adminJobsFrom+adminJobsWhere+` ORDER BY j.created_at DESC,j.id DESC LIMIT $4 OFFSET $5`, args...)
	if err != nil {
		s.internal(w, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		j, e := scanAdminJob(rows, false)
		if e != nil {
			s.internal(w, e)
			return
		}
		out.Data = append(out.Data, j)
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

func (s *Server) adminJob(w http.ResponseWriter, r *http.Request) {
	if !s.allowAdminJobs(w, r) {
		return
	}
	if r.URL.RawQuery != "" {
		problem(w, 400, "invalid_query", "invalid query parameters")
		return
	}
	j, err := scanAdminJob(s.Store.DB.QueryRowContext(r.Context(), `SELECT `+adminJobColumns+adminJobsFrom+` WHERE j.id=$1`, r.PathValue("id")), true)
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, 404, "not_found", "job not found")
		return
	}
	if err != nil {
		s.internal(w, err)
		return
	}
	writeJSON(w, 200, j)
}
