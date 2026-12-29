//go:build linux

package node

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestDatabaseBackupProcessDefaults(t *testing.T) {
	t.Setenv("PGPASSWORD", "secret")
	t.Setenv("PGSERVICEFILE", "/tenant/service")
	t.Setenv("MYSQL_HOME", "/tenant/config")
	t.Setenv("LD_PRELOAD", "/tenant/library")
	cmd := backupCommand(context.Background(), "/usr/bin/pg_restore", []string{"--no-owner"}, 1234, 2345)
	if cmd.Dir != "/" || cmd.Cancel == nil || cmd.WaitDelay != 200*time.Millisecond || !cmd.SysProcAttr.Setpgid || cmd.SysProcAttr.Pdeathsig != syscall.SIGKILL {
		t.Fatal("process lifetime defaults")
	}
	c := cmd.SysProcAttr.Credential
	if c == nil || c.Uid != 1234 || c.Gid != 2345 || len(c.Groups) != 1 || c.Groups[0] != 2345 {
		t.Fatal("tenant UID/GID required")
	}
	env := strings.Join(cmd.Env, "\n")
	for _, blocked := range []string{"PGPASSWORD", "PGSERVICEFILE", "MYSQL_HOME", "LD_PRELOAD"} {
		if strings.Contains(env, blocked) {
			t.Fatal("inherited " + blocked)
		}
	}
	if !strings.Contains(env, "PGOPTIONS=-c statement_timeout=20000 -c lock_timeout=2000") || !strings.Contains(env, "PGCONNECT_TIMEOUT=2") {
		t.Fatal("backend time bounds absent")
	}
}
func TestDatabaseBackupProcessCancelsGroup(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("tenant credential execution requires root")
	}
	// This executes only a local helper and proves a descendant cannot keep the
	// inherited output pipe alive when the operation context expires.
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	cmd := backupCommand(ctx, "/bin/sh", []string{"-c", "sleep 10 & wait"}, 65534, 65534)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	start := time.Now()
	if err := cmd.Run(); err == nil {
		t.Fatal("helper did not time out")
	}
	if ctx.Err() != context.DeadlineExceeded {
		t.Fatal("helper failed before timeout")
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("process group survived cancellation")
	}
}

func TestDatabaseBackupNativeStorageLimits(t *testing.T) {
	m, _, q := backupFixture(t, "postgresql")
	if err := backupSecureRoot(m.Root); err != nil {
		t.Fatal(err)
	}
	if err := backupFreeSpace(m.Root, ^uint64(0)); err == nil {
		t.Fatal("free space reserve ignored")
	}
	archive := m.archive(q.Username, q.BackupID)
	f, err := os.OpenFile(archive, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Truncate(2 << 30); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()
	if err = backupCapacity(m.Root); err == nil {
		t.Fatal("global cap ignored")
	}
	if err = os.Chmod(archive, 0644); err != nil {
		t.Fatal(err)
	}
	if f, err := backupOpen(archive); err == nil {
		f.Close()
		t.Fatal("public archive accepted")
	}
	if err = os.Chmod(archive, 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(m.Root, "hardlink")
	if err = os.Link(archive, link); err != nil {
		t.Fatal(err)
	}
	if f, err := backupOpen(archive); err == nil {
		f.Close()
		t.Fatal("hardlinked archive accepted")
	}
	os.Remove(link)
	if err = os.Chmod(m.Root, 0777); err != nil {
		t.Fatal(err)
	}
	if err = backupSecureRoot(m.Root); err == nil {
		t.Fatal("writable root accepted")
	}
	os.Chmod(m.Root, 0700)
}
