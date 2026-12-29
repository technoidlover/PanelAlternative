//go:build linux

package node

import (
	"fmt"
	"os"
	"syscall"
)

func sftpCheckOwnership(path string, info os.FileInfo, mode os.FileMode) error {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != 0 || (st.Gid != 0 && (!info.IsDir() || mode != 0)) || info.Mode().Perm()&0o022 != 0 || (!info.IsDir() && st.Nlink != 1) || (mode != 0 && info.Mode().Perm() != mode) {
		return fmt.Errorf("%w: SFTP artifact requires root ownership and safe permissions: %s", ErrOwnershipViolation, path)
	}
	return nil
}
