package control

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"
)

// Called only after readQuota has validated a live agent sample. ObservedAt is
// the monitor observation time; SampledAt remains the actual measurement time.
func (s *Store) recordAdminUsageSample(ctx context.Context, accountID string, sample quotaSample) error {
	if accountID == "" || !sample.FilesystemQuota || sample.DBAccounting || sample.MailAccounting || sample.UsedBytes < 0 || sample.UsedInodes < 0 || sample.SampledAt.IsZero() || sample.SampledAt.After(time.Now().Add(30*time.Second)) {
		return errors.New("invalid inventory usage sample")
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO admin_usage_samples(account_id,disk_used_bytes,inodes_used,sampled_at,available)
 VALUES($1,$2,$3,$4,true) ON CONFLICT(account_id) DO UPDATE SET
 disk_used_bytes=EXCLUDED.disk_used_bytes,inodes_used=EXCLUDED.inodes_used,sampled_at=EXCLUDED.sampled_at,observed_at=now(),available=true
 WHERE admin_usage_samples.sampled_at IS NULL OR EXCLUDED.sampled_at>=admin_usage_samples.sampled_at`, accountID, sample.UsedBytes, sample.UsedInodes, sample.SampledAt)
	return err
}

type AdminInventoryQuota struct {
	AccountID       string    `json:"account_id"`
	Username        string    `json:"username"`
	AccountHostname string    `json:"account_hostname"`
	Lifecycle       string    `json:"lifecycle"`
	DiskUsedBytes   int64     `json:"disk_used_bytes"`
	DiskLimitBytes  int64     `json:"disk_limit_bytes"`
	InodesUsed      int64     `json:"inodes_used"`
	InodesLimit     int64     `json:"inodes_limit"`
	SampledAt       time.Time `json:"sampled_at"`
	Stale           bool      `json:"stale"`
	OverDisk        bool      `json:"over_disk"`
	OverInodes      bool      `json:"over_inodes"`
}
type AdminInventoryCoverage struct {
	TotalAccounts     int64     `json:"total_accounts"`
	SampledAccounts   int64     `json:"sampled_accounts"`
	MissingAccounts   int64     `json:"missing_accounts"`
	FailedAccounts    int64     `json:"failed_accounts"`
	StaleAccounts     int64     `json:"stale_accounts"`
	StaleAfterSeconds int       `json:"stale_after_seconds"`
	EvaluatedAt       time.Time `json:"evaluated_at"`
}
type adminQuotaInventoryResponse struct {
	Kind       string                 `json:"kind"`
	Available  bool                   `json:"available"`
	Note       string                 `json:"note"`
	Data       []AdminInventoryQuota  `json:"data"`
	Pagination accountListPagination  `json:"pagination"`
	Coverage   AdminInventoryCoverage `json:"coverage"`
}

const adminQuotaInventoryCTE = `WITH inventory AS (
 SELECT a.id,a.username,a.hostname,a.lifecycle,u.account_id AS sample_account_id,u.available,
 u.disk_used_bytes,u.inodes_used,u.sampled_at,COALESCE(a.disk_quota_override_bytes,pv.disk_bytes) AS disk_limit_bytes,pv.inodes AS inodes_limit,
 (u.sampled_at < transaction_timestamp()-interval '120 seconds') AS stale
 FROM accounts a JOIN plan_versions pv ON pv.name=a.plan_name AND pv.version=a.plan_version
 LEFT JOIN admin_usage_samples u ON u.account_id=a.id
 WHERE a.lifecycle NOT IN ('deleted','deleting')
 AND ($1='' OR strpos(lower(a.id),lower($1))>0 OR strpos(lower(a.username),lower($1))>0 OR strpos(lower(a.hostname),lower($1))>0)) `
const adminQuotaInventoryOver = ` FROM inventory WHERE available=true
 AND ((disk_limit_bytes>0 AND disk_used_bytes>disk_limit_bytes) OR (inodes_limit>0 AND inodes_used>inodes_limit))
 AND ($2='all' OR ($2='stale' AND stale) OR ($2='fresh' AND NOT stale))`

func (s *Server) adminOverQuota(w http.ResponseWriter, r *http.Request, q adminInventoryQuery, note string) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	tx, err := s.Store.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		s.internal(w, err)
		return
	}
	defer tx.Rollback()
	out := adminQuotaInventoryResponse{Kind: "over-quota", Available: true, Note: note, Data: []AdminInventoryQuota{}, Pagination: accountListPagination{Page: q.Page, PerPage: q.PerPage}, Coverage: AdminInventoryCoverage{StaleAfterSeconds: 120}}
	c := &out.Coverage
	err = tx.QueryRowContext(ctx, adminQuotaInventoryCTE+`SELECT count(*),count(*) FILTER(WHERE available=true),
 count(*) FILTER(WHERE sample_account_id IS NULL),count(*) FILTER(WHERE available=false),
 count(*) FILTER(WHERE available=true AND stale),transaction_timestamp() FROM inventory`, q.Q).Scan(&c.TotalAccounts, &c.SampledAccounts, &c.MissingAccounts, &c.FailedAccounts, &c.StaleAccounts, &c.EvaluatedAt)
	if err != nil {
		s.internal(w, err)
		return
	}
	if c.TotalAccounts > 0 && c.SampledAccounts == 0 {
		out.Available = false
		out.Note = "Usage inventory unavailable: all matching accounts have missing or failed measurements."
	}
	args := []any{q.Q, q.Status}
	if err = tx.QueryRowContext(ctx, adminQuotaInventoryCTE+`SELECT count(*)`+adminQuotaInventoryOver, args...).Scan(&out.Pagination.Total); err != nil {
		s.internal(w, err)
		return
	}
	out.Pagination.TotalPages = (out.Pagination.Total + int64(q.PerPage) - 1) / int64(q.PerPage)
	args = append(args, q.PerPage, int64(q.Page-1)*int64(q.PerPage))
	rows, err := tx.QueryContext(ctx, adminQuotaInventoryCTE+`SELECT id,username,hostname,lifecycle,disk_used_bytes,disk_limit_bytes,inodes_used,inodes_limit,sampled_at,stale,
 (disk_limit_bytes>0 AND disk_used_bytes>disk_limit_bytes),(inodes_limit>0 AND inodes_used>inodes_limit)`+adminQuotaInventoryOver+` ORDER BY username,id LIMIT $3 OFFSET $4`, args...)
	if err != nil {
		s.internal(w, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var row AdminInventoryQuota
		if err = rows.Scan(&row.AccountID, &row.Username, &row.AccountHostname, &row.Lifecycle, &row.DiskUsedBytes, &row.DiskLimitBytes, &row.InodesUsed, &row.InodesLimit, &row.SampledAt, &row.Stale, &row.OverDisk, &row.OverInodes); err != nil {
			s.internal(w, err)
			return
		}
		out.Data = append(out.Data, row)
	}
	if err = rows.Err(); err != nil {
		s.internal(w, err)
		return
	}
	if err = rows.Close(); err != nil {
		s.internal(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		s.internal(w, err)
		return
	}
	writeJSON(w, 200, out)
}

// Do not replace the last measurement with zeros or store the agent's error.
func (s *Store) recordAdminUsageFailure(ctx context.Context, accountID string) error {
	if accountID == "" {
		return errors.New("missing inventory account")
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO admin_usage_samples(account_id,available) VALUES($1,false)
 ON CONFLICT(account_id) DO UPDATE SET available=false,observed_at=now()`, accountID)
	return err
}
