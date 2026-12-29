package control

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"time"
)

type quotaSample struct {
	FilesystemQuota bool      `json:"filesystem_quota"`
	UsedBytes       int64     `json:"disk_used_bytes"`
	LimitBytes      int64     `json:"disk_limit_bytes"`
	UsedInodes      int64     `json:"inodes_used"`
	LimitInodes     int64     `json:"inodes_limit"`
	OverLimit       bool      `json:"over_limit"`
	SampledAt       time.Time `json:"sampled_at"`
	DBAccounting    bool      `json:"db_accounting"`
	MailAccounting  bool      `json:"mail_accounting"`
}

func externalSuspension(restrictions []string) bool {
	for _, r := range restrictions {
		if r != "disk_over_limit" {
			return true
		}
	}
	return false
}
func quotaOver(s quotaSample, disk, inodes int64) bool {
	return (disk > 0 && s.UsedBytes >= disk) || s.UsedInodes >= inodes
}

func readQuota(ctx context.Context, client *http.Client, username string) (quotaSample, error) {
	var out quotaSample
	if client == nil {
		return out, errors.New("quota unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, "GET", "http://agent/v1/quota?username="+url.QueryEscape(username), nil)
	if e != nil {
		return out, e
	}
	res, e := client.Do(req)
	if e != nil {
		return out, errors.New("quota agent unavailable")
	}
	defer res.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(res.Body, 16385))
	if e != nil || len(raw) > 16384 || res.StatusCode != 200 || json.Unmarshal(raw, &out) != nil {
		return quotaSample{}, errors.New("quota agent unavailable")
	}
	age := time.Since(out.SampledAt)
	if !out.FilesystemQuota || out.UsedBytes < 0 || out.UsedInodes < 0 || (out.LimitBytes != 0 && (out.LimitBytes < 8388608 || out.LimitBytes > 8589934592 || out.LimitBytes%1024 != 0)) || out.LimitInodes < 32 || out.LimitInodes > 1000000 || out.DBAccounting || out.MailAccounting || out.SampledAt.IsZero() || age > 30*time.Second || age < -30*time.Second || out.OverLimit != quotaOver(out, out.LimitBytes, out.LimitInodes) {
		return quotaSample{}, errors.New("invalid quota sample")
	}
	return out, nil
}
func (s *Server) quotaCapability(ctx context.Context) bool {
	if s.AgentClient == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, "GET", "http://agent/healthz", nil)
	if e != nil {
		return false
	}
	res, e := s.AgentClient.Do(req)
	if e != nil {
		return false
	}
	defer res.Body.Close()
	var body struct {
		Capabilities struct {
			Enabled bool `json:"disk_quota_enforced"`
		} `json:"capabilities"`
	}
	raw, e := io.ReadAll(io.LimitReader(res.Body, 16385))
	return e == nil && len(raw) <= 16384 && res.StatusCode == 200 && json.Unmarshal(raw, &body) == nil && body.Capabilities.Enabled
}
func (s *Server) usage(w http.ResponseWriter, r *http.Request) {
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
	if a.Lifecycle == "deleted" {
		problem(w, 404, "not_found", "hosting usage not found")
		return
	}
	if a.Lifecycle == "deleting" {
		problem(w, 409, "conflict", "hosting unavailable")
		return
	}
	disk, inodes := a.effectiveDisk(), a.Plan.Inodes
	sample, e := readQuota(r.Context(), s.AgentClient, a.Username)
	if e != nil {
		problem(w, 503, "unavailable", "filesystem quota unavailable")
		return
	}
	appliedDisk := sample.LimitBytes
	sample.LimitBytes = disk
	sample.OverLimit = quotaOver(sample, disk, inodes)
	writeJSON(w, 200, struct {
		quotaSample
		AppliedDisk int64  `json:"applied_disk_limit_bytes"`
		PlanDisk    int64  `json:"plan_disk_limit_bytes"`
		PlanInodes  int64  `json:"plan_inodes_limit"`
		Scope       string `json:"quota_scope"`
	}{sample, appliedDisk, a.Plan.DiskBytes, inodes, "account_volume"})
}

func (w *Worker) monitorQuota(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			batch, stop := context.WithTimeout(ctx, 15*time.Second)
			if err := w.SweepQuota(batch); err != nil && ctx.Err() == nil {
				slog.Error("quota monitor failed", "error", err)
			}
			stop()
		}
	}
}

// SweepQuota reconciles policy through normal leased jobs; reads never clear restrictions.
func (w *Worker) SweepQuota(ctx context.Context) error {
	if !w.quotaMu.TryLock() {
		return nil
	}
	defer w.quotaMu.Unlock()
	rows, e := w.Store.DB.QueryContext(ctx, `SELECT a.id,a.username FROM accounts a WHERE a.lifecycle IN ('ready','failed') AND a.id>$1 AND NOT EXISTS(SELECT 1 FROM jobs j WHERE j.account_id=a.id AND j.status IN ('queued','running')) ORDER BY a.id LIMIT 20`, w.quotaCursor)
	if e != nil {
		return e
	}
	type candidate struct{ id, username string }
	list := []candidate{}
	for rows.Next() {
		var item candidate
		if e = rows.Scan(&item.id, &item.username); e != nil {
			rows.Close()
			return e
		}
		list = append(list, item)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return e
	}
	if len(list) == 0 {
		w.quotaCursor = ""
		return nil
	}
	for _, item := range list {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		sample, err := readQuota(ctx, w.Client, item.username)
		if err != nil {
			if err = w.Store.recordAdminUsageFailure(ctx, item.id); err != nil {
				return fmt.Errorf("record unavailable quota sample: %w", err)
			}
			w.quotaCursor = item.id
			continue
		}
		if err = w.Store.recordAdminUsageSample(ctx, item.id, sample); err != nil {
			return fmt.Errorf("record quota sample: %w", err)
		}
		if err = w.queueQuotaChange(ctx, item.id, sample); err != nil {
			return err
		}
		w.quotaCursor = item.id
	}
	return nil
}
func (w *Worker) queueQuotaChange(ctx context.Context, aid string, sample quotaSample) error {
	tx, e := w.Store.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	a, e := scanAccount(tx.QueryRowContext(ctx, `SELECT `+accountColumns+` FROM accounts WHERE id=$1 FOR UPDATE`, aid))
	if errors.Is(e, sql.ErrNoRows) {
		return nil
	}
	if e != nil {
		return e
	}
	if a.Lifecycle != "ready" && a.Lifecycle != "failed" {
		return nil
	}
	if e = ensureIdle(ctx, tx, a); errors.Is(e, errConflict) {
		return nil
	} else if e != nil {
		return e
	}
	disk, inodes := a.effectiveDisk(), a.Plan.Inodes
	hasRestriction := false
	for _, r := range a.Restrictions {
		if r == "disk_over_limit" {
			hasRestriction = true
		}
	}
	if hasRestriction == quotaOver(sample, disk, inodes) {
		return nil
	}
	if _, e = tx.ExecContext(ctx, `UPDATE accounts SET lifecycle='provisioning' WHERE id=$1`, aid); e != nil {
		return e
	}
	if _, e = enqueue(ctx, tx, aid, "apply"); e != nil {
		return e
	}
	if e = w.Store.audit(ctx, tx, "system:quota", "quota.reconcile", aid, id("req_")); e != nil {
		return e
	}
	return tx.Commit()
}
