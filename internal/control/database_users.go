package control

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/pbkdf2"
)

type DatabaseUser struct {
	ID           string    `json:"id"`
	DatabaseID   string    `json:"database_id"`
	Engine       string    `json:"engine"`
	Name         string    `json:"name"`
	DBUser       string    `json:"db_user"`
	DatabaseName string    `json:"database_name"`
	State        string    `json:"state"`
	Revision     int       `json:"revision"`
	CreatedAt    time.Time `json:"created_at"`
}

const databaseUserColumns = `u.id,u.database_id,d.engine,u.name,'hnu_'||substring(u.id from 5),d.database_name,u.state,u.revision,u.created_at`
const databaseUserFrom = ` FROM hosting_database_users u JOIN hosting_databases d ON d.id=u.database_id AND d.account_id=u.account_id `

func scanDatabaseUser(row scanner) (DatabaseUser, error) {
	var u DatabaseUser
	err := row.Scan(&u.ID, &u.DatabaseID, &u.Engine, &u.Name, &u.DBUser, &u.DatabaseName, &u.State, &u.Revision, &u.CreatedAt)
	return u, err
}

var databaseHashSlots = make(chan struct{}, 2)
var errDatabaseHashBusy = errors.New("database password hashing busy")

func databasePasswordValid(p string) bool {
	if len(p) < 16 || len(p) > 128 {
		return false
	}
	for i := range p {
		if p[i] < 33 || p[i] > 126 {
			return false
		}
	}
	return true
}

func databasePasswordHash(ctx context.Context, password string) (string, error) {
	select {
	case databaseHashSlots <- struct{}{}:
	default:
		return "", errDatabaseHashBusy
	}
	defer func() { <-databaseHashSlots }()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	derived := pbkdf2.Key([]byte(password), salt, 32768, 32, sha256.New)
	key := func(label string) []byte {
		h := hmac.New(sha256.New, derived)
		h.Write([]byte(label))
		return h.Sum(nil)
	}
	stored := sha256.Sum256(key("Client Key"))
	server := key("Server Key")
	if err := ctx.Err(); err != nil {
		return "", err
	}
	b64 := base64.StdEncoding.EncodeToString
	return "SCRAM-SHA-256$32768:" + b64(salt) + "$" + b64(stored[:]) + ":" + b64(server), nil
}

func databasePasswordHashForEngine(ctx context.Context, engine, password string) (string, error) {
	if engine == "postgresql" {
		return databasePasswordHash(ctx, password)
	}
	if engine != "mariadb" {
		return "", errors.New("unsupported database authentication")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	// MariaDB 10.11's mysql_native_password wire protocol requires this verifier.
	first := sha1.Sum([]byte(password))
	second := sha1.Sum(first[:])
	return "*" + strings.ToUpper(hex.EncodeToString(second[:])), nil
}

func (s *Server) databaseUsers(w http.ResponseWriter, r *http.Request) {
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
	rows, err := s.Store.DB.QueryContext(r.Context(), `SELECT `+databaseUserColumns+databaseUserFrom+`WHERE u.account_id=$1 ORDER BY u.created_at,u.id`, aid)
	if err != nil {
		s.internal(w, err)
		return
	}
	list := []DatabaseUser{}
	for rows.Next() {
		u, e := scanDatabaseUser(rows)
		if e != nil {
			rows.Close()
			s.internal(w, e)
			return
		}
		list = append(list, u)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		s.internal(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": list, "connection": map[string]any{"authentication": "scram-sha-256", "postgresql_socket": "/var/run/postgresql", "postgresql_port": 5433, "mariadb_socket": "/run/mysqld/mysqld.sock", "mariadb_authentication": "mysql_native_password", "public_listener": false}, "limits": map[string]int{"max_present": 10, "max_records": 40}, "capabilities": map[string]bool{"postgresql": true, "mariadb": true, "per_user_grants": false, "read_write": true}})
}

func (s *Server) mutateDatabaseUser(w http.ResponseWriter, r *http.Request) {
	if !canAccount(current(r), r.PathValue("id")) {
		problem(w, 404, "not_found", "hosting not found")
		return
	}
	tx, key, fp := s.mutationTxMode(w, r, r.Method != http.MethodDelete)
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
		problem(w, 409, "conflict", "hosting must be ready or failed for database user maintenance")
		return
	}
	uid := r.PathValue("user_id")
	action := "database_user.create"
	if uid == "" {
		if a.Lifecycle != "ready" || len(a.Restrictions) > 0 {
			problem(w, 409, "conflict", "hosting must be ready and unrestricted")
			return
		}
		var in struct {
			DatabaseID string `json:"database_id"`
			Name       string `json:"name"`
			Password   string `json:"password"`
		}
		if !decode(w, r, &in) {
			return
		}
		if !databaseLabel.MatchString(in.Name) || !databasePasswordValid(in.Password) {
			problem(w, 400, "invalid_database_user", "name must match [a-z][a-z0-9_]{0,23}; password must be 16-128 non-space printable ASCII bytes")
			return
		}
		var engine, state string
		err = tx.QueryRowContext(r.Context(), `SELECT engine,state FROM hosting_databases WHERE id=$1 AND account_id=$2 FOR UPDATE`, in.DatabaseID, aid).Scan(&engine, &state)
		if errors.Is(err, sql.ErrNoRows) {
			problem(w, 404, "not_found", "database not found")
			return
		}
		if err != nil {
			s.internal(w, err)
			return
		}
		if !validDatabaseEngine(engine) || state != "present" {
			problem(w, 409, "unsupported_database", "a present PostgreSQL or MariaDB database is required")
			return
		}
		var present, total int
		if err = tx.QueryRowContext(r.Context(), `SELECT count(*) FILTER(WHERE state='present'),count(*) FROM hosting_database_users WHERE account_id=$1`, aid).Scan(&present, &total); err != nil {
			s.internal(w, err)
			return
		}
		if present >= 10 || total >= 40 {
			problem(w, 409, "capacity_exhausted", "database user technical record limit reached")
			return
		}
		h, e := databasePasswordHashForEngine(r.Context(), engine, in.Password)
		in.Password = ""
		if e != nil {
			s.databaseHashError(w, e)
			return
		}
		uid = id("dbu_")
		_, err = tx.ExecContext(r.Context(), `INSERT INTO hosting_database_users(id,account_id,database_id,name,password_hash) VALUES($1,$2,$3,$4,$5)`, uid, aid, in.DatabaseID, in.Name, h)
	} else {
		var in struct {
			ExpectedRevision int    `json:"expected_revision"`
			Password         string `json:"password,omitempty"`
		}
		if !decode(w, r, &in) {
			return
		}
		u, e := scanDatabaseUser(tx.QueryRowContext(r.Context(), `SELECT `+databaseUserColumns+databaseUserFrom+`WHERE u.id=$1 AND u.account_id=$2 FOR UPDATE OF u`, uid, aid))
		if errors.Is(e, sql.ErrNoRows) {
			problem(w, 404, "not_found", "database user not found")
			return
		}
		if e != nil {
			s.internal(w, e)
			return
		}
		if u.State != "present" || u.Revision != in.ExpectedRevision || u.Revision >= 2147483646 {
			problem(w, 409, "revision_conflict", "database user is absent or revision has changed")
			return
		}
		if r.Method == http.MethodDelete {
			if in.Password != "" {
				problem(w, 400, "invalid_database_user", "password must be omitted when deleting")
				return
			}
			action = "database_user.delete"
			_, err = tx.ExecContext(r.Context(), `UPDATE hosting_database_users SET state='absent',password_hash='',revision=revision+1 WHERE id=$1 AND account_id=$2`, uid, aid)
		} else {
			if !databasePasswordValid(in.Password) {
				problem(w, 400, "invalid_database_user", "password must be 16-128 non-space printable ASCII bytes")
				return
			}
			h, e := databasePasswordHashForEngine(r.Context(), u.Engine, in.Password)
			in.Password = ""
			if e != nil {
				s.databaseHashError(w, e)
				return
			}
			action = "database_user.password"
			_, err = tx.ExecContext(r.Context(), `UPDATE hosting_database_users SET password_hash=$1,revision=revision+1 WHERE id=$2 AND account_id=$3`, h, uid, aid)
		}
	}
	if err != nil {
		s.mutationError(w, err)
		return
	}
	if _, err = tx.ExecContext(r.Context(), `UPDATE accounts SET lifecycle='provisioning' WHERE id=$1`, aid); err != nil {
		s.internal(w, err)
		return
	}
	job, err := enqueue(r.Context(), tx, aid, "apply")
	if err != nil {
		s.mutationError(w, err)
		return
	}
	s.finishMutation(w, r, tx, key, fp, job, aid, action)
}

func (s *Server) databaseHashError(w http.ResponseWriter, err error) {
	if errors.Is(err, errDatabaseHashBusy) {
		w.Header().Set("Retry-After", "1")
		problem(w, 503, "password_hash_busy", "password hashing busy; retry with the same idempotency key")
		return
	}
	// Never attach password-derived values to errors or audit records.
	s.internal(w, errors.New("database password hashing failed"))
}

type databaseDesiredUser struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	State        string `json:"state"`
	Revision     int    `json:"revision"`
	PasswordHash string `json:"password_hash,omitempty"`
}

func (s *Store) databaseUsersDesired(ctx context.Context, aid string) (map[string][]databaseDesiredUser, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT database_id,id,name,state,revision,password_hash FROM hosting_database_users WHERE account_id=$1 ORDER BY id`, aid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]databaseDesiredUser{}
	for rows.Next() {
		var db string
		var u databaseDesiredUser
		if err = rows.Scan(&db, &u.ID, &u.Name, &u.State, &u.Revision, &u.PasswordHash); err != nil {
			return nil, err
		}
		out[db] = append(out[db], u)
	}
	return out, rows.Err()
}
