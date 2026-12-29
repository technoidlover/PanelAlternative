package control

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"
)

const mailTXTLabel = "_hosting-native-mail."

type MailChallenge struct {
	Name      string    `json:"name"`
	Value     string    `json:"value"`
	ExpiresAt time.Time `json:"expires_at"`
}
type MailDomain struct {
	ID                    string         `json:"id"`
	DomainID              string         `json:"domain_id"`
	Hostname              string         `json:"hostname"`
	State                 string         `json:"state"`
	Revision              int            `json:"revision"`
	OwnershipVerified     bool           `json:"ownership_verified"`
	DomainPresent         bool           `json:"domain_present"`
	ChallengeValid        bool           `json:"challenge_valid"`
	Challenge             *MailChallenge `json:"challenge"`
	VerifiedAt            *time.Time     `json:"verified_at"`
	VerificationExpiresAt *time.Time     `json:"verification_expires_at"`
	CreatedAt             time.Time      `json:"created_at"`
}

const mailDomainColumns = `m.id,m.domain_id,d.hostname,m.state,m.revision,m.challenge_value,m.challenge_expires_at,m.verified_at,m.verification_expires_at,m.created_at,d.state='present',m.state='verified' AND m.verification_expires_at>clock_timestamp() AND d.state='present' AND owner_account.lifecycle NOT IN ('deleting','deleted'),m.state<>'revoked' AND m.challenge_expires_at>clock_timestamp() AND d.state='present' AND owner_account.lifecycle NOT IN ('deleting','deleted')`
const mailDomainFrom = ` FROM hosting_mail_domains m JOIN hosting_domains d ON d.id=m.domain_id AND d.account_id=m.account_id JOIN accounts owner_account ON owner_account.id=m.account_id `

func scanMailDomain(row scanner) (MailDomain, error) {
	var d MailDomain
	var value string
	var expires time.Time
	err := row.Scan(&d.ID, &d.DomainID, &d.Hostname, &d.State, &d.Revision, &value, &expires, &d.VerifiedAt, &d.VerificationExpiresAt, &d.CreatedAt, &d.DomainPresent, &d.OwnershipVerified, &d.ChallengeValid)
	if err == nil && d.State != "revoked" {
		d.Challenge = &MailChallenge{Name: mailTXTLabel + d.Hostname, Value: value, ExpiresAt: expires}
	}
	return d, err
}

func (s *Server) mailDomains(w http.ResponseWriter, r *http.Request) {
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
	rows, err := s.Store.DB.QueryContext(r.Context(), `SELECT `+mailDomainColumns+mailDomainFrom+`WHERE m.account_id=$1 ORDER BY d.hostname`, aid)
	if err != nil {
		s.internal(w, err)
		return
	}
	defer rows.Close()
	list := []MailDomain{}
	for rows.Next() {
		d, e := scanMailDomain(rows)
		if e != nil {
			s.internal(w, e)
			return
		}
		list = append(list, d)
	}
	if err = rows.Err(); err != nil {
		s.internal(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": list, "limits": map[string]int{"max_domains": 20, "max_records": 40, "challenge_hours": 24, "proof_days": 7}, "capabilities": map[string]bool{"domain_ownership_verification": true, "mailboxes": false, "delivery": false, "sending": false}})
}

func (s *Server) mutateMailDomain(w http.ResponseWriter, r *http.Request) {
	if current(r).AccountID != "" {
		problem(w, 403, "forbidden", "global credentials required")
		return
	}
	tx, key, fp := s.syncMutationTx(w, r)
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
	if a.Lifecycle == "deleting" {
		problem(w, 409, "conflict", "hosting deletion pending")
		return
	}
	mid := r.PathValue("mail_domain_id")
	status := 200
	action := "mail_domain.create"
	ready := func() bool {
		if a.Lifecycle != "ready" || len(a.Restrictions) > 0 {
			problem(w, 409, "conflict", "hosting must be ready and unrestricted")
			return false
		}
		return true
	}
	if mid == "" {
		if !ready() {
			return
		}
		var in struct {
			Hostname string `json:"hostname"`
		}
		if !decode(w, r, &in) {
			return
		}
		hostname, e := normalizedAlias(in.Hostname)
		if e != nil || len(mailTXTLabel+hostname) > 253 {
			problem(w, 400, "invalid_domain", "invalid email domain or DNS challenge name too long")
			return
		}
		var did string
		err = tx.QueryRowContext(r.Context(), `SELECT id FROM hosting_domains WHERE account_id=$1 AND hostname=$2 AND state='present'`, aid, hostname).Scan(&did)
		if errors.Is(err, sql.ErrNoRows) {
			problem(w, 400, "invalid_domain", "email domain must be a present primary or alias of this hosting")
			return
		}
		if err != nil {
			s.internal(w, err)
			return
		}
		var present, total int
		if err = tx.QueryRowContext(r.Context(), `SELECT count(*) FILTER(WHERE state<>'revoked'),count(*) FROM hosting_mail_domains WHERE account_id=$1`, aid).Scan(&present, &total); err != nil {
			s.internal(w, err)
			return
		}
		if present >= 20 || total >= 40 {
			problem(w, 409, "capacity_exhausted", "email domain technical record limit reached")
			return
		}
		mid = id("maildom_")
		_, err = tx.ExecContext(r.Context(), `INSERT INTO hosting_mail_domains(id,account_id,domain_id,challenge_value,challenge_expires_at) VALUES($1,$2,$3,$4,clock_timestamp()+interval '24 hours')`, mid, aid, did, "hosting-native-mail="+secret())
		status = 201
	} else {
		var in struct {
			ExpectedRevision int `json:"expected_revision"`
		}
		if !decode(w, r, &in) {
			return
		}
		if in.ExpectedRevision < 1 {
			problem(w, 400, "invalid_revision", "expected_revision must be positive")
			return
		}
		d, e := scanMailDomain(tx.QueryRowContext(r.Context(), `SELECT `+mailDomainColumns+mailDomainFrom+`WHERE m.account_id=$1 AND m.id=$2 FOR UPDATE OF m`, aid, mid))
		if errors.Is(e, sql.ErrNoRows) {
			problem(w, 404, "not_found", "email domain not found")
			return
		}
		if e != nil {
			s.internal(w, e)
			return
		}
		if d.Revision != in.ExpectedRevision {
			problem(w, 409, "revision_conflict", "email domain changed; refresh before retrying")
			return
		}
		if d.Revision >= 2147483646 {
			problem(w, 409, "capacity_exhausted", "revision limit reached")
			return
		}
		switch {
		case r.Method == http.MethodDelete:
			action = "mail_domain.revoke"
			_, err = tx.ExecContext(r.Context(), `UPDATE hosting_mail_domains SET state='revoked',challenge_value='',challenge_expires_at=clock_timestamp(),verified_at=NULL,verification_expires_at=NULL,revision=revision+1 WHERE id=$1`, mid)
		case strings.HasSuffix(r.URL.Path, "/challenge"):
			if !d.DomainPresent {
				problem(w, 409, "domain_absent", "website domain is no longer present")
				return
			}
			if d.State == "revoked" {
				var active int
				if err = tx.QueryRowContext(r.Context(), `SELECT count(*) FROM hosting_mail_domains WHERE account_id=$1 AND state<>'revoked'`, aid).Scan(&active); err != nil {
					s.internal(w, err)
					return
				}
				if active >= 20 {
					problem(w, 409, "capacity_exhausted", "email domain active record limit reached")
					return
				}
			}
			action = "mail_domain.challenge"
			_, err = tx.ExecContext(r.Context(), `UPDATE hosting_mail_domains SET state='pending',challenge_value=$2,challenge_expires_at=clock_timestamp()+interval '24 hours',verified_at=NULL,verification_expires_at=NULL,revision=revision+1 WHERE id=$1`, mid, "hosting-native-mail="+secret())
		default:
			if !ready() {
				return
			}
			if !d.ChallengeValid || d.Challenge == nil {
				problem(w, 409, "challenge_expired", "rotate the DNS challenge before verifying")
				return
			}
			lookup := s.LookupTXT
			if lookup == nil {
				lookup = net.DefaultResolver.LookupTXT
			}
			ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
			records, dnsErr := lookup(ctx, d.Challenge.Name)
			cancel()
			if dnsErr != nil {
				var dns *net.DNSError
				if errors.As(dnsErr, &dns) && dns.IsNotFound {
					problem(w, 409, "dns_not_verified", "matching TXT record not found")
				} else {
					problem(w, 503, "dns_unavailable", "DNS lookup unavailable; retry later")
				}
				return
			}
			found := false
			for _, record := range records {
				if record == d.Challenge.Value {
					found = true
					break
				}
			}
			if !found {
				problem(w, 409, "dns_not_verified", "matching TXT record not found")
				return
			}
			action = "mail_domain.verify"
			var result sql.Result
			result, err = tx.ExecContext(r.Context(), `UPDATE hosting_mail_domains SET state='verified',verified_at=clock_timestamp(),verification_expires_at=clock_timestamp()+interval '7 days',revision=revision+1 WHERE id=$1 AND challenge_expires_at>clock_timestamp() AND revision=$2`, mid, in.ExpectedRevision)
			if err == nil {
				affected, e := result.RowsAffected()
				if e != nil {
					s.internal(w, e)
					return
				}
				if affected != 1 {
					problem(w, 409, "challenge_expired", "DNS challenge expired during lookup")
					return
				}
			}
		}
	}
	if err != nil {
		s.mutationError(w, err)
		return
	}
	out, err := scanMailDomain(tx.QueryRowContext(r.Context(), `SELECT `+mailDomainColumns+mailDomainFrom+`WHERE m.account_id=$1 AND m.id=$2`, aid, mid))
	if err != nil {
		s.internal(w, err)
		return
	}
	response := map[string]any{"mail_domain": out}
	var hasMailboxes bool
	if err = tx.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM hosting_mailboxes WHERE account_id=$1 AND mail_domain_id=$2 AND state='present')`, aid, mid).Scan(&hasMailboxes); err != nil {
		s.internal(w, err)
		return
	}
	if hasMailboxes {
		job, e := enqueueMailboxApply(r.Context(), tx, aid)
		if e != nil {
			s.mutationError(w, e)
			return
		}
		response["job_id"] = job
	}
	s.finishSyncMutation(w, r, tx, key, fp, action+":"+mid, aid, status, response)
}
