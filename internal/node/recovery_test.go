package node

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDeleteMissingVhostStillReloadsNginx(t *testing.T) {
	runner := &fakeRunner{}
	manager := NginxManager{Dir: t.TempDir(), Runner: runner}
	if e := manager.RemoveVhost(context.Background(), "recover"); e != nil {
		t.Fatal(e)
	}
	calls := runner.recorded()
	if len(calls) != 2 || calls[0].name != "nginx" || calls[1].name != "systemctl" {
		t.Fatalf("missing file must still validate and reload: %+v", calls)
	}
}
func TestDeleteRecoversWithExternalClaimAfterMarkerRemoval(t *testing.T) {
	root := t.TempDir()
	backend := newFakeBackend()
	runner := &fakeRunner{}
	r, e := NewReconciler(ReconcilerConfig{ManagedRoot: root, NginxDir: t.TempDir(), SystemdDir: t.TempDir(), Backend: backend, Runner: runner})
	if e != nil {
		t.Fatal(e)
	}
	req := ApplyAccountRequest{Username: "recover", Hostname: "recover.example.test", CPUPercent: 100, MemoryBytes: 268435456, TasksMax: 64}
	if e = r.Apply(context.Background(), req); e != nil {
		t.Fatal(e)
	}
	dir, _ := ManagedAccountDir(root, req.Username)
	claim, _ := deletionClaimPath(root, req.Username)
	marker := filepath.Join(dir, OwnershipMarkerFile)
	record, e := os.ReadFile(marker)
	if e != nil {
		t.Fatal(e)
	}
	if e = WriteFileAtomic(claim, record, 0o600); e != nil {
		t.Fatal(e)
	}
	if e = os.Remove(marker); e != nil {
		t.Fatal(e)
	}
	if e = r.Apply(context.Background(), req); !errors.Is(e, ErrOwnershipViolation) {
		t.Fatal("apply must refuse pending deletion", e)
	}
	if e = r.Delete(context.Background(), DeleteAccountRequest{Username: req.Username}); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(dir); !os.IsNotExist(e) {
		t.Fatal("directory remains", e)
	}
	if _, e = os.Stat(claim); !os.IsNotExist(e) {
		t.Fatal("claim remains", e)
	}
	if e = r.Delete(context.Background(), DeleteAccountRequest{Username: req.Username}); e != nil {
		t.Fatal("idempotent retry", e)
	}
}
func TestDeleteRejectsMismatchedExternalClaim(t *testing.T) {
	root := t.TempDir()
	backend := newFakeBackend()
	r, e := NewReconciler(ReconcilerConfig{ManagedRoot: root, NginxDir: t.TempDir(), SystemdDir: t.TempDir(), Backend: backend, Runner: &fakeRunner{}})
	if e != nil {
		t.Fatal(e)
	}
	claim, _ := deletionClaimPath(root, "recover")
	if e = WriteFileAtomic(claim, []byte(`{"managed_by":"hosting-native","username":"other","linux_user":"hp_other","account_dir":"/unrelated"}`), 0o600); e != nil {
		t.Fatal(e)
	}
	if e = r.Delete(context.Background(), DeleteAccountRequest{Username: "recover"}); !errors.Is(e, ErrOwnershipViolation) {
		t.Fatal("accepted mismatched deletion journal", e)
	}
}
