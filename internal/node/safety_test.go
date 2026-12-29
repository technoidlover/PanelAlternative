package node

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type recordedCmd struct {
	name string
	args []string
}

type fakeRunner struct {
	mu    sync.Mutex
	calls []recordedCmd
	onRun func(ctx context.Context, name string, args ...string) ([]byte, int, error)
}

func (f *fakeRunner) Run(ctx context.Context, name string, args ...string) ([]byte, int, error) {
	f.mu.Lock()
	f.calls = append(f.calls, recordedCmd{name: name, args: slices.Clone(args)})
	fn := f.onRun
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, name, args...)
	}
	return nil, 0, nil
}

func (f *fakeRunner) recorded() []recordedCmd {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

type fakeBackend struct {
	mu                   sync.Mutex
	users                map[string]string // linuxUser -> homeDir
	suspended            map[string]bool
	phpInstalled         bool
	nodeInstalled        bool
	ensureCalls          int
	deleteCalls          int
	lockdownCalls        int
	verifySecurityCalls  int
	runtimeContentCalls  int
	phpSocketAccessCalls int
	unsupported          error
	securityErr          error
	ensureErr            error
}

func newFakeBackend() *fakeBackend {
	return &fakeBackend{
		users:         make(map[string]string),
		suspended:     make(map[string]bool),
		phpInstalled:  true,
		nodeInstalled: true,
	}
}

func (b *fakeBackend) EnsureSupportedOS() error {
	return b.unsupported
}

func (b *fakeBackend) ProbeRuntimes(_, _ string) []RuntimeInfo {
	b.mu.Lock()
	defer b.mu.Unlock()
	return []RuntimeInfo{
		{ID: RuntimeStatic, Version: "", Installed: true},
		{ID: RuntimePHP, Version: PHPVersion83, Installed: b.phpInstalled},
		{ID: RuntimeNode, Version: NodeVersion24, Installed: b.nodeInstalled},
	}
}

func (b *fakeBackend) CheckRuntimeInstalled(runtimeID, _, _ string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch runtimeID {
	case RuntimeStatic:
		return nil
	case RuntimePHP:
		if !b.phpInstalled {
			return ErrUnsupportedRuntime
		}
		return nil
	case RuntimeNode:
		if !b.nodeInstalled {
			return ErrUnsupportedRuntime
		}
		return nil
	default:
		return ErrUnsupportedRuntime
	}
}

func (b *fakeBackend) UserExists(_ context.Context, linuxUser string) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	_, ok := b.users[linuxUser]
	return ok, nil
}

func (b *fakeBackend) VerifyOwnershipSecurity(_, _ string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.verifySecurityCalls++
	return b.securityErr
}

func (b *fakeBackend) LockdownMarker(_, _ string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.lockdownCalls++
	return nil
}

func (b *fakeBackend) LockdownRuntimeDir(_, _ string) error {
	return nil
}

func (b *fakeBackend) LockdownRuntimeFile(_, _ string) error {
	return nil
}

func (b *fakeBackend) EnsureAccount(
	_ context.Context,
	managedRoot, _ /* username */, linuxUser, accountDir, publicHTMLDir string,
	suspended bool,
) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureCalls++
	if b.ensureErr != nil {
		return b.ensureErr
	}
	if home, exists := b.users[linuxUser]; exists && filepath.Clean(home) != filepath.Clean(accountDir) {
		return ErrOwnershipViolation
	}
	if err := os.MkdirAll(managedRoot, 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(accountDir, 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(publicHTMLDir, 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(accountDir, "app"), 0o750); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(accountDir, "private"), 0o750); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(accountDir, "tmp"), 0o700); err != nil {
		return err
	}
	b.users[linuxUser] = filepath.Clean(accountDir)
	b.suspended[linuxUser] = suspended
	return nil
}

func (b *fakeBackend) EnsureRuntimeContent(_ context.Context, username, _, accountDir, runtimeID, entrypoint string) error {
	b.mu.Lock()
	b.runtimeContentCalls++
	b.mu.Unlock()
	return EnsureWelcomeRuntimeFiles(accountDir, username, runtimeID, entrypoint, nil)
}

func (b *fakeBackend) EnsurePHPSocketAccess(_ context.Context, username, _, runtimeRunRoot string) error {
	b.mu.Lock()
	b.phpSocketAccessCalls++
	b.mu.Unlock()
	runDir, err := RuntimeRunDir(runtimeRunRoot, username)
	if err != nil {
		return err
	}
	return os.MkdirAll(runDir, 0o750)
}

func (b *fakeBackend) DeleteUser(_ context.Context, linuxUser, accountDir string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.deleteCalls++
	if home, exists := b.users[linuxUser]; exists {
		if filepath.Clean(home) != filepath.Clean(accountDir) {
			return ErrOwnershipViolation
		}
		delete(b.users, linuxUser)
		delete(b.suspended, linuxUser)
	}
	return nil
}

func newTestReconciler(t *testing.T, runner *fakeRunner, backend *fakeBackend) (*Reconciler, string, string, string) {
	t.Helper()
	base := t.TempDir()
	root := filepath.Join(base, "accounts")
	nginxDir := filepath.Join(base, "nginx")
	systemdDir := filepath.Join(base, "systemd")
	cfgRoot := filepath.Join(base, "runtime-config")
	runRoot := filepath.Join(base, "runtime-run")
	fixedNow := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

	r, err := NewReconciler(ReconcilerConfig{
		ManagedRoot:       root,
		NginxDir:          nginxDir,
		SystemdDir:        systemdDir,
		RuntimeConfigRoot: cfgRoot,
		RuntimeRunRoot:    runRoot,
		Backend:           backend,
		Runner:            runner,
		Now:               func() time.Time { return fixedNow },
	})
	if err != nil {
		t.Fatalf("NewReconciler: %v", err)
	}
	return r, root, nginxDir, systemdDir
}

func TestNginxApplyPreservesExistingConfigOnValidationFailure(t *testing.T) {
	nginxDir := t.TempDir()
	vhostPath := filepath.Join(nginxDir, "hosting-native-example01.conf")
	original := []byte("# prior valid config\nserver { listen 80; server_name old.example.test; }\n")
	if err := os.WriteFile(vhostPath, original, 0o644); err != nil {
		t.Fatal(err)
	}

	runner := &fakeRunner{
		onRun: func(_ context.Context, name string, args ...string) ([]byte, int, error) {
			if name == "nginx" && len(args) == 1 && args[0] == "-t" {
				return []byte("nginx: configuration file test failed"), 1, errors.New("exit 1")
			}
			return nil, 0, nil
		},
	}

	mgr := &NginxManager{Dir: nginxDir, Runner: runner}
	err := mgr.ApplyVhost(context.Background(), "example01", "new.example.test", filepath.Join(t.TempDir(), "public_html"), false)
	if err == nil {
		t.Fatal("expected error when nginx -t fails")
	}

	got, readErr := os.ReadFile(vhostPath)
	if readErr != nil {
		t.Fatalf("expected prior vhost file to still exist: %v", readErr)
	}
	if string(got) != string(original) {
		t.Fatalf("prior nginx config was not preserved:\ngot:\n%s\nwant:\n%s", got, original)
	}

	for _, c := range runner.recorded() {
		if c.name == "systemctl" && slices.Contains(c.args, "reload") {
			t.Fatalf("systemctl reload must not be called when nginx -t fails")
		}
		if c.name == "systemctl" && slices.Contains(c.args, "stop") {
			t.Fatalf("global nginx stop must never be called")
		}
	}
}

func TestNginxApplyRemovesNewConfigOnValidationFailure(t *testing.T) {
	nginxDir := t.TempDir()
	vhostPath := filepath.Join(nginxDir, "hosting-native-example01.conf")

	runner := &fakeRunner{
		onRun: func(_ context.Context, name string, args ...string) ([]byte, int, error) {
			if name == "nginx" && len(args) == 1 && args[0] == "-t" {
				return []byte("syntax error"), 1, errors.New("exit 1")
			}
			return nil, 0, nil
		},
	}

	mgr := &NginxManager{Dir: nginxDir, Runner: runner}
	err := mgr.ApplyVhost(context.Background(), "example01", "example.test", filepath.Join(t.TempDir(), "public_html"), false)
	if err == nil {
		t.Fatal("expected error when nginx -t fails")
	}
	if _, statErr := os.Stat(vhostPath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("newly created broken vhost file should have been removed, stat err = %v", statErr)
	}
}

func TestNginxApplyPreservesConfigOnReloadFailure(t *testing.T) {
	nginxDir := t.TempDir()
	vhostPath := filepath.Join(nginxDir, "hosting-native-example01.conf")
	original := []byte("# prior valid config\nserver { listen 80; server_name old.example.test; }\n")
	if err := os.WriteFile(vhostPath, original, 0o644); err != nil {
		t.Fatal(err)
	}

	runner := &fakeRunner{
		onRun: func(_ context.Context, name string, args ...string) ([]byte, int, error) {
			if name == "systemctl" && len(args) == 2 && args[0] == "reload" && args[1] == "nginx" {
				return []byte("reload failed"), 1, errors.New("exit 1")
			}
			return nil, 0, nil
		},
	}

	mgr := &NginxManager{Dir: nginxDir, Runner: runner}
	if err := mgr.ApplyVhost(context.Background(), "example01", "new.example.test", filepath.Join(t.TempDir(), "public_html"), false); err == nil {
		t.Fatal("expected error when reload fails")
	}
	got, err := os.ReadFile(vhostPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(original) {
		t.Fatalf("config not restored after reload failure")
	}
}

func TestNginxRemovePreservesConfigOnValidationFailure(t *testing.T) {
	nginxDir := t.TempDir()
	vhostPath := filepath.Join(nginxDir, "hosting-native-example01.conf")
	original := []byte("# prior valid config\nserver { listen 80; server_name keep.example.test; }\n")
	if err := os.WriteFile(vhostPath, original, 0o644); err != nil {
		t.Fatal(err)
	}

	runner := &fakeRunner{
		onRun: func(_ context.Context, name string, args ...string) ([]byte, int, error) {
			if name == "nginx" {
				return []byte("validation failed"), 1, errors.New("exit 1")
			}
			return nil, 0, nil
		},
	}

	mgr := &NginxManager{Dir: nginxDir, Runner: runner}
	if err := mgr.RemoveVhost(context.Background(), "example01"); err == nil {
		t.Fatal("expected error when nginx -t fails on remove")
	}
	got, err := os.ReadFile(vhostPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(original) {
		t.Fatalf("vhost file not restored after remove validation failure")
	}
}

func TestDeleteRefusesUnrelatedDirectoryWithoutOwnershipMarker(t *testing.T) {
	runner := &fakeRunner{}
	backend := newFakeBackend()
	rec, root, _, _ := newTestReconciler(t, runner, backend)

	unrelatedDir := filepath.Join(root, "victim01")
	if err := os.MkdirAll(unrelatedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	secretFile := filepath.Join(unrelatedDir, "important.txt")
	if err := os.WriteFile(secretFile, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}

	err := rec.Delete(context.Background(), DeleteAccountRequest{Username: "victim01"})
	if !errors.Is(err, ErrOwnershipViolation) {
		t.Fatalf("Delete error = %v, want ErrOwnershipViolation", err)
	}
	if _, statErr := os.Stat(secretFile); statErr != nil {
		t.Fatalf("unrelated file should remain untouched: %v", statErr)
	}
	if len(runner.recorded()) != 0 {
		t.Fatalf("no system commands should run when ownership check fails, got %v", runner.recorded())
	}
	if backend.deleteCalls != 0 {
		t.Fatalf("DeleteUser should not be called")
	}
}

func TestDeleteRefusesMismatchedOwnershipMarker(t *testing.T) {
	runner := &fakeRunner{}
	backend := newFakeBackend()
	rec, root, _, _ := newTestReconciler(t, runner, backend)

	dir := filepath.Join(root, "example01")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := WriteOwnershipMarkerAtomic(dir, "other01", "other.test", time.Now(), nil); err != nil {
		t.Fatal(err)
	}

	err := rec.Delete(context.Background(), DeleteAccountRequest{Username: "example01"})
	if !errors.Is(err, ErrOwnershipViolation) {
		t.Fatalf("Delete error = %v, want ErrOwnershipViolation", err)
	}
	if _, statErr := os.Stat(dir); statErr != nil {
		t.Fatalf("directory with mismatched ownership marker must not be removed: %v", statErr)
	}
}

func TestDeleteRefusesExistingLinuxUserWithoutMarker(t *testing.T) {
	runner := &fakeRunner{}
	backend := newFakeBackend()
	backend.users["hp_example01"] = "/home/hp_example01"
	rec, _, _, _ := newTestReconciler(t, runner, backend)

	err := rec.Delete(context.Background(), DeleteAccountRequest{Username: "example01"})
	if !errors.Is(err, ErrOwnershipViolation) {
		t.Fatalf("Delete error = %v, want ErrOwnershipViolation", err)
	}
	if backend.deleteCalls != 0 {
		t.Fatalf("DeleteUser must not be called without ownership marker")
	}
}

func TestApplyRefusesUnownedExistingDirectory(t *testing.T) {
	runner := &fakeRunner{}
	backend := newFakeBackend()
	rec, root, _, _ := newTestReconciler(t, runner, backend)

	unowned := filepath.Join(root, "example01")
	if err := os.MkdirAll(unowned, 0o755); err != nil {
		t.Fatal(err)
	}

	err := rec.Apply(context.Background(), ApplyAccountRequest{
		Username:    "example01",
		Hostname:    "example.test",
		CPUPercent:  100,
		MemoryBytes: 268435456,
		TasksMax:    64,
	})
	if !errors.Is(err, ErrOwnershipViolation) {
		t.Fatalf("Apply error = %v, want ErrOwnershipViolation", err)
	}
	if backend.ensureCalls != 0 {
		t.Fatalf("EnsureAccount must not run for unowned existing directory")
	}
}

func TestApplyUpdateSuspendAndIdempotentDelete(t *testing.T) {
	runner := &fakeRunner{}
	backend := newFakeBackend()
	rec, root, nginxDir, systemdDir := newTestReconciler(t, runner, backend)

	// 1. Initial apply
	err := rec.Apply(context.Background(), ApplyAccountRequest{
		Username:    "example01",
		Hostname:    "Example.Test",
		Suspended:   false,
		CPUPercent:  100,
		MemoryBytes: 268435456,
		TasksMax:    64,
	})
	if err != nil {
		t.Fatalf("initial Apply failed: %v", err)
	}

	accountDir := filepath.Join(root, "example01")
	marker, err := ReadAndVerifyOwnershipMarker(accountDir, "example01")
	if err != nil {
		t.Fatalf("ownership marker invalid: %v", err)
	}
	if marker.Hostname != "example.test" || marker.LinuxUser != "hp_example01" {
		t.Fatalf("unexpected marker: %+v", marker)
	}

	sliceRaw, err := os.ReadFile(filepath.Join(systemdDir, "hosting-native-example01.slice"))
	if err != nil {
		t.Fatal(err)
	}
	sliceStr := string(sliceRaw)
	for _, want := range []string{"CPUQuota=100%", "MemoryMax=268435456", "TasksMax=64"} {
		if !strings.Contains(sliceStr, want) {
			t.Errorf("slice missing %q:\n%s", want, sliceStr)
		}
	}

	vhostRaw, err := os.ReadFile(filepath.Join(nginxDir, "hosting-native-example01.conf"))
	if err != nil {
		t.Fatal(err)
	}
	vhostStr := string(vhostRaw)
	for _, want := range []string{"server_name example.test;", "autoindex off;", "disable_symlinks on;", "public_html"} {
		if !strings.Contains(vhostStr, want) {
			t.Errorf("vhost missing %q:\n%s", want, vhostStr)
		}
	}
	if backend.lockdownCalls != 1 {
		t.Errorf("expected LockdownMarker to be called on initial claim, got %d", backend.lockdownCalls)
	}

	// Verify no shell wrapper commands were ever executed.
	for _, c := range runner.recorded() {
		if c.name == "sh" || c.name == "bash" || c.name == "cmd" {
			t.Fatalf("shell execution forbidden, saw %+v", c)
		}
	}

	// 2. Update & suspend
	err = rec.Apply(context.Background(), ApplyAccountRequest{
		Username:    "example01",
		Hostname:    "app.example.test",
		Suspended:   true,
		CPUPercent:  200,
		MemoryBytes: 536870912,
		TasksMax:    128,
	})
	if err != nil {
		t.Fatalf("suspend Apply failed: %v", err)
	}
	vhostRaw, err = os.ReadFile(filepath.Join(nginxDir, "hosting-native-example01.conf"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(vhostRaw), "return 503;") || !strings.Contains(string(vhostRaw), "server_name app.example.test;") {
		t.Fatalf("expected suspended 503 vhost:\n%s", vhostRaw)
	}

	// 3. Delete
	if err := rec.Delete(context.Background(), DeleteAccountRequest{Username: "example01"}); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	for _, p := range []string{
		accountDir,
		filepath.Join(nginxDir, "hosting-native-example01.conf"),
		filepath.Join(systemdDir, "hosting-native-example01.slice"),
	} {
		if _, statErr := os.Stat(p); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("expected %s to be deleted, stat err = %v", p, statErr)
		}
	}

	// 4. Idempotent second delete
	if err := rec.Delete(context.Background(), DeleteAccountRequest{Username: "example01"}); err != nil {
		t.Fatalf("second idempotent Delete failed: %v", err)
	}
}

func TestSymlinkRejection(t *testing.T) {
	base := t.TempDir()
	realDir := filepath.Join(base, "real")
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(base, "link")
	if err := os.Symlink(realDir, linkPath); err != nil {
		t.Skipf("symlinks not permitted in this test environment: %v", err)
	}

	_, _, err := EnsureNoSymlink(linkPath)
	if !errors.Is(err, ErrOwnershipViolation) {
		t.Fatalf("EnsureNoSymlink error = %v, want ErrOwnershipViolation", err)
	}
}

func TestReconcilerSerializesConcurrentMutations(t *testing.T) {
	var active atomic.Int32
	var maxObserved atomic.Int32

	runner := &fakeRunner{
		onRun: func(_ context.Context, _ string, _ ...string) ([]byte, int, error) {
			cur := active.Add(1)
			for {
				prev := maxObserved.Load()
				if cur <= prev || maxObserved.CompareAndSwap(prev, cur) {
					break
				}
			}
			time.Sleep(15 * time.Millisecond)
			active.Add(-1)
			return nil, 0, nil
		},
	}
	backend := newFakeBackend()
	rec, _, _, _ := newTestReconciler(t, runner, backend)

	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- rec.Apply(context.Background(), ApplyAccountRequest{
				Username:    "example01",
				Hostname:    "example.test",
				CPUPercent:  100,
				MemoryBytes: 268435456,
				TasksMax:    64,
			})
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Apply error: %v", err)
		}
	}
	if maxObserved.Load() != 1 {
		t.Fatalf("expected mutations to be strictly serialized (maxObserved=1), got %d", maxObserved.Load())
	}
}

func TestNonLinuxOperationsFailClearly(t *testing.T) {
	if runtime.GOOS == "linux" {
		t.Skip("non-Linux test only")
	}

	if err := (LinuxAccountBackend{}).EnsureSupportedOS(); !errors.Is(err, ErrUnsupportedOS) {
		t.Errorf("EnsureSupportedOS = %v, want ErrUnsupportedOS", err)
	}
	if _, _, err := (ExecCommandRunner{}).Run(context.Background(), "nginx", "-t"); !errors.Is(err, ErrUnsupportedOS) {
		t.Errorf("ExecCommandRunner.Run = %v, want ErrUnsupportedOS", err)
	}
	if _, err := PrepareUnixSocket("/run/hosting-native/agent.sock", "hosting-panel"); !errors.Is(err, ErrUnsupportedOS) {
		t.Errorf("PrepareUnixSocket = %v, want ErrUnsupportedOS", err)
	}
}

func TestNginxStaticVhostDisablesSymlinks(t *testing.T) {
	active, err := RenderNginxStaticVhost("example01", "example.test", filepath.Join(t.TempDir(), "public_html"), false)
	if err != nil {
		t.Fatalf("RenderNginxStaticVhost active failed: %v", err)
	}
	if !strings.Contains(active, "disable_symlinks on;") {
		t.Fatalf("active vhost must enforce disable_symlinks on; got:\n%s", active)
	}
}

func TestApplyRefusesExistingLinuxUserWithoutMarker(t *testing.T) {
	runner := &fakeRunner{}
	backend := newFakeBackend()
	rec, root, _, _ := newTestReconciler(t, runner, backend)

	// Simulate pre-existing hp_example01 user whose home even matches accountDir,
	// with no directory or ownership marker on disk.
	accountDir := filepath.Join(root, "example01")
	backend.users["hp_example01"] = accountDir

	err := rec.Apply(context.Background(), ApplyAccountRequest{
		Username:    "example01",
		Hostname:    "example.test",
		CPUPercent:  100,
		MemoryBytes: 268435456,
		TasksMax:    64,
	})
	if !errors.Is(err, ErrOwnershipViolation) {
		t.Fatalf("Apply error = %v, want ErrOwnershipViolation", err)
	}
	if backend.ensureCalls != 0 {
		t.Fatalf("EnsureAccount must not run for unmarked existing Linux user")
	}
	if _, statErr := os.Stat(accountDir); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("account directory should not have been created, stat err = %v", statErr)
	}
}

func TestFirstTimeProvisioningRecoverableAfterInterruption(t *testing.T) {
	runner := &fakeRunner{}
	backend := newFakeBackend()
	backend.ensureErr = errors.New("simulated useradd interruption")
	rec, root, _, _ := newTestReconciler(t, runner, backend)

	req := ApplyAccountRequest{
		Username:    "example01",
		Hostname:    "example.test",
		CPUPercent:  100,
		MemoryBytes: 268435456,
		TasksMax:    64,
	}

	// First attempt fails during EnsureAccount, after the ownership claim was established.
	if err := rec.Apply(context.Background(), req); err == nil {
		t.Fatal("expected simulated EnsureAccount failure")
	}

	accountDir := filepath.Join(root, "example01")
	if _, err := ReadAndVerifyOwnershipMarker(accountDir, "example01"); err != nil {
		t.Fatalf("ownership claim must already exist after interruption: %v", err)
	}
	if backend.lockdownCalls != 1 {
		t.Fatalf("LockdownMarker should have run before EnsureAccount, got %d", backend.lockdownCalls)
	}

	// Retry succeeds and finishes provisioning.
	backend.ensureErr = nil
	if err := rec.Apply(context.Background(), req); err != nil {
		t.Fatalf("retry Apply after interruption failed: %v", err)
	}
	if backend.verifySecurityCalls == 0 {
		t.Fatalf("expected VerifyOwnershipSecurity to run on retry")
	}

	// Also verify interrupted claim (before user creation) can be cleaned up via Delete.
	req2 := req
	req2.Username = "example02"
	backend.ensureErr = errors.New("simulated interruption 2")
	if err := rec.Apply(context.Background(), req2); err == nil {
		t.Fatal("expected simulated failure for example02")
	}
	backend.ensureErr = nil
	if err := rec.Delete(context.Background(), DeleteAccountRequest{Username: "example02"}); err != nil {
		t.Fatalf("Delete after interrupted first-time claim failed: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(root, "example02")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected interrupted account directory to be removed, stat err = %v", statErr)
	}
}

func TestNonRootOrTamperedMarkerSecurityRejected(t *testing.T) {
	runner := &fakeRunner{}
	backend := newFakeBackend()
	rec, _, _, _ := newTestReconciler(t, runner, backend)

	req := ApplyAccountRequest{
		Username:    "example01",
		Hostname:    "example.test",
		CPUPercent:  100,
		MemoryBytes: 268435456,
		TasksMax:    64,
	}
	if err := rec.Apply(context.Background(), req); err != nil {
		t.Fatalf("initial Apply failed: %v", err)
	}

	// Simulate marker or accountDir replaced/owned by non-root or writable permissions.
	backend.securityErr = ErrOwnershipViolation
	prevEnsure := backend.ensureCalls
	prevDelete := backend.deleteCalls

	if err := rec.Apply(context.Background(), req); !errors.Is(err, ErrOwnershipViolation) {
		t.Fatalf("Apply with tampered marker security = %v, want ErrOwnershipViolation", err)
	}
	if backend.ensureCalls != prevEnsure {
		t.Fatalf("EnsureAccount must not execute when VerifyOwnershipSecurity fails")
	}

	if err := rec.Delete(context.Background(), DeleteAccountRequest{Username: "example01"}); !errors.Is(err, ErrOwnershipViolation) {
		t.Fatalf("Delete with tampered marker security = %v, want ErrOwnershipViolation", err)
	}
	if backend.deleteCalls != prevDelete {
		t.Fatalf("DeleteUser must not execute when VerifyOwnershipSecurity fails")
	}
}
