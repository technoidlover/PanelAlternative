package control

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode"
)

type SFTPKey struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	PublicKey   string    `json:"public_key"`
	Fingerprint string    `json:"fingerprint"`
	State       string    `json:"state"`
	CreatedAt   time.Time `json:"created_at"`
}

type sftpDesired struct {
	Enabled    bool     `json:"enabled"`
	Port       int      `json:"port"`
	PublicKeys []string `json:"public_keys"`
}

type sftpApplied struct {
	Available       bool   `json:"available"`
	Running         bool   `json:"running"`
	HostPublicKey   string `json:"host_public_key"`
	HostFingerprint string `json:"host_fingerprint"`
}

func parseSFTPPublicKey(raw string) (string, string, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) > 1024 || strings.ContainsAny(raw, "\r\n\t") {
		return "", "", errors.New("one ssh-ed25519 public key required")
	}
	fields := strings.Fields(raw)
	if len(fields) < 2 || fields[0] != "ssh-ed25519" {
		return "", "", errors.New("only ssh-ed25519 public keys without options are accepted")
	}
	blob, err := base64.StdEncoding.Strict().DecodeString(fields[1])
	if err != nil || len(blob) != 51 || binary.BigEndian.Uint32(blob[:4]) != 11 || !bytes.Equal(blob[4:15], []byte("ssh-ed25519")) || binary.BigEndian.Uint32(blob[15:19]) != 32 {
		return "", "", errors.New("invalid ssh-ed25519 public key")
	}
	sum := sha256.Sum256(blob)
	return "ssh-ed25519 " + base64.StdEncoding.EncodeToString(blob), "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:]), nil
}

func (s *Store) sftpDesired(ctx context.Context, aid string) (sftpDesired, []SFTPKey, error) {
	var d sftpDesired
	if err := s.DB.QueryRowContext(ctx, `SELECT sftp_enabled,COALESCE(sftp_port,0) FROM accounts WHERE id=$1`, aid).Scan(&d.Enabled, &d.Port); err != nil {
		return d, nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id,name,public_key,fingerprint,state,created_at FROM hosting_sftp_keys WHERE account_id=$1 ORDER BY created_at,id`, aid)
	if err != nil {
		return d, nil, err
	}
	defer rows.Close()
	keys := []SFTPKey{}
	d.PublicKeys = []string{}
	for rows.Next() {
		var k SFTPKey
		if err := rows.Scan(&k.ID, &k.Name, &k.PublicKey, &k.Fingerprint, &k.State, &k.CreatedAt); err != nil {
			return d, nil, err
		}
		keys = append(keys, k)
		if k.State == "present" {
			d.PublicKeys = append(d.PublicKeys, k.PublicKey)
		}
	}
	sort.Strings(d.PublicKeys)
	return d, keys, rows.Err()
}

func (s *Server) sftpApplied(ctx context.Context, username string) (sftpApplied, error) {
	var out sftpApplied
	if s.AgentClient == nil {
		return out, errors.New("SFTP agent unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent/v1/sftp?username="+url.QueryEscape(username), nil)
	if err != nil {
		return out, err
	}
	res, err := s.AgentClient.Do(req)
	if err != nil {
		return out, errors.New("SFTP status unavailable")
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 8193))
	if err != nil || res.StatusCode != 200 || len(raw) > 8192 || json.Unmarshal(raw, &out) != nil {
		return out, errors.New("SFTP status unavailable")
	}
	if out.HostPublicKey != "" {
		canonical, fp, err := parseSFTPPublicKey(out.HostPublicKey)
		if err != nil || canonical != out.HostPublicKey || fp != out.HostFingerprint {
			return sftpApplied{}, errors.New("invalid SFTP host identity")
		}
	} else if out.HostFingerprint != "" || out.Running {
		return sftpApplied{}, errors.New("missing SFTP host identity")
	}
	if out.Running && !out.Available {
		return sftpApplied{}, errors.New("invalid SFTP status")
	}
	return out, nil
}

func (s *Server) sftp(w http.ResponseWriter, r *http.Request) {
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
	if a.Lifecycle == "deleting" {
		problem(w, 409, "conflict", "hosting deletion pending")
		return
	}
	d, keys, err := s.Store.sftpDesired(r.Context(), aid)
	if err != nil {
		s.internal(w, err)
		return
	}
	out := map[string]any{"enabled": d.Enabled, "port": d.Port, "username": "hp_" + a.Username, "listen_host": "127.0.0.1", "transport": "ssh_tunnel", "directories": []string{"public_html", "app", "private", "tmp"}, "keys": keys, "limits": map[string]int{"max_keys": 10, "max_records": 20}, "capabilities": map[string]bool{"shell": false, "password_auth": false, "public_listener": false, "per_tenant_cgroup": true}}
	if applied, err := s.sftpApplied(r.Context(), a.Username); err == nil {
		out["applied"] = applied
	} else {
		out["status_error"] = "Không lấy được trạng thái SFTP từ agent; thay đổi mục tiêu chưa xác nhận được áp dụng."
	}
	writeJSON(w, 200, out)
}

func (s *Server) mutateSFTP(w http.ResponseWriter, r *http.Request) {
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
	if a.Lifecycle == "deleting" {
		problem(w, 409, "conflict", "hosting deletion pending")
		return
	}
	keysPath := strings.HasSuffix(r.URL.Path, "/keys") || r.Method == http.MethodDelete
	action := "sftp.configure"
	if r.Method == http.MethodDelete {
		action = "sftp.key.delete"
		result, e := tx.ExecContext(r.Context(), `UPDATE hosting_sftp_keys SET state='absent' WHERE account_id=$1 AND id=$2`, aid, r.PathValue("key_id"))
		if e != nil {
			s.internal(w, e)
			return
		}
		n, e := result.RowsAffected()
		if e != nil {
			s.internal(w, e)
			return
		}
		if n == 0 {
			problem(w, 404, "not_found", "SFTP key not found")
			return
		}
		if _, err = tx.ExecContext(r.Context(), `UPDATE accounts SET sftp_enabled=false WHERE id=$1 AND NOT EXISTS(SELECT 1 FROM hosting_sftp_keys WHERE account_id=$1 AND state='present')`, aid); err != nil {
			s.internal(w, err)
			return
		}
	} else if keysPath {
		action = "sftp.key.create"
		if a.Lifecycle != "ready" || len(a.Restrictions) > 0 {
			problem(w, 409, "conflict", "hosting must be ready and unrestricted to add an SFTP key")
			return
		}
		var in struct {
			Name      string `json:"name"`
			PublicKey string `json:"public_key"`
		}
		if !decode(w, r, &in) {
			return
		}
		if in.Name == "" || in.Name != strings.TrimSpace(in.Name) || len(in.Name) > 64 || strings.ContainsFunc(in.Name, unicode.IsControl) {
			problem(w, 400, "invalid_key", "key name must be 1-64 bytes without control characters or surrounding whitespace")
			return
		}
		pub, finger, e := parseSFTPPublicKey(in.PublicKey)
		if e != nil {
			problem(w, 400, "invalid_key", e.Error())
			return
		}
		var active, total int
		if err = tx.QueryRowContext(r.Context(), `SELECT count(*) FILTER(WHERE state='present'),count(*) FROM hosting_sftp_keys WHERE account_id=$1`, aid).Scan(&active, &total); err != nil {
			s.internal(w, err)
			return
		}
		if active >= 10 || total >= 20 {
			problem(w, 409, "capacity_exhausted", "SFTP key technical record limit reached")
			return
		}
		_, err = tx.ExecContext(r.Context(), `INSERT INTO hosting_sftp_keys(id,account_id,name,public_key,fingerprint) VALUES($1,$2,$3,$4,$5)`, id("skey_"), aid, in.Name, pub, finger)
		if err != nil {
			s.mutationError(w, err)
			return
		}
	} else {
		var in struct {
			Enabled *bool `json:"enabled"`
		}
		if !decode(w, r, &in) {
			return
		}
		if in.Enabled == nil {
			problem(w, 400, "invalid_request", "enabled is required")
			return
		}
		if *in.Enabled {
			if a.Lifecycle != "ready" || len(a.Restrictions) > 0 {
				problem(w, 409, "conflict", "hosting must be ready and unrestricted to enable SFTP")
				return
			}
			var count, port int
			if err = tx.QueryRowContext(r.Context(), `SELECT count(*) FROM hosting_sftp_keys WHERE account_id=$1 AND state='present'`, aid).Scan(&count); err != nil {
				s.internal(w, err)
				return
			}
			if count == 0 {
				problem(w, 409, "conflict", "add a public key before enabling SFTP")
				return
			}
			if err = tx.QueryRowContext(r.Context(), `SELECT COALESCE(sftp_port,0) FROM accounts WHERE id=$1`, aid).Scan(&port); err != nil {
				s.internal(w, err)
				return
			}
			if port == 0 {
				if _, err = tx.ExecContext(r.Context(), `SELECT pg_advisory_xact_lock(20870003)`); err != nil {
					s.internal(w, err)
					return
				}
				err = tx.QueryRowContext(r.Context(), `SELECT p FROM generate_series(30000,39999) p WHERE NOT EXISTS(SELECT 1 FROM accounts WHERE sftp_port=p) ORDER BY p LIMIT 1`).Scan(&port)
				if errors.Is(err, sql.ErrNoRows) {
					problem(w, 409, "capacity_exhausted", "no SFTP port capacity available")
					return
				}
				if err != nil {
					s.internal(w, err)
					return
				}
				if _, err = tx.ExecContext(r.Context(), `UPDATE accounts SET sftp_port=$2 WHERE id=$1`, aid, port); err != nil {
					s.internal(w, err)
					return
				}
			}
		}
		if _, err = tx.ExecContext(r.Context(), `UPDATE accounts SET sftp_enabled=$2 WHERE id=$1`, aid, *in.Enabled); err != nil {
			s.internal(w, err)
			return
		}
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
