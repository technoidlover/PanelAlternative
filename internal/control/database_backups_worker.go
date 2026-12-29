package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
)

type backupNodeRequest struct {
	Username   string `json:"username"`
	AccountID  string `json:"account_id"`
	Generation int64  `json:"generation"`
	BackupID   string `json:"backup_id"`
	DatabaseID string `json:"database_id"`
	Engine     string `json:"engine"`
	Name       string `json:"name"`
}
type backupNodeResult struct {
	Status    string `json:"status"`
	ID        string `json:"id"`
	Engine    string `json:"engine"`
	SizeBytes int64  `json:"size_bytes"`
	SHA256    string `json:"sha256"`
}

var backupSHA256Pattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func (w *Worker) executeDatabaseBackup(ctx context.Context, j Job, a Account) error {
	in := backupNodeRequest{Username: a.Username, AccountID: a.ID, Generation: j.Generation}
	var targetID *string
	err := w.Store.DB.QueryRowContext(ctx, `SELECT b.id,b.source_database_id,b.engine,d.name,t.target_database_id FROM database_backup_tasks t JOIN hosting_database_backups b ON b.id=t.backup_id AND b.account_id=t.account_id JOIN hosting_databases d ON d.id=b.source_database_id AND d.account_id=b.account_id WHERE t.job_id=$1 AND t.account_id=$2`, j.ID, a.ID).Scan(&in.BackupID, &in.DatabaseID, &in.Engine, &in.Name, &targetID)
	if err != nil {
		return errors.New("backup task unavailable")
	}
	path := "/v1/database-backups/create"
	expected := "ready"
	if j.Operation == "database_backup_delete" {
		path = "/v1/database-backups/delete"
		expected = "absent"
	}
	if j.Operation == "database_restore" {
		if targetID == nil {
			return errors.New("restore target unavailable")
		}
		in.DatabaseID = *targetID
		err = w.Store.DB.QueryRowContext(ctx, `SELECT name FROM hosting_databases WHERE id=$1 AND account_id=$2 AND engine=$3 AND state='present'`, *targetID, a.ID, in.Engine).Scan(&in.Name)
		if err != nil {
			return errors.New("restore target unavailable")
		}
		path = "/v1/database-backups/restore"
		expected = "restored"
	}
	raw, _ := json.Marshal(in)
	req, err := http.NewRequestWithContext(ctx, "POST", "http://agent"+path, bytes.NewReader(raw))
	if err != nil {
		return errors.New("backup node request unavailable")
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := w.Client.Do(req)
	if err != nil {
		return errors.New("backup node unavailable")
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 4097))
	var result backupNodeResult
	if err != nil || response.StatusCode != 200 || len(data) > 4096 || json.Unmarshal(data, &result) != nil || result.Status != expected || result.ID != in.BackupID || result.Engine != in.Engine {
		return errors.New("invalid backup node result")
	}
	if expected == "ready" && (result.SizeBytes < 1 || result.SizeBytes > 67108864 || !backupSHA256Pattern.MatchString(result.SHA256)) {
		return errors.New("invalid backup archive metadata")
	}
	if expected == "absent" && (result.SizeBytes != 0 || result.SHA256 != "") {
		return errors.New("deleted backup retained archive metadata")
	}
	if j.Operation != "database_restore" {
		status := "ready"
		if expected == "absent" {
			status = "absent"
		}
		out, e := w.Store.DB.ExecContext(ctx, `UPDATE hosting_database_backups b SET status=$1,size_bytes=$2,sha256=$3 FROM database_backup_tasks t,jobs j WHERE b.id=t.backup_id AND b.account_id=t.account_id AND t.job_id=j.id AND j.id=$4 AND j.status='running' AND j.attempts=$5`, status, result.SizeBytes, result.SHA256, j.ID, j.Attempts)
		if e != nil {
			return errors.New("backup metadata persistence failed")
		}
		n, e := out.RowsAffected()
		if e != nil || n != 1 {
			return errors.New("backup job lease changed")
		}
	}
	return nil
}
