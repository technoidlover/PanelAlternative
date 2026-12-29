//go:build linux

package node

import (
	"fmt"
	"os"
	"syscall"
)

func secureDatabaseStatePath(path string, dir, initialize bool) error {
	mode := os.FileMode(0o600)
	if dir {
		mode = 0o700
	}
	if initialize {
		if err := os.Chown(path, 0, 0); err != nil {
			return err
		}
		if err := os.Chmod(path, mode); err != nil {
			return err
		}
	}
	info, exists, err := EnsureNoSymlink(path)
	if err != nil {
		return err
	}
	if !exists || info.IsDir() != dir || (!dir && !info.Mode().IsRegular()) {
		return fmt.Errorf("%w: invalid database state path", ErrOwnershipViolation)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != 0 || st.Gid != 0 || info.Mode().Perm() != mode {
		return fmt.Errorf("%w: database state requires root ownership and private permissions", ErrOwnershipViolation)
	}
	return nil
}
