//go:build linux

package node

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

type fileModeVersionTestInfo struct {
	os.FileInfo
	stat syscall.Stat_t
}

func (info fileModeVersionTestInfo) Sys() any { return &info.stat }

func TestFileMetadataVersionIncludesRawModeWithIdenticalTimestamps(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(filename, []byte("unchanged"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(filename)
	if err != nil {
		t.Fatal(err)
	}
	base := fileModeVersionTestInfo{FileInfo: info, stat: *info.Sys().(*syscall.Stat_t)}
	version := fileMetadataVersion(base)
	if !fileHashPattern.MatchString(version) {
		t.Fatal("invalid opaque version", version)
	}
	// Only raw mode changes: inode, size, ownership, links and both timestamps
	// remain exactly identical, as they can after chmod on a coarse filesystem.
	for _, bit := range []uint32{0o200, unix.S_ISUID, unix.S_ISGID, unix.S_ISVTX, unix.S_IFDIR} {
		changed := base
		changed.stat.Mode ^= bit
		if fileMetadataVersion(changed) == version {
			t.Fatalf("raw mode change %o -> %o did not invalidate version", base.stat.Mode, changed.stat.Mode)
		}
	}
}

func TestChmodRejectsCapturedModeVersionWithIdenticalTimestamps(t *testing.T) {
	dir := t.TempDir()
	filename := filepath.Join(dir, "file")
	if err := os.WriteFile(filename, []byte("unchanged"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	f, err := root.OpenFile("file", unix.O_PATH|unix.O_NOFOLLOW, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	current, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	// Reconstruct a previously captured mode while keeping every other stat
	// field identical to the current pinned inode. No clock precision required.
	captured := fileModeVersionTestInfo{FileInfo: current, stat: *current.Sys().(*syscall.Stat_t)}
	captured.stat.Mode ^= 0o040
	req := chmodTestRequest()
	req.Path, req.Mode, req.ExpectedVersion = "file", "0777", fileMetadataVersion(captured)
	_, err = chmodTenantFile(root, "file", req, uint32(os.Getuid()))
	requireFileError(t, err, 409, "conflict")
	requireFileError(t, chmodPinnedTenantFile(f, current, req, uint32(os.Getuid())), 409, "conflict")
	after, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if fileMetadataVersion(after) != fileMetadataVersion(current) {
		t.Fatal("stale request changed pinned metadata")
	}
}

func TestLargeFileMetadataDeleteRecovery(t *testing.T) {
	home := tenantFileTestHome(t)
	filename := filepath.Join(home, "app", "large.bin")
	if err := os.WriteFile(filename, []byte("data"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(filename, MaxFileBytes+4096); err != nil {
		t.Fatal(err)
	}
	list := tenantFileTestDo(t, home, tenantFileTestRequest("list", "app", ""))
	var response struct {
		Data []fileListEntry `json:"data"`
	}
	if err := json.Unmarshal(list.Body, &response); err != nil || len(response.Data) != 1 {
		t.Fatal(err, response)
	}
	entry := response.Data[0]
	if !fileHashPattern.MatchString(entry.Version) || entry.Size <= MaxFileBytes {
		t.Fatal(entry)
	}
	req := tenantFileTestRequest("delete", "app", "large.bin")
	req.ExpectedVersion = entry.Version
	if err := os.Truncate(filename, entry.Size+1); err != nil {
		t.Fatal(err)
	}
	_, err := executeTenantFiles(req, home, uint32(os.Getuid()))
	requireFileError(t, err, 409, "conflict")
	info, err := os.Lstat(filename)
	if err != nil {
		t.Fatal(err)
	}
	req.ExpectedVersion = fileMetadataVersion(info)
	tenantFileTestDo(t, home, req)
	if _, err := os.Lstat(filename); !os.IsNotExist(err) {
		t.Fatal("large file survived", err)
	}
}

func TestFileMetadataDeleteKeepsOwnershipAndGuardRules(t *testing.T) {
	home := tenantFileTestHome(t)
	filename := filepath.Join(home, "app", "data.bin")
	if err := os.WriteFile(filename, []byte("owned"), 0644); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Lstat(filename)
	req := tenantFileTestRequest("delete", "app", "data.bin")
	req.ExpectedVersion = fileMetadataVersion(info)
	if err := os.Link(filename, filepath.Join(home, "app", "link.bin")); err != nil {
		t.Fatal(err)
	}
	_, err := executeTenantFiles(req, home, uint32(os.Getuid()))
	requireFileError(t, err, 403, "forbidden")
	for _, mutate := range []func(*FileRequest){func(r *FileRequest) { r.ExpectedSHA256 = strings.Repeat("0", 64) }, func(r *FileRequest) { r.ExpectedVersion = "bad" }, func(r *FileRequest) { r.Operation = "write" }} {
		v := req
		mutate(&v)
		if err := validateFileRequest(v); err == nil {
			t.Fatal("accepted invalid guard", v)
		}
	}
	if err := os.Remove(filepath.Join(home, "app", "link.bin")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filename); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", filename); err != nil {
		t.Fatal(err)
	}
	_, err = executeTenantFiles(req, home, uint32(os.Getuid()))
	requireFileError(t, err, 403, "forbidden")
}
