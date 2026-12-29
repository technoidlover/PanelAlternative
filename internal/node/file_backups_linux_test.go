//go:build linux

package node

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type backupTestExecutor struct{}

func (backupTestExecutor) Execute(_ context.Context, q FileRequest, home string) (FileReply, error) {
	return executeTenantFiles(q, home, uint32(os.Getuid()))
}
func fileBackupNativeFixture(t *testing.T) (*Reconciler, string, string, FileBackupRequest) {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("Linux root fixture")
	}
	home := tenantFileTestHome(t)
	if e := WriteOwnershipMarkerAtomic(home, "account", "account.example.test", time.Now(), nil); e != nil {
		t.Fatal(e)
	}
	r, e := NewReconciler(ReconcilerConfig{ManagedRoot: filepath.Dir(home), Backend: newFakeBackend(), Files: backupTestExecutor{}})
	if e != nil {
		t.Fatal(e)
	}
	root, e := os.MkdirTemp("/root", "hosting-file-backup-test-")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	q := FileBackupRequest{ID: "fbop_" + strings.Repeat("a", 24), AccountID: "host_" + strings.Repeat("a", 24), Username: "account", Area: "public_html", Label: "before_change"}
	return r, home, root, q
}
func TestFileBackupNativeCreateRestoreReplayDelete(t *testing.T) {
	r, home, root, q := fileBackupNativeFixture(t)
	ctx := context.Background()
	if e := os.WriteFile(filepath.Join(home, "public_html", "index.html"), []byte("before"), 0644); e != nil {
		t.Fatal(e)
	}
	out, e := r.fileBackupExecute(ctx, root, "create", q)
	if e != nil {
		t.Fatal(e)
	}
	created := out.(FileBackupResult)
	if created.Status != "ready" || created.Backup.SizeBytes < 1 {
		t.Fatal(created)
	}
	replay, e := r.fileBackupExecute(ctx, root, "create", q)
	if e != nil {
		t.Fatal(e)
	}
	a, _ := json.Marshal(created)
	b, _ := json.Marshal(replay)
	if string(a) != string(b) {
		t.Fatal("create replay changed")
	}
	if e := os.WriteFile(filepath.Join(home, "public_html", "index.html"), []byte("after"), 0644); e != nil {
		t.Fatal(e)
	}
	restore := FileBackupRequest{ID: "fbop_" + strings.Repeat("b", 24), AccountID: q.AccountID, Username: q.Username, BackupID: created.Backup.ID}
	out, e = r.fileBackupExecute(ctx, root, "restore", restore)
	if e != nil {
		t.Fatal(e)
	}
	restored := out.(FileBackupResult)
	data, e := os.ReadFile(filepath.Join(home, restored.RestoredPath, "public_html", "index.html"))
	if e != nil || string(data) != "before" {
		t.Fatal("restore mismatch", e, string(data))
	}
	original, _ := os.ReadFile(filepath.Join(home, "public_html", "index.html"))
	if string(original) != "after" {
		t.Fatal("original overwritten")
	}
	replay, e = r.fileBackupExecute(ctx, root, "restore", restore)
	if e != nil || replay.(FileBackupResult).RestoredPath != restored.RestoredPath {
		t.Fatal("restore replay changed", e)
	}
	restore.ID = "fbop_" + strings.Repeat("c", 24)
	out, e = r.fileBackupExecute(ctx, root, "delete", restore)
	if e != nil || out.(FileBackupResult).Status != "absent" {
		t.Fatal(out, e)
	}
	if _, e = os.Stat(filepath.Join(root, created.Backup.ID+".zip")); !os.IsNotExist(e) {
		t.Fatal("archive retained", e)
	}
}
func TestFileBackupCorruptionAndUncertainJournalDoNotRestore(t *testing.T) {
	r, home, root, q := fileBackupNativeFixture(t)
	ctx := context.Background()
	if e := os.WriteFile(filepath.Join(home, "public_html", "file"), []byte("snapshot"), 0644); e != nil {
		t.Fatal(e)
	}
	out, e := r.fileBackupExecute(ctx, root, "create", q)
	if e != nil {
		t.Fatal(e)
	}
	b := out.(FileBackupResult).Backup
	if e = os.WriteFile(filepath.Join(root, b.ID+".zip"), []byte("corrupt"), 0600); e != nil {
		t.Fatal(e)
	}
	restore := FileBackupRequest{ID: "fbop_" + strings.Repeat("b", 24), AccountID: q.AccountID, Username: q.Username, BackupID: b.ID}
	if _, e = r.fileBackupExecute(ctx, root, "restore", restore); e == nil {
		t.Fatal("corrupt archive restored")
	}
	if _, e = r.fileBackupExecute(ctx, root, "restore", restore); e == nil {
		t.Fatal("uncertain replay applied again")
	}
	q.Username = "other"
	if _, e = r.fileBackupExecute(ctx, root, "list", q); e == nil {
		t.Fatal("cross-owner inventory accepted")
	}
}
