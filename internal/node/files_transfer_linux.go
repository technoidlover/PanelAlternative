//go:build linux

package node

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// Parent descriptors are already anchored and tenant-owned; the kernel provides
// exclusive publication so an existing destination is never replaced.
func renameFileExclusive(source *os.Root, old string, target *os.Root, next string) error {
	src, err := source.OpenFile(".", os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return fileNativeError(err)
	}
	defer src.Close()
	dst, err := target.OpenFile(".", os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return fileNativeError(err)
	}
	defer dst.Close()
	err = unix.Renameat2(int(src.Fd()), old, int(dst.Fd()), next, unix.RENAME_NOREPLACE)
	if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EINVAL) || errors.Is(err, unix.EXDEV) {
		return fileFailure(501, "unsupported")
	}
	return fileNativeError(err)
}

func checkTransferSource(parent *os.Root, name, version string, uid uint32) (os.FileInfo, error) {
	info, err := parent.Lstat(name)
	if err != nil {
		return nil, fileNativeError(err)
	}
	if !ownedFileInfo(info, uid, info.IsDir()) {
		return nil, fileFailure(403, "forbidden")
	}
	if fileMetadataVersion(info) != version {
		return nil, fileFailure(409, "conflict")
	}
	return info, nil
}

func transferTenantFile(account, area, source *os.Root, name string, req FileRequest, uid uint32) (FileReply, error) {
	info, err := checkTransferSource(source, name, req.ExpectedVersion, uid)
	if err != nil {
		return FileReply{}, err
	}
	target, err := openFileDirectory(area, path.Dir(req.Destination), uid)
	if err != nil {
		return FileReply{}, err
	}
	defer target.Close()
	next := path.Base(req.Destination)
	if _, err = target.Lstat(next); err == nil {
		return FileReply{}, fileFailure(409, "conflict")
	} else if !errors.Is(err, os.ErrNotExist) {
		return FileReply{}, fileNativeError(err)
	}
	if _, err = fileDirectoryEntries(target, MaxDirectoryFileEntries-1); err != nil {
		return FileReply{}, err
	}
	if info.IsDir() && strings.HasPrefix(req.Destination, req.Path+"/") {
		return FileReply{}, fileFailure(400, "invalid_path")
	}
	if req.Operation == "copy" {
		budget, err := accountFileBudget(account, uid)
		if err != nil {
			return FileReply{}, err
		}
		var random [16]byte
		if _, err = rand.Read(random[:]); err != nil {
			return FileReply{}, err
		}
		temp := ".hosting-native-copy-" + hex.EncodeToString(random[:])
		defer target.RemoveAll(temp)
		if err = copyTenantTree(source, name, target, temp, req.Destination, uid, &budget); err != nil {
			return FileReply{}, err
		}
		if _, err = checkTransferSource(source, name, req.ExpectedVersion, uid); err != nil {
			return FileReply{}, err
		}
		if err = renameFileExclusive(target, temp, target, next); err != nil {
			return FileReply{}, err
		}
	} else {
		if info.IsDir() {
			entries := 0
			if err = preflightTenantMove(source, name, req.Destination, uid, &entries); err != nil {
				return FileReply{}, err
			}
		}
		if _, err = checkTransferSource(source, name, req.ExpectedVersion, uid); err != nil {
			return FileReply{}, err
		}
		if err = renameFileExclusive(source, name, target, next); err != nil {
			return FileReply{}, err
		}
		if err = syncFileRoot(source); err != nil {
			return FileReply{}, err
		}
	}
	if err = syncFileRoot(target); err != nil {
		return FileReply{}, err
	}
	return fileJSON(200, map[string]string{"status": map[string]string{"copy": "copied", "move": "moved", "rename": "renamed"}[req.Operation], "area": req.Area, "path": req.Path, "destination": req.Destination}), nil
}

// Bound metadata work by the existing entry and published-path limits. Never
// open regular files: rename must also work for files above copy's byte caps.
// Blocked descendants fail closed rather than following symlinks or traversing
// directories that are not owned by the tenant.
func preflightTenantMove(parent *os.Root, name, destination string, uid uint32, visited *int) error {
	if err := validateFilePath(destination, false); err != nil {
		return err
	}
	if *visited >= MaxAccountFileEntries {
		return fileFailure(413, "too_large")
	}
	*visited += 1
	before, err := parent.Lstat(name)
	if err != nil {
		return fileNativeError(err)
	}
	if !ownedFileInfo(before, uid, before.IsDir()) {
		return fileFailure(403, "forbidden")
	}
	if !before.IsDir() {
		return nil
	}
	dir, err := openFileDirectory(parent, name, uid)
	if err != nil {
		return err
	}
	defer dir.Close()
	opened, err := dir.Stat(".")
	if err != nil || !os.SameFile(before, opened) || fileMetadataVersion(before) != fileMetadataVersion(opened) {
		return fileFailure(409, "conflict")
	}
	limit := min(MaxDirectoryFileEntries, MaxAccountFileEntries-*visited)
	entries, err := fileDirectoryEntries(dir, limit)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err = preflightTenantMove(dir, entry.Name(), destination+"/"+entry.Name(), uid, visited); err != nil {
			return err
		}
	}
	after, err := parent.Lstat(name)
	if err != nil || !os.SameFile(before, after) || fileMetadataVersion(before) != fileMetadataVersion(after) {
		return fileFailure(409, "conflict")
	}
	return nil
}

func copyTenantTree(source *os.Root, name string, target *os.Root, next, destination string, uid uint32, budget *fileBudget) error {
	// Validate the final published path, not the shorter random staging name.
	// Every copied child must remain addressable through the normal file API.
	if err := validateFilePath(destination, false); err != nil {
		return err
	}
	if budget.entries >= MaxAccountFileEntries {
		return fileFailure(413, "too_large")
	}
	before, err := source.Lstat(name)
	if err != nil {
		return fileNativeError(err)
	}
	if !ownedFileInfo(before, uid, before.IsDir()) {
		return fileFailure(403, "forbidden")
	}
	budget.entries++
	if !before.IsDir() {
		data, _, err := readOwnedFile(source, name, uid)
		if err != nil {
			return err
		}
		after, err := source.Lstat(name)
		if err != nil || !os.SameFile(before, after) || fileMetadataVersion(before) != fileMetadataVersion(after) {
			return fileFailure(409, "conflict")
		}
		budget.bytes += int64(len(data))
		if budget.bytes > MaxAccountFileBytes {
			return fileFailure(413, "too_large")
		}
		file, err := target.OpenFile(next, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, before.Mode().Perm()&0o777)
		if err != nil {
			return fileNativeError(err)
		}
		_, err = file.Write(data)
		if err == nil {
			err = file.Chmod(before.Mode().Perm() & 0o777)
		}
		if err == nil {
			err = file.Sync()
		}
		closeErr := file.Close()
		if err == nil {
			err = closeErr
		}
		return err
	}
	src, err := openFileDirectory(source, name, uid)
	if err != nil {
		return err
	}
	defer src.Close()
	if err = target.Mkdir(next, 0o700); err != nil {
		return fileNativeError(err)
	}
	dst, err := openFileDirectory(target, next, uid)
	if err != nil {
		return err
	}
	defer dst.Close()
	entries, err := fileDirectoryEntries(src, MaxDirectoryFileEntries)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err = validateFilePath(entry.Name(), false); err != nil {
			return err
		}
		if err = copyTenantTree(src, entry.Name(), dst, entry.Name(), path.Join(destination, entry.Name()), uid, budget); err != nil {
			return err
		}
	}
	after, err := source.Lstat(name)
	if err != nil || !os.SameFile(before, after) || fileMetadataVersion(before) != fileMetadataVersion(after) {
		return fileFailure(409, "conflict")
	}
	if err = syncFileRoot(dst); err != nil {
		return err
	}
	return target.Chmod(next, before.Mode().Perm()&0o777)
}
