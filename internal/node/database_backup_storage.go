package node

import (
	"os"
	"path/filepath"
	"strings"
)

func backupSecureRoot(root string) error {
	if !filepath.IsAbs(root) || filepath.Clean(root) == filepath.VolumeName(root)+string(os.PathSeparator) {
		return ErrOwnershipViolation
	}
	// Validate ancestors before creating anything. A tenant-writable ancestor is unsafe
	// even when the final directory currently looks private.
	for p := filepath.Clean(root); ; p = filepath.Dir(p) {
		info, err := os.Lstat(p)
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
				return ErrOwnershipViolation
			}
			if err = backupCheckOwner(info, p == filepath.Clean(root)); err != nil {
				return err
			}
		} else if !os.IsNotExist(err) {
			return err
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(root)
	if err != nil {
		return err
	}
	return backupCheckOwner(info, true)
}
func backupOpen(path string) (*os.File, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return nil, ErrOwnershipViolation
	}
	if err = backupCheckOwner(info, true); err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	after, err := f.Stat()
	if err != nil || !os.SameFile(info, after) {
		f.Close()
		return nil, ErrOwnershipViolation
	}
	return f, nil
}
func backupPublish(root, path string, b []byte) error {
	if f, e := backupOpen(path); e == nil {
		f.Close()
	} else if !os.IsNotExist(e) {
		return e
	}
	f, err := os.CreateTemp(root, ".ledger-"+strings.TrimSuffix(filepath.Base(path), ".json")+"-")
	if err != nil {
		return err
	}
	defer func() { f.Close(); os.Remove(f.Name()) }()
	if _, err = f.Write(b); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return err
	}
	return backupSync(root)
}
func backupSync(root string) error {
	f, err := os.Open(root)
	if err != nil {
		return err
	}
	defer f.Close()
	return backupSyncFile(f)
}
func backupCapacity(root string) error {
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	var total int64
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".dump-") || strings.HasPrefix(e.Name(), ".ledger-") {
			p := filepath.Join(root, e.Name())
			f, err := backupOpen(p)
			if err != nil {
				return err
			}
			f.Close()
			if err = os.Remove(p); err != nil {
				return err
			}
			continue
		}
		if filepath.Ext(e.Name()) != ".archive" && e.Name()[:1] != "." {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return ErrOwnershipViolation
		}
		total += info.Size()
	}
	if total+MaxDatabaseBackupBytes > 2<<30 {
		return errBackup
	}
	if err = backupSync(root); err != nil {
		return err
	}
	return backupFreeSpace(root, uint64((1<<30)+MaxDatabaseBackupBytes))
}

func backupAccountBytes(root, username string) (int64, error) {
	if ValidateUsername(username) != nil {
		return 0, ErrInvalidInput
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), username+"-") || filepath.Ext(entry.Name()) != ".archive" {
			continue
		}
		f, err := backupOpen(filepath.Join(root, entry.Name()))
		if err != nil {
			return 0, err
		}
		info, err := f.Stat()
		f.Close()
		if err != nil {
			return 0, err
		}
		if info.Size() > 512<<20 || info.Size() < 0 {
			return 0, errBackup
		}
		total += info.Size()
		if total > 512<<20 {
			return total, errBackup
		}
	}
	return total, nil
}
