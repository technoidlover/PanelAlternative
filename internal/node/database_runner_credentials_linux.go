//go:build linux

package node

import (
	"context"
	"io"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

type nativeCredentialSQLRunner struct{}

func (nativeCredentialSQLRunner) RunSQL(ctx context.Context, database, sql string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	spec := credentialCommand(database, sql)
	cmd := exec.CommandContext(ctx, "/usr/sbin/runuser", spec.args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 200 * time.Millisecond
	cmd.Env = spec.env
	cmd.Stdin = strings.NewReader(spec.stdin)
	var out credentialOutput
	cmd.Stdout = &out
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil || out.exceeded {
		return "", errCredentialSQL
	}
	return string(out.data), nil
}
