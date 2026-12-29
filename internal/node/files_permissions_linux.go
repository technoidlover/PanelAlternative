//go:build linux

package node

import (
	"errors"
	"os"
	"strconv"

	"golang.org/x/sys/unix"
)

func chmodTenantFile(parent *os.Root, name string, req FileRequest, uid uint32) (FileReply, error) {
	before, err := parent.Lstat(name)
	if err != nil {
		return FileReply{}, fileNativeError(err)
	}
	if !ownedFileInfo(before, uid, before.IsDir()) {
		return FileReply{}, fileFailure(403, "forbidden")
	}
	if fileMetadataVersion(before) != req.ExpectedVersion {
		return FileReply{}, fileFailure(409, "conflict")
	}
	// O_PATH requires no read permission on the leaf, including a directory at
	// mode 0000. O_NOFOLLOW pins a symlink itself so the metadata check rejects it.
	f, err := parent.OpenFile(name, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return FileReply{}, fileNativeError(err)
	}
	defer f.Close()
	if err = chmodPinnedTenantFile(f, before, req, uid); err != nil {
		return FileReply{}, err
	}
	return fileJSON(200, map[string]string{"status": "permissions_changed", "area": req.Area, "path": req.Path, "mode": req.Mode}), nil
}

func chmodPinnedTenantFile(f *os.File, before os.FileInfo, req FileRequest, uid uint32) error {
	// Validate the opened inode immediately before mutation. The pathname is
	// never used again; concurrent tenant changes are not an atomic metadata CAS.
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !ownedFileInfo(info, uid, info.IsDir()) {
		return fileFailure(403, "forbidden")
	}
	if !os.SameFile(before, info) || fileMetadataVersion(info) != req.ExpectedVersion {
		return fileFailure(409, "conflict")
	}
	mode, err := strconv.ParseUint(req.Mode, 8, 32)
	if err != nil || !fileModePattern.MatchString(req.Mode) {
		return fileFailure(400, "invalid_request")
	}
	return filePermissionError(unix.Fchmodat(int(f.Fd()), "", uint32(mode), unix.AT_EMPTY_PATH))
}

func filePermissionError(err error) error {
	// x/sys maps an unavailable fchmodat2 with AT_EMPTY_PATH to EOPNOTSUPP.
	// Never fall back to chmod by pathname (including /proc/self/fd paths).
	if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EOPNOTSUPP) || errors.Is(err, unix.EINVAL) {
		return fileFailure(501, "unsupported")
	}
	return fileNativeError(err)
}
