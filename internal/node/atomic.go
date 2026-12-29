package node

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// EnsureNoSymlink checks path via Lstat, rejecting symlinks while distinguishing non-existence.
func EnsureNoSymlink(path string) (os.FileInfo, bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return info, true, fmt.Errorf("%w: symlink not allowed at %s", ErrOwnershipViolation, path)
	}
	return info, true, nil
}

// EnsureNoSymlinkTree checks baseDir and every relative path segment leading to leaf
// to ensure no intermediate directory or leaf file is a symlink.
func EnsureNoSymlinkTree(baseDir, relPath string) (os.FileInfo, bool, error) {
	if _, _, err := EnsureNoSymlink(baseDir); err != nil {
		return nil, false, err
	}
	parts := strings.Split(relPath, "/")
	cur := filepath.Clean(baseDir)
	for i, part := range parts {
		if part == "" || part == "." || part == ".." {
			return nil, false, fmt.Errorf("%w: invalid path segment", ErrInvalidInput)
		}
		cur = filepath.Join(cur, part)
		info, exists, err := EnsureNoSymlink(cur)
		if err != nil {
			return nil, false, err
		}
		if !exists {
			return nil, false, nil
		}
		if i < len(parts)-1 && !info.IsDir() {
			return nil, false, fmt.Errorf("%w: expected directory at %s", ErrInvalidInput, cur)
		}
		if i == len(parts)-1 {
			return info, true, nil
		}
	}
	return nil, false, nil
}

// WriteFileExclusive creates a new regular file with O_EXCL so existing files are never overwritten.
func WriteFileExclusive(path string, data []byte, mode os.FileMode) error {
	if _, _, err := EnsureNoSymlink(path); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = f.Close()
			_ = os.Remove(path)
		}
	}()
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	cleanup = false
	return syncDirectory(filepath.Dir(path))
}

// WriteFileAtomic writes data to a temporary file in the same directory, syncs it,
// sets mode, and atomically renames it into place.
func WriteFileAtomic(path string, data []byte, mode os.FileMode) error {
	if _, _, err := EnsureNoSymlink(path); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tmp-hosting-native-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return syncDirectory(dir)
}

// SnapshotFile reads an existing non-symlink regular file so it can be restored on error.
func SnapshotFile(path string) ([]byte, os.FileMode, bool, error) {
	info, exists, err := EnsureNoSymlink(path)
	if err != nil {
		return nil, 0, false, err
	}
	if !exists {
		return nil, 0, false, nil
	}
	if !info.Mode().IsRegular() {
		return nil, 0, true, fmt.Errorf("%w: expected regular file at %s", ErrOwnershipViolation, path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, true, err
	}
	return data, info.Mode().Perm(), true, nil
}

// RestoreFile restores a previously snapshotted file or removes a newly created file.
func RestoreFile(path string, data []byte, mode os.FileMode, existed bool) error {
	if !existed {
		if _, exists, err := EnsureNoSymlink(path); err != nil {
			return err
		} else if !exists {
			return nil
		}
		err := os.Remove(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if mode == 0 {
		mode = 0o644
	}
	return WriteFileAtomic(path, data, mode)
}
