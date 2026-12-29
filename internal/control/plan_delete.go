package control

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5/pgconn"
)

type planDeleteInput struct {
	ExpectedVersion int
	ConfirmName     string
}

// Keep the original bytes for the shared exact-request idempotency fingerprint.
// Token decoding also rejects duplicate keys and differently cased field names.
func decodePlanDelete(w http.ResponseWriter, r *http.Request) (planDeleteInput, bool) {
	var in planDeleteInput
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16384))
	if err != nil {
		problem(w, 400, "invalid_json", "invalid or oversized JSON body")
		return in, false
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	d := json.NewDecoder(bytes.NewReader(raw))
	token, err := d.Token()
	valid := err == nil && token == json.Delim('{')
	seen := map[string]bool{}
	for valid && d.More() {
		token, err = d.Token()
		key, ok := token.(string)
		if err != nil || !ok || seen[key] {
			valid = false
			break
		}
		seen[key] = true
		switch key {
		case "expected_version":
			err = d.Decode(&in.ExpectedVersion)
		case "confirm_name":
			err = d.Decode(&in.ConfirmName)
		default:
			valid = false
		}
		valid = valid && err == nil
	}
	if valid {
		token, err = d.Token()
		valid = err == nil && token == json.Delim('}') && len(seen) == 2
	}
	if valid {
		valid = d.Decode(new(any)) == io.EOF
	}
	if !valid {
		problem(w, 400, "invalid_json", "exactly expected_version and confirm_name are required once")
		return in, false
	}
	if in.ExpectedVersion < 1 || in.ExpectedVersion > 2147483647 || in.ConfirmName != r.PathValue("name") {
		problem(w, 400, "invalid_plan", "positive expected_version and exact confirm_name are required")
		return in, false
	}
	return in, true
}

// Delete only the catalog entry. Immutable revision history and all audit/replay
// records remain intact; the retained v1 snapshot reserves the deleted name.
func (s *Server) deletePlan(w http.ResponseWriter, r *http.Request) {
	if s.Role != "admin" || current(r).AccountID != "" {
		problem(w, 403, "forbidden", "global admin credentials required")
		return
	}
	if r.Method != http.MethodDelete {
		w.Header().Set("Allow", http.MethodDelete)
		problem(w, 405, "method_not_allowed", "DELETE required")
		return
	}
	name := r.PathValue("name")
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		problem(w, 400, "invalid_query", "query parameters are not accepted")
		return
	}
	if !planNamePattern.MatchString(name) {
		problem(w, 400, "invalid_plan", "invalid plan name")
		return
	}
	in, ok := decodePlanDelete(w, r)
	if !ok {
		return
	}
	tx, key, fp := s.syncMutationTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	// Match create/publish/availability lock order before taking a catalog row lock.
	if _, err := tx.ExecContext(r.Context(), `SELECT pg_advisory_xact_lock(20872084)`); err != nil {
		s.internal(w, err)
		return
	}
	var version int
	var active bool
	err := tx.QueryRowContext(r.Context(), `SELECT version,active FROM plans WHERE name=$1 FOR UPDATE`, name).Scan(&version, &active)
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, 404, "not_found", "plan not found")
		return
	}
	if err != nil {
		s.internal(w, err)
		return
	}
	if in.ExpectedVersion != version {
		problem(w, 409, "version_conflict", "catalog version changed; refresh before retrying")
		return
	}
	var referenced bool
	if err = tx.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM accounts WHERE plan_name=$1)`, name).Scan(&referenced); err != nil {
		s.internal(w, err)
		return
	}
	if referenced {
		problem(w, 409, "plan_in_use", "plan is referenced by an account, including retained deleted accounts")
		return
	}
	if active {
		var others bool
		if err = tx.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM plans WHERE active AND name<>$1)`, name).Scan(&others); err != nil {
			s.internal(w, err)
			return
		}
		if !others {
			problem(w, 409, "last_active_plan", "the last active plan cannot be deleted")
			return
		}
	}
	if _, err = tx.ExecContext(r.Context(), `DELETE FROM plans WHERE name=$1`, name); err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23503" {
			problem(w, 409, "plan_in_use", "plan is still referenced")
			return
		}
		s.mutationError(w, err)
		return
	}
	s.finishSyncMutation(w, r, tx, key, fp, "plan.delete:"+name+":v"+strconv.Itoa(version), "", 200, struct {
		Name    string `json:"name"`
		Deleted bool   `json:"deleted"`
		Version int    `json:"version"`
	}{name, true, version})
}
