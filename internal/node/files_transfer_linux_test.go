//go:build linux

package node

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func fileTransferRequest(t *testing.T, home, operation, source, destination string) FileRequest {
	t.Helper()
	info, err := os.Lstat(filepath.Join(home, "public_html", source))
	if err != nil {
		t.Fatal(err)
	}
	return FileRequest{Username: "alpha", Area: "public_html", Operation: operation, Path: source, Destination: destination, ExpectedVersion: fileMetadataVersion(info)}
}

func TestTenantFileTransfersAndTreeCopy(t *testing.T) {
	home := tenantFileTestHome(t)
	tenantFileTestDo(t, home, tenantFileTestRequest("mkdir", "public_html", "one"))
	tenantFileTestDo(t, home, tenantFileTestRequest("mkdir", "public_html", "two"))
	tenantFileTestWrite(t, home, "public_html", "one/data.bin", []byte("binary\x00\xff"), "")
	req := fileTransferRequest(t, home, "rename", "one/data.bin", "one/renamed.bin")
	tenantFileTestDo(t, home, req)
	if _, err := os.Stat(filepath.Join(home, "public_html/one/data.bin")); !os.IsNotExist(err) {
		t.Fatal("old name remains", err)
	}
	tenantFileTestDo(t, home, fileTransferRequest(t, home, "move", "one/renamed.bin", "two/data.bin"))
	tenantFileTestDo(t, home, fileTransferRequest(t, home, "copy", "two", "tree-copy"))
	content, err := os.ReadFile(filepath.Join(home, "public_html/tree-copy/data.bin"))
	if err != nil || string(content) != "binary\x00\xff" {
		t.Fatal("copy mismatch", err)
	}
	tenantFileTestDo(t, home, fileTransferRequest(t, home, "rename", "tree-copy", "tree-renamed"))
	tenantFileTestDo(t, home, fileTransferRequest(t, home, "move", "tree-renamed", "one/subtree"))
	if _, err := os.Stat(filepath.Join(home, "public_html/one/subtree/data.bin")); err != nil {
		t.Fatal(err)
	}
	reply := tenantFileTestDo(t, home, tenantFileTestRequest("list", "public_html", "one"))
	var listing struct{ Data []fileListEntry }
	if json.Unmarshal(reply.Body, &listing) != nil || len(listing.Data) != 1 || listing.Data[0].Version == "" {
		t.Fatal("missing directory version", string(reply.Body))
	}
}

func TestTenantFileTransferConflictAndUnsafeSources(t *testing.T) {
	home := tenantFileTestHome(t)
	tenantFileTestWrite(t, home, "public_html", "source", []byte("old"), "")
	tenantFileTestWrite(t, home, "public_html", "target", []byte("keep"), "")
	for _, op := range []string{"copy", "move", "rename"} {
		_, err := executeTenantFiles(fileTransferRequest(t, home, op, "source", "target"), home, uint32(os.Getuid()))
		requireFileError(t, err, 409, "conflict")
	}
	req := fileTransferRequest(t, home, "copy", "source", "new")
	os.WriteFile(filepath.Join(home, "public_html/source"), []byte("new"), 0o644)
	_, err := executeTenantFiles(req, home, uint32(os.Getuid()))
	requireFileError(t, err, 409, "conflict")
	if err = os.Symlink("/etc/passwd", filepath.Join(home, "public_html/link")); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Lstat(filepath.Join(home, "public_html/link"))
	req.Path = "link"
	req.ExpectedVersion = fileMetadataVersion(info)
	_, err = executeTenantFiles(req, home, uint32(os.Getuid()))
	requireFileError(t, err, 403, "forbidden")
	if err = os.Link(filepath.Join(home, "public_html/source"), filepath.Join(home, "public_html/hard")); err != nil {
		t.Fatal(err)
	}
	_, err = executeTenantFiles(fileTransferRequest(t, home, "move", "hard", "new"), home, uint32(os.Getuid()))
	requireFileError(t, err, 403, "forbidden")
	if err = os.Symlink("/tmp", filepath.Join(home, "public_html/escape")); err != nil {
		t.Fatal(err)
	}
	_, err = executeTenantFiles(fileTransferRequest(t, home, "copy", "target", "escape/new"), home, uint32(os.Getuid()))
	requireFileError(t, err, 403, "forbidden")
	data, _ := os.ReadFile(filepath.Join(home, "public_html/target"))
	if string(data) != "keep" {
		t.Fatal("destination changed")
	}
}

func TestTenantTreeCopyFailureDoesNotPublishPartialDestination(t *testing.T) {
	home := tenantFileTestHome(t)
	tenantFileTestDo(t, home, tenantFileTestRequest("mkdir", "public_html", "tree"))
	tenantFileTestWrite(t, home, "public_html", "tree/a", []byte("test"), "")
	os.Symlink("/etc/passwd", filepath.Join(home, "public_html/tree/z"))
	_, err := executeTenantFiles(fileTransferRequest(t, home, "copy", "tree", "copied"), home, uint32(os.Getuid()))
	requireFileError(t, err, 403, "forbidden")
	entries, _ := os.ReadDir(filepath.Join(home, "public_html"))
	for _, entry := range entries {
		if entry.Name() == "copied" || strings.HasPrefix(entry.Name(), ".hosting-native-copy-") {
			t.Fatal("partial copy leaked", entry.Name())
		}
	}
	f, err := os.Create(filepath.Join(home, "public_html/large"))
	if err != nil {
		t.Fatal(err)
	}
	f.Truncate(MaxFileBytes + 1)
	f.Close()
	_, err = executeTenantFiles(fileTransferRequest(t, home, "copy", "large", "large-copy"), home, uint32(os.Getuid()))
	requireFileError(t, err, 413, "too_large")
	tenantFileTestDo(t, home, fileTransferRequest(t, home, "rename", "large", "large-renamed"))
}

func TestTenantTreeCopyPublishedPathLimits(t *testing.T) {
	for _, tc := range []struct{ name, parent string }{
		{"depth", strings.TrimSuffix(strings.Repeat("d/", 31), "/")},
		{"bytes", strings.Join([]string{strings.Repeat("x", 255), strings.Repeat("y", 255), strings.Repeat("z", 255)}, "/")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := tenantFileTestHome(t)
			area := filepath.Join(home, "public_html")
			if err := os.MkdirAll(filepath.Join(area, tc.parent), 0755); err != nil {
				t.Fatal(err)
			}
			tenantFileTestDo(t, home, tenantFileTestRequest("mkdir", "public_html", "tree"))
			child := "child"
			if tc.name == "bytes" {
				child = strings.Repeat("c", 255)
			}
			tenantFileTestWrite(t, home, "public_html", "tree/"+child, []byte("data"), "")
			dest := tc.parent + "/copy"
			_, err := executeTenantFiles(fileTransferRequest(t, home, "copy", "tree", dest), home, uint32(os.Getuid()))
			requireFileError(t, err, 400, "invalid_path")
			entries, err := os.ReadDir(filepath.Join(area, tc.parent))
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 0 {
				t.Fatal("invalid published path leaked copy/staging")
			}
		})
	}
}

func TestTenantFileExclusiveDestinationUnderConcurrency(t *testing.T) {
	home := tenantFileTestHome(t)
	tenantFileTestWrite(t, home, "public_html", "one", []byte("one"), "")
	tenantFileTestWrite(t, home, "public_html", "two", []byte("two"), "")
	requests := []FileRequest{fileTransferRequest(t, home, "move", "one", "winner"), fileTransferRequest(t, home, "move", "two", "winner")}
	var wg sync.WaitGroup
	result := make(chan error, 2)
	for _, req := range requests {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := executeTenantFiles(req, home, uint32(os.Getuid())); result <- err }()
	}
	wg.Wait()
	close(result)
	success := 0
	for err := range result {
		if err == nil {
			success++
		} else {
			requireFileError(t, err, 409, "conflict")
		}
	}
	if success != 1 {
		t.Fatal("exclusive rename lost", success)
	}
}

func TestTenantDirectoryMovePublishedPathLimits(t *testing.T) {
	deep := strings.TrimSuffix(strings.Repeat("d/", 31), "/")
	long := strings.Join([]string{strings.Repeat("x", 255), strings.Repeat("y", 255), strings.Repeat("z", 255)}, "/")
	for _, tc := range []struct {
		name, operation, source, destination, child string
		valid                                       bool
	}{
		{"move-depth-rejected", "move", "tree", deep + "/tree", "child", false},
		{"move-bytes-rejected", "move", "tree", long + "/tree", strings.Repeat("c", 255), false},
		{"rename-bytes-rejected", "rename", long + "/s", long + "/tree", strings.Repeat("c", 254), false},
		// A tree created outside the API may already exceed its depth limit.
		{"rename-depth-rejected", "rename", deep + "/s", deep + "/tree", "child", false},
		{"move-depth-boundary", "move", "tree", deep, "child", true},
		{"move-bytes-boundary", "move", "tree", long + "/t", strings.Repeat("c", 254), true},
		{"rename-bytes-boundary", "rename", long + "/s", long + "/t", strings.Repeat("c", 254), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := tenantFileTestHome(t)
			area := filepath.Join(home, "public_html")
			if err := os.MkdirAll(filepath.Join(area, tc.source), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Dir(filepath.Join(area, tc.destination)), 0o755); err != nil {
				t.Fatal(err)
			}
			childPath := filepath.Join(area, tc.source, tc.child)
			if err := os.WriteFile(childPath, []byte("keep"), 0o600); err != nil {
				t.Fatal(err)
			}
			before, err := os.Lstat(childPath)
			if err != nil {
				t.Fatal(err)
			}
			req := fileTransferRequest(t, home, tc.operation, tc.source, tc.destination)
			if err := validateFileRequest(req); err != nil {
				t.Fatalf("test must exercise a valid root request: %v", err)
			}
			if !tc.valid {
				assertTenantMoveRejected(t, home, req, 400, "invalid_path")
			} else {
				tenantFileTestDo(t, home, req)
				if _, err := os.Lstat(filepath.Join(area, tc.source)); !os.IsNotExist(err) {
					t.Fatalf("source remains: %v", err)
				}
				childPath = filepath.Join(area, tc.destination, tc.child)
				if err := validateFilePath(tc.destination+"/"+tc.child, false); err != nil {
					t.Fatalf("boundary child must be addressable: %v", err)
				}
			}
			after, err := os.Lstat(childPath)
			if err != nil || !os.SameFile(before, after) || fileMetadataVersion(before) != fileMetadataVersion(after) {
				t.Fatalf("child changed: %v", err)
			}
			data, err := os.ReadFile(childPath)
			if err != nil || string(data) != "keep" {
				t.Fatalf("child content changed: %q, %v", data, err)
			}
		})
	}
}

func assertTenantMoveRejected(t *testing.T, home string, req FileRequest, status int, code string) {
	t.Helper()
	area := filepath.Join(home, "public_html")
	destinationParent := filepath.Dir(filepath.Join(area, req.Destination))
	before, err := os.ReadDir(destinationParent)
	if err != nil {
		t.Fatal(err)
	}
	_, err = executeTenantFiles(req, home, uint32(os.Getuid()))
	requireFileError(t, err, status, code)
	info, err := os.Lstat(filepath.Join(area, req.Path))
	if err != nil || fileMetadataVersion(info) != req.ExpectedVersion {
		t.Fatalf("source changed on rejection: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(area, req.Destination)); !os.IsNotExist(err) {
		t.Fatalf("destination published on rejection: %v", err)
	}
	after, err := os.ReadDir(destinationParent)
	if err != nil || len(after) != len(before) {
		t.Fatalf("destination parent changed on rejection: %v", err)
	}
	for i := range before {
		if before[i].Name() != after[i].Name() {
			t.Fatal("destination parent entries changed on rejection")
		}
	}
}

func TestTenantDirectoryMoveBlockedDescendants(t *testing.T) {
	for _, operation := range []string{"move", "rename"} {
		for _, kind := range []string{"symlink", "directory-symlink", "hardlink", "fifo", "foreign-directory"} {
			t.Run(operation+"/"+kind, func(t *testing.T) {
				home := tenantFileTestHome(t)
				area := filepath.Join(home, "public_html")
				if err := os.MkdirAll(filepath.Join(area, "tree/nested"), 0o755); err != nil {
					t.Fatal(err)
				}
				blocked := filepath.Join(area, "tree/nested/blocked")
				var err error
				switch kind {
				case "symlink":
					err = os.Symlink("/nonexistent-hosting-native-target", blocked)
				case "directory-symlink":
					err = os.Symlink(area, blocked)
				case "hardlink":
					if err = os.WriteFile(filepath.Join(area, "original"), []byte("keep"), 0o600); err == nil {
						err = os.Link(filepath.Join(area, "original"), blocked)
					}
				case "fifo":
					err = syscall.Mkfifo(blocked, 0o600)
				case "foreign-directory":
					if err = os.Mkdir(blocked, 0o755); err == nil {
						err = os.Chown(blocked, 1, -1)
					}
				}
				if err != nil {
					t.Fatal(err)
				}
				before, err := os.Lstat(blocked)
				if err != nil {
					t.Fatal(err)
				}
				assertTenantMoveRejected(t, home, fileTransferRequest(t, home, operation, "tree", "moved"), 403, "forbidden")
				after, err := os.Lstat(blocked)
				if err != nil || !os.SameFile(before, after) || fileMetadataVersion(before) != fileMetadataVersion(after) {
					t.Fatalf("blocked child changed: %v", err)
				}
			})
		}
	}
}

func TestTenantDirectoryMoveLargeFileAndVersion(t *testing.T) {
	for _, operation := range []string{"move", "rename"} {
		t.Run(operation, func(t *testing.T) {
			home := tenantFileTestHome(t)
			area := filepath.Join(home, "public_html")
			if err := os.MkdirAll(filepath.Join(area, "tree/nested"), 0o755); err != nil {
				t.Fatal(err)
			}
			file, err := os.Create(filepath.Join(area, "tree/nested/large"))
			if err != nil {
				t.Fatal(err)
			}
			err = file.Truncate(MaxAccountFileBytes + 1)
			closeErr := file.Close()
			if err != nil || closeErr != nil {
				t.Fatalf("create sparse file: %v, %v", err, closeErr)
			}
			tree := filepath.Join(area, "tree")
			initialTime := time.Unix(1700000000, 0)
			if err := os.Chtimes(tree, initialTime, initialTime); err != nil {
				t.Fatal(err)
			}
			req := fileTransferRequest(t, home, operation, "tree", "moved")
			if err := os.WriteFile(filepath.Join(area, "tree/added"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			// Rapid entry creation can retain the same directory timestamps on
			// coarse filesystems. Force a real, deterministic metadata change.
			changedTime := initialTime.Add(time.Hour)
			if err := os.Chtimes(tree, changedTime, changedTime); err != nil {
				t.Fatal(err)
			}
			_, err = executeTenantFiles(req, home, uint32(os.Getuid()))
			requireFileError(t, err, 409, "conflict")
			tenantFileTestDo(t, home, fileTransferRequest(t, home, operation, "tree", "moved"))
			info, err := os.Stat(filepath.Join(area, "moved/nested/large"))
			if err != nil || info.Size() != MaxAccountFileBytes+1 {
				t.Fatalf("large file was not moved intact: %v", err)
			}
		})
	}
}

func TestTenantDirectoryMovePreflightEntryBounds(t *testing.T) {
	for _, wide := range []bool{true, false} {
		name := "total"
		if wide {
			name = "directory"
		}
		t.Run(name, func(t *testing.T) {
			home := tenantFileTestHome(t)
			area := filepath.Join(home, "public_html")
			count, perDirectory := MaxAccountFileEntries, MaxDirectoryFileEntries
			if wide {
				count, perDirectory = MaxDirectoryFileEntries+1, MaxDirectoryFileEntries+1
			}
			for i := 0; i < count; i++ {
				dir := filepath.Join(area, "tree")
				if !wide {
					dir = filepath.Join(dir, string(rune('a'+i/perDirectory)))
				}
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, fmt.Sprint(i)), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			assertTenantMoveRejected(t, home, fileTransferRequest(t, home, "move", "tree", "moved"), 413, "too_large")
		})
	}
}
