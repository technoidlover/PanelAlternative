//go:build linux

package node

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

type nativeDatabaseRunner struct{}

func newNativeDatabaseRunner() CommandRunner { return nativeDatabaseRunner{} }

func (nativeDatabaseRunner) Run(ctx context.Context, name string, args ...string) ([]byte, int, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	// Killing runuser alone can leave psql holding the output pipe open.
	cmd.WaitDelay = 200 * time.Millisecond
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "PG") && !strings.HasPrefix(entry, "PSQL") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "PGCONNECT_TIMEOUT=2")
	out, err := cmd.CombinedOutput()
	if err == nil {
		return out, 0, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return out, exit.ExitCode(), err
	}
	return out, -1, err
}
