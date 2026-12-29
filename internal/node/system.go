package node

import (
	"context"
	"strings"
)

// CommandRunner executes external commands using structured arguments without a shell.
type CommandRunner interface {
	Run(ctx context.Context, name string, args ...string) (output []byte, exitCode int, err error)
}

// AccountBackend manages OS-level Linux users, directories, and native runtime probes.
type AccountBackend interface {
	EnsureSupportedOS() error
	ProbeRuntimes(phpBinary, nodeBinary string) []RuntimeInfo
	CheckRuntimeInstalled(runtimeID, phpBinary, nodeBinary string) error
	UserExists(ctx context.Context, linuxUser string) (bool, error)
	VerifyOwnershipSecurity(accountDir, markerPath string) error
	LockdownMarker(accountDir, markerPath string) error
	LockdownRuntimeDir(dir, username string) error
	LockdownRuntimeFile(file, username string) error
	EnsureAccount(ctx context.Context, managedRoot, username, linuxUser, accountDir, publicHTMLDir string, suspended bool) error
	EnsureRuntimeContent(ctx context.Context, username, linuxUser, accountDir, runtimeID, entrypoint string) error
	EnsurePHPSocketAccess(ctx context.Context, username, linuxUser, runtimeRunRoot string) error
	DeleteUser(ctx context.Context, linuxUser, accountDir string) error
}

func sanitizeCommandOutput(out []byte, err error) string {
	msg := strings.TrimSpace(string(out))
	if msg == "" && err != nil {
		msg = err.Error()
	}
	msg = strings.ReplaceAll(msg, "\r", " ")
	msg = strings.ReplaceAll(msg, "\n", "; ")
	const maxLen = 256
	if len(msg) > maxLen {
		msg = msg[:maxLen] + "..."
	}
	if msg == "" {
		return "command failed"
	}
	return msg
}
