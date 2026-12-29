package control

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"hostingnative/internal/node"
)

func init() { knownScopes["backups.manage"] = true }

var adminFileBackupID = regexp.MustCompile(`^fbk_[a-f0-9]{24}$`)
var adminFileBackupOperationID = regexp.MustCompile(`^fbop_[a-f0-9]{24}$`)

func (s *Server) adminFileBackups(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	p := current(r)
	if s.Role != "admin" || p.AccountID != "" || !hasScope(p.Scopes, "hosting.read") || r.Method != "GET" && !hasScope(p.Scopes, "backups.manage") {
		problem(w, 403, "forbidden", "global hosting.read and backups.manage required")
		return
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		problem(w, 400, "invalid_query", "query not accepted")
		return
	}
	aid := r.PathValue("id")
	if r.Method == "GET" {
		a, e := s.Store.account(r.Context(), aid)
		if errors.Is(e, sql.ErrNoRows) || e == nil && a.Lifecycle == "deleted" {
			problem(w, 404, "not_found", "hosting not found")
			return
		}
		if e != nil {
			s.internal(w, e)
			return
		}
		out, e := s.fileBackupRPC(r.Context(), "list", node.FileBackupRequest{AccountID: a.ID, Username: a.Username})
		if e != nil {
			problem(w, 503, "backup_unavailable", "native backup list unavailable")
			return
		}
		writeJSON(w, 200, json.RawMessage(out))
		return
	}
	tx, key, fp := s.syncMutationTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	var input struct {
		Area         string `json:"area"`
		Label        string `json:"label"`
		Confirmation string `json:"confirmation"`
	}
	if !decode(w, r, &input) {
		return
	}
	a, e := scanAccount(tx.QueryRowContext(r.Context(), `SELECT `+accountColumns+` FROM accounts WHERE id=$1 FOR UPDATE`, aid))
	if errors.Is(e, sql.ErrNoRows) || e == nil && a.Lifecycle == "deleted" {
		problem(w, 404, "not_found", "hosting not found")
		return
	}
	if e != nil {
		s.internal(w, e)
		return
	}
	if e = ensureIdle(r.Context(), tx, a); e != nil {
		s.mutationError(w, e)
		return
	}
	if a.Lifecycle != "ready" || input.Confirmation != a.Username {
		problem(w, 409, "confirmation_required", "ready account and exact username confirmation required")
		return
	}
	action := "create"
	bid := r.PathValue("backup_id")
	if bid != "" {
		if !adminFileBackupID.MatchString(bid) {
			problem(w, 400, "invalid_backup", "invalid backup id")
			return
		}
		action = "restore"
		if r.Method == "DELETE" {
			action = "delete"
		}
		if input.Area != "" || input.Label != "" {
			problem(w, 400, "invalid_backup", "only confirmation accepted")
			return
		}
	} else if r.Method != "POST" || !databaseLabel.MatchString(input.Label) || input.Area != "public_html" && input.Area != "app" && input.Area != "private" {
		problem(w, 400, "invalid_backup", "valid label and file area required")
		return
	}
	sum := sha256.Sum256([]byte("file-backup\n" + p.ID + "\n" + key + "\n" + fp))
	oid := "fbop_" + hex.EncodeToString(sum[:])[:24]
	q := node.FileBackupRequest{ID: oid, AccountID: a.ID, Username: a.Username, Area: input.Area, Label: input.Label, BackupID: bid}
	raw, e := s.fileBackupRPC(r.Context(), action, q)
	if e != nil {
		problem(w, 503, "backup_unavailable", "native backup action not confirmed; retry with same Idempotency-Key")
		return
	}
	var result node.FileBackupResult
	if json.Unmarshal(raw, &result) != nil || result.OperationID != oid || result.Action != action || result.Backup.AccountID != a.ID || result.Backup.Username != a.Username || !adminFileBackupID.MatchString(result.Backup.ID) || action != "create" && result.Backup.ID != bid {
		problem(w, 503, "invalid_response", "backup receipt identity mismatch")
		return
	}
	valid := action == "create" && result.Status == "ready" && result.Backup.Status == "ready" && result.Backup.SizeBytes > 0 && result.Backup.SizeBytes <= 8388608 && backupSHA256Pattern.MatchString(result.Backup.SHA256) && result.RestoredPath == "" || action == "restore" && result.Status == "restored" && result.Backup.Status == "ready" && result.RestoredPath == "private/recovered_"+strings.TrimPrefix(oid, "fbop_") || action == "delete" && result.Status == "absent" && result.Backup.Status == "absent" && result.Backup.SizeBytes == 0 && result.Backup.SHA256 == "" && result.RestoredPath == ""
	if action == "create" && (result.Backup.ID != "fbk_"+strings.TrimPrefix(oid, "fbop_") || result.Backup.Area != input.Area || result.Backup.Label != input.Label) {
		valid = false
	}
	if result.Backup.Entries < 1 || result.Backup.Entries > 1000 || result.Backup.UncompressedBytes < 0 || result.Backup.UncompressedBytes > 33554432 || result.Backup.CreatedAt.IsZero() {
		valid = false
	}
	if !valid {
		problem(w, 503, "invalid_response", "native backup result not confirmed")
		return
	}
	s.finishSyncMutation(w, r, tx, key, fp, "hosting.file_backup."+action, a.ID, 200, result)
}

func (s *Server) fileBackupRPC(ctx context.Context, action string, q node.FileBackupRequest) ([]byte, error) {
	if s.AgentClient == nil {
		return nil, errors.New("agent unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	b, _ := json.Marshal(q)
	req, _ := http.NewRequestWithContext(ctx, "POST", "http://agent/v1/file-backups/"+action, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	res, e := s.AgentClient.Do(req)
	if e != nil {
		return nil, e
	}
	defer res.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(res.Body, 131073))
	if e != nil || res.StatusCode != 200 || len(raw) > 131072 || !json.Valid(raw) {
		return nil, errors.New("invalid native backup response")
	}
	if action == "list" {
		var out struct {
			AccountID string            `json:"account_id"`
			Username  string            `json:"username"`
			Data      []node.FileBackup `json:"data"`
		}
		if json.Unmarshal(raw, &out) != nil || out.AccountID != q.AccountID || out.Username != q.Username || out.Data == nil || len(out.Data) > 40 {
			return nil, errors.New("invalid backup inventory")
		}
		for _, b := range out.Data {
			if b.AccountID != q.AccountID || b.Username != q.Username || !adminFileBackupID.MatchString(b.ID) {
				return nil, errors.New("invalid backup owner")
			}
		}
	}
	return raw, nil
}
