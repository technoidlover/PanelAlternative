package node

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"
)

var ErrQuotaUnavailable = errors.New("account filesystem quota unavailable")

type QuotaStatus struct {
	FilesystemQuota bool      `json:"filesystem_quota"`
	DiskUsedBytes   int64     `json:"disk_used_bytes"`
	DiskLimitBytes  int64     `json:"disk_limit_bytes"`
	InodesUsed      int64     `json:"inodes_used"`
	InodesLimit     int64     `json:"inodes_limit"`
	OverLimit       bool      `json:"over_limit"`
	SampledAt       time.Time `json:"sampled_at"`
	DBAccounting    bool      `json:"db_accounting"`
	MailAccounting  bool      `json:"mail_accounting"`
}

type QuotaManager interface {
	Probe(context.Context) error
	Claim(context.Context, string, string, uint32, uint32) error
	Apply(context.Context, string, string, int64, int64) (QuotaStatus, error)
	Status(context.Context, string, string) (QuotaStatus, error)
	Clear(context.Context, string, string, *OwnershipMarker) error
}

func validateQuotaLimits(disk, inodes int64, allowZero bool) error {
	if allowZero && disk == 0 && inodes == 0 {
		return nil
	}
	if disk < 8*1024*1024 || disk > 8*1024*1024*1024 || disk%1024 != 0 || inodes < 32 || inodes > 1000000 {
		return fmt.Errorf("%w: invalid disk_bytes or inodes", ErrInvalidInput)
	}
	return nil
}

// Internal manager limits permit an explicit unlimited block quota with bounded inodes.
// Wire callers must first pass validateApplyQuotaLimits so legacy zero never opts in.
func validateAppliedQuotaLimits(disk, inodes int64) error {
	if disk == 0 && inodes >= 32 && inodes <= 1000000 {
		return nil
	}
	return validateQuotaLimits(disk, inodes, false)
}
func validateApplyQuotaLimits(req *ApplyAccountRequest, allowLegacyZero bool) error {
	if req.DiskUnlimited {
		if req.DiskBytes != 0 {
			return fmt.Errorf("%w: disk_unlimited requires disk_bytes=0", ErrInvalidInput)
		}
		return validateAppliedQuotaLimits(req.DiskBytes, req.Inodes)
	}
	return validateQuotaLimits(req.DiskBytes, req.Inodes, allowLegacyZero)
}
func quotaStatusOver(diskUsed, diskLimit, inodesUsed, inodesLimit int64) bool {
	return (diskLimit > 0 && diskUsed >= diskLimit) || inodesUsed >= inodesLimit
}

func (r *Reconciler) QuotaStatus(ctx context.Context, username string) (QuotaStatus, error) {
	if ValidateUsername(username) != nil {
		return QuotaStatus{}, ErrInvalidInput
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	release, err := r.acquireLock(ctx)
	if err != nil {
		return QuotaStatus{}, err
	}
	defer release()
	if r.cfg.Quota == nil {
		return QuotaStatus{}, ErrQuotaUnavailable
	}
	home, err := ManagedAccountDir(r.cfg.ManagedRoot, username)
	if err != nil {
		return QuotaStatus{}, err
	}
	claim, err := deletionClaimPath(r.cfg.ManagedRoot, username)
	if err != nil {
		return QuotaStatus{}, err
	}
	if _, exists, e := EnsureNoSymlink(claim); e != nil || exists {
		return QuotaStatus{}, ErrOwnershipViolation
	}
	if _, err = ReadAndVerifyOwnershipMarker(home, username); err != nil {
		return QuotaStatus{}, ErrOwnershipViolation
	}
	if err = r.cfg.Backend.VerifyOwnershipSecurity(home, filepath.Join(home, OwnershipMarkerFile)); err != nil {
		return QuotaStatus{}, ErrOwnershipViolation
	}
	return r.cfg.Quota.Status(ctx, username, home)
}
