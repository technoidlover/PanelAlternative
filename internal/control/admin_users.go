package control

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"time"
)

type AdminUserMetadata struct {
	Username  string    `json:"username"`
	Enabled   bool      `json:"enabled"`
	Revision  int       `json:"revision"`
	UpdatedAt time.Time `json:"updated_at"`
}

var (
	ErrAdminUserNotFound  = errors.New("admin user not found")
	ErrAdminUserConflict  = errors.New("admin password revision conflict")
	ErrAdminUserInvalid   = errors.New("invalid admin username, password, or revision")
	ErrAdminUserOperation = errors.New("admin password operation failed")
	adminUsernamePattern  = regexp.MustCompile(`^[a-z][a-z0-9_-]{2,31}$`)
)

const adminMetadataColumns = `username,enabled,revision,updated_at`

func scanAdminMetadata(row scanner) (AdminUserMetadata, error) {
	var m AdminUserMetadata
	err := row.Scan(&m.Username, &m.Enabled, &m.Revision, &m.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return m, ErrAdminUserNotFound
	}
	if err != nil {
		return m, ErrAdminUserOperation
	}
	return m, nil
}

func (s *Store) AdminUserMetadata(ctx context.Context, username string) (AdminUserMetadata, error) {
	if !adminUsernamePattern.MatchString(username) {
		return AdminUserMetadata{}, ErrAdminUserInvalid
	}
	return scanAdminMetadata(s.DB.QueryRowContext(ctx, `SELECT `+adminMetadataColumns+` FROM admin_users WHERE username=$1`, username))
}

func (s *Store) SetAdminUser(ctx context.Context, username, password string, expectedRevision int) (AdminUserMetadata, error) {
	if !adminUsernamePattern.MatchString(username) || !panelPasswordValid(password) || expectedRevision < 0 || expectedRevision >= 2147483646 {
		return AdminUserMetadata{}, ErrAdminUserInvalid
	}
	encoded, err := panelPasswordHash(ctx, password)
	if err != nil {
		if errors.Is(err, errMailboxHashBusy) {
			return AdminUserMetadata{}, errMailboxHashBusy
		}
		return AdminUserMetadata{}, ErrAdminUserOperation
	}
	return s.mutateAdminUser(ctx, username, encoded, expectedRevision, true)
}

func (s *Store) DisableAdminUser(ctx context.Context, username string, expectedRevision int) (AdminUserMetadata, error) {
	if !adminUsernamePattern.MatchString(username) || expectedRevision < 1 || expectedRevision >= 2147483646 {
		return AdminUserMetadata{}, ErrAdminUserInvalid
	}
	return s.mutateAdminUser(ctx, username, "", expectedRevision, false)
}

func (s *Store) mutateAdminUser(ctx context.Context, username, encoded string, expectedRevision int, enabled bool) (AdminUserMetadata, error) {
	var zero AdminUserMetadata
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return zero, ErrAdminUserOperation
	}
	defer tx.Rollback()
	// Serialize the absent-row case as well as resets of an existing username.
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('admin-password:' || $1,0))`, username); err != nil {
		return zero, ErrAdminUserOperation
	}
	var uid string
	var revision int
	err = tx.QueryRowContext(ctx, `SELECT id,revision FROM admin_users WHERE username=$1 FOR UPDATE`, username).Scan(&uid, &revision)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return zero, ErrAdminUserOperation
	}
	if errors.Is(err, sql.ErrNoRows) && !enabled {
		return zero, ErrAdminUserNotFound
	}
	if revision != expectedRevision || revision >= 2147483646 {
		return zero, ErrAdminUserConflict
	}
	if revision == 0 {
		uid = id("adm_")
		keyID := id("admkey_")
		// Persist only the digest. The random backing credential is never returned.
		_, err = tx.ExecContext(ctx, `INSERT INTO api_keys(id,name,secret_hash,scopes,cidrs) VALUES($1,'admin password backing key',$2,'["*"]','["0.0.0.0/0","::/0"]')`, keyID, hash(secret()))
		if err == nil {
			_, err = tx.ExecContext(ctx, `INSERT INTO admin_users(id,username,source_key_id,password_hash,enabled,revision) VALUES($1,$2,$3,$4,true,1)`, uid, username, keyID, encoded)
		}
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE admin_users SET password_hash=$2,enabled=$3,revision=revision+1,failed_attempts=0,blocked_until=NULL,updated_at=clock_timestamp() WHERE id=$1`, uid, encoded, enabled)
	}
	if err == nil {
		err = revokeAdminSessions(ctx, tx, uid)
	}
	if err != nil {
		return zero, ErrAdminUserOperation
	}
	m, err := scanAdminMetadata(tx.QueryRowContext(ctx, `SELECT `+adminMetadataColumns+` FROM admin_users WHERE id=$1`, uid))
	if err != nil {
		return zero, err
	}
	action := "admin_password.set"
	if !enabled {
		action = "admin_password.disable"
	}
	if err = s.audit(ctx, tx, "operator", action, uid, ""); err != nil {
		return zero, ErrAdminUserOperation
	}
	if err = tx.Commit(); err != nil {
		return zero, ErrAdminUserOperation
	}
	return m, nil
}

func revokeAdminSessions(ctx context.Context, tx *sql.Tx, uid string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE admin_user_id=$1`, uid); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM login_tokens WHERE admin_user_id=$1`, uid)
	return err
}
