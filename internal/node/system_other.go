//go:build !linux

package node

import (
	"context"
	"fmt"
	"net"
	"runtime"
)

// Linux is the deployment target; other platforms only exercise validation and mock backends.
func syncDirectory(_ string) error { return nil }

// ExecCommandRunner fails clearly on non-Linux operating systems.
type ExecCommandRunner struct{}

// Run returns ErrUnsupportedOS on non-Linux operating systems.
func (ExecCommandRunner) Run(_ context.Context, _ string, _ ...string) ([]byte, int, error) {
	return nil, -1, fmt.Errorf("%w (current OS: %s)", ErrUnsupportedOS, runtime.GOOS)
}

// LinuxAccountBackend fails clearly for Linux-only operations on non-Linux operating systems.
type LinuxAccountBackend struct {
	Runner CommandRunner
	Quota  QuotaManager
}

// EnsureSupportedOS returns ErrUnsupportedOS on non-Linux operating systems.
func (LinuxAccountBackend) EnsureSupportedOS() error {
	return fmt.Errorf("%w (current OS: %s)", ErrUnsupportedOS, runtime.GOOS)
}

// ProbeRuntimes reports only static as available on non-Linux operating systems.
func (LinuxAccountBackend) ProbeRuntimes(_, _ string) []RuntimeInfo {
	return []RuntimeInfo{
		{ID: RuntimeStatic, Version: "", Installed: true},
		{ID: RuntimePHP, Version: PHPVersion83, Installed: false},
		{ID: RuntimeNode, Version: NodeVersion24, Installed: false},
		{ID: RuntimeJava, Version: JavaVersion21, Installed: false},
		{ID: RuntimeDotnet, Version: DotnetVersion10, Installed: false},
	}
}

// CheckRuntimeInstalled fails clearly on non-Linux operating systems for php/node.
func (LinuxAccountBackend) CheckRuntimeInstalled(runtimeID, _, _ string) error {
	if runtimeID == RuntimeStatic {
		return nil
	}
	return fmt.Errorf("%w (current OS: %s)", ErrUnsupportedOS, runtime.GOOS)
}

// UserExists returns ErrUnsupportedOS on non-Linux operating systems.
func (LinuxAccountBackend) UserExists(_ context.Context, _ string) (bool, error) {
	return false, fmt.Errorf("%w (current OS: %s)", ErrUnsupportedOS, runtime.GOOS)
}

// VerifyOwnershipSecurity returns ErrUnsupportedOS on non-Linux operating systems.
func (LinuxAccountBackend) VerifyOwnershipSecurity(_, _ string) error {
	return fmt.Errorf("%w (current OS: %s)", ErrUnsupportedOS, runtime.GOOS)
}

// LockdownMarker returns ErrUnsupportedOS on non-Linux operating systems.
func (LinuxAccountBackend) LockdownMarker(_, _ string) error {
	return fmt.Errorf("%w (current OS: %s)", ErrUnsupportedOS, runtime.GOOS)
}

// LockdownRuntimeDir returns ErrUnsupportedOS on non-Linux operating systems.
func (LinuxAccountBackend) LockdownRuntimeDir(_, _ string) error {
	return fmt.Errorf("%w (current OS: %s)", ErrUnsupportedOS, runtime.GOOS)
}

// LockdownRuntimeFile returns ErrUnsupportedOS on non-Linux operating systems.
func (LinuxAccountBackend) LockdownRuntimeFile(_, _ string) error {
	return fmt.Errorf("%w (current OS: %s)", ErrUnsupportedOS, runtime.GOOS)
}

// EnsureAccount returns ErrUnsupportedOS on non-Linux operating systems.
func (LinuxAccountBackend) EnsureAccount(_ context.Context, _, _, _, _, _ string, _ bool) error {
	return fmt.Errorf("%w (current OS: %s)", ErrUnsupportedOS, runtime.GOOS)
}

// EnsureRuntimeContent returns ErrUnsupportedOS on non-Linux operating systems.
func (LinuxAccountBackend) EnsureRuntimeContent(_ context.Context, _, _, _, _, _ string) error {
	return fmt.Errorf("%w (current OS: %s)", ErrUnsupportedOS, runtime.GOOS)
}

// EnsurePHPSocketAccess returns ErrUnsupportedOS on non-Linux operating systems.
func (LinuxAccountBackend) EnsurePHPSocketAccess(_ context.Context, _, _, _ string) error {
	return fmt.Errorf("%w (current OS: %s)", ErrUnsupportedOS, runtime.GOOS)
}

// DeleteUser returns ErrUnsupportedOS on non-Linux operating systems.
func (LinuxAccountBackend) DeleteUser(_ context.Context, _, _ string) error {
	return fmt.Errorf("%w (current OS: %s)", ErrUnsupportedOS, runtime.GOOS)
}

// PrepareUnixSocket returns ErrUnsupportedOS on non-Linux operating systems.
func PrepareUnixSocket(_, _ string) (net.Listener, error) {
	return nil, fmt.Errorf("%w (current OS: %s)", ErrUnsupportedOS, runtime.GOOS)
}
