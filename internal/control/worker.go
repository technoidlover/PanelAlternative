package control

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"
)

type Worker struct {
	Store       *Store
	Client      *http.Client
	Probe       func(context.Context, Account, bool) error
	quotaMu     sync.Mutex
	quotaCursor string
}

func NewWorker(store *Store, socket string) *Worker {
	tr := &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}
	return &Worker{Store: store, Client: &http.Client{Transport: tr, Timeout: 45 * time.Second}, Probe: probeStaticVhost}
}
func (w *Worker) Run(ctx context.Context) {
	go w.monitorQuota(ctx)
	go w.monitorMail(ctx)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if e := w.Step(ctx); e != nil {
				slog.Error("worker step", "error", e)
			}
		}
	}
}
func (w *Worker) Step(ctx context.Context) error {
	tx, e := w.Store.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var jid string
	e = tx.QueryRowContext(ctx, `SELECT id FROM jobs WHERE (status='queued' AND run_after<=now()) OR (status='running' AND lease_until<now()) ORDER BY created_at FOR UPDATE SKIP LOCKED LIMIT 1`).Scan(&jid)
	if e == sql.ErrNoRows {
		return nil
	}
	if e != nil {
		return e
	}
	j, e := scanJob(tx.QueryRowContext(ctx, `UPDATE jobs SET status='running',attempts=attempts+1,lease_until=now()+interval '2 minutes',updated_at=now() WHERE id=$1 RETURNING `+jobColumns, jid))
	if e != nil {
		return e
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	a, e := w.Store.account(ctx, j.AccountID)
	if e != nil {
		return e
	}
	if j.Operation == "database_backup" || j.Operation == "database_backup_delete" {
		return w.complete(ctx, j, w.executeDatabaseBackup(ctx, j, a))
	}
	domains, domainErr := w.Store.hostingDomains(ctx, a.ID)
	if domainErr != nil {
		return w.complete(ctx, j, domainErr)
	}
	path := "/v1/accounts/apply"
	var payload any
	if j.Operation == "delete" {
		path = "/v1/accounts/delete"
		payload = map[string]any{"username": a.Username, "account_id": a.ID, "generation": j.Generation}
	} else {
		p := a.effectivePlan()
		payload = map[string]any{"username": a.Username, "account_id": a.ID, "generation": j.Generation, "hostname": a.Hostname, "suspended": externalSuspension(a.Restrictions), "cpu_percent": p.CPUPercent, "memory_bytes": p.MemoryBytes, "tasks_max": p.TasksMax, "disk_bytes": p.DiskBytes, "inodes": p.Inodes}
		if p.DiskBytes == 0 {
			payload.(map[string]any)["disk_unlimited"] = true
		}
		mail, mailErr := w.Store.mailDesired(ctx, a, j.Generation)
		if mailErr != nil {
			return w.complete(ctx, j, mailErr)
		}
		if mail != nil {
			payload.(map[string]any)["mail"] = mail
		}
		sftp, _, sftpErr := w.Store.sftpDesired(ctx, a.ID)
		if sftpErr != nil {
			return w.complete(ctx, j, sftpErr)
		}
		if sftp.Port > 0 || sftp.Enabled || len(sftp.PublicKeys) > 0 {
			payload.(map[string]any)["sftp"] = sftp
		}
		aliases := []string{}
		for _, d := range domains {
			if d.Kind == "alias" && d.State == "present" {
				aliases = append(aliases, d.Hostname)
			}
		}
		if len(aliases) > 0 {
			payload.(map[string]any)["aliases"] = aliases
		}
		databases, databaseErr := w.Store.hostingDatabases(ctx, a.ID)
		if databaseErr != nil {
			return w.complete(ctx, j, databaseErr)
		}
		if len(databases) > 0 {
			users, userErr := w.Store.databaseUsersDesired(ctx, a.ID)
			if userErr != nil {
				return w.complete(ctx, j, userErr)
			}
			resources := make([]map[string]any, 0, len(databases))
			for _, d := range databases {
				resource := map[string]any{"id": d.ID, "engine": d.Engine, "name": d.Name, "state": d.State}
				if len(users[d.ID]) > 0 {
					resource["users"] = users[d.ID]
				}
				resources = append(resources, resource)
			}
			payload.(map[string]any)["databases"] = resources
		}
		if a.Runtime != "" && a.Runtime != "static" {
			m := payload.(map[string]any)
			m["runtime"] = a.Runtime
			m["runtime_version"] = a.RuntimeVersion
			if usesAppPort(a.Runtime) {
				m["node_port"] = a.NodePort
				m["entrypoint"] = a.Entrypoint
			}
		}
	}
	b, e := json.Marshal(payload)
	if e != nil {
		return w.complete(ctx, j, e)
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, "http://agent"+path, bytes.NewReader(b))
	if e != nil {
		return w.complete(ctx, j, e)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, e := w.Client.Do(req)
	var quotaOutcome *bool
	if e == nil {
		defer resp.Body.Close()
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, 8192))
		if readErr != nil {
			e = readErr
		} else if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			e = fmt.Errorf("agent returned HTTP %d", resp.StatusCode)
			slog.Error("agent rejected job", "job", j.ID, "response", string(data))
		} else {
			var result struct {
				Status         string `json:"status"`
				QuotaOverLimit *bool  `json:"quota_over_limit"`
			}
			if json.Unmarshal(data, &result) != nil || (j.Operation == "delete" && result.Status != "deleted") || (j.Operation != "delete" && result.Status != "applied") {
				e = fmt.Errorf("invalid agent success response")
			} else if j.Operation != "delete" {
				quotaOutcome = result.QuotaOverLimit
				if quotaOutcome != nil {
					a.Restrictions = setRestriction(a.Restrictions, "disk_over_limit", *quotaOutcome)
				}
			}
		}
	}
	if e == nil && j.Operation == "database_restore" {
		e = w.executeDatabaseBackup(ctx, j, a)
	}
	if e == nil && w.Probe != nil {
		e = w.probeDomains(ctx, a, j.Operation == "delete", domains)
	}
	return w.completeWithQuota(ctx, j, e, quotaOutcome)
}

func (w *Worker) probeDomains(ctx context.Context, account Account, deleted bool, domains []HostingDomain) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := w.Probe(ctx, account, deleted); err != nil {
		return err
	}
	for _, domain := range domains {
		if domain.Kind != "alias" {
			continue
		}
		probeAccount := account
		probeAccount.Hostname = domain.Hostname
		if err := w.Probe(ctx, probeAccount, deleted || domain.State == "absent"); err != nil {
			return err
		}
	}
	return nil
}
func probeStaticVhost(ctx context.Context, a Account, deleted bool) error {
	return probeStaticVhostAt(ctx, a, deleted, "http://127.0.0.1/")
}
func probeStaticVhostAt(ctx context.Context, a Account, deleted bool, target string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	transport := &http.Transport{DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		req, e := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if e != nil {
			return e
		}
		req.Host = a.Hostname
		resp, e := client.Do(req)
		if e == nil {
			account := resp.Header.Get("X-Hosting-Native-Account")
			state := resp.Header.Get("X-Hosting-Native-State")
			runtime := resp.Header.Get("X-Hosting-Native-Runtime")
			runtimeMatches := a.Runtime == "" || runtime == a.Runtime
			healthy := len(a.Restrictions) > 0 || a.Runtime != "php" && !usesAppPort(a.Runtime) || resp.StatusCode != 502 && resp.StatusCode != 503 && resp.StatusCode != 504
			resp.Body.Close()
			wanted := "active"
			if len(a.Restrictions) > 0 {
				wanted = "suspended"
			}
			if deleted && account != a.Username || !deleted && account == a.Username && state == wanted && runtimeMatches && healthy {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("vhost did not reach requested state before timeout")
		case <-ticker.C:
		}
	}
}
func (w *Worker) complete(ctx context.Context, j Job, operationErr error) error {
	return w.completeWithQuota(ctx, j, operationErr, nil)
}
func (w *Worker) completeWithQuota(ctx context.Context, j Job, operationErr error, quotaOutcome *bool) error {
	tx, e := w.Store.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var status string
	var attempt int
	e = tx.QueryRowContext(ctx, `SELECT status,attempts FROM jobs WHERE id=$1 FOR UPDATE`, j.ID).Scan(&status, &attempt)
	if e != nil {
		return e
	}
	if status != "running" || attempt != j.Attempts {
		return nil
	}
	if quotaOutcome != nil && j.Operation != "delete" {
		var raw []byte
		if e = tx.QueryRowContext(ctx, `SELECT restrictions FROM accounts WHERE id=$1 FOR UPDATE`, j.AccountID).Scan(&raw); e != nil {
			return e
		}
		var restrictions []string
		if e = json.Unmarshal(raw, &restrictions); e != nil {
			return e
		}
		raw, e = json.Marshal(setRestriction(restrictions, "disk_over_limit", *quotaOutcome))
		if e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, `UPDATE accounts SET restrictions=$2 WHERE id=$1`, j.AccountID, raw); e != nil {
			return e
		}
	}
	if operationErr != nil {
		message := "node agent operation failed; consult operator logs"
		slog.Error("job failed", "job", j.ID, "attempt", j.Attempts, "error", operationErr)
		next := "queued"
		if j.Attempts >= 5 {
			next = "failed"
		}
		_, e = tx.ExecContext(ctx, `UPDATE jobs SET status=$2,error=$3,lease_until=NULL,run_after=now()+($4*interval '1 second'),updated_at=now() WHERE id=$1`, j.ID, next, message, j.Attempts*5)
		if e == nil && next == "failed" {
			if j.Operation == "database_backup" || j.Operation == "database_backup_delete" {
				_, e = tx.ExecContext(ctx, `UPDATE hosting_database_backups b SET status='failed' FROM database_backup_tasks t WHERE t.job_id=$1 AND b.id=t.backup_id AND b.account_id=t.account_id AND b.status<>'absent'`, j.ID)
			} else {
				_, e = tx.ExecContext(ctx, `UPDATE accounts SET lifecycle=CASE WHEN $2='delete' THEN 'deleting' ELSE 'failed' END WHERE id=$1`, j.AccountID, j.Operation)
			}
		}
	} else {
		_, e = tx.ExecContext(ctx, `UPDATE jobs SET status='succeeded',error='',lease_until=NULL,updated_at=now() WHERE id=$1`, j.ID)
		lifecycle := "ready"
		if j.Operation == "delete" {
			lifecycle = "deleted"
		}
		if e == nil && j.Operation != "database_backup" && j.Operation != "database_backup_delete" {
			_, e = tx.ExecContext(ctx, `UPDATE accounts SET lifecycle=$2 WHERE id=$1`, j.AccountID, lifecycle)
		}
		if e == nil && j.Operation != "delete" {
			_, e = tx.ExecContext(ctx, `UPDATE accounts SET mail_next_expiry=(SELECT min(m.verification_expires_at) FROM hosting_mailboxes b JOIN hosting_mail_domains m ON m.id=b.mail_domain_id AND m.account_id=b.account_id JOIN hosting_domains d ON d.id=m.domain_id AND d.account_id=m.account_id WHERE b.account_id=$1 AND b.state='present' AND m.state='verified' AND d.state='present' AND m.verification_expires_at>clock_timestamp()) WHERE id=$1`, j.AccountID)
		}
		if e == nil && j.Operation == "delete" {
			_, e = tx.ExecContext(ctx, `UPDATE hosting_mailboxes SET state='absent',password_hash='',revision=revision+CASE WHEN revision<2147483646 THEN 1 ELSE 0 END WHERE account_id=$1 AND state<>'absent'`, j.AccountID)
			if e == nil {
				_, e = tx.ExecContext(ctx, `UPDATE accounts SET mail_port=NULL,mail_next_expiry=NULL WHERE id=$1`, j.AccountID)
			}
		}
		if e == nil && j.Operation == "delete" {
			_, e = tx.ExecContext(ctx, `UPDATE hosting_mail_domains SET state='revoked',challenge_value='',challenge_expires_at=clock_timestamp(),verified_at=NULL,verification_expires_at=NULL,revision=revision+CASE WHEN revision<2147483646 THEN 1 ELSE 0 END WHERE account_id=$1 AND state<>'revoked'`, j.AccountID)
		}
		if e == nil && j.Operation == "delete" {
			_, e = tx.ExecContext(ctx, `UPDATE accounts SET node_port=NULL WHERE id=$1`, j.AccountID)
			if e == nil {
				_, e = tx.ExecContext(ctx, `UPDATE panel_credentials SET enabled=false,password_hash='',revision=LEAST(revision+1,2147483646),failed_attempts=0,blocked_until=NULL,updated_at=now() WHERE account_id=$1`, j.AccountID)
			}
			if e == nil {
				_, e = tx.ExecContext(ctx, `UPDATE hosting_database_backups SET status='absent',size_bytes=0,sha256='' WHERE account_id=$1`, j.AccountID)
			}
			if e == nil {
				_, e = tx.ExecContext(ctx, `UPDATE hosting_database_users SET state='absent',password_hash='',revision=LEAST(revision+1,2147483646) WHERE account_id=$1 AND state='present'`, j.AccountID)
			}
			if e == nil {
				_, e = tx.ExecContext(ctx, `UPDATE hosting_databases SET state='absent' WHERE account_id=$1`, j.AccountID)
			}
			if e == nil {
				_, e = tx.ExecContext(ctx, `UPDATE hosting_domains SET state='absent' WHERE account_id=$1`, j.AccountID)
			}
			if e == nil {
				_, e = tx.ExecContext(ctx, `UPDATE accounts SET sftp_enabled=false,sftp_port=NULL WHERE id=$1`, j.AccountID)
			}
			if e == nil {
				_, e = tx.ExecContext(ctx, `UPDATE hosting_sftp_keys SET state='absent' WHERE account_id=$1`, j.AccountID)
			}
		}
	}
	if e != nil {
		return e
	}
	return tx.Commit()
}
