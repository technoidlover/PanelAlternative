//go:build linux

package node

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func tenantFileTestHome(t *testing.T) string {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("root-owned account fixture requires root; helper identity is tested separately")
	}
	home := filepath.Join(t.TempDir(), "account")
	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, area := range []string{"public_html", "app", "private", "tmp"} {
		if err := os.Mkdir(filepath.Join(home, area), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return home
}
func tenantFileTestRequest(operation, area, path string) FileRequest {
	return FileRequest{Username: "alpha", Operation: operation, Area: area, Path: path}
}
func tenantFileTestHash(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}
func tenantFileTestDo(t *testing.T, home string, req FileRequest) FileReply {
	t.Helper()
	reply, err := executeTenantFiles(req, home, uint32(os.Getuid()))
	if err != nil {
		t.Fatalf("%s %q: %v", req.Operation, req.Path, err)
	}
	if reply.Status != 200 {
		t.Fatalf("unexpected reply: %+v", reply)
	}
	return reply
}
func tenantFileTestWrite(t *testing.T, home, area, path string, content []byte, expected string) FileReply {
	t.Helper()
	req := tenantFileTestRequest("write", area, path)
	req.ContentBase64 = base64.StdEncoding.EncodeToString(content)
	req.ExpectedSHA256 = expected
	return tenantFileTestDo(t, home, req)
}

func TestTenantFilesCRUDHashesAndPreservedContent(t *testing.T) {
	home := tenantFileTestHome(t)
	tenantFileTestDo(t, home, tenantFileTestRequest("mkdir", "public_html", "assets"))
	original := []byte("original customer content\x00\xff")
	tenantFileTestWrite(t, home, "public_html", "assets/data.bin", original, "")
	read := tenantFileTestDo(t, home, tenantFileTestRequest("read", "public_html", "assets/data.bin"))
	var result struct {
		Content string `json:"content_base64"`
		SHA     string `json:"sha256"`
		Size    int    `json:"size"`
	}
	if err := json.Unmarshal(read.Body, &result); err != nil {
		t.Fatal(err)
	}
	decoded, err := base64.StdEncoding.DecodeString(result.Content)
	if err != nil || !bytes.Equal(decoded, original) || result.SHA != tenantFileTestHash(original) || result.Size != len(original) {
		t.Fatal("binary roundtrip/hash failed", result, err)
	}
	stale := tenantFileTestRequest("write", "public_html", "assets/data.bin")
	stale.ContentBase64 = base64.StdEncoding.EncodeToString([]byte("replacement"))
	for _, expected := range []string{"", strings.Repeat("0", 64)} {
		stale.ExpectedSHA256 = expected
		_, err := executeTenantFiles(stale, home, uint32(os.Getuid()))
		requireFileError(t, err, 409, "conflict")
	}
	stale.ExpectedSHA256 = result.SHA
	stale.ContentBase64 = "invalid base64!"
	_, err = executeTenantFiles(stale, home, uint32(os.Getuid()))
	requireFileError(t, err, 400, "invalid_request")
	stale.ContentBase64 = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("a"), MaxFileBytes+1))
	_, err = executeTenantFiles(stale, home, uint32(os.Getuid()))
	requireFileError(t, err, 413, "too_large")
	disk, err := os.ReadFile(filepath.Join(home, "public_html", "assets", "data.bin"))
	if err != nil || !bytes.Equal(disk, original) {
		t.Fatal("failed save damaged original", err)
	}
	entries, err := os.ReadDir(filepath.Join(home, "public_html", "assets"))
	if err != nil || len(entries) != 1 {
		t.Fatal("failed save left temporary files", entries, err)
	}
	replacement := []byte("saved customer content")
	tenantFileTestWrite(t, home, "public_html", "assets/data.bin", replacement, result.SHA)
	del := tenantFileTestRequest("delete", "public_html", "assets/data.bin")
	del.ExpectedSHA256 = result.SHA
	_, err = executeTenantFiles(del, home, uint32(os.Getuid()))
	requireFileError(t, err, 409, "conflict")
	_, err = executeTenantFiles(tenantFileTestRequest("delete", "public_html", "assets"), home, uint32(os.Getuid()))
	requireFileError(t, err, 409, "conflict")
	del.ExpectedSHA256 = tenantFileTestHash(replacement)
	tenantFileTestDo(t, home, del)
	tenantFileTestDo(t, home, tenantFileTestRequest("delete", "public_html", "assets"))
	if _, err = os.Stat(filepath.Join(home, "public_html")); err != nil {
		t.Fatal("deleted area root", err)
	}
}

func TestTenantFilesRejectSymlinksHardlinksSpecialAndWrongUID(t *testing.T) {
	home := tenantFileTestHome(t)
	area := filepath.Join(home, "public_html")
	outside := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(outside, []byte("outside secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(area, "escape")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "private"), filepath.Join(area, "private-link")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "private", "secret"), []byte("private secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(outside, filepath.Join(area, "hardlink")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(area, "fifo"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(area, "foreign"), []byte("foreign data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(filepath.Join(area, "foreign"), 65534, 65534); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	for _, p := range []string{"escape", "private-link/secret", "hardlink", "fifo", "foreign"} {
		for _, operation := range []string{"read", "write", "delete"} {
			req := tenantFileTestRequest(operation, "public_html", p)
			if operation == "write" {
				req.ContentBase64 = base64.StdEncoding.EncodeToString([]byte("unsafe replacement"))
			}
			if operation == "delete" {
				req.ExpectedSHA256 = strings.Repeat("0", 64)
			}
			_, err := executeTenantFiles(req, home, uint32(os.Getuid()))
			requireFileError(t, err, 403, "forbidden")
		}
	}
	if time.Since(start) > time.Second {
		t.Fatal("special-file access blocked instead of rejecting immediately")
	}
	reply := tenantFileTestDo(t, home, tenantFileTestRequest("list", "public_html", ""))
	var list struct {
		Data []fileListEntry `json:"data"`
	}
	if err := json.Unmarshal(reply.Body, &list); err != nil {
		t.Fatal(err)
	}
	for _, entry := range list.Data {
		if entry.Type != "blocked" {
			t.Fatalf("unsafe entry advertised as operable: %+v", entry)
		}
	}
	disk, err := os.ReadFile(outside)
	if err != nil || string(disk) != "outside secret" {
		t.Fatal("unsafe operation modified external file", err)
	}
	if err = os.RemoveAll(filepath.Join(home, "app")); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(filepath.Join(home, "private"), filepath.Join(home, "app")); err != nil {
		t.Fatal(err)
	}
	_, err = executeTenantFiles(tenantFileTestRequest("list", "app", ""), home, uint32(os.Getuid()))
	requireFileError(t, err, 403, "forbidden")
}

func TestTenantFilesExclusiveCreateRace(t *testing.T) {
	home := tenantFileTestHome(t)
	var wg sync.WaitGroup
	start := make(chan struct{})
	success := make(chan string, 12)
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			content := fmt.Sprintf("writer-%d", i)
			req := tenantFileTestRequest("write", "public_html", "exclusive.txt")
			req.ContentBase64 = base64.StdEncoding.EncodeToString([]byte(content))
			if _, err := executeTenantFiles(req, home, uint32(os.Getuid())); err == nil {
				success <- content
			}
		}(i)
	}
	close(start)
	wg.Wait()
	close(success)
	winners := []string{}
	for s := range success {
		winners = append(winners, s)
	}
	if len(winners) != 1 {
		t.Fatalf("exclusive publication had %d winners", len(winners))
	}
	data, err := os.ReadFile(filepath.Join(home, "public_html", "exclusive.txt"))
	if err != nil || string(data) != winners[0] {
		t.Fatal("concurrent creation clobbered winner", err)
	}
	entries, err := os.ReadDir(filepath.Join(home, "public_html"))
	if err != nil || len(entries) != 1 {
		t.Fatal("upload temp files remain", entries, err)
	}
}

func TestTenantFileBudgetsAllowRecoveryReadDelete(t *testing.T) {
	home := tenantFileTestHome(t)
	small := []byte("recovery")
	tenantFileTestWrite(t, home, "public_html", "small", small, "")
	f, err := os.Create(filepath.Join(home, "app", "large-app-output"))
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Truncate(MaxAccountFileBytes + 1); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()
	for _, operation := range []string{"write", "mkdir"} {
		req := tenantFileTestRequest(operation, "private", "new")
		req.ContentBase64 = ""
		_, err := executeTenantFiles(req, home, uint32(os.Getuid()))
		requireFileError(t, err, 413, "too_large")
	}
	tenantFileTestDo(t, home, tenantFileTestRequest("read", "public_html", "small"))
	del := tenantFileTestRequest("delete", "public_html", "small")
	del.ExpectedSHA256 = tenantFileTestHash(small)
	tenantFileTestDo(t, home, del)
}

func TestTenantFileDirectoryAndAccountEntryCaps(t *testing.T) {
	home := tenantFileTestHome(t)
	for i := 0; i <= MaxDirectoryFileEntries; i++ {
		f, err := os.Create(filepath.Join(home, "public_html", fmt.Sprintf("entry%04d", i)))
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	_, err := executeTenantFiles(tenantFileTestRequest("list", "public_html", ""), home, uint32(os.Getuid()))
	requireFileError(t, err, 413, "too_large")
	for i := 0; i < MaxAccountFileEntries-MaxDirectoryFileEntries; i++ {
		f, err := os.Create(filepath.Join(home, "app", fmt.Sprintf("entry%04d", i)))
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	req := tenantFileTestRequest("mkdir", "private", "rejected")
	_, err = executeTenantFiles(req, home, uint32(os.Getuid()))
	requireFileError(t, err, 413, "too_large")
}

func TestFileHelperRefusesRootAndNativeOutputBounds(t *testing.T) {
	if os.Getuid() == 0 {
		var out bytes.Buffer
		RunFileHelper(strings.NewReader(`{"username":"alpha","operation":"list","area":"public_html","path":""}`), &out)
		var reply FileReply
		if json.Unmarshal(out.Bytes(), &reply) != nil || reply.Status != 403 {
			t.Fatal("helper accepted root", out.String())
		}
	}
	buffer := &fileBoundedBuffer{limit: 4}
	if n, err := buffer.Write([]byte("sensitive unbounded output")); err != nil || n != len("sensitive unbounded output") || !buffer.overflow || len(buffer.data) != 4 {
		t.Fatal("output cap failed", n, err)
	}
	if validHelperReply(FileReply{Status: 200, Body: json.RawMessage(`broken`)}) || validHelperReply(fileJSON(403, map[string]string{"code": "not_found"})) {
		t.Fatal("accepted malformed helper framing")
	}
}

func TestFileHelperInheritedUmaskSubprocess(t *testing.T) {
	if os.Getenv("HN_TEST_HELPER_UMASK") == "1" {
		syscall.Umask(0o027)
		configureFileHelperUmask()
		dir := os.Getenv("HN_TEST_HELPER_MODE_DIR")
		for name, mode := range map[string]os.FileMode{"public-file": 0o644, "private-file": 0o600} {
			f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
			if err != nil {
				t.Fatal(err)
			}
			f.Close()
		}
		for name, mode := range map[string]os.FileMode{"public-dir": 0o755, "private-dir": 0o700} {
			if err := os.Mkdir(filepath.Join(dir, name), mode); err != nil {
				t.Fatal(err)
			}
		}
		return
	}
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestFileHelperInheritedUmaskSubprocess$")
	cmd.Env = append(os.Environ(), "HN_TEST_HELPER_UMASK=1", "HN_TEST_HELPER_MODE_DIR="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal("subprocess failed", err, string(out))
	}
	for name, want := range map[string]os.FileMode{"public-file": 0o644, "private-file": 0o600, "public-dir": 0o755, "private-dir": 0o700} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil || info.Mode().Perm() != want {
			t.Fatalf("%s mode must be %o, got %v (%v)", name, want, info, err)
		}
	}
}

func TestTenantFilesMissingParentDoesNotCreateAncestors(t *testing.T) {
	home := tenantFileTestHome(t)
	req := tenantFileTestRequest("write", "private", "missing/child")
	req.ContentBase64 = ""
	_, err := executeTenantFiles(req, home, uint32(os.Getuid()))
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unexpected missing-parent error", err)
	}
	if _, err = os.Stat(filepath.Join(home, "private", "missing")); !os.IsNotExist(err) {
		t.Fatal("created missing ancestors", err)
	}
}
