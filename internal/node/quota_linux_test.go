//go:build linux

package node

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func testQuotaNow() time.Time { return time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC) }

func TestKernelQuotaABILayoutAndExactUnits(t *testing.T) {
	var q kernelDqblk
	if unsafe.Sizeof(q) != 72 || unsafe.Offsetof(q.CurrentSpace) != 16 || unsafe.Offsetof(q.InodeHard) != 24 || unsafe.Offsetof(q.CurrentInodes) != 40 || unsafe.Offsetof(q.Valid) != 64 {
		t.Fatal("if_dqblk ABI mismatch", unsafe.Sizeof(q))
	}
	if quotaGet != 0x80000700 || quotaSet != 0x80000800 || quotaValidLimits != 5 {
		t.Fatal("Linux quota constants changed")
	}
	state := kernelDqblk{CurrentSpace: 9 * 1024 * 1024, CurrentInodes: 70}
	commands := []uintptr{}
	manager := &kernelQuotaManager{device: func() (string, error) { return "/dev/test-quota", nil }}
	manager.call = func(command uintptr, device string, uid uint32, data unsafe.Pointer) error {
		commands = append(commands, command)
		if device != "/dev/test-quota" {
			t.Fatal("wrong device")
		}
		switch command {
		case quotaGetFormat:
			*(*uint32)(data) = 4
		case quotaGetInfo:
			(*kernelDqinfo)(data).Flags = quotaInternalFile
		case quotaGet:
			if uid != 1234 {
				t.Fatal("wrong UID")
			}
			*(*kernelDqblk)(data) = state
		case quotaSet:
			if uid != 1234 {
				t.Fatal("wrong UID")
			}
			limits := *(*kernelDqblk)(data)
			if limits.BlockHard != 8192 || limits.BlockSoft != 8192 || limits.InodeHard != 128 || limits.InodeSoft != 128 || limits.Valid != 5 || limits.CurrentSpace != 0 || limits.CurrentInodes != 0 {
				t.Fatal("set must change only exact KiB/inode limits", limits)
			}
			state.BlockHard, state.BlockSoft = limits.BlockHard, limits.BlockSoft
			state.InodeHard, state.InodeSoft = limits.InodeHard, limits.InodeSoft
		default:
			t.Fatal("unexpected kernel command", command)
		}
		return nil
	}
	status, err := manager.applyUID(context.Background(), 1234, 8*1024*1024, 128)
	if err != nil || !status.OverLimit || status.DiskUsedBytes != 9*1024*1024 || status.DiskLimitBytes != 8*1024*1024 || status.InodesUsed != 70 || !status.FilesystemQuota || status.DBAccounting || status.MailAccounting {
		t.Fatal("incorrect kernel usage/limits", status, err)
	}
	if len(commands) != 4 {
		t.Fatal("unexpected kernel call sequence", commands)
	}
	if _, err = manager.applyUID(context.Background(), 0, 8*1024*1024, 128); !errors.Is(err, ErrOwnershipViolation) {
		t.Fatal("root UID quota modified", err)
	}
}

func TestKernelQuotaMountParserRefusesWrongOrAmbiguousVolume(t *testing.T) {
	good := "31 20 7:0 / /srv/hosting-native/accounts rw,nosuid,nodev - ext4 /dev/loop0 rw,quota,usrquota\n"
	m, err := parseQuotaMount(good, "/srv/hosting-native/accounts")
	if err != nil || m.source != "/dev/loop0" || m.major != 7 || m.minor != 0 {
		t.Fatal(m, err)
	}
	for _, bad := range []string{"", strings.Replace(good, "ext4", "xfs", 1), strings.Replace(good, "7:0", "invalid", 1), strings.Replace(good, "7:0 / ", "7:0 /subdir ", 1), good + good, strings.Replace(good, "/dev/loop0", "relative-device", 1)} {
		if _, err := parseQuotaMount(bad, "/srv/hosting-native/accounts"); !errors.Is(err, ErrQuotaUnavailable) {
			t.Fatal("adopted unsafe volume", bad, err)
		}
	}
	if _, err := validatedQuotaDevice(t.TempDir()); !errors.Is(err, ErrQuotaUnavailable) {
		t.Fatal("ordinary directory claimed quota enforcement", err)
	}
}

func TestQuotaUIDClaimRejectsStaleAllocationsAndKeepsIdentity(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("root-owned marker fixture requires root")
	}
	root := t.TempDir()
	home := filepath.Join(root, "alpha")
	if err := os.Mkdir(home, 0o751); err != nil {
		t.Fatal(err)
	}
	if err := WriteOwnershipMarkerAtomic(home, "alpha", "alpha.example.test", testQuotaNow(), nil); err != nil {
		t.Fatal(err)
	}
	stale := true
	manager := &kernelQuotaManager{root: root, device: func() (string, error) { return "/dev/test", nil }, call: func(command uintptr, _ string, _ uint32, data unsafe.Pointer) error {
		switch command {
		case quotaGetFormat:
			*(*uint32)(data) = 4
		case quotaGetInfo:
			(*kernelDqinfo)(data).Flags = quotaInternalFile
		case quotaGet:
			if stale {
				(*kernelDqblk)(data).CurrentSpace = 4096
			}
		default:
			t.Fatal(command)
		}
		return nil
	}}
	if err := manager.Claim(context.Background(), "alpha", home, 1234, 1234); !errors.Is(err, ErrOwnershipViolation) {
		t.Fatal("adopted stale UID allocation", err)
	}
	stale = false
	if err := manager.Claim(context.Background(), "alpha", home, 1234, 1234); err != nil {
		t.Fatal(err)
	}
	record, err := ReadAndVerifyOwnershipMarker(home, "alpha")
	if err != nil || !quotaIdentity(record, 1234, 1234) {
		t.Fatal("UID claim not durable", record, err)
	}
	if err = manager.Claim(context.Background(), "alpha", home, 2345, 2345); !errors.Is(err, ErrOwnershipViolation) {
		t.Fatal("reused UID was adopted", err)
	}
	if err = WriteOwnershipMarkerAtomic(home, "alpha", "alpha.example.test", testQuotaNow(), record); err != nil {
		t.Fatal(err)
	}
	record, err = ReadAndVerifyOwnershipMarker(home, "alpha")
	if err != nil || !quotaIdentity(record, 1234, 1234) {
		t.Fatal("marker update lost quota identity", err)
	}
}

func TestQuotaTmpRootRejectsSymlinkAndUnsafeModes(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("root-owned account fixture requires root")
	}
	home := t.TempDir()
	if err := ensureAccountTmp(home, 0, 0); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(home, "tmp"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := ensureAccountTmp(home, 0, 0); !errors.Is(err, ErrOwnershipViolation) {
		t.Fatal("unsafe tmp mode adopted", err)
	}
	if err := os.Remove(filepath.Join(home, "tmp")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(home, "tmp")); err != nil {
		t.Fatal(err)
	}
	if err := ensureAccountTmp(home, 0, 0); !errors.Is(err, ErrOwnershipViolation) {
		t.Fatal("symlink tmp adopted", err)
	}
}

func TestQuotaFileKernelCapacityErrorsAndTmpBudget(t *testing.T) {
	for _, err := range []error{syscall.EDQUOT, syscall.ENOSPC, &os.PathError{Op: "write", Path: "/secret/path", Err: syscall.EDQUOT}} {
		requireFileError(t, err, 413, "too_large")
	}
	home := tenantFileTestHome(t)
	tenantFileTestWrite(t, home, "tmp", "recover.txt", []byte("recover"), "")
	f, err := os.Create(filepath.Join(home, "tmp", "app-output"))
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Truncate(MaxAccountFileBytes + 1); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()
	req := tenantFileTestRequest("mkdir", "public_html", "blocked")
	_, err = executeTenantFiles(req, home, uint32(os.Getuid()))
	requireFileError(t, err, 413, "too_large")
	tenantFileTestDo(t, home, tenantFileTestRequest("read", "tmp", "recover.txt"))
}
