package control

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

const adminDNSBodyLimit = 65536

// DNS has its own body budget. Shared mutation helpers retain their existing
// limits, and this ledger uses the identical actor/key locks and raw-byte hash.
func (s *Server) dnsMutationTx(w http.ResponseWriter, r *http.Request) (*sql.Tx, string, string) {
	key := r.Header.Get("Idempotency-Key")
	if len(key) < 8 || len(key) > 128 {
		problem(w, 400, "invalid_request", "Idempotency-Key must be 8-128 characters")
		return nil, "", ""
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, adminDNSBodyLimit))
	if err != nil {
		problem(w, 400, "invalid_request", "DNS JSON body must not exceed 65536 bytes")
		return nil, "", ""
	}
	if err = validateAdminDNSJSON(raw); err != nil {
		problem(w, 400, "invalid_json", "one JSON object required, without duplicate fields")
		return nil, "", ""
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	fp := hash(r.Method + " " + r.URL.Path + "\n" + string(raw))
	p := current(r)
	tx, err := s.Store.DB.BeginTx(r.Context(), nil)
	if err != nil {
		s.internal(w, err)
		return nil, "", ""
	}
	fail := func() { tx.Rollback() }
	if _, err = tx.ExecContext(r.Context(), `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, p.ID+":"+key); err != nil {
		fail()
		s.internal(w, err)
		return nil, "", ""
	}
	var previous string
	var status int
	var response []byte
	err = tx.QueryRowContext(r.Context(), `SELECT fingerprint,status,response FROM plan_idempotency WHERE key_id=$1 AND request_key=$2`, p.ID, key).Scan(&previous, &status, &response)
	if err == nil {
		fail()
		if previous != fp {
			problem(w, 409, "idempotency_conflict", "key already used for a different request")
		} else {
			writeJSON(w, status, json.RawMessage(response))
		}
		return nil, "", ""
	}
	if !errors.Is(err, sql.ErrNoRows) {
		fail()
		s.internal(w, err)
		return nil, "", ""
	}
	var used bool
	if err = tx.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM idempotency WHERE key_id=$1 AND request_key=$2)`, p.ID, key).Scan(&used); err != nil {
		fail()
		s.internal(w, err)
		return nil, "", ""
	}
	if used {
		fail()
		problem(w, 409, "idempotency_conflict", "key already used for a different request")
		return nil, "", ""
	}
	return tx, key, fp
}

func decodeAdminDNS(w http.ResponseWriter, r *http.Request, v any) bool {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, adminDNSBodyLimit))
	if err != nil || validateAdminDNSJSON(raw) != nil {
		problem(w, 400, "invalid_json", "DNS JSON object must fit 65536 bytes and contain no duplicate fields")
		return false
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		problem(w, 400, "invalid_json", "invalid DNS JSON body or unknown field")
		return false
	}
	return true
}

func validateAdminDNSJSON(raw []byte) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	token, err := d.Token()
	if err != nil || token != json.Delim('{') {
		return errors.New("object required")
	}
	if err = validateAdminDNSObject(d, 0); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("one object required")
	}
	return nil
}
func validateAdminDNSObject(d *json.Decoder, depth int) error {
	if depth > 16 {
		return errors.New("excess JSON nesting")
	}
	seen := map[string]bool{}
	for d.More() {
		token, err := d.Token()
		key, ok := token.(string)
		if err != nil || !ok {
			return errors.New("invalid object key")
		}
		key = strings.ToLower(key)
		if seen[key] {
			return errors.New("duplicate JSON field")
		}
		seen[key] = true
		if err = validateAdminDNSValue(d, depth+1); err != nil {
			return err
		}
	}
	token, err := d.Token()
	if err != nil || token != json.Delim('}') {
		return errors.New("invalid object")
	}
	return nil
}
func validateAdminDNSValue(d *json.Decoder, depth int) error {
	if depth > 16 {
		return errors.New("excess JSON nesting")
	}
	token, err := d.Token()
	if err != nil {
		return err
	}
	switch token {
	case json.Delim('{'):
		return validateAdminDNSObject(d, depth)
	case json.Delim('['):
		for d.More() {
			if err = validateAdminDNSValue(d, depth+1); err != nil {
				return err
			}
		}
		token, err = d.Token()
		if err != nil || token != json.Delim(']') {
			return errors.New("invalid array")
		}
	}
	return nil
}
