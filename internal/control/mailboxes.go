package control

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"
)

var mailboxLocalPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
var mailboxHashSlots = make(chan struct{}, 2)

func mailboxPasswordValid(password string) bool {
	if len(password) < 12 || len(password) > 128 {
		return false
	}
	for _, c := range password {
		if c < 33 || c > 126 {
			return false
		}
	}
	return true
}

func mailboxPasswordHash(ctx context.Context, password string) (string, error) {
	select {
	case mailboxHashSlots <- struct{}{}:
	default:
		return "", errMailboxHashBusy
	}
	defer func() { <-mailboxHashSlots }()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	derived := argon2.IDKey([]byte(password), salt, 3, 65536, 1, 32)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return "{ARGON2ID}$argon2id$v=19$m=65536,t=3,p=1$" + base64.RawStdEncoding.EncodeToString(salt) + "$" + base64.RawStdEncoding.EncodeToString(derived), nil
}

var errMailboxHashBusy = errors.New("mailbox password hashing busy")

type Mailbox struct {
	ID                    string     `json:"id"`
	MailDomainID          string     `json:"mail_domain_id"`
	LocalPart             string     `json:"local_part"`
	Address               string     `json:"address"`
	State                 string     `json:"state"`
	Revision              int        `json:"revision"`
	OwnershipVerified     bool       `json:"ownership_verified"`
	DomainPresent         bool       `json:"domain_present"`
	VerificationExpiresAt *time.Time `json:"verification_expires_at"`
	CreatedAt             time.Time  `json:"created_at"`
}

const mailboxColumns = `b.id,b.mail_domain_id,b.local_part,b.local_part||'@'||d.hostname,b.state,b.revision,m.state='verified' AND m.verification_expires_at>clock_timestamp() AND d.state='present',d.state='present',m.verification_expires_at,b.created_at`
const mailboxFrom = ` FROM hosting_mailboxes b JOIN hosting_mail_domains m ON m.id=b.mail_domain_id AND m.account_id=b.account_id JOIN hosting_domains d ON d.id=m.domain_id AND d.account_id=m.account_id `

func scanMailbox(row scanner) (Mailbox, error) {
	var b Mailbox
	err := row.Scan(&b.ID, &b.MailDomainID, &b.LocalPart, &b.Address, &b.State, &b.Revision, &b.OwnershipVerified, &b.DomainPresent, &b.VerificationExpiresAt, &b.CreatedAt)
	return b, err
}

type mailboxApplied struct {
	Available bool `json:"available"`
	Running   bool `json:"running"`
	Port      int  `json:"port"`
}

func (s *Server) mailboxApplied(ctx context.Context, username string) (mailboxApplied, error) {
	var out mailboxApplied
	if s.AgentClient == nil {
		return out, errors.New("mail agent unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", "http://agent/v1/mail?username="+url.QueryEscape(username), nil)
	if err != nil {
		return out, err
	}
	res, err := s.AgentClient.Do(req)
	if err != nil {
		return out, errors.New("mail status unavailable")
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 8193))
	if err != nil || res.StatusCode != 200 || len(raw) > 8192 || json.Unmarshal(raw, &out) != nil || out.Running && (!out.Available || out.Port < 40000 || out.Port > 49999) || out.Port != 0 && (out.Port < 40000 || out.Port > 49999) {
		return mailboxApplied{}, errors.New("invalid mail status")
	}
	return out, nil
}

func (s *Server) mailboxes(w http.ResponseWriter, r *http.Request) {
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
	rows, err := s.Store.DB.QueryContext(r.Context(), `SELECT `+mailboxColumns+mailboxFrom+`WHERE b.account_id=$1 ORDER BY b.created_at,b.id`, aid)
	if err != nil {
		s.internal(w, err)
		return
	}
	list := []Mailbox{}
	for rows.Next() {
		b, e := scanMailbox(rows)
		if e != nil {
			rows.Close()
			s.internal(w, e)
			return
		}
		list = append(list, b)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		s.internal(w, err)
		return
	}
	var port int
	if err = s.Store.DB.QueryRowContext(r.Context(), `SELECT COALESCE(mail_port,0) FROM accounts WHERE id=$1`, aid).Scan(&port); err != nil {
		s.internal(w, err)
		return
	}
	out := map[string]any{"data": list, "port": port, "listen_host": "127.0.0.1", "transport": "ssh_tunnel", "limits": map[string]int{"max_mailboxes": 20, "max_records": 40}, "capabilities": map[string]bool{"imap": true, "lmtp_local": true, "public_listener": false, "sending": false, "mail_storage_in_account_quota": true, "per_mailbox_quota": false}}
	if applied, e := s.mailboxApplied(r.Context(), a.Username); e == nil {
		out["applied"] = applied
	} else {
		out["status_error"] = "Chưa xác nhận được trạng thái mailbox từ agent."
	}
	writeJSON(w, 200, out)
}

func (s *Server) mutateMailbox(w http.ResponseWriter, r *http.Request) {
	if current(r).AccountID != "" {
		problem(w, 403, "forbidden", "global credentials required")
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
		problem(w, 409, "conflict", "hosting must be ready or failed for mailbox maintenance")
		return
	}
	bid := r.PathValue("mailbox_id")
	action := "mailbox.create"
	if bid == "" {
		if a.Lifecycle != "ready" || len(a.Restrictions) > 0 {
			problem(w, 409, "conflict", "hosting must be ready and unrestricted")
			return
		}
		var in struct {
			MailDomainID string `json:"mail_domain_id"`
			LocalPart    string `json:"local_part"`
			Password     string `json:"password"`
		}
		if !decode(w, r, &in) {
			return
		}
		if !mailboxLocalPattern.MatchString(in.LocalPart) || strings.Contains(in.LocalPart, "..") || strings.HasSuffix(in.LocalPart, ".") || !mailboxPasswordValid(in.Password) {
			problem(w, 400, "invalid_mailbox", "lowercase local_part required; password must be 12-128 non-space printable ASCII bytes")
			return
		}
		d, e := scanMailDomain(tx.QueryRowContext(r.Context(), `SELECT `+mailDomainColumns+mailDomainFrom+`WHERE m.id=$1 AND m.account_id=$2 FOR UPDATE OF m`, in.MailDomainID, aid))
		if errors.Is(e, sql.ErrNoRows) {
			problem(w, 404, "not_found", "email domain not found")
			return
		}
		if e != nil {
			s.internal(w, e)
			return
		}
		if !d.OwnershipVerified {
			problem(w, 409, "domain_not_verified", "email domain ownership proof must be current")
			return
		}
		if len(in.LocalPart)+1+len(d.Hostname) > 254 {
			problem(w, 400, "invalid_mailbox", "email address exceeds 254 bytes")
			return
		}
		var present, total int
		if err = tx.QueryRowContext(r.Context(), `SELECT count(*) FILTER(WHERE state='present'),count(*) FROM hosting_mailboxes WHERE account_id=$1`, aid).Scan(&present, &total); err != nil {
			s.internal(w, err)
			return
		}
		if present >= 20 || total >= 40 {
			problem(w, 409, "capacity_exhausted", "mailbox technical record limit reached")
			return
		}
		h, e := mailboxPasswordHash(r.Context(), in.Password)
		in.Password = ""
		if e != nil {
			s.mailboxHashError(w, e)
			return
		}
		bid = id("mbx_")
		_, err = tx.ExecContext(r.Context(), `INSERT INTO hosting_mailboxes(id,account_id,mail_domain_id,local_part,password_hash) VALUES($1,$2,$3,$4,$5)`, bid, aid, in.MailDomainID, in.LocalPart, h)
		if err == nil {
			err = allocateMailPort(r.Context(), tx, aid)
		}
	} else {
		var in struct {
			Password         string `json:"password,omitempty"`
			ExpectedRevision int    `json:"expected_revision"`
		}
		if !decode(w, r, &in) {
			return
		}
		b, e := scanMailbox(tx.QueryRowContext(r.Context(), `SELECT `+mailboxColumns+mailboxFrom+`WHERE b.id=$1 AND b.account_id=$2 FOR UPDATE OF b`, bid, aid))
		if errors.Is(e, sql.ErrNoRows) {
			problem(w, 404, "not_found", "mailbox not found")
			return
		}
		if e != nil {
			s.internal(w, e)
			return
		}
		if in.ExpectedRevision != b.Revision || b.Revision >= 2147483646 || b.State != "present" {
			problem(w, 409, "revision_conflict", "mailbox changed; refresh before retrying")
			return
		}
		if r.Method == http.MethodDelete {
			if in.Password != "" {
				problem(w, 400, "invalid_request", "password is not accepted for deletion")
				return
			}
			action = "mailbox.delete"
			_, err = tx.ExecContext(r.Context(), `UPDATE hosting_mailboxes SET state='absent',password_hash='',revision=revision+1 WHERE id=$1`, bid)
		} else {
			if !mailboxPasswordValid(in.Password) {
				problem(w, 400, "invalid_password", "password must be 12-128 non-space printable ASCII bytes")
				return
			}
			h, e := mailboxPasswordHash(r.Context(), in.Password)
			in.Password = ""
			if e != nil {
				s.mailboxHashError(w, e)
				return
			}
			action = "mailbox.password"
			_, err = tx.ExecContext(r.Context(), `UPDATE hosting_mailboxes SET password_hash=$2,revision=revision+1 WHERE id=$1`, bid, h)
		}
	}
	if err != nil {
		s.mutationError(w, err)
		return
	}
	job, err := enqueueMailboxApply(r.Context(), tx, aid)
	if err != nil {
		s.mutationError(w, err)
		return
	}
	s.finishMutation(w, r, tx, key, fp, job, aid, action+":"+bid)
}

func (s *Server) mailboxHashError(w http.ResponseWriter, err error) {
	if errors.Is(err, errMailboxHashBusy) {
		problem(w, 503, "busy", "password hashing busy; retry with the same idempotency key")
		return
	}
	s.internal(w, err)
}

func allocateMailPort(ctx context.Context, tx *sql.Tx, aid string) error {
	var port int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(mail_port,0) FROM accounts WHERE id=$1`, aid).Scan(&port); err != nil {
		return err
	}
	if port > 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(20870004)`); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, `SELECT p FROM generate_series(40000,49999) p WHERE NOT EXISTS(SELECT 1 FROM accounts WHERE mail_port=p) ORDER BY p LIMIT 1`).Scan(&port); err != nil {
		return fmt.Errorf("mail port allocation unavailable")
	}
	_, err := tx.ExecContext(ctx, `UPDATE accounts SET mail_port=$2 WHERE id=$1`, aid, port)
	return err
}

func enqueueMailboxApply(ctx context.Context, tx *sql.Tx, aid string) (string, error) {
	job, err := enqueue(ctx, tx, aid, "apply")
	if err == nil {
		_, err = tx.ExecContext(ctx, `UPDATE accounts SET lifecycle='provisioning',mail_next_expiry=NULL WHERE id=$1`, aid)
	}
	return job, err
}

type mailDesired struct {
	AccountID  string        `json:"account_id"`
	Generation int64         `json:"generation"`
	Port       int           `json:"port"`
	Mailboxes  []mailboxSpec `json:"mailboxes"`
	Suspended  bool          `json:"suspended"`
}
type mailboxSpec struct {
	ID             string     `json:"id"`
	Address        string     `json:"address"`
	PasswordHash   string     `json:"password_hash"`
	State          string     `json:"state"`
	ProofVerified  bool       `json:"proof_verified"`
	ProofExpiresAt *time.Time `json:"proof_expires_at"`
	DomainPresent  bool       `json:"domain_present"`
}

func (s *Store) mailDesired(ctx context.Context, a Account, generation int64) (*mailDesired, error) {
	d := &mailDesired{AccountID: a.ID, Generation: generation, Mailboxes: []mailboxSpec{}, Suspended: externalSuspension(a.Restrictions)}
	if err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(mail_port,0) FROM accounts WHERE id=$1`, a.ID).Scan(&d.Port); err != nil {
		return nil, err
	}
	if d.Port == 0 {
		return nil, nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT b.id,b.local_part||'@'||d.hostname,b.password_hash,b.state,m.state='verified',m.verification_expires_at,d.state='present'`+mailboxFrom+`WHERE b.account_id=$1 ORDER BY b.id`, a.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var b mailboxSpec
		if err = rows.Scan(&b.ID, &b.Address, &b.PasswordHash, &b.State, &b.ProofVerified, &b.ProofExpiresAt, &b.DomainPresent); err != nil {
			return nil, err
		}
		d.Mailboxes = append(d.Mailboxes, b)
	}
	return d, rows.Err()
}

// The native timer enforces the deadline even while this worker is offline.
func (w *Worker) monitorMail(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := w.queueExpiredMail(ctx); err != nil {
				slog.Error("mail expiry reconciliation failed", "error", err)
			}
		}
	}
}
func (w *Worker) queueExpiredMail(ctx context.Context) error {
	tx, err := w.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var aid string
	err = tx.QueryRowContext(ctx, `SELECT id FROM accounts a WHERE mail_next_expiry<=clock_timestamp() AND lifecycle='ready' AND NOT EXISTS(SELECT 1 FROM jobs j WHERE j.account_id=a.id AND j.status IN ('queued','running')) ORDER BY mail_next_expiry LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&aid)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err = enqueueMailboxApply(ctx, tx, aid); err != nil {
		return err
	}
	return tx.Commit()
}
