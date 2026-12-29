//go:build linux

package node

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"unsafe"
)

func TestKernelUnlimitedQuotaWritesZeroBlockLimitsAndRetainsInodes(t *testing.T) {
	state := kernelDqblk{CurrentSpace: 64 * 1024 * 1024, CurrentInodes: 4, BlockHard: 8192, BlockSoft: 8192, InodeHard: 128, InodeSoft: 128}
	manager := &kernelQuotaManager{device: func() (string, error) { return "/dev/quota-fixture", nil }}
	wantDisk := int64(0)
	manager.call = func(command uintptr, _ string, uid uint32, data unsafe.Pointer) error {
		switch command {
		case quotaGetFormat:
			*(*uint32)(data) = 4
		case quotaGetInfo:
			(*kernelDqinfo)(data).Flags = quotaInternalFile
		case quotaGet:
			*(*kernelDqblk)(data) = state
		case quotaSet:
			q := *(*kernelDqblk)(data)
			if uid != 1234 || q.BlockHard != uint64(wantDisk/1024) || q.BlockSoft != q.BlockHard || q.InodeHard != 128 || q.InodeSoft != 128 || q.Valid != quotaValidLimits || q.CurrentSpace != 0 {
				t.Fatal("kernel unlimited write changed counters or inode ceiling", q)
			}
			state.BlockHard, state.BlockSoft, state.InodeHard, state.InodeSoft = q.BlockHard, q.BlockSoft, q.InodeHard, q.InodeSoft
		default:
			t.Fatal(command)
		}
		return nil
	}
	status, err := manager.applyUID(t.Context(), 1234, 0, 128)
	if err != nil || status.DiskLimitBytes != 0 || status.OverLimit || !status.FilesystemQuota || status.InodesLimit != 128 {
		t.Fatal("kernel unlimited sample invalid", status, err)
	}
	state.CurrentInodes = 128
	status, err = dqStatus(state)
	if err != nil || !status.OverLimit {
		t.Fatal("unlimited disk disabled inode enforcement", status, err)
	}
	state.CurrentInodes = 4
	wantDisk = 8388608
	status, err = manager.applyUID(t.Context(), 1234, wantDisk, 128)
	if err != nil || !status.OverLimit || status.DiskLimitBytes != wantDisk {
		t.Fatal("restoring bounded quota did not restore disk enforcement", status, err)
	}
	for _, q := range []kernelDqblk{{}, {InodeHard: 128, InodeSoft: 127}, {InodeHard: 1, InodeSoft: 1}, {BlockSoft: 1, InodeHard: 128, InodeSoft: 128}} {
		if _, err := dqStatus(q); !errors.Is(err, ErrQuotaUnavailable) {
			t.Fatal("malformed zero sample became healthy unlimited", q, err)
		}
	}
}

func TestUnlimitedQuotaStillReportsPhysicalCapacityAndAllowsRecovery(t *testing.T) {
	for _, err := range []error{syscall.ENOSPC, syscall.EDQUOT, &os.PathError{Op: "write", Path: "/fixture", Err: syscall.ENOSPC}} {
		requireFileError(t, err, 413, "too_large")
	}
	home := tenantFileTestHome(t)
	// File I/O remains bounded by technical limits and real filesystem capacity,
	// never by subtracting bytes from the unlimited quota's zero sentinel.
	content := []byte("physical-space-backed write")
	tenantFileTestWrite(t, home, "tmp", "unlimited.txt", content, "")
	read := tenantFileTestDo(t, home, tenantFileTestRequest("read", "tmp", "unlimited.txt"))
	var snapshot struct {
		SHA256 string `json:"sha256"`
	}
	if err := json.Unmarshal(read.Body, &snapshot); err != nil || snapshot.SHA256 != tenantFileTestHash(content) {
		t.Fatal("recovery read did not return the current content hash", err)
	}
	remove := tenantFileTestRequest("delete", "tmp", "unlimited.txt")
	_, err := executeTenantFiles(remove, home, uint32(os.Getuid()))
	requireFileError(t, err, 409, "conflict")
	remove.ExpectedSHA256 = snapshot.SHA256
	tenantFileTestDo(t, home, remove)
	if _, err := os.Stat(filepath.Join(home, "tmp", "unlimited.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("guarded recovery delete did not remove the expected file", err)
	}
}
