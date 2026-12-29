package control

import (
	"bytes"
	"database/sql"
	"encoding/csv"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const adminExportMaxAccounts = 10000
const adminExportMaxBytes = 8 * 1024 * 1024

// Quoting alone does not stop spreadsheet formula evaluation.
func accountCSVCell(value string) string {
	trimmed := strings.TrimLeft(value, " \t\r\n")
	if trimmed != "" && strings.ContainsRune("=+-@", rune(trimmed[0])) || strings.HasPrefix(value, "\t") || strings.HasPrefix(value, "\r") || strings.HasPrefix(value, "\n") {
		return "'" + value
	}
	return value
}

func (s *Server) exportAdminAccounts(w http.ResponseWriter, r *http.Request) {
	if s.Role != "admin" || current(r).AccountID != "" {
		problem(w, 403, "forbidden", "global admin credentials required")
		return
	}
	v, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(r.URL.RawQuery) > 2048 {
		problem(w, 400, "invalid_query", "invalid export query")
		return
	}
	for key, values := range v {
		if key != "q" && key != "status" || len(values) != 1 {
			problem(w, 400, "invalid_query", "export accepts q and status filters only")
			return
		}
	}
	query, err := parseAccountListQuery(v.Encode())
	if err != nil {
		problem(w, 400, "invalid_query", "invalid export filters")
		return
	}
	tx, err := s.Store.DB.BeginTx(r.Context(), &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		s.internal(w, err)
		return
	}
	defer tx.Rollback()
	args := []any{"", query.Q, query.Status}
	var count int
	if err = tx.QueryRowContext(r.Context(), `SELECT count(*) FROM accounts`+accountListWhere, args...).Scan(&count); err != nil {
		s.internal(w, err)
		return
	}
	if count > adminExportMaxAccounts {
		problem(w, 413, "export_too_large", "narrow filters to at most 10000 accounts")
		return
	}
	rows, err := tx.QueryContext(r.Context(), `SELECT `+accountColumns+` FROM accounts`+accountListWhere+` ORDER BY created_at DESC,id DESC`, args...)
	if err != nil {
		s.internal(w, err)
		return
	}
	defer rows.Close()
	var buffer bytes.Buffer
	buffer.WriteString("\xef\xbb\xbf")
	writer := csv.NewWriter(&buffer)
	writer.UseCRLF = true
	if err = writer.Write([]string{"id", "username", "domain", "contact_email", "package", "package_version", "runtime", "runtime_version", "lifecycle", "restrictions", "created_at"}); err != nil {
		s.internal(w, err)
		return
	}
	for rows.Next() {
		account, scanErr := scanAccount(rows)
		if scanErr != nil {
			s.internal(w, scanErr)
			return
		}
		record := []string{account.ID, account.Username, account.Hostname, account.Email, account.PlanName, strconv.Itoa(account.PlanVersion), account.Runtime, account.RuntimeVersion, account.Lifecycle, strings.Join(account.Restrictions, ";"), account.CreatedAt.UTC().Format(time.RFC3339)}
		for i := range record {
			record[i] = accountCSVCell(record[i])
		}
		if err = writer.Write(record); err != nil {
			s.internal(w, err)
			return
		}
		writer.Flush()
		if err = writer.Error(); err != nil {
			s.internal(w, err)
			return
		}
		if buffer.Len() > adminExportMaxBytes {
			problem(w, 413, "export_too_large", "narrow filters to reduce CSV size")
			return
		}
	}
	if err = rows.Err(); err != nil {
		s.internal(w, err)
		return
	}
	if err = rows.Close(); err != nil {
		s.internal(w, err)
		return
	}
	writer.Flush()
	if err = tx.Commit(); err != nil {
		s.internal(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="hosting-accounts-`+time.Now().UTC().Format("20060102")+`.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.Itoa(buffer.Len()))
	w.WriteHeader(200)
	_, _ = w.Write(buffer.Bytes())
}
