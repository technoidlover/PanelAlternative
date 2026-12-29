//go:build linux

package node

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"syscall"
	"time"
)

// Apt's dotnet path may be a symlink. Validate the resolved binary and every
// ancestor before executing it with a clean operator environment.
func trustedRuntimeBinary(binary string) bool {
	resolved, err := filepath.EvalSymlinks(binary)
	if err != nil || !filepath.IsAbs(resolved) {
		return false
	}
	for p := resolved; ; p = filepath.Dir(p) {
		info, err := os.Lstat(p)
		if err != nil {
			return false
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok || st.Uid != 0 || info.Mode().Perm()&0o022 != 0 {
			return false
		}
		if p == resolved && (!info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0) {
			return false
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	// Also reject a writable directory containing the operator-facing symlink.
	for p := filepath.Dir(binary); ; p = filepath.Dir(p) {
		info, err := os.Stat(p)
		if err != nil {
			return false
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok || st.Uid != 0 || !info.IsDir() || info.Mode().Perm()&0o022 != 0 {
			return false
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	return true
}

func probeManagedRuntime(runtimeID string) bool {
	binary, arg := DefaultJavaBinary, "-version"
	if runtimeID == RuntimeDotnet {
		binary, arg = DefaultDotnetBinary, "--list-runtimes"
	}
	if !trustedRuntimeBinary(binary) {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, arg)
	cmd.Dir = "/"
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C", "HOME=/", "DOTNET_NOLOGO=1", "DOTNET_CLI_TELEMETRY_OPTOUT=1"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 200 * time.Millisecond
	output := &fileBoundedBuffer{limit: 16 * 1024}
	cmd.Stdout, cmd.Stderr = output, output
	return cmd.Run() == nil && !output.overflow && matchesManagedRuntime(runtimeID, output.data)
}

func validateManagedArtifact(accountDir, runtimeID, entrypoint string, uid uint32) error {
	if entrypoint == "" {
		entrypoint = defaultTCPEntrypoint(runtimeID)
	}
	if err := ValidateRuntimeEntrypoint(runtimeID, entrypoint); err != nil {
		return err
	}
	account, err := openTenantFileRoots(accountDir, uid)
	if err != nil {
		return fmt.Errorf("%w: unsafe artifact account root", ErrOwnershipViolation)
	}
	defer account.Close()
	parent, err := openFileDirectory(account, path.Join("app", path.Dir(entrypoint)), uid)
	if err != nil {
		return fmt.Errorf("%w: unsafe artifact directory", ErrOwnershipViolation)
	}
	defer parent.Close()
	name := path.Base(entrypoint)
	before, err := parent.Lstat(name)
	if err != nil {
		return fmt.Errorf("%w: upload prebuilt artifact under app/ before apply", ErrInvalidInput)
	}
	if !ownedFileInfo(before, uid, false) {
		return fmt.Errorf("%w: artifact must be a single-link regular file owned by the account", ErrOwnershipViolation)
	}
	f, err := parent.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return fmt.Errorf("%w: unsafe artifact", ErrOwnershipViolation)
	}
	defer f.Close()
	after, err := f.Stat()
	if err != nil || !ownedFileInfo(after, uid, false) || !os.SameFile(before, after) {
		return fmt.Errorf("%w: artifact changed during validation", ErrOwnershipViolation)
	}
	return nil
}
