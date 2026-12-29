//go:build linux

package node

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func secureDNSPath(path string, dir bool) error {
	path = filepath.Clean(path)
	if !filepath.IsAbs(path) {
		return errors.New("absolute DNS path required")
	}
	for p := path; ; p = filepath.Dir(p) {
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		var stat unix.Stat_t
		if err = unix.Lstat(p, &stat); err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || stat.Uid != 0 || info.Mode().Perm()&0022 != 0 {
			return errors.New("DNS paths must be root owned, non-writable and symlink free")
		}
		if p == path && !dir && (!info.Mode().IsRegular() || stat.Nlink != 1) {
			return errors.New("regular unlinked DNS file required")
		}
		if (p != path || dir) && !info.IsDir() {
			return errors.New("DNS directory required")
		}
		if p == "/" {
			break
		}
	}
	return nil
}
func lockDNS(path string) (func(), error) {
	if err := secureDNSPath(path, false); err != nil {
		return nil, err
	}
	fd, err := unix.Open(path, unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	if err = unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		unix.Close(fd)
		return nil, err
	}
	return func() { unix.Flock(fd, unix.LOCK_UN); unix.Close(fd) }, nil
}
