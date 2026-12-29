package control

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"
)

type DatabaseBackup struct {
	ID                 string    `json:"id"`
	SourceDatabaseID   string    `json:"source_database_id"`
	Engine             string    `json:"engine"`
	SourceDatabaseName string    `json:"source_database_name"`
	Label              string    `json:"label"`
	Status             string    `json:"status"`
	SizeBytes          int64     `json:"size_bytes"`
	SHA256             string    `json:"sha256"`
	CreatedAt          time.Time `json:"created_at"`
}

const backupColumns = `id,source_database_id,engine,source_database_name,label,status,size_bytes,sha256,created_at`

func scanDatabaseBackup(row scanner) (DatabaseBackup, error) {
	var b DatabaseBackup
	err := row.Scan(&b.ID, &b.SourceDatabaseID, &b.Engine, &b.SourceDatabaseName, &b.Label, &b.Status, &b.SizeBytes, &b.SHA256, &b.CreatedAt)
	return b, err
}
func (s *Store) hostingDatabaseBackups(ctx context.Context, aid string) ([]DatabaseBackup, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+backupColumns+` FROM hosting_database_backups WHERE account_id=$1 ORDER BY created_at,id`, aid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []DatabaseBackup{}
	for rows.Next() {
		b, e := scanDatabaseBackup(rows)
		if e != nil {
			return nil, e
		}
		list = append(list, b)
	}
	return list, rows.Err()
}
func (s *Server) databaseBackups(w http.ResponseWriter, r *http.Request) {
	aid := r.PathValue("id")
	if !canAccount(current(r), aid) {
		problem(w, 404, "not_found", "hosting not found")
		return
	}
	a, err := s.Store.account(r.Context(), aid)
	if errors.Is(err, sql.ErrNoRows) || err == nil && a.Lifecycle == "deleted" {
		problem(w, 404, "not_found", "hosting not found")
		return
	}
	if err != nil {
		s.internal(w, err)
		return
	}
	list, err := s.Store.hostingDatabaseBackups(r.Context(), aid)
	if err != nil {
		s.internal(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": list, "limits": map[string]int{"max_present": 10, "max_records": 40, "max_archive_bytes": 67108864}, "capabilities": map[string]bool{"postgresql": true, "mariadb": true, "local_only": true, "restore_to_new_database": true, "overwrite_restore": false, "download": false}})
}

func (s *Server) mutateDatabaseBackup(w http.ResponseWriter, r *http.Request) {
	if current(r).AccountID != "" {
		problem(w, 403, "forbidden", "global credentials required")
		return
	}
	tx, key, fp := s.mutationTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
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
		problem(w, 409, "conflict", "hosting must be ready or failed for backup maintenance")
		return
	}
	bid := r.PathValue("backup_id")
	op := "database_backup"
	action := "database_backup.create"
	var targetID any
	if r.Method == http.MethodDelete {
		b, e := scanDatabaseBackup(tx.QueryRowContext(r.Context(), `SELECT `+backupColumns+` FROM hosting_database_backups WHERE id=$1 AND account_id=$2 FOR UPDATE`, bid, aid))
		if errors.Is(e, sql.ErrNoRows) {
			problem(w, 404, "not_found", "backup not found")
			return
		}
		if e != nil {
			s.internal(w, e)
			return
		}
		if b.Status != "ready" && b.Status != "failed" {
			problem(w, 409, "conflict", "backup must be ready or failed to delete")
			return
		}
		if _, err = tx.ExecContext(r.Context(), `UPDATE hosting_database_backups SET status='deleting' WHERE id=$1`, bid); err != nil {
			s.internal(w, err)
			return
		}
		op = "database_backup_delete"
		action = "database_backup.delete"
	} else {
		if a.Lifecycle != "ready" || len(a.Restrictions) > 0 {
			problem(w, 409, "conflict", "hosting must be ready and unrestricted")
			return
		}
		if bid == "" {
			var in struct {
				DatabaseID string `json:"database_id"`
				Label      string `json:"label"`
			}
			if !decode(w, r, &in) {
				return
			}
			if !databaseLabel.MatchString(in.Label) {
				problem(w, 400, "invalid_backup", "label must match [a-z][a-z0-9_]{0,23}")
				return
			}
			var engine, name, state string
			err = tx.QueryRowContext(r.Context(), `SELECT engine,database_name,state FROM hosting_databases WHERE account_id=$1 AND id=$2 FOR UPDATE`, aid, in.DatabaseID).Scan(&engine, &name, &state)
			if errors.Is(err, sql.ErrNoRows) {
				problem(w, 404, "not_found", "database not found")
				return
			}
			if err != nil {
				s.internal(w, err)
				return
			}
			if state != "present" {
				problem(w, 409, "conflict", "source database must be present")
				return
			}
			var present, total int
			if err = tx.QueryRowContext(r.Context(), `SELECT count(*) FILTER(WHERE status<>'absent'),count(*) FROM hosting_database_backups WHERE account_id=$1`, aid).Scan(&present, &total); err != nil {
				s.internal(w, err)
				return
			}
			if present >= 10 || total >= 40 {
				problem(w, 409, "capacity_exhausted", "backup record limit reached")
				return
			}
			bid = id("bkp_")
			_, err = tx.ExecContext(r.Context(), `INSERT INTO hosting_database_backups(id,account_id,source_database_id,engine,source_database_name,label) VALUES($1,$2,$3,$4,$5,$6)`, bid, aid, in.DatabaseID, engine, name, in.Label)
		} else {
			var in struct {
				Name string `json:"name"`
			}
			if !decode(w, r, &in) {
				return
			}
			if !databaseLabel.MatchString(in.Name) {
				problem(w, 400, "invalid_backup", "new database name must match [a-z][a-z0-9_]{0,23}")
				return
			}
			b, e := scanDatabaseBackup(tx.QueryRowContext(r.Context(), `SELECT `+backupColumns+` FROM hosting_database_backups WHERE id=$1 AND account_id=$2 FOR UPDATE`, bid, aid))
			if errors.Is(e, sql.ErrNoRows) {
				problem(w, 404, "not_found", "backup not found")
				return
			}
			if e != nil {
				s.internal(w, e)
				return
			}
			if b.Status != "ready" {
				problem(w, 409, "conflict", "backup must be ready to restore")
				return
			}
			var present, total int
			if err = tx.QueryRowContext(r.Context(), `SELECT count(*) FILTER(WHERE state='present'),count(*) FROM hosting_databases WHERE account_id=$1`, aid).Scan(&present, &total); err != nil {
				s.internal(w, err)
				return
			}
			if present >= 20 || total >= 40 {
				problem(w, 409, "capacity_exhausted", "database record limit reached")
				return
			}
			targetID = id("db_")
			_, err = tx.ExecContext(r.Context(), `INSERT INTO hosting_databases(id,account_id,engine,name,database_name,db_user) VALUES($1,$2,$3,$4,$5,$6)`, targetID, aid, b.Engine, in.Name, "hn_"+a.Username+"_"+in.Name, "hp_"+a.Username)
			op = "database_restore"
			action = "database_backup.restore"
			if err == nil {
				_, err = tx.ExecContext(r.Context(), `UPDATE accounts SET lifecycle='provisioning' WHERE id=$1`, aid)
			}
		}
	}
	if err != nil {
		s.mutationError(w, err)
		return
	}
	job, err := enqueue(r.Context(), tx, aid, op)
	if err == nil {
		_, err = tx.ExecContext(r.Context(), `INSERT INTO database_backup_tasks(job_id,account_id,backup_id,target_database_id) VALUES($1,$2,$3,$4)`, job, aid, bid, targetID)
	}
	if err != nil {
		s.mutationError(w, err)
		return
	}
	s.finishMutation(w, r, tx, key, fp, job, aid, action)
}
