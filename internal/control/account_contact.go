package control

import (
	"database/sql"
	"errors"
	"net/http"
	"net/mail"
)

func validContactEmail(value string) bool {
	if len(value) == 0 || len(value) > 254 {
		return false
	}
	for _, b := range []byte(value) {
		if b < 33 || b > 126 {
			return false
		}
	}
	address, err := mail.ParseAddress(value)
	return err == nil && address.Address == value && address.Name == ""
}

func (s *Server) updateAccountContact(w http.ResponseWriter, r *http.Request) {
	if s.Role != "admin" || current(r).AccountID != "" {
		problem(w, 403, "forbidden", "global admin credentials required")
		return
	}
	tx, key, fp := s.syncMutationTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	var in struct {
		Email         *string `json:"email"`
		ExpectedEmail *string `json:"expected_email"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Email == nil || in.ExpectedEmail == nil || !validContactEmail(*in.Email) {
		problem(w, 400, "invalid_contact", "email and expected_email are required; email must be a valid ASCII address up to 254 bytes")
		return
	}
	aid := r.PathValue("id")
	var email, lifecycle string
	err := tx.QueryRowContext(r.Context(), `SELECT email,lifecycle FROM accounts WHERE id=$1 FOR UPDATE`, aid).Scan(&email, &lifecycle)
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, 404, "not_found", "hosting not found")
		return
	}
	if err != nil {
		s.internal(w, err)
		return
	}
	switch lifecycle {
	case "ready", "failed":
	default:
		problem(w, 409, "account_unavailable", "contact cannot be edited during provisioning or deletion")
		return
	}
	if email != *in.ExpectedEmail {
		problem(w, 409, "contact_conflict", "contact email changed; refresh before editing")
		return
	}
	if _, err = tx.ExecContext(r.Context(), `UPDATE accounts SET email=$2 WHERE id=$1`, aid, *in.Email); err != nil {
		s.internal(w, err)
		return
	}
	s.finishSyncMutation(w, r, tx, key, fp, "hosting.contact.update", aid, 200, map[string]string{"account_id": aid, "email": *in.Email})
}
