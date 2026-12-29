package control

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"time"
)

type HostingDatabase struct {
	ID           string    `json:"id"`
	Engine       string    `json:"engine"`
	Name         string    `json:"name"`
	DatabaseName string    `json:"database_name"`
	DBUser       string    `json:"db_user"`
	State        string    `json:"state"`
	CreatedAt    time.Time `json:"created_at"`
}

var databaseLabel = regexp.MustCompile(`^[a-z][a-z0-9_]{0,23}$`)

func validDatabaseEngine(engine string) bool { return engine == "postgresql" || engine == "mariadb" }

type databaseEngine struct {
	ID        string `json:"id"`
	Installed bool   `json:"installed"`
}
type databaseEngineCatalog struct {
	Data []databaseEngine `json:"data"`
}

func (s *Server) databaseCatalog(ctx context.Context) (databaseEngineCatalog, error) {
	var out databaseEngineCatalog
	if s.AgentClient == nil {
		return out, errors.New("database catalog unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, "GET", "http://agent/v1/database-engines", nil)
	if e != nil {
		return out, e
	}
	res, e := s.AgentClient.Do(req)
	if e != nil {
		return out, errors.New("database node unavailable")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return out, errors.New("database catalog unavailable")
	}
	raw, e := io.ReadAll(io.LimitReader(res.Body, 4097))
	if e != nil || len(raw) > 4096 || json.Unmarshal(raw, &out) != nil || len(out.Data) != 2 {
		return databaseEngineCatalog{}, errors.New("invalid database catalog")
	}
	seen := map[string]bool{}
	for _, v := range out.Data {
		if !validDatabaseEngine(v.ID) || seen[v.ID] {
			return databaseEngineCatalog{}, errors.New("invalid database catalog")
		}
		seen[v.ID] = true
	}
	return out, nil
}
func (s *Server) databaseEngines(w http.ResponseWriter, r *http.Request) {
	out, e := s.databaseCatalog(r.Context())
	if e != nil {
		problem(w, 503, "database_catalog_unavailable", e.Error())
		return
	}
	writeJSON(w, 200, out)
}
func (s *Store) hostingDatabases(ctx context.Context, aid string) ([]HostingDatabase, error) {
	rows, e := s.DB.QueryContext(ctx, `SELECT id,engine,name,database_name,db_user,state,created_at FROM hosting_databases WHERE account_id=$1 ORDER BY created_at,id`, aid)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []HostingDatabase{}
	for rows.Next() {
		var d HostingDatabase
		if e = rows.Scan(&d.ID, &d.Engine, &d.Name, &d.DatabaseName, &d.DBUser, &d.State, &d.CreatedAt); e != nil {
			return nil, e
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
func (s *Server) databases(w http.ResponseWriter, r *http.Request) {
	aid := r.PathValue("id")
	if !canAccount(current(r), aid) {
		problem(w, 404, "not_found", "hosting not found")
		return
	}
	a, e := s.Store.account(r.Context(), aid)
	if errors.Is(e, sql.ErrNoRows) {
		problem(w, 404, "not_found", "hosting not found")
		return
	}
	if e != nil {
		s.internal(w, e)
		return
	}
	out, e := s.Store.hostingDatabases(r.Context(), aid)
	if e != nil {
		s.internal(w, e)
		return
	}
	writeJSON(w, 200, map[string]any{"data": out, "lifecycle": a.Lifecycle, "restrictions": a.Restrictions,
		"connection": map[string]any{"authentication": "unix_socket", "postgresql_socket": "/var/run/postgresql", "postgresql_port": 5433, "mariadb_socket": "/run/mysqld/mysqld.sock"},
		"limits":     map[string]any{"per_tenant_database_cgroup": false, "password_auth": false, "max_present": 20, "max_records": 40}})
}
func (s *Server) mutateDatabase(w http.ResponseWriter, r *http.Request) {
	aid := r.PathValue("id")
	if !canAccount(current(r), aid) {
		problem(w, 404, "not_found", "hosting not found")
		return
	}
	tx, key, fp := s.mutationTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	a, e := scanAccount(tx.QueryRowContext(r.Context(), `SELECT `+accountColumns+` FROM accounts WHERE id=$1 FOR UPDATE`, aid))
	if errors.Is(e, sql.ErrNoRows) {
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
	if a.Lifecycle == "deleting" {
		problem(w, 409, "conflict", "hosting deletion pending")
		return
	}
	action := "database.create"
	if r.Method == "DELETE" {
		action = "database.delete"
		var hasUsers bool
		if e = tx.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM hosting_database_users WHERE account_id=$1 AND database_id=$2 AND state='present')`, aid, r.PathValue("database_id")).Scan(&hasUsers); e != nil {
			s.internal(w, e)
			return
		}
		if hasUsers {
			problem(w, 409, "database_users_present", "delete database users before deleting this database")
			return
		}
		result, err := tx.ExecContext(r.Context(), `UPDATE hosting_databases SET state='absent' WHERE id=$1 AND account_id=$2`, r.PathValue("database_id"), aid)
		if err != nil {
			s.internal(w, err)
			return
		}
		count, err := result.RowsAffected()
		if err != nil {
			s.internal(w, err)
			return
		}
		if count == 0 {
			problem(w, 404, "not_found", "database not found")
			return
		}
	} else {
		if a.Lifecycle != "ready" || len(a.Restrictions) > 0 {
			problem(w, 409, "conflict", "hosting must be ready and unsuspended to create a database")
			return
		}
		var in struct {
			Engine string `json:"engine"`
			Name   string `json:"name"`
		}
		if !decode(w, r, &in) {
			return
		}
		if !validDatabaseEngine(in.Engine) || !databaseLabel.MatchString(in.Name) {
			problem(w, 400, "invalid_database", "engine must be postgresql or mariadb; name must match [a-z][a-z0-9_]{0,23}")
			return
		}
		var present, total int
		if e = tx.QueryRowContext(r.Context(), `SELECT count(*) FILTER(WHERE state='present'),count(*) FROM hosting_databases WHERE account_id=$1`, aid).Scan(&present, &total); e != nil {
			s.internal(w, e)
			return
		}
		if present >= 20 || total >= 40 {
			problem(w, 409, "capacity_exhausted", "database technical record limit reached")
			return
		}
		catalog, err := s.databaseCatalog(r.Context())
		if err != nil {
			problem(w, 503, "database_unavailable", err.Error())
			return
		}
		installed := false
		for _, v := range catalog.Data {
			if v.ID == in.Engine {
				installed = v.Installed
			}
		}
		if !installed {
			problem(w, 503, "database_unavailable", "requested database engine is unavailable")
			return
		}
		_, e = tx.ExecContext(r.Context(), `INSERT INTO hosting_databases(id,account_id,engine,name,database_name,db_user) VALUES($1,$2,$3,$4,$5,$6)`, id("db_"), aid, in.Engine, in.Name, "hn_"+a.Username+"_"+in.Name, "hp_"+a.Username)
		if e != nil {
			s.mutationError(w, e)
			return
		}
	}
	if _, e = tx.ExecContext(r.Context(), `UPDATE accounts SET lifecycle='provisioning' WHERE id=$1`, aid); e != nil {
		s.internal(w, e)
		return
	}
	job, e := enqueue(r.Context(), tx, aid, "apply")
	if e != nil {
		s.mutationError(w, e)
		return
	}
	s.finishMutation(w, r, tx, key, fp, job, aid, action)
}
