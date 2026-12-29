package control

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

// The existing catalog response ledger also serves synchronous resource mutations.
func (s *Server) syncMutationTx(w http.ResponseWriter, r *http.Request) (*sql.Tx, string, string) {
	return s.syncMutationTxMode(w, r, false)
}
func (s *Server) syncMutationTxMode(w http.ResponseWriter, r *http.Request, sensitive bool) (*sql.Tx, string, string) {
	key := r.Header.Get("Idempotency-Key")
	if len(key) < 8 || len(key) > 128 {
		problem(w, 400, "invalid_request", "Idempotency-Key must be 8-128 characters")
		return nil, "", ""
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16384))
	if err != nil {
		problem(w, 400, "invalid_request", "body too large")
		return nil, "", ""
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	fp := hash(r.Method + " " + r.URL.Path + "\n" + string(raw))
	if sensitive {
		credential := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if r.Header.Get("Authorization") == "" {
			if c, e := r.Cookie(cookieName(s.Role)); e == nil {
				credential = c.Value
			}
		}
		if credential == "" {
			problem(w, 401, "unauthorized", "authenticated credential required")
			return nil, "", ""
		}
		mac := hmac.New(sha256.New, []byte(credential))
		mac.Write([]byte(r.Method + " " + r.URL.Path + "\n"))
		mac.Write(raw)
		fp = "hmac-sha256:" + hex.EncodeToString(mac.Sum(nil))
	}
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

func (s *Server) finishSyncMutation(w http.ResponseWriter, r *http.Request, tx *sql.Tx, key, fp, action, aid string, status int, value any) {
	response, err := json.Marshal(value)
	if err == nil {
		err = tx.QueryRowContext(r.Context(), `INSERT INTO plan_idempotency(key_id,request_key,fingerprint,status,response) VALUES($1,$2,$3,$4,$5) RETURNING response`, current(r).ID, key, fp, status, response).Scan(&response)
	}
	if err == nil {
		err = s.Store.audit(r.Context(), tx, current(r).ID, action, aid, w.Header().Get("X-Request-ID"))
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		s.mutationError(w, err)
		return
	}
	writeJSON(w, status, json.RawMessage(response))
}
