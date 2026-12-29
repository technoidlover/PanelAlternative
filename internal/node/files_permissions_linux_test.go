//go:build linux

package node

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

func chmodRequestFor(t *testing.T, filename, rel, mode string) FileRequest {
	t.Helper()
	info, err := os.Lstat(filename)
	if err != nil {
		t.Fatal(err)
	}
	req := chmodTestRequest()
	req.Path, req.Mode, req.ExpectedVersion = rel, mode, fileMetadataVersion(info)
	return req
}

func chmodDo(t *testing.T, home string, req FileRequest) {
	t.Helper()
	reply, err := executeTenantFiles(req, home, uint32(os.Getuid()))
	if err != nil {
		t.Fatal(err)
	}
	want := fileJSON(200, map[string]string{"status": "permissions_changed", "area": req.Area, "path": req.Path, "mode": req.Mode})
	if reply.Status != want.Status || !bytes.Equal(reply.Body, want.Body) {
		t.Fatalf("reply = %d %s, want %s", reply.Status, reply.Body, want.Body)
	}
	info, err := os.Lstat(filepath.Join(home, req.Area, req.Path))
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Sys().(*syscall.Stat_t).Mode & 0o7777; got != mustChmodMode(t, req.Mode) {
		t.Fatalf("mode = %04o, want %s", got, req.Mode)
	}
}

func mustChmodMode(t *testing.T, mode string) uint32 {
	t.Helper()
	var value uint32
	for _, c := range mode {
		value = value*8 + uint32(c-'0')
	}
	return value
}

// Exercise mode 0000 restoration as the unprivileged owner, not root with DAC
// override. The production executor uses the same Credential mechanism.
func TestChmodTenantUIDFileDirectoryAndZeroRestore(t *testing.T) {
	if home := os.Getenv("HN_TEST_CHMOD_HOME"); home != "" {
		if os.Getuid() == 0 || os.Geteuid() != os.Getuid() {
			t.Fatal("test must run as unprivileged tenant")
		}
		area := filepath.Join(home, "app")
		filename := filepath.Join(area, "file")
		content := []byte("customer bytes\x00\xff")
		if err := os.WriteFile(filename, content, 0o600); err != nil {
			t.Fatal(err)
		}
		watch, err := unix.InotifyInit1(unix.IN_NONBLOCK | unix.IN_CLOEXEC)
		if err != nil {
			t.Fatal(err)
		}
		defer unix.Close(watch)
		if _, err := unix.InotifyAddWatch(watch, filename, unix.IN_ACCESS|unix.IN_OPEN); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(area, "dir"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(area, "dir", "child"), content, 0o600); err != nil {
			t.Fatal(err)
		}
		// Exceed both per-file and account budgets: metadata maintenance still works.
		f, err := os.Create(filepath.Join(area, "large"))
		if err != nil {
			t.Fatal(err)
		}
		err = f.Truncate(MaxAccountFileBytes + 1)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		for _, rel := range []string{"file", "dir", "large"} {
			p := filepath.Join(area, rel)
			for _, mode := range []string{"0000", "0750", "0777", "0640"} {
				chmodDo(t, home, chmodRequestFor(t, p, rel, mode))
			}
		}
		chmodDo(t, home, chmodRequestFor(t, filepath.Join(area, "dir"), "dir", "0750"))
		var events [4096]byte
		if n, err := unix.Read(watch, events[:]); n > 0 || err != unix.EAGAIN {
			t.Fatalf("chmod opened/read customer bytes: events=%d, err=%v", n, err)
		}
		for _, p := range []string{filename, filepath.Join(area, "dir", "child")} {
			got, err := os.ReadFile(p)
			if err != nil || !bytes.Equal(got, content) {
				t.Fatalf("bytes changed: %q, %v", got, err)
			}
		}
		child, err := os.Stat(filepath.Join(area, "dir", "child"))
		if err != nil || child.Mode().Perm() != 0o600 {
			t.Fatal("chmod recursed into child", child, err)
		}
		return
	}
	if os.Geteuid() != 0 {
		t.Skip("requires root to spawn tenant UID")
	}
	home, err := os.MkdirTemp("/tmp", "hn-chmod-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	if err := os.Chmod(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(home, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(filepath.Join(home, "app"), 65534, 65534); err != nil {
		t.Fatal(err)
	}
	// Go's temporary test binary directory may be inaccessible to the tenant.
	binary, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(home, "node.test")
	if err := os.WriteFile(exe, binary, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestChmodTenantUIDFileDirectoryAndZeroRestore$", "-test.v")
	cmd.Env = append(os.Environ(), "HN_TEST_CHMOD_HOME="+home)
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: 65534, Gid: 65534, Groups: []uint32{65534}}}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("tenant subprocess: %v\n%s", err, out)
	}
}

func TestChmodRejectsStaleAndUnsafeTargets(t *testing.T) {
	home := tenantFileTestHome(t)
	area := filepath.Join(home, "app")
	filename := filepath.Join(area, "file")
	if err := os.WriteFile(filename, []byte("unchanged"), 0o600); err != nil {
		t.Fatal(err)
	}
	req := chmodRequestFor(t, filename, "file", "0777")
	if err := os.Chmod(filename, 0o640); err != nil {
		t.Fatal(err)
	}
	_, err := executeTenantFiles(req, home, uint32(os.Getuid()))
	requireFileError(t, err, 409, "conflict")
	if err := os.Symlink(filename, filepath.Join(area, "symlink")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(area, filepath.Join(area, "parent-link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filename, filepath.Join(area, "hardlink")); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(filepath.Join(area, "fifo"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(area, "foreign"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(filepath.Join(area, "foreign"), 65534, 65534); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(area, "foreign-dir"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(filepath.Join(area, "foreign-dir"), 65534, 65534); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"file", "symlink", "hardlink", "fifo", "foreign", "foreign-dir", "parent-link/file"} {
		req := chmodRequestFor(t, filepath.Join(area, rel), rel, "0777")
		_, err := executeTenantFiles(req, home, uint32(os.Getuid()))
		requireFileError(t, err, 403, "forbidden")
	}
	info, err := os.Stat(filename)
	if err != nil || info.Mode().Perm() != 0o640 {
		t.Fatal("rejected chmod changed mode", info, err)
	}
}

func TestChmodPinnedDescriptorRejectsSwapAndIgnoresReplacementPath(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "file")
	if err := os.WriteFile(p, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Lstat(p)
	if err != nil {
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
	if err := os.Rename(p, filepath.Join(dir, "original")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("replacement"), 0o600); err != nil {
		t.Fatal(err)
	}
	req := chmodTestRequest()
	req.ExpectedVersion = fileMetadataVersion(before)
	replacement, err := root.OpenFile("file", unix.O_PATH|unix.O_NOFOLLOW, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer replacement.Close()
	requireFileError(t, chmodPinnedTenantFile(replacement, before, req, uint32(os.Getuid())), 409, "conflict")
	// The pinned inode remains the only mutation target after a pathname swap.
	before, err = f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	req.ExpectedVersion = fileMetadataVersion(before)
	if err := chmodPinnedTenantFile(f, before, req, uint32(os.Getuid())); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]os.FileMode{"file": 0o600, "original": 0o640} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil || info.Mode().Perm() != want {
			t.Fatal(name, info, err)
		}
	}
	if err := os.Link(filepath.Join(dir, "original"), filepath.Join(dir, "alias")); err != nil {
		t.Fatal(err)
	}
	requireFileError(t, chmodPinnedTenantFile(f, before, req, uint32(os.Getuid())), 403, "forbidden")
}

func TestChmodListModesAndStripSpecialBits(t *testing.T) {
	home := tenantFileTestHome(t)
	area := filepath.Join(home, "app")
	for name, mode := range map[string]os.FileMode{"file": 0o755 | os.ModeSetuid | os.ModeSetgid, "dir": 0o755 | os.ModeSticky, "zero": 0} {
		p := filepath.Join(area, name)
		if name == "dir" {
			if err := os.Mkdir(p, 0o755); err != nil {
				t.Fatal(err)
			}
		} else if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("file", filepath.Join(area, "blocked")); err != nil {
		t.Fatal(err)
	}
	reply := tenantFileTestDo(t, home, tenantFileTestRequest("list", "app", ""))
	var list struct {
		Data []fileListEntry `json:"data"`
	}
	if err := json.Unmarshal(reply.Body, &list); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"file": "6755", "dir": "1755", "zero": "0000", "blocked": ""}
	if len(list.Data) != len(want) {
		t.Fatal(list)
	}
	for _, entry := range list.Data {
		if entry.Mode != want[entry.Name] {
			t.Fatalf("entry = %+v, want mode %s", entry, want[entry.Name])
		}
		if entry.Type == "blocked" {
			b, _ := json.Marshal(entry)
			if bytes.Contains(b, []byte(`"mode"`)) {
				t.Fatal("blocked mode exposed", string(b))
			}
		}
	}
	for _, rel := range []string{"file", "dir"} {
		chmodDo(t, home, chmodRequestFor(t, filepath.Join(area, rel), rel, "0755"))
	}
}

func TestChmodUnsupportedFailsClosed(t *testing.T) {
	for _, err := range []error{unix.ENOSYS, unix.EOPNOTSUPP, unix.EINVAL} {
		requireFileError(t, filePermissionError(err), 501, "unsupported")
	}
	if filePermissionError(nil) != nil {
		t.Fatal("success became error")
	}
	requireFileError(t, filePermissionError(unix.EPERM), 403, "forbidden")
}

func TestChmodAnchoredParentAfterPathSwap(t *testing.T) {
	base := t.TempDir()
	parent := filepath.Join(base, "parent")
	outside := filepath.Join(base, "outside")
	for _, dir := range []string{parent, outside} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "file"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	req := chmodRequestFor(t, filepath.Join(parent, "file"), "file", "0640")
	root, err := os.OpenRoot(parent)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	moved := filepath.Join(base, "moved")
	if err := os.Rename(parent, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, parent); err != nil {
		t.Fatal(err)
	}
	if _, err := chmodTenantFile(root, "file", req, uint32(os.Getuid())); err != nil {
		t.Fatal(err)
	}
	for dir, want := range map[string]os.FileMode{moved: 0o640, outside: 0o600} {
		info, err := os.Lstat(filepath.Join(dir, "file"))
		if err != nil || info.Mode().Perm() != want {
			t.Fatal("chmod escaped anchored parent", dir, info, err)
		}
	}
}
