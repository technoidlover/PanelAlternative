package control

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"time"
)

func init() { knownScopes["server.processes.kill"] = true }

var adminProcessBootID = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)
var adminProcessOperationID = regexp.MustCompile(`^prc_[a-f0-9]{32}$`)

type adminProcessInput struct {
	PID            int    `json:"pid"`
	StartTimeTicks uint64 `json:"start_time_ticks"`
	BootID         string `json:"boot_id"`
	Signal         string `json:"signal"`
	Confirmation   string `json:"confirmation"`
}
type adminProcessRPC struct {
	adminProcessInput
	ID        string `json:"id"`
	Mode      string `json:"mode"`
	UID       uint32 `json:"uid,omitempty"`
	Username  string `json:"username,omitempty"`
	AccountID string `json:"account_id,omitempty"`
}
type adminProcessAction struct {
	OperationID    string `json:"operation_id"`
	PID            int    `json:"pid"`
	StartTimeTicks uint64 `json:"start_time_ticks"`
	BootID         string `json:"boot_id"`
	Signal         string `json:"signal"`
	UID            uint32 `json:"uid"`
	Username       string `json:"username"`
	AccountID      string `json:"account_id,omitempty"`
	Status         string `json:"status"`
	Code           string `json:"code,omitempty"`
}
type adminProcessFailure struct {
	status int
	code   string
}

func (e *adminProcessFailure) Error() string { return e.code }
func processAPIError(w http.ResponseWriter, e error) {
	var failure *adminProcessFailure
	if errors.As(e, &failure) {
		problem(w, failure.status, failure.code, "process action rejected: "+failure.code)
	} else {
		problem(w, 503, "process_action_unavailable", "process action unavailable; retry with the same Idempotency-Key")
	}
}
func decodeAdminProcess(w http.ResponseWriter, r *http.Request) (adminProcessInput, []byte, bool) {
	var in adminProcessInput
	raw, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	if e != nil {
		problem(w, 400, "invalid_request", "invalid process action body")
		return in, nil, false
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	token, e := d.Token()
	valid := e == nil && token == json.Delim('{')
	seen := map[string]bool{}
	for valid && d.More() {
		key, e := d.Token()
		name, ok := key.(string)
		if e != nil || !ok || seen[name] {
			valid = false
			break
		}
		seen[name] = true
		switch name {
		case "pid", "start_time_ticks", "boot_id", "signal", "confirmation":
		default:
			valid = false
		}
		if d.Decode(new(json.RawMessage)) != nil {
			valid = false
		}
	}
	if valid {
		token, e = d.Token()
		valid = e == nil && token == json.Delim('}') && len(seen) == 5 && d.Decode(new(any)) == io.EOF
	}
	if !valid || json.Unmarshal(raw, &in) != nil || in.PID <= 1 || in.PID > 2147483647 || in.StartTimeTicks == 0 || in.StartTimeTicks > 9007199254740991 || !adminProcessBootID.MatchString(in.BootID) || (in.Signal != "TERM" && in.Signal != "KILL") || in.Confirmation != strconv.Itoa(in.PID) {
		problem(w, 400, "invalid_request", "PID identity, TERM/KILL and exact PID confirmation required")
		return in, nil, false
	}
	return in, raw, true
}
func (s *Server) processAgent(ctx context.Context, in adminProcessRPC) (adminProcessAction, error) {
	var result adminProcessAction
	if s.AgentClient == nil {
		return result, &adminProcessFailure{503, "agent_unavailable"}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	body, _ := json.Marshal(in)
	req, e := http.NewRequestWithContext(ctx, "POST", "http://agent/v1/process-actions", bytes.NewReader(body))
	if e != nil {
		return result, e
	}
	req.Header.Set("Content-Type", "application/json")
	response, e := s.AgentClient.Do(req)
	if e != nil {
		return result, e
	}
	defer response.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(response.Body, 8193))
	if e != nil || len(raw) > 8192 {
		return result, &adminProcessFailure{503, "invalid_native_response"}
	}
	if response.StatusCode != 200 {
		var v struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(raw, &v)
		allowed := map[string]int{"protected_process": 403, "unmanaged_process": 403, "untrusted_registry": 403, "account_deleting": 403, "process_access_denied": 403, "process_identity_changed": 409, "boot_identity_changed": 409, "operation_conflict": 409, "process_gone": 410, "pidfd_unavailable": 501, "agent_busy": 503, "registry_unavailable": 503, "journal_unavailable": 503, "journal_invalid": 503, "process_metadata_unavailable": 503}
		if allowed[v.Code] == response.StatusCode {
			return result, &adminProcessFailure{response.StatusCode, v.Code}
		}
		return result, &adminProcessFailure{503, "invalid_native_response"}
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&result) != nil || d.Decode(new(any)) != io.EOF || result.OperationID != in.ID || result.PID != in.PID || result.StartTimeTicks != in.StartTimeTicks || result.BootID != in.BootID || result.Signal != in.Signal || result.UID < 1000 || !usernamePattern.MatchString(result.Username) {
		return result, &adminProcessFailure{503, "invalid_native_response"}
	}
	if in.Mode == "inspect" {
		if result.Status != "eligible" || result.AccountID != "" {
			return result, &adminProcessFailure{503, "invalid_native_response"}
		}
	} else if (result.Status != "signal_delivered" && result.Status != "rejected" && result.Status != "uncertain") || result.UID != in.UID || result.Username != in.Username || result.AccountID != in.AccountID {
		return result, &adminProcessFailure{503, "invalid_native_response"}
	}
	if in.Mode == "signal" {
		codes := map[string]bool{"": true, "outcome_uncertain": true, "signal_rejected": true, "process_gone": true, "pidfd_unavailable": true, "process_identity_changed": true, "boot_identity_changed": true, "protected_process": true, "unmanaged_process": true, "untrusted_registry": true, "account_deleting": true, "registry_unavailable": true, "process_metadata_unavailable": true}
		if !codes[result.Code] || (result.Status == "signal_delivered" && result.Code != "") {
			return result, &adminProcessFailure{503, "invalid_native_response"}
		}
	}
	return result, nil
}

// POST /api/v1/admin/process-actions. Parent retains the normal authorize/CSRF
// middleware and require("server.processes.kill", s.createAdminProcessAction).
// Acceptance plus audit commit BEFORE any native signal; no new schema required.
// A pending acceptance is resumed only by replaying the exact same request/key.
func (s *Server) createAdminProcessAction(w http.ResponseWriter, r *http.Request) {
	p := current(r)
	if s.Role != "admin" || p.AccountID != "" || !hasScope(p.Scopes, "server.processes.kill") {
		problem(w, 403, "forbidden", "global server.processes.kill required")
		return
	}
	if r.Method != "POST" {
		w.Header().Set("Allow", "POST")
		problem(w, 405, "method_not_allowed", "POST required")
		return
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		problem(w, 400, "invalid_query", "query parameters are not accepted")
		return
	}
	if p.Browser && (!sameOrigin(r) || !validCSRF(p.CSRFToken, r.Header.Get("X-CSRF-Token"))) {
		problem(w, 403, "csrf_failed", "same-origin request and CSRF required")
		return
	}
	in, raw, ok := decodeAdminProcess(w, r)
	if !ok {
		return
	}
	key := r.Header.Get("Idempotency-Key")
	if len(key) < 8 || len(key) > 128 {
		problem(w, 400, "invalid_request", "Idempotency-Key must be 8-128 characters")
		return
	}
	fingerprint := hash(r.Method + " " + r.URL.Path + "\n" + string(raw))
	tx, e := s.Store.DB.BeginTx(r.Context(), nil)
	if e != nil {
		s.internal(w, e)
		return
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(r.Context(), `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, p.ID+":"+key); e != nil {
		s.internal(w, e)
		return
	}
	var prior string
	var cached []byte
	var httpStatus int
	var record adminProcessAction
	e = tx.QueryRowContext(r.Context(), `SELECT fingerprint,status,response FROM plan_idempotency WHERE key_id=$1 AND request_key=$2`, p.ID, key).Scan(&prior, &httpStatus, &cached)
	if e == nil {
		if prior != fingerprint {
			problem(w, 409, "idempotency_conflict", "key already used for another request")
			return
		}
		if json.Unmarshal(cached, &record) != nil || !adminProcessOperationID.MatchString(record.OperationID) || record.PID != in.PID || record.StartTimeTicks != in.StartTimeTicks || record.BootID != in.BootID || record.Signal != in.Signal {
			s.internal(w, errors.New("invalid process acceptance record"))
			return
		}
		if record.Status != "accepted" {
			tx.Rollback()
			writeJSON(w, httpStatus, record)
			return
		}
	} else if errors.Is(e, sql.ErrNoRows) {
		var used bool
		if e = tx.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM idempotency WHERE key_id=$1 AND request_key=$2)`, p.ID, key).Scan(&used); e != nil {
			s.internal(w, e)
			return
		}
		if used {
			problem(w, 409, "idempotency_conflict", "key already used for another mutation")
			return
		}
		oid := "prc_" + hash(p.ID + "\n" + key + "\n" + fingerprint)[:32]
		record, e = s.processAgent(r.Context(), adminProcessRPC{adminProcessInput: in, ID: oid, Mode: "inspect"})
		if e != nil {
			processAPIError(w, e)
			return
		}
		var lifecycle string
		e = tx.QueryRowContext(r.Context(), `SELECT id,lifecycle FROM accounts WHERE username=$1 FOR SHARE`, record.Username).Scan(&record.AccountID, &lifecycle)
		if errors.Is(e, sql.ErrNoRows) {
			problem(w, 403, "unmanaged_process", "target is not a registered hosting account")
			return
		}
		if e != nil {
			s.internal(w, e)
			return
		}
		if lifecycle != "ready" && lifecycle != "failed" {
			problem(w, 409, "account_unavailable", "hosting is not mutable")
			return
		}
		record.Status = "accepted"
		record.Code = ""
		encoded, _ := json.Marshal(record)
		_, e = tx.ExecContext(r.Context(), `INSERT INTO plan_idempotency(key_id,request_key,fingerprint,status,response) VALUES($1,$2,$3,202,$4)`, p.ID, key, fingerprint, encoded)
		if e == nil {
			e = s.Store.audit(r.Context(), tx, p.ID, "process.signal.accept:"+oid+":"+in.Signal+":"+strconv.Itoa(in.PID), record.AccountID, w.Header().Get("X-Request-ID"))
		}
		if e != nil {
			s.internal(w, e)
			return
		}
	} else {
		s.internal(w, e)
		return
	}
	if e = tx.Commit(); e != nil {
		s.internal(w, e)
		return
	}
	// The durable native ID is reused on transport ambiguity, even if the PID is
	// now gone/recycled. Native replay is checked before opening a fresh pidfd.
	result, e := s.processAgent(r.Context(), adminProcessRPC{adminProcessInput: in, ID: record.OperationID, Mode: "signal", UID: record.UID, Username: record.Username, AccountID: record.AccountID})
	if e != nil {
		var failure *adminProcessFailure
		if errors.As(e, &failure) && failure.status < 500 {
			result = record
			result.Status = "rejected"
			result.Code = failure.code
			httpStatus = failure.status
		} else {
			writeJSON(w, 202, record)
			return
		}
	} else {
		httpStatus = 200
	}
	// A failed result/audit commit leaves acceptance resumable, never a false
	// completed result. The native journal prevents a second signal on replay.
	finish, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	final, e := s.Store.DB.BeginTx(finish, nil)
	if e != nil {
		writeJSON(w, 202, record)
		return
	}
	defer final.Rollback()
	_, e = final.ExecContext(finish, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, p.ID+":"+key)
	if e == nil {
		var stored []byte
		var storedStatus int
		e = final.QueryRowContext(finish, `SELECT status,response FROM plan_idempotency WHERE key_id=$1 AND request_key=$2 FOR UPDATE`, p.ID, key).Scan(&storedStatus, &stored)
		var existing adminProcessAction
		if e == nil {
			e = json.Unmarshal(stored, &existing)
		}
		if e == nil && existing.Status != "accepted" {
			final.Rollback()
			writeJSON(w, storedStatus, existing)
			return
		}
	}
	encoded, _ := json.Marshal(result)
	if e == nil {
		_, e = final.ExecContext(finish, `UPDATE plan_idempotency SET status=$3,response=$4 WHERE key_id=$1 AND request_key=$2 AND fingerprint=$5`, p.ID, key, httpStatus, encoded, fingerprint)
	}
	if e == nil {
		e = s.Store.audit(finish, final, p.ID, "process.signal.result:"+record.OperationID+":"+result.Status, record.AccountID, w.Header().Get("X-Request-ID"))
	}
	if e == nil {
		e = final.Commit()
	}
	if e != nil {
		writeJSON(w, 202, record)
		return
	}
	writeJSON(w, httpStatus, result)
}
