//go:build linux

package node

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
)

func backupExportTestArea(t *testing.T, area string) (*os.Root, string) {
	t.Helper()
	home := tenantFileTestHome(t)
	account, err := openTenantFileRoots(home, uint32(os.Getuid()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { account.Close() })
	root, err := openFileDirectory(account, area, uint32(os.Getuid()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root, filepath.Join(home, area)
}

func backupExportTestZIP(t *testing.T, root *os.Root, area string) *zip.Reader {
	t.Helper()
	reply, err := exportTenantBackup(root, tenantFileTestRequest("backup_export", area, ""), uint32(os.Getuid()))
	if err != nil || reply.Status != 200 {
		t.Fatalf("export: status=%d err=%v", reply.Status, err)
	}
	var body struct {
		Area              string `json:"area"`
		ContentBase64     string `json:"content_base64"`
		SHA256            string `json:"sha256"`
		SizeBytes         int    `json:"size_bytes"`
		Entries           int    `json:"entries"`
		UncompressedBytes int64  `json:"uncompressed_bytes"`
	}
	if err = json.Unmarshal(reply.Body, &body); err != nil {
		t.Fatal(err)
	}
	data, err := base64.StdEncoding.DecodeString(body.ContentBase64)
	if err != nil || body.Area != area || body.SizeBytes != len(data) || body.SHA256 != tenantFileTestHash(data) || len(data) > MaxFileBytes {
		t.Fatal("wrong export metadata", err)
	}
	plan, err := inspectArchive(data)
	if err != nil {
		t.Fatal("export fails archive validation", err)
	}
	if body.Entries != len(plan.entries) || body.UncompressedBytes != plan.total {
		t.Fatalf("wrong export budgets: entries=%d bytes=%d", body.Entries, body.UncompressedBytes)
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	return z
}

func TestBackupExportNestedRoundtrip(t *testing.T) {
	for _, area := range []string{"public_html", "app", "private"} {
		t.Run(area, func(t *testing.T) {
			root, dir := backupExportTestArea(t, area)
			if err := os.MkdirAll(filepath.Join(dir, "nested/empty"), 0700); err != nil {
				t.Fatal(err)
			}
			payload := []byte{0, 255, 'a', '\n', 128}
			for name, data := range map[string][]byte{"nested/binary": payload, "zero": {}} {
				if err := root.WriteFile(name, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			before, err := root.Stat("nested/binary")
			if err != nil {
				t.Fatal(err)
			}
			found := map[string][]byte{}
			for _, f := range backupExportTestZIP(t, root, area).File {
				r, err := f.Open()
				if err != nil {
					t.Fatal(err)
				}
				data, err := io.ReadAll(r)
				r.Close()
				if err != nil {
					t.Fatal(err)
				}
				found[f.Name] = data
				mode := os.FileMode(0644)
				if f.FileInfo().IsDir() {
					mode = 0755
				}
				if f.Mode().Perm() != mode {
					t.Fatal("wrong archive permissions", f.Name, f.Mode())
				}
			}
			want := map[string][]byte{area + "/": {}, area + "/nested/": {}, area + "/nested/empty/": {}, area + "/nested/binary": payload, area + "/zero": {}}
			if !reflect.DeepEqual(found, want) {
				t.Fatal("wrong ZIP members", found)
			}
			after, err := root.Stat("nested/binary")
			if err != nil || fileMetadataVersion(before) != fileMetadataVersion(after) || after.Mode().Perm() != 0600 {
				t.Fatal("export changed native source metadata", err)
			}
			entries, err := fileDirectoryEntries(root, 2)
			if err != nil || len(entries) != 2 {
				t.Fatal("export wrote files into tenant area", err)
			}
			assertNoArchiveStaging(t, dir)
		})
	}
}

func TestBackupExportEmptyArea(t *testing.T) {
	root, _ := backupExportTestArea(t, "private")
	z := backupExportTestZIP(t, root, "private")
	if len(z.File) != 1 || z.File[0].Name != "private/" || !z.File[0].FileInfo().IsDir() {
		t.Fatal("empty area missing explicit directory", z.File)
	}
	if entries, err := fileDirectoryEntries(root, 0); err != nil || len(entries) != 0 {
		t.Fatal("empty export wrote tenant files", err)
	}
}

func TestBackupExportRejectsUnsafeMembers(t *testing.T) {
	for _, kind := range []string{"symlink", "hardlink", "fifo", "foreign", "setuid"} {
		t.Run(kind, func(t *testing.T) {
			root, dir := backupExportTestArea(t, "public_html")
			if err := root.Mkdir("nested", 0755); err != nil {
				t.Fatal(err)
			}
			member := filepath.Join(dir, "nested/member")
			var err error
			switch kind {
			case "symlink":
				err = os.Symlink("/etc/passwd", member)
			case "hardlink":
				other := filepath.Join(filepath.Dir(dir), "private/other")
				if err = os.WriteFile(other, []byte("linked"), 0600); err == nil {
					err = os.Link(other, member)
				}
			case "fifo":
				err = syscall.Mkfifo(member, 0600)
			default:
				if err = os.WriteFile(member, []byte("unsafe"), 0600); err == nil {
					if kind == "foreign" {
						err = os.Chown(member, 65534, 65534)
					} else {
						err = os.Chmod(member, os.ModeSetuid|0755)
					}
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			reply, err := exportTenantBackup(root, tenantFileTestRequest("backup_export", "public_html", ""), uint32(os.Getuid()))
			requireFileError(t, err, 403, "forbidden")
			if len(reply.Body) != 0 {
				t.Fatal("returned partial unsafe archive")
			}
			assertNoArchiveStaging(t, dir)
		})
	}
}

func TestBackupExportLimits(t *testing.T) {
	t.Run("entries include area", func(t *testing.T) {
		root, _ := backupExportTestArea(t, "app")
		for i := 0; i < maxArchiveEntries-1; i++ {
			if err := root.WriteFile(fmt.Sprint(i), nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
		if z := backupExportTestZIP(t, root, "app"); len(z.File) != maxArchiveEntries {
			t.Fatal("exact entry cap rejected")
		}
		if err := root.WriteFile("extra", nil, 0600); err != nil {
			t.Fatal(err)
		}
		_, err := exportTenantBackup(root, tenantFileTestRequest("backup_export", "app", ""), uint32(os.Getuid()))
		requireFileError(t, err, 413, "too_large")
	})
	t.Run("uncompressed", func(t *testing.T) {
		root, _ := backupExportTestArea(t, "app")
		for i := 0; i < MaxAccountFileBytes/MaxFileBytes; i++ {
			if err := root.WriteFile(fmt.Sprint(i), bytes.Repeat([]byte("x"), MaxFileBytes), 0600); err != nil {
				t.Fatal(err)
			}
		}
		backupExportTestZIP(t, root, "app")
		if err := root.WriteFile("extra", []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
		_, err := exportTenantBackup(root, tenantFileTestRequest("backup_export", "app", ""), uint32(os.Getuid()))
		requireFileError(t, err, 413, "too_large")
	})
	t.Run("compressed", func(t *testing.T) {
		root, _ := backupExportTestArea(t, "app")
		data := make([]byte, MaxFileBytes)
		if _, err := rand.Read(data); err != nil {
			t.Fatal(err)
		}
		if err := root.WriteFile("random", data, 0600); err != nil {
			t.Fatal(err)
		}
		_, err := exportTenantBackup(root, tenantFileTestRequest("backup_export", "app", ""), uint32(os.Getuid()))
		requireFileError(t, err, 413, "too_large")
	})
	t.Run("depth", func(t *testing.T) {
		root, dir := backupExportTestArea(t, "app")
		if err := os.MkdirAll(filepath.Join(dir, strings.Repeat("d/", 32)), 0755); err != nil {
			t.Fatal(err)
		}
		_, err := exportTenantBackup(root, tenantFileTestRequest("backup_export", "app", ""), uint32(os.Getuid()))
		requireFileError(t, err, 400, "invalid_path")
	})
}

func TestBackupExportRejectsInvalidRequestAndOwner(t *testing.T) {
	root, _ := backupExportTestArea(t, "app")
	for _, req := range []FileRequest{
		tenantFileTestRequest("backup_export", "tmp", ""),
		tenantFileTestRequest("backup_export", "../app", ""),
		tenantFileTestRequest("backup_export", "app", "file"),
		tenantFileTestRequest("compress", "app", ""),
	} {
		_, err := exportTenantBackup(root, req, uint32(os.Getuid()))
		requireFileError(t, err, 400, "invalid_request")
	}
	_, err := exportTenantBackup(root, tenantFileTestRequest("backup_export", "app", ""), 65534)
	requireFileError(t, err, 403, "forbidden")
}
