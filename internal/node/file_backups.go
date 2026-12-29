package node

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const fileBackupRoot = "/var/lib/hosting-native-file-backups"

var fileBackupID = regexp.MustCompile(`^fbk_[a-f0-9]{24}$`)
var fileBackupOpID = regexp.MustCompile(`^fbop_[a-f0-9]{24}$`)
var fileBackupAccountID = regexp.MustCompile(`^host_[a-f0-9]{24}$`)
var fileBackupLabel = regexp.MustCompile(`^[a-z][a-z0-9_]{0,23}$`)

type FileBackup struct {
	ID                string    `json:"id"`
	AccountID         string    `json:"account_id"`
	Username          string    `json:"username"`
	Area              string    `json:"area"`
	Label             string    `json:"label"`
	Status            string    `json:"status"`
	SizeBytes         int64     `json:"size_bytes"`
	SHA256            string    `json:"sha256"`
	Entries           int       `json:"entries"`
	UncompressedBytes int64     `json:"uncompressed_bytes"`
	CreatedAt         time.Time `json:"created_at"`
}
type FileBackupRequest struct {
	ID        string `json:"id"`
	AccountID string `json:"account_id"`
	Username  string `json:"username"`
	BackupID  string `json:"backup_id"`
	Area      string `json:"area"`
	Label     string `json:"label"`
}
type FileBackupResult struct {
	OperationID  string     `json:"operation_id"`
	Action       string     `json:"action"`
	Status       string     `json:"status"`
	Backup       FileBackup `json:"backup"`
	RestoredPath string     `json:"restored_path"`
}
type fileBackupOperation struct {
	Fingerprint string           `json:"fingerprint"`
	State       string           `json:"state"`
	Result      FileBackupResult `json:"result"`
}
type fileBackupLedger struct {
	AccountID  string                         `json:"account_id"`
	Username   string                         `json:"username"`
	Records    map[string]FileBackup          `json:"records"`
	Operations map[string]fileBackupOperation `json:"operations"`
}

func fileBackupHash(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func fileBackupFailure() error       { return fileFailure(409, "backup_uncertain") }
func loadFileBackupLedger(root string, q FileBackupRequest) (*fileBackupLedger, error) {
	if err := backupSecureRoot(root); err != nil {
		return nil, err
	}
	l := &fileBackupLedger{AccountID: q.AccountID, Username: q.Username, Records: map[string]FileBackup{}, Operations: map[string]fileBackupOperation{}}
	f, e := backupOpen(filepath.Join(root, q.AccountID+".json"))
	if os.IsNotExist(e) {
		return l, nil
	}
	if e != nil {
		return nil, e
	}
	defer f.Close()
	if info, e := f.Stat(); e != nil || info.Size() > 524288 {
		return nil, ErrOwnershipViolation
	}
	d := json.NewDecoder(f)
	d.DisallowUnknownFields()
	if d.Decode(l) != nil || l.AccountID != q.AccountID || l.Username != q.Username || l.Records == nil || l.Operations == nil || len(l.Records) > 40 || len(l.Operations) > 200 {
		return nil, ErrOwnershipViolation
	}
	for id, b := range l.Records {
		if !fileBackupID.MatchString(id) || b.ID != id || b.AccountID != q.AccountID || b.Username != q.Username || b.SizeBytes < 0 || b.SizeBytes > MaxFileBytes || b.UncompressedBytes < 0 || b.UncompressedBytes > MaxAccountFileBytes || b.Entries < 0 || b.Entries > 1000 || !fileBackupLabel.MatchString(b.Label) || b.Area != "public_html" && b.Area != "app" && b.Area != "private" || b.Status != "ready" && b.Status != "uncertain" && b.Status != "absent" || b.Status == "ready" && (b.SizeBytes == 0 || !fileHashPattern.MatchString(b.SHA256)) {
			return nil, ErrOwnershipViolation
		}
	}
	return l, nil
}
func saveFileBackupLedger(root string, l *fileBackupLedger) error {
	b, e := json.Marshal(l)
	if e != nil {
		return e
	}
	return backupPublish(root, filepath.Join(root, l.AccountID+".json"), b)
}
func fileBackupList(l *fileBackupLedger) map[string]any {
	data := []FileBackup{}
	for _, b := range l.Records {
		data = append(data, b)
	}
	sort.Slice(data, func(i, j int) bool { return data[i].CreatedAt.After(data[j].CreatedAt) })
	return map[string]any{"account_id": l.AccountID, "username": l.Username, "data": data, "limits": map[string]int{"max_backups": 10, "max_records": 40, "max_archive_bytes": MaxFileBytes, "max_uncompressed_bytes": MaxAccountFileBytes, "max_entries": 1000}, "capabilities": map[string]bool{"files_only": true, "restore_to_private": true, "overwrite_restore": false, "download": false}}
}
func (r *Reconciler) fileBackupExecute(ctx context.Context, root, action string, q FileBackupRequest) (any, error) {
	if !fileBackupAccountID.MatchString(q.AccountID) || ValidateUsername(q.Username) != nil || !strings.Contains("|list|create|restore|delete|", "|"+action+"|") {
		return nil, ErrInvalidInput
	}
	if action != "list" && !fileBackupOpID.MatchString(q.ID) {
		return nil, ErrInvalidInput
	}
	if action == "create" && ((!fileBackupLabel.MatchString(q.Label)) || q.Area != "public_html" && q.Area != "app" && q.Area != "private") {
		return nil, ErrInvalidInput
	}
	if (action == "restore" || action == "delete") && !fileBackupID.MatchString(q.BackupID) {
		return nil, ErrInvalidInput
	}
	release, e := r.acquireLock(ctx)
	if e != nil {
		return nil, e
	}
	defer release()
	home, e := ManagedAccountDir(r.cfg.ManagedRoot, q.Username)
	if e != nil {
		return nil, e
	}
	if _, e = ReadAndVerifyOwnershipMarker(home, q.Username); e != nil {
		return nil, e
	}
	if e = r.cfg.Backend.VerifyOwnershipSecurity(home, filepath.Join(home, OwnershipMarkerFile)); e != nil {
		return nil, e
	}
	claim, e := deletionClaimPath(r.cfg.ManagedRoot, q.Username)
	if e != nil {
		return nil, e
	}
	if _, exists, e := EnsureNoSymlink(claim); e != nil || exists {
		return nil, ErrOwnershipViolation
	}
	l, e := loadFileBackupLedger(root, q)
	if e != nil {
		return nil, e
	}
	if action == "list" {
		return fileBackupList(l), nil
	}
	input, _ := json.Marshal(q)
	fp := fileBackupHash(append([]byte(action+"\n"), input...))
	if prior, ok := l.Operations[q.ID]; ok {
		if prior.Fingerprint != fp {
			return nil, ErrOwnershipViolation
		}
		if prior.State != "complete" {
			return nil, fileBackupFailure()
		}
		return prior.Result, nil
	}
	if len(l.Operations) >= 200 {
		return nil, fileFailure(409, "capacity_exhausted")
	}
	if r.cfg.Files == nil {
		return nil, ErrUnsupportedOS
	}
	call := func(req FileRequest) (json.RawMessage, error) {
		req.Username = q.Username
		reply, err := r.cfg.Files.Execute(ctx, req, home)
		if err != nil {
			return nil, err
		}
		if reply.Status != 200 {
			return nil, fileFailure(reply.Status, "backup_file_operation_failed")
		}
		return reply.Body, nil
	}
	var b FileBackup
	if action == "create" {
		present := 0
		for _, b := range l.Records {
			if b.Status != "absent" {
				present++
			}
		}
		if present >= 10 || len(l.Records) >= 40 {
			return nil, fileFailure(409, "capacity_exhausted")
		}
		b = FileBackup{ID: "fbk_" + strings.TrimPrefix(q.ID, "fbop_"), AccountID: q.AccountID, Username: q.Username, Area: q.Area, Label: q.Label, Status: "uncertain", CreatedAt: time.Now().UTC()}
	} else {
		var ok bool
		b, ok = l.Records[q.BackupID]
		if !ok {
			return nil, os.ErrNotExist
		}
		if b.Status != "ready" && !(action == "delete" && b.Status == "uncertain") {
			return nil, fileFailure(409, "backup_not_ready")
		}
	}
	l.Operations[q.ID] = fileBackupOperation{Fingerprint: fp, State: "running"}
	if action == "create" {
		l.Records[b.ID] = b
	}
	if e = saveFileBackupLedger(root, l); e != nil {
		return nil, e
	}
	result := FileBackupResult{OperationID: q.ID, Action: action, Backup: b}
	archivePath := filepath.Join(root, b.ID+".zip")
	if action == "create" {
		raw, err := call(FileRequest{Operation: "backup_export", Area: q.Area})
		if err != nil {
			return nil, err
		}
		// Explicit JSON field tags are used for the helper's public framing.
		var data struct {
			Area    string `json:"area"`
			Content string `json:"content_base64"`
			Hash    string `json:"sha256"`
			Size    int64  `json:"size_bytes"`
			Entries int    `json:"entries"`
			Bytes   int64  `json:"uncompressed_bytes"`
		}
		if json.Unmarshal(raw, &data) != nil || data.Area != q.Area || data.Size < 1 || data.Size > MaxFileBytes || data.Entries < 1 || data.Entries > 1000 || data.Bytes < 0 || data.Bytes > MaxAccountFileBytes || len(data.Content) > base64.StdEncoding.EncodedLen(MaxFileBytes) {
			return nil, ErrOwnershipViolation
		}
		archive, err := base64.StdEncoding.DecodeString(data.Content)
		if err != nil || int64(len(archive)) != data.Size || fileBackupHash(archive) != data.Hash {
			return nil, ErrOwnershipViolation
		}
		if err = backupFreeSpace(root, uint64(len(archive))+1048576); err != nil {
			return nil, err
		}
		if err = backupPublish(root, archivePath, archive); err != nil {
			return nil, err
		}
		b.Status = "ready"
		b.SizeBytes = data.Size
		b.SHA256 = data.Hash
		b.Entries = data.Entries
		b.UncompressedBytes = data.Bytes
		result.Status = "ready"
	} else if action == "delete" {
		f, err := backupOpen(archivePath)
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		if err == nil {
			f.Close()
			if e = os.Remove(archivePath); e != nil {
				return nil, e
			}
		}
		if e = backupSync(root); e != nil {
			return nil, e
		}
		b.Status = "absent"
		b.SizeBytes = 0
		b.SHA256 = ""
		result.Status = "absent"
	} else {
		if r.cfg.Quota != nil {
			if _, err := r.cfg.Quota.Status(ctx, q.Username, home); err != nil {
				return nil, err
			}
		}
		f, err := backupOpen(archivePath)
		if err != nil {
			return nil, err
		}
		archive := make([]byte, b.SizeBytes+1)
		n, err := f.ReadAt(archive, 0)
		f.Close()
		archive = archive[:n]
		if int64(n) != b.SizeBytes || fileBackupHash(archive) != b.SHA256 {
			return nil, ErrOwnershipViolation
		}
		importName := ".backup_import_" + strings.TrimPrefix(q.ID, "fbop_") + ".zip"
		target := "recovered_" + strings.TrimPrefix(q.ID, "fbop_")
		if _, err = call(FileRequest{Operation: "write", Area: "private", Path: importName, ContentBase64: base64.StdEncoding.EncodeToString(archive)}); err != nil {
			return nil, err
		}
		defer func() {
			_, _ = call(FileRequest{Operation: "delete", Area: "private", Path: importName, ExpectedSHA256: b.SHA256})
		}()
		raw, err := call(FileRequest{Operation: "list", Area: "private"})
		if err != nil {
			return nil, err
		}
		var listing struct {
			Data []struct{ Name, Version string }
		}
		if json.Unmarshal(raw, &listing) != nil {
			return nil, ErrOwnershipViolation
		}
		version := ""
		for _, entry := range listing.Data {
			if entry.Name == importName {
				version = entry.Version
			}
		}
		if !fileHashPattern.MatchString(version) {
			return nil, ErrOwnershipViolation
		}
		if _, err = call(FileRequest{Operation: "extract", Area: "private", Path: importName, Destination: target, ExpectedVersion: version}); err != nil {
			return nil, err
		}
		result.Status = "restored"
		result.RestoredPath = "private/" + target
	}
	result.Backup = b
	l.Records[b.ID] = b
	l.Operations[q.ID] = fileBackupOperation{Fingerprint: fp, State: "complete", Result: result}
	if e = saveFileBackupLedger(root, l); e != nil {
		return nil, e
	}
	return result, nil
}
func handleFileBackups(r *Reconciler) http.HandlerFunc {
	return func(w http.ResponseWriter, h *http.Request) {
		var q FileBackupRequest
		if code, e := decodeStrictJSON(w, h, &q); e != nil {
			writeError(w, code, "invalid file backup request")
			return
		}
		ctx, cancel := context.WithTimeout(h.Context(), 35*time.Second)
		defer cancel()
		out, e := r.fileBackupExecute(ctx, fileBackupRoot, h.PathValue("action"), q)
		if e != nil {
			var fe *fileError
			if errors.As(e, &fe) {
				writeError(w, fe.status, fe.code)
			} else {
				writeError(w, 503, "file backup unavailable; retry the same operation")
			}
			return
		}
		writeJSON(w, 200, out)
	}
}

func purgeFileBackupArchives(accountID, username string) error {
	if !fileBackupAccountID.MatchString(accountID) || ValidateUsername(username) != nil {
		return ErrInvalidInput
	}
	if _, e := os.Lstat(fileBackupRoot); os.IsNotExist(e) {
		return nil
	}
	f, err := backupOpen(filepath.Join(fileBackupRoot, accountID+".json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	f.Close()
	l, e := loadFileBackupLedger(fileBackupRoot, FileBackupRequest{AccountID: accountID, Username: username})
	if e != nil {
		return e
	}
	for id, b := range l.Records {
		if b.Status == "absent" {
			continue
		}
		p := filepath.Join(fileBackupRoot, id+".zip")
		if f, e := backupOpen(p); e == nil {
			f.Close()
			if e = os.Remove(p); e != nil {
				return e
			}
		} else if !os.IsNotExist(e) {
			return e
		}
		b.Status = "absent"
		b.SizeBytes = 0
		b.SHA256 = ""
		l.Records[id] = b
	}
	if e = saveFileBackupLedger(fileBackupRoot, l); e != nil {
		return fmt.Errorf("file backup cleanup failed")
	}
	return backupSync(fileBackupRoot)
}
