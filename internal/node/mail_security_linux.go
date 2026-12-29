//go:build linux

package node

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"
)

func mailIdentity(username string, marker *OwnershipMarker) (uint32, uint32, error) {
	u, err := user.Lookup(LinuxUsername(username))
	if err != nil {
		return 0, 0, ErrOwnershipViolation
	}
	uid, e1 := strconv.ParseUint(u.Uid, 10, 32)
	gid, e2 := strconv.ParseUint(u.Gid, 10, 32)
	if e1 != nil || e2 != nil || uid == 0 || gid == 0 || marker.QuotaUID == nil || marker.QuotaGID == nil || *marker.QuotaUID != uint32(uid) || *marker.QuotaGID != uint32(gid) {
		return 0, 0, ErrOwnershipViolation
	}
	return uint32(uid), uint32(gid), nil
}

func mailRootDirectory(path string) error {
	if _, exists, err := EnsureNoSymlink(path); err != nil {
		return err
	} else if !exists {
		if err := os.Mkdir(path, 0o711); err != nil {
			return err
		}
		if err := os.Chmod(path, 0o711); err != nil {
			return err
		}
	}
	return sftpCheck(path, true, 0o711)
}

func mailDataCheck(info os.FileInfo, uid, gid uint32) error {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != uid || st.Gid != gid || info.Mode()&os.ModeSymlink != 0 || info.IsDir() && info.Mode().Perm()&0o077 != 0 || !info.IsDir() && (!info.Mode().IsRegular() || st.Nlink != 1 || info.Mode().Perm()&0o133 != 0) {
		return fmt.Errorf("%w: unsafe mail data", ErrOwnershipViolation)
	}
	return nil
}

func mailCheckLinkOwnership(info os.FileInfo) error {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != 0 || st.Gid != 0 || st.Nlink != 1 {
		return ErrOwnershipViolation
	}
	return nil
}

func mailLeafDirectory(path string, uid, gid uint32) error {
	info, exists, err := EnsureNoSymlink(path)
	if err != nil {
		return err
	}
	if exists {
		if !info.IsDir() {
			return ErrOwnershipViolation
		}
		return mailDataCheck(info, uid, gid)
	}
	// The parent is root-owned. Only this newly created, empty inode is ever chowned.
	if err := os.Mkdir(path, 0o700); err != nil {
		return err
	}
	if err := os.Chown(path, int(uid), int(gid)); err != nil {
		return err
	}
	return syncDirectory(filepath.Dir(path))
}

func mailPurge(parent, id string, uid, gid uint32) error {
	if !mailboxIDPattern.MatchString(id) {
		return ErrInvalidInput
	}
	if err := sftpCheck(parent, true, 0o711); err != nil {
		return err
	}
	root, err := os.OpenRoot(parent)
	if err != nil {
		return err
	}
	defer root.Close()
	info, err := root.Lstat(id)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || mailDataCheck(info, uid, gid) != nil {
		return ErrOwnershipViolation
	}
	// os.Root confines both inspection and removal even if the hosting UID mutates its children.
	var inspect func(string) error
	inspect = func(path string) error {
		info, err := root.Lstat(path)
		if err != nil {
			return err
		}
		if err := mailDataCheck(info, uid, gid); err != nil {
			return err
		}
		if info.IsDir() {
			f, err := root.Open(path)
			if err != nil {
				return err
			}
			entries, err := f.ReadDir(-1)
			f.Close()
			if err != nil {
				return err
			}
			for _, entry := range entries {
				if err := inspect(filepath.Join(path, entry.Name())); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := inspect(id); err != nil {
		return err
	}
	if err := root.RemoveAll(id); err != nil {
		return err
	}
	return syncDirectory(parent)
}
