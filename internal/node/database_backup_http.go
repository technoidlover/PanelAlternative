package node

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
)

func handleDatabaseBackups(r *Reconciler) http.HandlerFunc {
	return func(w http.ResponseWriter, h *http.Request) {
		if h.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			writeError(w, 405, "method not allowed")
			return
		}
		op := strings.TrimPrefix(h.URL.Path, "/v1/database-backups/")
		if op != "create" && op != "restore" && op != "delete" {
			writeError(w, 404, "not found")
			return
		}
		var q DatabaseBackupRequest
		if code, err := decodeStrictJSON(w, h, &q); err != nil {
			writeError(w, code, "invalid database backup request")
			return
		}
		ctx, cancel := context.WithTimeout(h.Context(), DefaultMutationTimeout)
		defer cancel()
		result, err := r.DatabaseBackup(ctx, op, q)
		if err != nil {
			code, _ := mapReconcileError(err)
			writeError(w, code, "database backup operation failed")
			return
		}
		writeJSON(w, 200, result)
	}
}
func (r *Reconciler) DatabaseBackup(ctx context.Context, op string, q DatabaseBackupRequest) (DatabaseBackupResult, error) {
	var zero DatabaseBackupResult
	if validateBackupRequest(q) != nil {
		return zero, ErrInvalidInput
	}
	release, err := r.acquireLock(ctx)
	if err != nil {
		return zero, err
	}
	defer release()
	if r.cfg.DatabaseBackups == nil {
		return zero, errBackup
	}
	account, err := ManagedAccountDir(r.cfg.ManagedRoot, q.Username)
	if err != nil {
		return zero, err
	}
	if _, err = ReadAndVerifyOwnershipMarker(account, q.Username); err != nil {
		return zero, err
	}
	if err = r.cfg.Backend.VerifyOwnershipSecurity(account, filepath.Join(account, OwnershipMarkerFile)); err != nil {
		return zero, err
	}
	claim, err := deletionClaimPath(r.cfg.ManagedRoot, q.Username)
	if err != nil {
		return zero, err
	}
	if _, exists, e := EnsureNoSymlink(claim); e != nil {
		return zero, e
	} else if exists {
		return zero, ErrOwnershipViolation
	}
	return r.cfg.DatabaseBackups.Execute(ctx, op, q)
}
