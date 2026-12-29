//go:build !linux

package node

import (
	"context"
	"io"
	"os"
)

// Portable storage permits fake-executor tests; native processes remain Linux-only.
func backupCheckOwner(info os.FileInfo, private bool) error {
	if info.Mode()&os.ModeSymlink != 0 {
		return ErrOwnershipViolation
	}
	return nil
}
func backupSyncFile(f *os.File) error                  { return nil }
func backupFreeSpace(path string, needed uint64) error { return ErrUnsupportedOS }
func backupProcess(context.Context, DatabaseBackupRequest, string, []string, io.Reader, io.Writer) error {
	return ErrUnsupportedOS
}
