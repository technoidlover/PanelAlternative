//go:build linux

package node

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type nativeFileExecutor struct{}

func NewFileExecutor() FileExecutor { return nativeFileExecutor{} }

type fileBoundedBuffer struct {
	data     []byte
	limit    int
	overflow bool
}

func (b *fileBoundedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	space := b.limit - len(b.data)
	if n > space {
		b.overflow = true
		p = p[:space]
	}
	b.data = append(b.data, p...)
	return n, nil
}

func (nativeFileExecutor) Execute(ctx context.Context, req FileRequest, home string) (FileReply, error) {
	u, err := user.Lookup(LinuxUsername(req.Username))
	if err != nil {
		return FileReply{}, fileFailure(403, "forbidden")
	}
	if verifyLinuxUserOwnership(u, home) != nil {
		return FileReply{}, fileFailure(403, "forbidden")
	}
	uid, gid, err := parseVerifiedIDs(u)
	if err != nil {
		return FileReply{}, fileFailure(403, "forbidden")
	}
	binary, err := os.Executable()
	if err != nil {
		return FileReply{}, fileFailure(503, "unavailable")
	}
	binary, err = filepath.EvalSymlinks(binary)
	if err != nil {
		return FileReply{}, fileFailure(503, "unavailable")
	}
	info, err := os.Lstat(binary)
	if err != nil {
		return FileReply{}, fileFailure(503, "unavailable")
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || st.Uid != 0 || info.Mode().Perm()&0o022 != 0 {
		return FileReply{}, fileFailure(403, "forbidden")
	}
	data, err := json.Marshal(req)
	if err != nil {
		return FileReply{}, fileFailure(400, "invalid_request")
	}
	cmd := exec.CommandContext(ctx, binary, "--file-helper")
	cmd.Dir = "/"
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C"}
	cmd.Stdin = strings.NewReader(string(data))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Credential: &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid), Groups: []uint32{uint32(gid)}}}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 200 * time.Millisecond
	out, stderr := &fileBoundedBuffer{limit: MaxFileRPCBytes}, &fileBoundedBuffer{limit: 4096}
	cmd.Stdout, cmd.Stderr = out, stderr
	if err = cmd.Run(); err != nil || out.overflow || stderr.overflow {
		return FileReply{}, fileFailure(503, "unavailable")
	}
	var reply FileReply
	d := json.NewDecoder(strings.NewReader(string(out.data)))
	d.DisallowUnknownFields()
	if d.Decode(&reply) != nil || d.Decode(new(any)) != io.EOF || !validHelperReply(reply) {
		return FileReply{}, fileFailure(503, "unavailable")
	}
	return reply, nil
}

func validHelperReply(reply FileReply) bool {
	if !json.Valid(reply.Body) {
		return false
	}
	if reply.Status == 200 {
		return true
	}
	var body struct {
		Code  string `json:"code"`
		Error string `json:"error"`
	}
	if json.Unmarshal(reply.Body, &body) != nil {
		return false
	}
	return map[string]int{"invalid_path": 400, "invalid_request": 400, "forbidden": 403, "not_found": 404, "conflict": 409, "too_large": 413, "unsupported": 501, "unavailable": 503, "internal": 500}[body.Code] == reply.Status
}

// RunFileHelper never starts a server, and derives its root/identity from passwd,
// not from stdin, argv, HOME, or other inherited environment variables.
func RunFileHelper(input io.Reader, output io.Writer) {
	reply := fileErrorReply(fileFailure(403, "forbidden"))
	if os.Getuid() != 0 && os.Geteuid() != 0 && os.Getuid() == os.Geteuid() && os.Getgid() == os.Getegid() {
		req, err := decodeFileRequest(input)
		if err == nil {
			var u *user.User
			u, err = user.LookupId(strconv.Itoa(os.Getuid()))
			if err == nil && u.Username == LinuxUsername(req.Username) {
				uid, gid, idErr := parseVerifiedIDs(u)
				groups, groupErr := os.Getgroups()
				if idErr == nil && uid == os.Getuid() && gid == os.Getgid() && groupErr == nil {
					for _, g := range groups {
						if g != gid {
							idErr = fileFailure(403, "forbidden")
						}
					}
					if idErr == nil {
						// This process has already dropped privileges and never runs a
						// server. Do not inherit the root service's restrictive umask.
						configureFileHelperUmask()
						reply, err = executeTenantFiles(req, u.HomeDir, uint32(uid))
					} else {
						err = idErr
					}
				} else {
					err = fileFailure(403, "forbidden")
				}
			} else {
				err = fileFailure(403, "forbidden")
			}
		}
		if err != nil {
			reply = fileErrorReply(err)
		}
	}
	if len(reply.Body) > MaxFileRPCBytes-1024 {
		reply = fileErrorReply(fileFailure(413, "too_large"))
	}
	_ = json.NewEncoder(output).Encode(reply)
}

func configureFileHelperUmask() { syscall.Umask(0o022) }

func ownedFileInfo(info os.FileInfo, uid uint32, directory bool) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != uid || info.Mode()&os.ModeSymlink != 0 {
		return false
	}
	if directory {
		return info.IsDir()
	}
	return info.Mode().IsRegular() && st.Nlink == 1
}

func fileNativeError(err error) error {
	if errors.Is(err, syscall.ENOTEMPTY) || errors.Is(err, syscall.EEXIST) {
		return fileFailure(409, "conflict")
	}
	if errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.ENOTDIR) {
		return fileFailure(403, "forbidden")
	}
	return err
}

func isFileCapacityError(err error) bool {
	return errors.Is(err, syscall.EDQUOT) || errors.Is(err, syscall.ENOSPC)
}

// Open each directory as its own Root and compare inode identity across opening.
// Subsequent leaf operations stay anchored even when the app renames a parent.
func openFileDirectory(root *os.Root, rel string, uid uint32) (*os.Root, error) {
	current, err := root.OpenRoot(".")
	if err != nil {
		return nil, fileNativeError(err)
	}
	if rel == "" || rel == "." {
		return current, nil
	}
	for _, part := range strings.Split(rel, "/") {
		before, err := current.Lstat(part)
		if err != nil {
			current.Close()
			return nil, fileNativeError(err)
		}
		if !ownedFileInfo(before, uid, true) {
			current.Close()
			return nil, fileFailure(403, "forbidden")
		}
		next, err := current.OpenRoot(part)
		current.Close()
		if err != nil {
			return nil, fileNativeError(err)
		}
		after, err := next.Stat(".")
		if err != nil || !os.SameFile(before, after) || !ownedFileInfo(after, uid, true) {
			next.Close()
			return nil, fileFailure(403, "forbidden")
		}
		current = next
	}
	return current, nil
}

func openTenantFileRoots(home string, uid uint32) (*os.Root, error) {
	if !filepath.IsAbs(home) {
		return nil, fileFailure(403, "forbidden")
	}
	for p := filepath.Clean(home); ; p = filepath.Dir(p) {
		if _, _, err := EnsureNoSymlink(p); err != nil {
			return nil, fileFailure(403, "forbidden")
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	info, err := os.Lstat(home)
	if err != nil {
		return nil, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != 0 || !info.IsDir() || info.Mode().Perm()&0o022 != 0 {
		return nil, fileFailure(403, "forbidden")
	}
	root, err := os.OpenRoot(home)
	if err != nil {
		return nil, err
	}
	after, err := root.Stat(".")
	if err != nil || !os.SameFile(info, after) {
		root.Close()
		return nil, fileFailure(403, "forbidden")
	}
	return root, nil
}

func readOwnedFile(parent *os.Root, name string, uid uint32) ([]byte, string, error) {
	before, err := parent.Lstat(name)
	if err != nil {
		return nil, "", fileNativeError(err)
	}
	if !ownedFileInfo(before, uid, false) {
		return nil, "", fileFailure(403, "forbidden")
	}
	f, err := parent.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, "", fileNativeError(err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, "", err
	}
	if !ownedFileInfo(info, uid, false) || !os.SameFile(before, info) {
		return nil, "", fileFailure(403, "forbidden")
	}
	if info.Size() > MaxFileBytes {
		return nil, "", fileFailure(413, "too_large")
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > MaxFileBytes {
		return nil, "", fileFailure(413, "too_large")
	}
	sum := sha256.Sum256(data)
	return data, hex.EncodeToString(sum[:]), nil
}

type fileListEntry struct {
	Name       string    `json:"name"`
	Path       string    `json:"path"`
	Type       string    `json:"type"`
	Size       int64     `json:"size"`
	ModifiedAt time.Time `json:"modified_at"`
	Version    string    `json:"version,omitempty"`
	Mode       string    `json:"mode,omitempty"`
}

func fileMetadataVersion(info os.FileInfo) string {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}
	data := fmt.Sprintf("v2:%d:%d:%d:%d:%d:%d:%d:%d:%d:%d:%d", st.Dev, st.Ino, info.Size(), st.Mtim.Sec, st.Mtim.Nsec, st.Ctim.Sec, st.Ctim.Nsec, st.Uid, st.Gid, st.Nlink, st.Mode)
	sum := sha256.Sum256([]byte(data))
	return hex.EncodeToString(sum[:])
}

func fileDirectoryEntries(root *os.Root, limit int) ([]os.DirEntry, error) {
	f, err := root.OpenFile(".", os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, fileNativeError(err)
	}
	defer f.Close()
	entries, err := f.ReadDir(limit + 1)
	if err != nil && err != io.EOF {
		return nil, err
	}
	if len(entries) > limit {
		return nil, fileFailure(413, "too_large")
	}
	return entries, nil
}

func listTenantFiles(root *os.Root, req FileRequest, uid uint32) (FileReply, error) {
	dir, err := openFileDirectory(root, req.Path, uid)
	if err != nil {
		return FileReply{}, err
	}
	defer dir.Close()
	entries, err := fileDirectoryEntries(dir, MaxDirectoryFileEntries)
	if err != nil {
		return FileReply{}, err
	}
	data := []fileListEntry{}
	for _, entry := range entries {
		info, err := dir.Lstat(entry.Name())
		if err != nil {
			return FileReply{}, fileNativeError(err)
		}
		kind := "blocked"
		if validateFilePath(path.Join(req.Path, entry.Name()), false) == nil {
			if ownedFileInfo(info, uid, true) {
				kind = "directory"
			} else if ownedFileInfo(info, uid, false) {
				kind = "file"
			}
		}
		version, mode := "", ""
		if kind == "file" || kind == "directory" {
			version = fileMetadataVersion(info)
			mode = fmt.Sprintf("%04o", info.Sys().(*syscall.Stat_t).Mode&0o7777)
		}
		data = append(data, fileListEntry{Name: entry.Name(), Path: path.Join(req.Path, entry.Name()), Type: kind, Size: info.Size(), ModifiedAt: info.ModTime().UTC(), Version: version, Mode: mode})
	}
	sort.Slice(data, func(i, j int) bool {
		if (data[i].Type == "directory") != (data[j].Type == "directory") {
			return data[i].Type == "directory"
		}
		return data[i].Name < data[j].Name
	})
	return fileJSON(200, map[string]any{"area": req.Area, "path": req.Path, "data": data, "limits": map[string]any{"max_file_bytes": MaxFileBytes, "max_edit_bytes": MaxFileEditBytes, "max_account_bytes": MaxAccountFileBytes, "max_entries": MaxAccountFileEntries, "filesystem_quota": false}}), nil
}

type fileBudget struct {
	bytes   int64
	entries int
}

func scanFileBudget(root *os.Root, uid uint32, budget *fileBudget, depth int) error {
	if depth > 32 {
		return fileFailure(413, "too_large")
	}
	entries, err := fileDirectoryEntries(root, MaxAccountFileEntries-budget.entries)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		budget.entries++
		if budget.entries > MaxAccountFileEntries {
			return fileFailure(413, "too_large")
		}
		info, err := root.Lstat(entry.Name())
		if err != nil {
			return fileNativeError(err)
		}
		if info.Mode().IsRegular() {
			budget.bytes += info.Size()
			if budget.bytes > MaxAccountFileBytes {
				return fileFailure(413, "too_large")
			}
		}
		if info.IsDir() {
			if !ownedFileInfo(info, uid, true) {
				return fileFailure(403, "forbidden")
			}
			dir, err := openFileDirectory(root, entry.Name(), uid)
			if err != nil {
				return err
			}
			err = scanFileBudget(dir, uid, budget, depth+1)
			dir.Close()
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func accountFileBudget(account *os.Root, uid uint32) (fileBudget, error) {
	budget := fileBudget{}
	for _, area := range []string{"public_html", "app", "private", "tmp"} {
		root, err := openFileDirectory(account, area, uid)
		if err != nil {
			return budget, err
		}
		err = scanFileBudget(root, uid, &budget, 0)
		root.Close()
		if err != nil {
			return budget, err
		}
	}
	return budget, nil
}

func executeTenantFiles(req FileRequest, home string, uid uint32) (FileReply, error) {
	if err := validateFileRequest(req); err != nil {
		return FileReply{}, err
	}
	account, err := openTenantFileRoots(home, uid)
	if err != nil {
		return FileReply{}, err
	}
	defer account.Close()
	root, err := openFileDirectory(account, req.Area, uid)
	if err != nil {
		return FileReply{}, err
	}
	defer root.Close()
	if req.Operation == "list" {
		return listTenantFiles(root, req, uid)
	}
	if req.Operation == "backup_export" {
		return exportTenantBackup(root, req, uid)
	}
	if req.Operation == "compress_many" {
		source, err := openFileDirectory(root, path.Dir(req.Sources[0].Path), uid)
		if err != nil {
			return FileReply{}, err
		}
		defer source.Close()
		return compressTenantArchives(account, root, source, req.Sources, req, uid)
	}
	parent, err := openFileDirectory(root, path.Dir(req.Path), uid)
	if err != nil {
		return FileReply{}, err
	}
	defer parent.Close()
	name := path.Base(req.Path)
	if req.Operation == "compress" || req.Operation == "archive_list" || req.Operation == "extract" {
		return archiveTenantFile(account, root, parent, name, req, uid)
	}
	if req.Operation == "rename" || req.Operation == "move" || req.Operation == "copy" {
		return transferTenantFile(account, root, parent, name, req, uid)
	}
	switch req.Operation {
	case "chmod":
		return chmodTenantFile(parent, name, req, uid)
	case "read":
		data, hash, err := readOwnedFile(parent, name, uid)
		if err != nil {
			return FileReply{}, err
		}
		return fileJSON(200, map[string]any{"area": req.Area, "path": req.Path, "content_base64": base64.StdEncoding.EncodeToString(data), "sha256": hash, "size": len(data)}), nil
	case "delete":
		info, err := parent.Lstat(name)
		if err != nil {
			return FileReply{}, fileNativeError(err)
		}
		if info.IsDir() {
			if !ownedFileInfo(info, uid, true) {
				return FileReply{}, fileFailure(403, "forbidden")
			}
			if req.ExpectedSHA256 != "" || req.ExpectedVersion != "" {
				return FileReply{}, fileFailure(409, "conflict")
			}
		} else if req.ExpectedVersion != "" {
			if !ownedFileInfo(info, uid, false) {
				return FileReply{}, fileFailure(403, "forbidden")
			}
			if fileMetadataVersion(info) != req.ExpectedVersion {
				return FileReply{}, fileFailure(409, "conflict")
			}
			current, err := parent.Lstat(name)
			if err != nil {
				return FileReply{}, fileNativeError(err)
			}
			if !ownedFileInfo(current, uid, false) || !os.SameFile(info, current) || fileMetadataVersion(current) != req.ExpectedVersion {
				return FileReply{}, fileFailure(409, "conflict")
			}
		} else {
			_, hash, err := readOwnedFile(parent, name, uid)
			if err != nil {
				return FileReply{}, err
			}
			if req.ExpectedSHA256 == "" || hash != req.ExpectedSHA256 {
				return FileReply{}, fileFailure(409, "conflict")
			}
		}
		if err = parent.Remove(name); err != nil {
			return FileReply{}, fileNativeError(err)
		}
		if err = syncFileRoot(parent); err != nil {
			return FileReply{}, err
		}
		return fileJSON(200, map[string]string{"status": "deleted"}), nil
	case "mkdir":
		budget, err := accountFileBudget(account, uid)
		if err != nil {
			return FileReply{}, err
		}
		if budget.entries >= MaxAccountFileEntries {
			return FileReply{}, fileFailure(413, "too_large")
		}
		if _, err = fileDirectoryEntries(parent, MaxDirectoryFileEntries-1); err != nil {
			return FileReply{}, err
		}
		mode := os.FileMode(0o755)
		if req.Area == "private" || req.Area == "tmp" {
			mode = 0o700
		}
		if err = parent.Mkdir(name, mode); err != nil {
			return FileReply{}, fileNativeError(err)
		}
		if err = syncFileRoot(parent); err != nil {
			return FileReply{}, err
		}
		return fileJSON(200, map[string]string{"status": "created"}), nil
	case "write":
		return writeTenantFile(account, parent, name, req, uid)
	}
	return FileReply{}, fileFailure(400, "invalid_request")
}

func syncFileRoot(root *os.Root) error {
	f, err := root.OpenFile(".", os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

func writeTenantFile(account, parent *os.Root, name string, req FileRequest, uid uint32) (FileReply, error) {
	data, err := base64.StdEncoding.Strict().DecodeString(req.ContentBase64)
	if err != nil {
		return FileReply{}, fileFailure(400, "invalid_request")
	}
	if len(data) > MaxFileBytes {
		return FileReply{}, fileFailure(413, "too_large")
	}
	var oldSize int64
	exists := false
	if _, err = parent.Lstat(name); err == nil {
		exists = true
		old, hash, err := readOwnedFile(parent, name, uid)
		if err != nil {
			return FileReply{}, err
		}
		if req.ExpectedSHA256 == "" || hash != req.ExpectedSHA256 {
			return FileReply{}, fileFailure(409, "conflict")
		}
		oldSize = int64(len(old))
	} else if !errors.Is(err, os.ErrNotExist) {
		return FileReply{}, fileNativeError(err)
	}
	if !exists && req.ExpectedSHA256 != "" {
		return FileReply{}, fileFailure(409, "conflict")
	}
	budget, err := accountFileBudget(account, uid)
	if err != nil {
		return FileReply{}, err
	}
	if budget.bytes-oldSize+int64(len(data)) > MaxAccountFileBytes || (!exists && budget.entries >= MaxAccountFileEntries) {
		return FileReply{}, fileFailure(413, "too_large")
	}
	if !exists {
		if _, err = fileDirectoryEntries(parent, MaxDirectoryFileEntries-1); err != nil {
			return FileReply{}, err
		}
	}
	var random [16]byte
	if _, err = rand.Read(random[:]); err != nil {
		return FileReply{}, err
	}
	temp := ".hosting-native-upload-" + hex.EncodeToString(random[:])
	mode := os.FileMode(0o644)
	if req.Area == "private" || req.Area == "tmp" {
		mode = 0o600
	}
	f, err := parent.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, mode)
	if err != nil {
		return FileReply{}, fileNativeError(err)
	}
	defer parent.Remove(temp)
	if info, statErr := f.Stat(); statErr != nil || !ownedFileInfo(info, uid, false) {
		f.Close()
		return FileReply{}, fileFailure(403, "forbidden")
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return FileReply{}, err
	}
	if exists {
		// Repeat validation immediately before publication. App writes are not an
		// atomic CAS, but stale requests and replaced unsafe targets fail closed.
		_, hash, err := readOwnedFile(parent, name, uid)
		if err != nil {
			return FileReply{}, err
		}
		if hash != req.ExpectedSHA256 {
			return FileReply{}, fileFailure(409, "conflict")
		}
		err = parent.Rename(temp, name)
	} else {
		err = parent.Link(temp, name)
	}
	if err != nil {
		return FileReply{}, fileNativeError(err)
	}
	if !exists {
		if err = parent.Remove(temp); err != nil {
			return FileReply{}, err
		}
	}
	if err = syncFileRoot(parent); err != nil {
		return FileReply{}, err
	}
	sum := sha256.Sum256(data)
	return fileJSON(200, map[string]any{"status": "written", "sha256": hex.EncodeToString(sum[:]), "size": len(data)}), nil
}
