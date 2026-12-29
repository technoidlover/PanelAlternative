package control

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const bootstrapIdentitySQL = `(id='bootstrap' OR id ~ '^boot_[a-f0-9]{24}$')`

var errBootstrapState = errors.New("bootstrap credential state invalid; operator recovery required")
var errBootstrapCredential = errors.New("bootstrap credential mismatch")

type BootstrapStatus struct {
	Initialized bool       `json:"initialized"`
	KeyID       string     `json:"key_id,omitempty"`
	CreatedAt   *time.Time `json:"created_at,omitempty"`
}

type BootstrapRotation struct {
	KeyID         string `json:"key_id"`
	PreviousKeyID string `json:"previous_key_id"`
	Replayed      bool   `json:"replayed"`
}

type bootstrapRecord struct {
	id, verifier string
	createdAt    time.Time
}

func bootstrapKeyValid(key string) bool {
	if len(key) < 48 || len(key) > 4096 {
		return false
	}
	for i := range key {
		if key[i] < 32 || key[i] > 126 {
			return false
		}
	}
	return true
}

func bootstrapNewKeyValid(key string) bool {
	if len(key) != 64 {
		return false
	}
	for i := range key {
		if !(key[i] >= '0' && key[i] <= '9' || key[i] >= 'a' && key[i] <= 'f') {
			return false
		}
	}
	return true
}

func bootstrapHashMatches(verifier, key string) bool {
	return subtle.ConstantTimeCompare([]byte(verifier), []byte(hash(key))) == 1
}

func readBootstrap(ctx context.Context, tx *sql.Tx) (*bootstrapRecord, bool, error) {
	var history bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM api_keys WHERE `+bootstrapIdentitySQL+`)`).Scan(&history); err != nil {
		return nil, false, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,secret_hash,scopes,cidrs,account_id,expires_at,created_at FROM api_keys WHERE `+bootstrapIdentitySQL+` AND revoked_at IS NULL ORDER BY id LIMIT 2`)
	if err != nil {
		return nil, history, err
	}
	defer rows.Close()
	var active *bootstrapRecord
	for rows.Next() {
		var record bootstrapRecord
		var rawScopes, rawCIDRs []byte
		var account sql.NullString
		var expiry sql.NullTime
		if err = rows.Scan(&record.id, &record.verifier, &rawScopes, &rawCIDRs, &account, &expiry, &record.createdAt); err != nil {
			return nil, history, err
		}
		var scopes, cidrs []string
		if active != nil || account.Valid || expiry.Valid || json.Unmarshal(rawScopes, &scopes) != nil || json.Unmarshal(rawCIDRs, &cidrs) != nil || len(scopes) != 1 || scopes[0] != "*" || len(cidrs) != 2 || !((cidrs[0] == "127.0.0.0/8" && cidrs[1] == "::1/128") || (cidrs[1] == "127.0.0.0/8" && cidrs[0] == "::1/128")) {
			return nil, history, errBootstrapState
		}
		active = &record
	}
	if err = rows.Err(); err != nil {
		return nil, history, err
	}
	if history && active == nil {
		return nil, history, errBootstrapState
	}
	return active, history, nil
}

func (s *Store) bootstrapTx(ctx context.Context) (*sql.Tx, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `SET LOCAL lock_timeout='5s'; SET LOCAL statement_timeout='15s'; SELECT pg_advisory_xact_lock(20870009)`); err != nil {
		tx.Rollback()
		return nil, err
	}
	return tx, nil
}

func (s *Store) Bootstrap(ctx context.Context, key string) error {
	if !bootstrapKeyValid(key) {
		return errors.New("bootstrap key must be 48-4096 printable ASCII characters")
	}
	tx, err := s.bootstrapTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	active, _, err := readBootstrap(ctx, tx)
	if err != nil {
		return err
	}
	if active == nil {
		_, err = tx.ExecContext(ctx, `INSERT INTO api_keys(id,name,secret_hash,scopes,cidrs) VALUES('bootstrap','bootstrap',$1,'["*"]','["127.0.0.0/8","::1/128"]')`, hash(key))
	} else if !bootstrapHashMatches(active.verifier, key) {
		return errBootstrapCredential
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) BootstrapStatus(ctx context.Context) (BootstrapStatus, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return BootstrapStatus{}, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SET LOCAL lock_timeout='5s'; SET LOCAL statement_timeout='10s'`); err != nil {
		return BootstrapStatus{}, err
	}
	active, _, err := readBootstrap(ctx, tx)
	if err != nil {
		return BootstrapStatus{}, err
	}
	status := BootstrapStatus{}
	if active != nil {
		status = BootstrapStatus{Initialized: true, KeyID: active.id, CreatedAt: &active.createdAt}
	}
	return status, tx.Commit()
}

func (s *Store) RotateBootstrap(ctx context.Context, current, next string) (BootstrapRotation, error) {
	if !bootstrapKeyValid(current) || !bootstrapNewKeyValid(next) || current == next {
		return BootstrapRotation{}, errors.New("invalid bootstrap rotation input")
	}
	tx, err := s.bootstrapTx(ctx)
	if err != nil {
		return BootstrapRotation{}, err
	}
	defer tx.Rollback()
	active, _, err := readBootstrap(ctx, tx)
	if err != nil {
		return BootstrapRotation{}, err
	}
	if active == nil {
		return BootstrapRotation{}, errBootstrapState
	}
	if bootstrapHashMatches(active.verifier, next) {
		var previous string
		err = tx.QueryRowContext(ctx, `SELECT id FROM api_keys WHERE `+bootstrapIdentitySQL+` AND secret_hash=$1 AND revoked_at=$2`, hash(current), active.createdAt).Scan(&previous)
		if err != nil {
			return BootstrapRotation{}, errBootstrapCredential
		}
		return BootstrapRotation{KeyID: active.id, PreviousKeyID: previous, Replayed: true}, tx.Commit()
	}
	if !bootstrapHashMatches(active.verifier, current) {
		return BootstrapRotation{}, errBootstrapCredential
	}
	nextID := id("boot_")
	if _, err = tx.ExecContext(ctx, `UPDATE api_keys SET revoked_at=now() WHERE id=$1`, active.id); err != nil {
		return BootstrapRotation{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO api_keys(id,name,secret_hash,scopes,cidrs) VALUES($1,'bootstrap',$2,'["*"]','["127.0.0.0/8","::1/128"]')`, nextID, hash(next)); err != nil {
		return BootstrapRotation{}, err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM sessions WHERE source_key_id=$1`, active.id); err != nil {
		return BootstrapRotation{}, err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM login_tokens WHERE source_key_id=$1`, active.id); err != nil {
		return BootstrapRotation{}, err
	}
	if err = s.audit(ctx, tx, "operator", "bootstrap.rotate:"+active.id+":"+nextID, "", id("rotation_")); err != nil {
		return BootstrapRotation{}, err
	}
	return BootstrapRotation{KeyID: nextID, PreviousKeyID: active.id}, tx.Commit()
}

func reservedBootstrapID(value string) bool {
	return value == "bootstrap" || strings.HasPrefix(value, "boot_")
}
