//go:build linux

package node

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// Linux UAPI include/uapi/linux/quota.h (verified against v6.8).
const (
	quotaGetFormat    = uintptr(0x800004 << 8)
	quotaGetInfo      = uintptr(0x800005 << 8)
	quotaGet          = uintptr(0x800007 << 8)
	quotaSet          = uintptr(0x800008 << 8)
	quotaValidLimits  = uint32(5)
	quotaInternalFile = uint32(1 << 16)
)

type kernelDqblk struct {
	BlockHard, BlockSoft, CurrentSpace  uint64
	InodeHard, InodeSoft, CurrentInodes uint64
	BlockTime, InodeTime                uint64
	Valid                               uint32
	_                                   uint32
}
type kernelDqinfo struct {
	BlockGrace, InodeGrace uint64
	Flags, Valid           uint32
}

type kernelQuotaManager struct {
	root   string
	device func() (string, error)
	call   func(uintptr, string, uint32, unsafe.Pointer) error
}

func NewQuotaManager(root string) QuotaManager {
	m := &kernelQuotaManager{root: filepath.Clean(root), call: nativeQuotaCall}
	m.device = func() (string, error) { return validatedQuotaDevice(m.root) }
	return m
}

func nativeQuotaCall(command uintptr, device string, uid uint32, data unsafe.Pointer) error {
	name, err := syscall.BytePtrFromString(device)
	if err != nil {
		return ErrQuotaUnavailable
	}
	_, _, errno := syscall.Syscall6(syscall.SYS_QUOTACTL, command, uintptr(unsafe.Pointer(name)), uintptr(uid), uintptr(data), 0, 0)
	runtime.KeepAlive(name)
	runtime.KeepAlive(data)
	if errno != 0 {
		return ErrQuotaUnavailable
	}
	return nil
}

func unescapeMountField(value string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(value); i++ {
		if value[i] != '\\' {
			b.WriteByte(value[i])
			continue
		}
		if i+3 >= len(value) {
			return "", ErrQuotaUnavailable
		}
		switch value[i+1 : i+4] {
		case "040":
			b.WriteByte(' ')
		case "011":
			b.WriteByte('\t')
		case "012":
			b.WriteByte('\n')
		case "134":
			b.WriteByte('\\')
		default:
			return "", ErrQuotaUnavailable
		}
		i += 3
	}
	return b.String(), nil
}

type quotaMount struct {
	source       string
	major, minor uint64
}

func parseQuotaMount(data, root string) (quotaMount, error) {
	var found quotaMount
	count := 0
	scanner := bufio.NewScanner(strings.NewReader(data))
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	for scanner.Scan() {
		parts := strings.SplitN(scanner.Text(), " - ", 2)
		if len(parts) != 2 {
			continue
		}
		left, right := strings.Fields(parts[0]), strings.Fields(parts[1])
		if len(left) < 6 || len(right) < 3 {
			continue
		}
		mountpoint, err := unescapeMountField(left[4])
		if err != nil {
			return found, err
		}
		if mountpoint != root {
			continue
		}
		if right[0] != "ext4" || left[3] != "/" {
			return found, ErrQuotaUnavailable
		}
		dev := strings.Split(left[2], ":")
		if len(dev) != 2 {
			return found, ErrQuotaUnavailable
		}
		major, err := strconv.ParseUint(dev[0], 10, 32)
		if err != nil {
			return found, ErrQuotaUnavailable
		}
		minor, err := strconv.ParseUint(dev[1], 10, 32)
		if err != nil {
			return found, ErrQuotaUnavailable
		}
		source, err := unescapeMountField(right[1])
		if err != nil || !filepath.IsAbs(source) {
			return found, ErrQuotaUnavailable
		}
		found = quotaMount{source: source, major: major, minor: minor}
		count++
	}
	if scanner.Err() != nil || count != 1 {
		return found, ErrQuotaUnavailable
	}
	return found, nil
}

func deviceNumbers(dev uint64) (uint64, uint64) {
	return (dev>>8)&0xfff | (dev>>32)&0xfffff000, dev&0xff | (dev>>12)&0xffffff00
}

func validatedQuotaDevice(root string) (string, error) {
	if !filepath.IsAbs(root) {
		return "", ErrQuotaUnavailable
	}
	for p := root; ; p = filepath.Dir(p) {
		if _, _, err := EnsureNoSymlink(p); err != nil {
			return "", ErrQuotaUnavailable
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	data, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return "", ErrQuotaUnavailable
	}
	mount, err := parseQuotaMount(string(data), root)
	if err != nil {
		return "", err
	}
	var fs syscall.Statfs_t
	if syscall.Statfs(root, &fs) != nil || uint64(fs.Type) != 0xef53 {
		return "", ErrQuotaUnavailable
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() {
		return "", ErrQuotaUnavailable
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != 0 || st.Gid != 0 || info.Mode().Perm()&0o022 != 0 {
		return "", ErrQuotaUnavailable
	}
	major, minor := deviceNumbers(uint64(st.Dev))
	if major != mount.major || minor != mount.minor {
		return "", ErrQuotaUnavailable
	}
	device, err := os.Stat(mount.source)
	if err != nil || device.Mode()&os.ModeDevice == 0 || device.Mode()&os.ModeCharDevice != 0 {
		return "", ErrQuotaUnavailable
	}
	deviceStat, ok := device.Sys().(*syscall.Stat_t)
	if !ok {
		return "", ErrQuotaUnavailable
	}
	major, minor = deviceNumbers(uint64(deviceStat.Rdev))
	if major != mount.major || minor != mount.minor {
		return "", ErrQuotaUnavailable
	}
	marker, exists, err := EnsureNoSymlink(filepath.Join(root, ".hosting-native-quota-volume"))
	if err != nil || !exists || !marker.Mode().IsRegular() || marker.Mode().Perm() != 0o600 {
		return "", ErrQuotaUnavailable
	}
	markerStat, ok := marker.Sys().(*syscall.Stat_t)
	if !ok || markerStat.Uid != 0 || markerStat.Gid != 0 || markerStat.Nlink != 1 || markerStat.Dev != st.Dev {
		return "", ErrQuotaUnavailable
	}
	return mount.source, nil
}

func (m *kernelQuotaManager) checkedDevice(ctx context.Context) (string, error) {
	if ctx.Err() != nil {
		return "", ErrQuotaUnavailable
	}
	device, err := m.device()
	if err != nil {
		return "", ErrQuotaUnavailable
	}
	var format uint32
	if m.call(quotaGetFormat, device, 0, unsafe.Pointer(&format)) != nil || format != 4 {
		return "", ErrQuotaUnavailable
	}
	var info kernelDqinfo
	if m.call(quotaGetInfo, device, 0, unsafe.Pointer(&info)) != nil || info.Flags&quotaInternalFile == 0 {
		return "", ErrQuotaUnavailable
	}
	return device, nil
}

func (m *kernelQuotaManager) Probe(ctx context.Context) error {
	_, err := m.checkedDevice(ctx)
	return err
}

func (m *kernelQuotaManager) read(device string, uid uint32) (kernelDqblk, error) {
	var quota kernelDqblk
	if uid < minManagedUID || m.call(quotaGet, device, uid, unsafe.Pointer(&quota)) != nil {
		return quota, ErrQuotaUnavailable
	}
	return quota, nil
}

func quotaIdentity(record *OwnershipMarker, uid, gid uint32) bool {
	return record != nil && record.QuotaUID != nil && record.QuotaGID != nil && *record.QuotaUID == uid && *record.QuotaGID == gid && uid >= minManagedUID && gid >= minManagedUID
}

func (m *kernelQuotaManager) Claim(ctx context.Context, username, home string, uid, gid uint32) error {
	if home != filepath.Join(m.root, username) || ValidateUsername(username) != nil || uid < minManagedUID || gid < minManagedUID {
		return ErrOwnershipViolation
	}
	record, err := ReadAndVerifyOwnershipMarker(home, username)
	if err != nil {
		return err
	}
	if err = (LinuxAccountBackend{}).VerifyOwnershipSecurity(home, filepath.Join(home, OwnershipMarkerFile)); err != nil {
		return err
	}
	if record.QuotaUID != nil || record.QuotaGID != nil {
		if !quotaIdentity(record, uid, gid) {
			return ErrOwnershipViolation
		}
		return nil
	}
	device, err := m.checkedDevice(ctx)
	if err != nil {
		return err
	}
	quota, err := m.read(device, uid)
	if err != nil {
		return err
	}
	// This runs before assigning any account files to a newly allocated UID.
	// Refuse stale limits or orphaned allocations instead of adopting them.
	if quota.CurrentSpace != 0 || quota.CurrentInodes != 0 || quota.BlockHard != 0 || quota.BlockSoft != 0 || quota.InodeHard != 0 || quota.InodeSoft != 0 {
		return ErrOwnershipViolation
	}
	record.QuotaUID = &uid
	record.QuotaGID = &gid
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	return WriteFileAtomic(filepath.Join(home, OwnershipMarkerFile), data, 0o644)
}

func (m *kernelQuotaManager) verifiedUID(username, home string) (uint32, error) {
	if ValidateUsername(username) != nil || home != filepath.Join(m.root, username) {
		return 0, ErrOwnershipViolation
	}
	u, err := user.Lookup(LinuxUsername(username))
	if err != nil || verifyLinuxUserOwnership(u, home) != nil {
		return 0, ErrOwnershipViolation
	}
	uid, gid, err := parseVerifiedIDs(u)
	if err != nil {
		return 0, err
	}
	record, err := ReadAndVerifyOwnershipMarker(home, username)
	if err != nil || !quotaIdentity(record, uint32(uid), uint32(gid)) {
		return 0, ErrOwnershipViolation
	}
	return uint32(uid), nil
}

func dqStatus(q kernelDqblk) (QuotaStatus, error) {
	if q.CurrentSpace > math.MaxInt64 || q.CurrentInodes > math.MaxInt64 || q.BlockHard > math.MaxInt64/1024 || q.InodeHard > math.MaxInt64 {
		return QuotaStatus{}, ErrQuotaUnavailable
	}
	if q.InodeHard == 0 || q.BlockHard != q.BlockSoft || q.InodeHard != q.InodeSoft {
		return QuotaStatus{}, ErrQuotaUnavailable
	}
	s := QuotaStatus{FilesystemQuota: true, DiskUsedBytes: int64(q.CurrentSpace), DiskLimitBytes: int64(q.BlockHard) * 1024, InodesUsed: int64(q.CurrentInodes), InodesLimit: int64(q.InodeHard), SampledAt: time.Now().UTC()}
	if validateAppliedQuotaLimits(s.DiskLimitBytes, s.InodesLimit) != nil {
		return QuotaStatus{}, ErrQuotaUnavailable
	}
	s.OverLimit = quotaStatusOver(s.DiskUsedBytes, s.DiskLimitBytes, s.InodesUsed, s.InodesLimit)
	return s, nil
}

func (m *kernelQuotaManager) Apply(ctx context.Context, username, home string, disk, inodes int64) (QuotaStatus, error) {
	if err := validateAppliedQuotaLimits(disk, inodes); err != nil {
		return QuotaStatus{}, err
	}
	uid, err := m.verifiedUID(username, home)
	if err != nil {
		return QuotaStatus{}, err
	}
	return m.applyUID(ctx, uid, disk, inodes)
}

func (m *kernelQuotaManager) applyUID(ctx context.Context, uid uint32, disk, inodes int64) (QuotaStatus, error) {
	if uid < minManagedUID {
		return QuotaStatus{}, ErrOwnershipViolation
	}
	if err := validateAppliedQuotaLimits(disk, inodes); err != nil {
		return QuotaStatus{}, err
	}
	device, err := m.checkedDevice(ctx)
	if err != nil {
		return QuotaStatus{}, err
	}
	limits := kernelDqblk{BlockHard: uint64(disk / 1024), BlockSoft: uint64(disk / 1024), InodeHard: uint64(inodes), InodeSoft: uint64(inodes), Valid: quotaValidLimits}
	if m.call(quotaSet, device, uid, unsafe.Pointer(&limits)) != nil {
		return QuotaStatus{}, ErrQuotaUnavailable
	}
	quota, err := m.read(device, uid)
	if err != nil {
		return QuotaStatus{}, err
	}
	if quota.BlockHard != limits.BlockHard || quota.InodeHard != limits.InodeHard {
		return QuotaStatus{}, ErrQuotaUnavailable
	}
	return dqStatus(quota)
}

func (m *kernelQuotaManager) Status(ctx context.Context, username, home string) (QuotaStatus, error) {
	uid, err := m.verifiedUID(username, home)
	if err != nil {
		return QuotaStatus{}, err
	}
	device, err := m.checkedDevice(ctx)
	if err != nil {
		return QuotaStatus{}, err
	}
	quota, err := m.read(device, uid)
	if err != nil {
		return QuotaStatus{}, err
	}
	return dqStatus(quota)
}

func (m *kernelQuotaManager) Clear(ctx context.Context, username, home string, record *OwnershipMarker) error {
	if ValidateUsername(username) != nil || home != filepath.Join(m.root, username) {
		return ErrOwnershipViolation
	}
	if _, exists, err := EnsureNoSymlink(home); err != nil || exists {
		return ErrOwnershipViolation
	}
	u, err := user.Lookup(LinuxUsername(username))
	if err != nil {
		var unknown user.UnknownUserError
		if !errors.As(err, &unknown) {
			return ErrOwnershipViolation
		}
		if record == nil || record.QuotaUID == nil {
			return nil
		}
		if _, err = user.LookupId(strconv.FormatUint(uint64(*record.QuotaUID), 10)); err == nil {
			return ErrOwnershipViolation
		}
		var unknownID user.UnknownUserIdError
		if !errors.As(err, &unknownID) {
			return ErrOwnershipViolation
		}
	} else {
		if verifyLinuxUserOwnership(u, home) != nil {
			return ErrOwnershipViolation
		}
		uid, gid, err := parseVerifiedIDs(u)
		if err != nil || !quotaIdentity(record, uint32(uid), uint32(gid)) {
			return ErrOwnershipViolation
		}
	}
	if record == nil || record.QuotaUID == nil || record.QuotaGID == nil || *record.QuotaUID < minManagedUID {
		return ErrOwnershipViolation
	}
	device, err := m.checkedDevice(ctx)
	if err != nil {
		return err
	}
	quota, err := m.read(device, *record.QuotaUID)
	if err != nil {
		return err
	}
	if quota.CurrentSpace != 0 || quota.CurrentInodes != 0 {
		return ErrOwnershipViolation
	}
	zero := kernelDqblk{Valid: quotaValidLimits}
	if m.call(quotaSet, device, *record.QuotaUID, unsafe.Pointer(&zero)) != nil {
		return ErrQuotaUnavailable
	}
	quota, err = m.read(device, *record.QuotaUID)
	if err != nil {
		return err
	}
	if quota.BlockHard != 0 || quota.BlockSoft != 0 || quota.InodeHard != 0 || quota.InodeSoft != 0 {
		return ErrQuotaUnavailable
	}
	return nil
}
