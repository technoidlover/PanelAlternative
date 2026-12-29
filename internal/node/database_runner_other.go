//go:build !linux

package node

func newNativeDatabaseRunner() CommandRunner { return ExecCommandRunner{} }
