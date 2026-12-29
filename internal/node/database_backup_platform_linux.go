//go:build linux

package node

import (
	"context"
	"io"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"syscall"
	"time"
)

func backupCheckOwner(info os.FileInfo, private bool) error {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != 0 || st.Gid != 0 || info.Mode().Perm()&0022 != 0 {
		return ErrOwnershipViolation
	}
	if private && ((info.IsDir() && info.Mode().Perm() != 0700) || (!info.IsDir() && (info.Mode().Perm() != 0600 || st.Nlink != 1))) {
		return ErrOwnershipViolation
	}
	return nil
}
func backupSyncFile(f *os.File) error { return f.Sync() }
func backupFreeSpace(path string, needed uint64) error {
	var s syscall.Statfs_t
	if err := syscall.Statfs(path, &s); err != nil {
		return err
	}
	if s.Bavail*uint64(s.Bsize) < needed {
		return errBackup
	}
	return nil
}
func backupProcess(ctx context.Context, q DatabaseBackupRequest, binary string, args []string, in io.Reader, out io.Writer) error {
	u, err := user.Lookup(LinuxUsername(q.Username))
	if err != nil {
		return errBackup
	}
	uid, e1 := strconv.ParseUint(u.Uid, 10, 32)
	gid, e2 := strconv.ParseUint(u.Gid, 10, 32)
	if e1 != nil || e2 != nil || uid == 0 {
		return ErrOwnershipViolation
	}
	cmd := backupCommand(ctx, binary, args, uint32(uid), uint32(gid))
	cmd.Stdin = in
	cmd.Stdout = out
	cmd.Stderr = io.Discard
	if cmd.Run() != nil {
		return errBackup
	}
	return nil
}

func backupCommand(ctx context.Context, binary string, args []string, uid, gid uint32) *exec.Cmd {
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir = "/"
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=/nonexistent", "LANG=C", "LC_ALL=C", "PGCONNECT_TIMEOUT=2", "PGOPTIONS=-c statement_timeout=20000 -c lock_timeout=2000"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL, Credential: &syscall.Credential{Uid: uid, Gid: gid, Groups: []uint32{gid}}}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 200 * time.Millisecond

	return cmd
}
