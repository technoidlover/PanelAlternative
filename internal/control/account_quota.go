package control

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
)

type accountQuotaInput struct {
	ExpectedRevision int64
	DiskBytes        *int64
}

func decodeAccountQuota(w http.ResponseWriter, r *http.Request) (accountQuotaInput, bool) {
	in := accountQuotaInput{ExpectedRevision: -1}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
	token, err := d.Token()
	valid := err == nil && token == json.Delim('{')
	seen := map[string]bool{}
	for valid && d.More() {
		token, err = d.Token()
		field, ok := token.(string)
		if err != nil || !ok || seen[field] {
			valid = false
			break
		}
		seen[field] = true
		switch field {
		case "expected_revision":
			err = d.Decode(&in.ExpectedRevision)
		case "disk_bytes":
			err = d.Decode(&in.DiskBytes)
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
		problem(w, 400, "invalid_json", "exactly expected_revision and disk_bytes are required once")
		return in, false
	}
	if in.ExpectedRevision < 0 || (in.DiskBytes != nil && *in.DiskBytes != 0 && (*in.DiskBytes < 8388608 || *in.DiskBytes > 8589934592 || *in.DiskBytes%1024 != 0)) {
		problem(w, 400, "invalid_quota", "expected_revision must be nonnegative; disk_bytes must be null, 0 (unlimited), or 8 MiB–8 GiB in multiples of 1024")
		return in, false
	}
	return in, true
}

func (s *Server) setAccountQuota(w http.ResponseWriter, r *http.Request) {
	if s.Role != "admin" || current(r).AccountID != "" || !hasScope(current(r).Scopes, "hosting.quota") {
		problem(w, 403, "forbidden", "global admin credentials with hosting.quota required")
		return
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		problem(w, 400, "invalid_query", "query parameters are not accepted")
		return
	}
	tx, key, fp := s.mutationTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	in, ok := decodeAccountQuota(w, r)
	if !ok {
		return
	}
	aid := r.PathValue("id")
	a, err := scanAccount(tx.QueryRowContext(r.Context(), `SELECT `+accountColumns+` FROM accounts WHERE id=$1 FOR UPDATE`, aid))
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, 404, "not_found", "hosting not found")
		return
	}
	if err != nil {
		s.internal(w, err)
		return
	}
	if err = ensureIdle(r.Context(), tx, a); err != nil {
		s.mutationError(w, err)
		return
	}
	if a.Lifecycle != "ready" && a.Lifecycle != "failed" {
		problem(w, 409, "conflict", "hosting is not mutable")
		return
	}
	if in.ExpectedRevision != a.QuotaRevision {
		problem(w, 409, "revision_conflict", "quota revision changed; refresh before retrying")
		return
	}
	if a.QuotaRevision == math.MaxInt64 {
		problem(w, 409, "revision_exhausted", "quota revision limit reached")
		return
	}
	// No runtime/capability probe: this is desired quota, applied by the normal job.
	if _, err = tx.ExecContext(r.Context(), `UPDATE accounts SET disk_quota_override_bytes=$2,quota_revision=quota_revision+1,lifecycle='provisioning' WHERE id=$1`, aid, in.DiskBytes); err != nil {
		s.mutationError(w, err)
		return
	}
	job, err := enqueue(r.Context(), tx, aid, "apply")
	if err != nil {
		s.mutationError(w, err)
		return
	}
	s.finishMutation(w, r, tx, key, fp, job, aid, "hosting.quota")
}
