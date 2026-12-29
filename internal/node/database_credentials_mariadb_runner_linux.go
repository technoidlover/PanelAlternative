//go:build linux

package node

import (
	"context"
	"io"
	"os/exec"
	"syscall"
	"time"
)

type nativeMariaCredentialSQLRunner struct{}

func (nativeMariaCredentialSQLRunner) RunMariaSQL(ctx context.Context, sql string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	spec := mariaCredentialCommand()
	cmd := exec.CommandContext(ctx, "/usr/bin/mariadb", spec.args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 200 * time.Millisecond
	cmd.Env = spec.env
	cmd.Stderr = io.Discard
	in, err := cmd.StdinPipe()
	if err != nil {
		return "", errMariaCredentialSQL
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		_ = in.Close()
		return "", errMariaCredentialSQL
	}
	if err = cmd.Start(); err != nil {
		_ = in.Close()
		_ = out.Close()
		return "", errMariaCredentialSQL
	}
	result, exchangeErr := mariaCredentialExchange(in, out, sql)
	if exchangeErr != nil {
		_ = cmd.Cancel()
	}
	if err = cmd.Wait(); err != nil || exchangeErr != nil || ctx.Err() != nil {
		return "", errMariaCredentialSQL
	}
	return result, nil
}
