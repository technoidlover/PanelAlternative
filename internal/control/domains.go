package control

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
)

const maxDomainAliases = 20
const maxDomainRecords = 40

type HostingDomain struct {
	ID        string    `json:"id"`
	Hostname  string    `json:"hostname"`
	Kind      string    `json:"kind"`
	State     string    `json:"state"`
	CreatedAt time.Time `json:"created_at"`
}

func normalizedAlias(hostname string) (string, error) {
	for _, b := range []byte(hostname) {
		if b > 127 {
			return "", errors.New("hostname must be ASCII; supply punycode for an international domain")
		}
	}
	hostname = strings.ToLower(hostname)
	if !validHostname(hostname) {
		return "", errors.New("hostname must be an ASCII DNS name without wildcard, IP, port or trailing dot")
	}
	return hostname, nil
}

func (s *Store) hostingDomains(ctx context.Context, aid string) ([]HostingDomain, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,hostname,kind,state,created_at FROM hosting_domains WHERE account_id=$1 ORDER BY kind DESC,hostname`, aid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	domains := []HostingDomain{}
	for rows.Next() {
		var d HostingDomain
		if err := rows.Scan(&d.ID, &d.Hostname, &d.Kind, &d.State, &d.CreatedAt); err != nil {
			return nil, err
		}
		domains = append(domains, d)
	}
	return domains, rows.Err()
}

func (s *Server) domains(w http.ResponseWriter, r *http.Request) {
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
	domains, err := s.Store.hostingDomains(r.Context(), aid)
	if err != nil {
		s.internal(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{
		"data":         domains,
		"limits":       map[string]int{"max_aliases": maxDomainAliases, "max_records": maxDomainRecords},
		"capabilities": map[string]bool{"dns_management": false, "website_tls": false, "ownership_verification": false},
	})
}

func (s *Server) mutateDomain(w http.ResponseWriter, r *http.Request) {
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
	action := "domain.create"
	if r.Method == http.MethodDelete {
		action = "domain.delete"
		var kind string
		err = tx.QueryRowContext(r.Context(), `SELECT kind FROM hosting_domains WHERE account_id=$1 AND id=$2`, aid, r.PathValue("domain_id")).Scan(&kind)
		if errors.Is(err, sql.ErrNoRows) {
			problem(w, 404, "not_found", "domain not found")
			return
		}
		if err != nil {
			s.internal(w, err)
			return
		}
		if kind == "primary" {
			problem(w, 400, "primary_domain", "primary domain cannot be removed separately")
			return
		}
		var mailActive bool
		if err = tx.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM hosting_mail_domains WHERE account_id=$1 AND domain_id=$2 AND state<>'revoked')`, aid, r.PathValue("domain_id")).Scan(&mailActive); err != nil {
			s.internal(w, err)
			return
		}
		if mailActive {
			problem(w, 409, "mail_domain_exists", "revoke the email domain before removing its website alias")
			return
		}
		_, err = tx.ExecContext(r.Context(), `UPDATE hosting_domains SET state='absent' WHERE account_id=$1 AND id=$2`, aid, r.PathValue("domain_id"))
	} else {
		if a.Lifecycle != "ready" || len(a.Restrictions) > 0 {
			problem(w, 409, "conflict", "hosting must be ready and unsuspended to add a domain")
			return
		}
		var in struct {
			Hostname string `json:"hostname"`
		}
		if !decode(w, r, &in) {
			return
		}
		hostname, validationErr := normalizedAlias(in.Hostname)
		if validationErr != nil {
			problem(w, 400, "invalid_domain", validationErr.Error())
			return
		}
		var present, total int
		if err = tx.QueryRowContext(r.Context(), `SELECT count(*) FILTER(WHERE state='present'),count(*) FROM hosting_domains WHERE account_id=$1 AND kind='alias'`, aid).Scan(&present, &total); err != nil {
			s.internal(w, err)
			return
		}
		if present >= maxDomainAliases || total >= maxDomainRecords {
			problem(w, 409, "capacity_exhausted", "domain technical record limit reached")
			return
		}
		_, err = tx.ExecContext(r.Context(), `INSERT INTO hosting_domains(id,account_id,hostname,kind,state) VALUES($1,$2,$3,'alias','present')`, id("dom_"), aid, hostname)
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
