package node

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func sftpTestKey(seed byte) string {
	wire := make([]byte, 51)
	binary.BigEndian.PutUint32(wire[:4], 11)
	copy(wire[4:15], "ssh-ed25519")
	binary.BigEndian.PutUint32(wire[15:19], 32)
	for i := 19; i < len(wire); i++ {
		wire[i] = seed + byte(i)
	}
	return "ssh-ed25519 " + base64.StdEncoding.EncodeToString(wire)
}

func TestSFTPKeyValidation(t *testing.T) {
	key := sftpTestKey(1)
	if err := ValidateSFTPPublicKey(key); err != nil {
		t.Fatal(err)
	}
	wire, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(key, "ssh-ed25519 "))
	badLength := append([]byte(nil), wire...)
	badLength[18] = 31
	badType := append([]byte(nil), wire...)
	badType[4] = 'x'
	for _, value := range []string{"", key + "\n", key + " comment", "restrict " + key, "command=\"id\" " + key, strings.Replace(key, " ", "\t", 1), strings.Replace(key, "ssh-ed25519", "ssh-rsa", 1), key[:len(key)-1], "ssh-ed25519 " + base64.StdEncoding.EncodeToString(badLength), "ssh-ed25519 " + base64.StdEncoding.EncodeToString(badType), "ssh-ed25519 " + strings.Repeat("!", 68)} {
		if err := ValidateSFTPPublicKey(value); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("accepted malformed key %q: %v", value, err)
		}
	}
	for _, cfg := range []*SFTPConfig{nil, {}, {Port: 30000}, {Enabled: true, Port: 39999, PublicKeys: []string{key}}} {
		if err := ValidateSFTPConfig(cfg); err != nil {
			t.Fatal(err)
		}
	}
	for _, cfg := range []*SFTPConfig{{Port: -1}, {Port: 29999}, {Port: 40000}, {Enabled: true}, {Enabled: true, Port: 30000}, {PublicKeys: []string{key, key}}, {PublicKeys: []string{key + " x"}}} {
		if err := ValidateSFTPConfig(cfg); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("accepted invalid config %+v: %v", cfg, err)
		}
	}
	keys := make([]string, 11)
	for i := range keys {
		keys[i] = sftpTestKey(byte(i))
	}
	if err := ValidateSFTPConfig(&SFTPConfig{PublicKeys: keys}); !errors.Is(err, ErrInvalidInput) {
		t.Fatal(err)
	}
}

func sftpTestRoot(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "linux" {
		return t.TempDir()
	}
	if os.Geteuid() != 0 {
		t.Skip("SFTP artifact tests require root-owned ancestors")
	}
	root, err := os.MkdirTemp("/run", "hosting-native-sftp-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	return root
}

type sftpHarness struct {
	m       *SFTPManager
	runner  *fakeRunner
	running bool
	enabled bool
	keygens int
	fail    string
	cgroup  string
}

func newSFTPHarness(t *testing.T) *sftpHarness {
	t.Helper()
	root := sftpTestRoot(t)
	h := &sftpHarness{runner: &fakeRunner{}}
	h.m = NewSFTPManager(SFTPManagerConfig{ManagedRoot: filepath.Join(root, "accounts"), ConfigRoot: filepath.Join(root, "config"), JailRoot: filepath.Join(root, "jails"), SystemdDir: filepath.Join(root, "units"), Runner: h.runner})
	p, _ := h.m.paths("alpha")
	for _, dir := range []string{p.account, filepath.Join(p.account, "public_html"), filepath.Join(p.account, "app"), filepath.Join(p.account, "private"), filepath.Join(p.account, "tmp")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := WriteOwnershipMarkerAtomic(p.account, "alpha", "alpha.test", time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	h.runner.onRun = func(_ context.Context, name string, args ...string) ([]byte, int, error) {
		if h.fail != "" && name+" "+strings.Join(args, " ") == h.fail {
			return nil, 1, errors.New("injected command failure")
		}
		if name == "/usr/bin/ssh-keygen" {
			if args[0] == "-y" {
				return []byte(sftpTestKey(42) + " generated host comment\n"), 0, nil
			}
			h.keygens++
			path := args[len(args)-1]
			if err := WriteFileExclusive(path, []byte("private fixture, never returned by status"), 0o600); err != nil {
				return nil, 1, err
			}
			if err := WriteFileExclusive(path+".pub", []byte(sftpTestKey(42)+" root@fixture\n"), 0o644); err != nil {
				return nil, 1, err
			}
		}
		if name == "systemctl" {
			switch args[0] {
			case "start":
				h.running = true
			case "enable":
				h.enabled = true
			case "disable":
				h.enabled = false
			case "stop":
				h.running = false
			case "show":
				active := "inactive"
				cg := ""
				if h.running {
					active = "active"
					cg = "/hosting.slice/hosting-native.slice/" + SystemdSliceName("alpha") + "/" + SFTPServiceName("alpha")
				}
				if h.cgroup != "" {
					cg = h.cgroup
				}
				return []byte(fmt.Sprintf("LoadState=loaded\nActiveState=%s\nSlice=%s\nControlGroup=%s\n", active, SystemdSliceName("alpha"), cg)), 0, nil
			}
		}
		return nil, 0, nil
	}
	return h
}

func sftpEnabled() *SFTPConfig {
	return &SFTPConfig{Enabled: true, Port: 30001, PublicKeys: []string{sftpTestKey(1)}}
}

func TestSFTPManagerLifecycleAndHostKeyStability(t *testing.T) {
	h := newSFTPHarness(t)
	ctx := t.Context()
	if err := h.m.Apply(ctx, "alpha", nil); err != nil {
		t.Fatal(err)
	}
	if len(h.runner.recorded()) != 0 {
		t.Fatal("legacy disabled apply issued commands")
	}
	if err := h.m.Apply(ctx, "alpha", sftpEnabled()); err != nil {
		t.Fatal(err)
	}
	validated := false
	enabled := false
	for _, call := range h.runner.recorded() {
		if call.name == "/usr/sbin/sshd" && len(call.args) > 0 && call.args[0] == "-t" {
			validated = true
		}
		if call.name == "systemctl" && call.args[0] == "enable" {
			if !validated {
				t.Fatal("enabled SFTP before sshd validated config")
			}
			enabled = true
		}
		if call.name == "systemctl" && call.args[0] == "start" && (!validated || !enabled) {
			t.Fatal("started SFTP before validation/enable")
		}
	}
	p, _ := h.m.paths("alpha")
	first, err := h.m.Status(ctx, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if !first.Available || !first.Running || first.HostPublicKey != sftpTestKey(42) || first.HostFingerprint != sftpFingerprint(sftpTestKey(42)) {
		t.Fatalf("bad status: %+v", first)
	}
	encoded, _ := json.Marshal(first)
	if strings.Contains(string(encoded), "private") || strings.Contains(first.HostPublicKey, "\n") || len(strings.Fields(first.HostPublicKey)) != 2 {
		t.Fatal("status exposed noncanonical key or private material")
	}
	before, _ := os.ReadFile(filepath.Join(p.config, "ssh_host_ed25519_key"))
	if err := h.m.Apply(ctx, "alpha", &SFTPConfig{Port: 30001}); err != nil {
		t.Fatal(err)
	}
	if h.running || h.enabled {
		t.Fatal("disable left connections running")
	}
	disabled, err := h.m.Status(ctx, "alpha")
	if err != nil || disabled.Running || disabled.HostPublicKey != first.HostPublicKey {
		t.Fatal(disabled, err)
	}
	revoked := sftpEnabled()
	revoked.PublicKeys = []string{sftpTestKey(2)}
	if err := h.m.Apply(ctx, "alpha", revoked); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(filepath.Join(p.config, "ssh_host_ed25519_key"))
	if string(before) != string(after) || h.keygens != 1 {
		t.Fatal("host private key rotated across disable/enable")
	}
	keys, _ := os.ReadFile(filepath.Join(p.config, "authorized_keys"))
	if string(keys) != "restrict "+sftpTestKey(2)+"\n" {
		t.Fatal("revoked key remained authorized")
	}
	if err := h.m.Remove(ctx, "alpha"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{p.config, p.jail, p.claim, p.unit} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("artifact survived delete: %s %v", path, err)
		}
	}
	if err := h.m.Remove(ctx, "alpha"); err != nil {
		t.Fatal("delete retry:", err)
	}
	if _, err := os.Stat(p.account); err != nil {
		t.Fatal("SFTP removal removed account data")
	}
}

func TestSFTPConfigAndUnitIsolation(t *testing.T) {
	p := sftpPaths{config: "/etc/hosting-native-sftp/alpha", jail: "/srv/hosting-native/sftp-jails/alpha", account: "/srv/hosting-native/accounts/alpha"}
	config := renderSFTPConfig("alpha", 30001, p)
	for _, line := range []string{"ListenAddress 127.0.0.1", "Port 30001", "AllowUsers hp_alpha", "UsePAM yes", "PasswordAuthentication no", "KbdInteractiveAuthentication no", "DisableForwarding yes", "PermitTTY no", "PermitUserRC no", "PubkeyAcceptedAlgorithms ssh-ed25519", "AuthenticationMethods publickey", "StrictModes yes", "Subsystem sftp internal-sftp", "ForceCommand internal-sftp -d /public_html -u 0022 -P symlink,hardlink", "MaxStartups 3:30:10"} {
		if !strings.Contains(config, line+"\n") {
			t.Errorf("missing directive %s", line)
		}
	}
	for _, bad := range []string{"Include ", "/etc/ssh/", "AuthorizedKeysCommand /", "PasswordAuthentication yes", "PermitTTY yes"} {
		if strings.Contains(config, bad) {
			t.Errorf("unsafe sshd config %s", bad)
		}
	}
	unit := renderSFTPUnit("alpha", p)
	for _, line := range []string{"Slice=hosting-native-alpha.slice", "KillMode=control-group", "NoNewPrivileges=yes", "ProtectSystem=strict", "PrivateMounts=yes", "ProtectControlGroups=yes", "InaccessiblePaths=-/run/dbus/system_bus_socket -/run/systemd/private", "RuntimeDirectory=hosting-native-sftp-alpha"} {
		if !strings.Contains(unit, line+"\n") {
			t.Errorf("missing unit protection %s", line)
		}
	}
	for _, dir := range []string{"public_html", "app", "private", "tmp"} {
		want := "BindPaths=" + p.account + "/" + dir + ":" + p.jail + "/" + dir + "\nReadWritePaths=" + p.jail + "/" + dir + "\n"
		if !strings.Contains(unit, want) {
			t.Errorf("missing namespace bind %s", dir)
		}
	}
	if strings.Contains(unit, "ReadWritePaths=/run\n") || strings.Contains(unit, OwnershipMarkerFile) || strings.Contains(unit, "User=hp_") {
		t.Fatal("unit exposed broad writes/marker or dropped sshd root")
	}
}

func TestSFTPFailureStopsOldSessionsAndRejectsCorruption(t *testing.T) {
	for _, kind := range []string{"missing-hostkey", "unit-mismatch", "bad-public-key", "outside-cgroup", "sshd-validation"} {
		t.Run(kind, func(t *testing.T) {
			h := newSFTPHarness(t)
			ctx := t.Context()
			if err := h.m.Apply(ctx, "alpha", sftpEnabled()); err != nil {
				t.Fatal(err)
			}
			p, _ := h.m.paths("alpha")
			switch kind {
			case "missing-hostkey":
				if err := os.Remove(filepath.Join(p.config, "ssh_host_ed25519_key")); err != nil {
					t.Fatal(err)
				}
			case "unit-mismatch":
				if err := os.WriteFile(p.unit, []byte("unowned unit"), 0o644); err != nil {
					t.Fatal(err)
				}
			case "bad-public-key":
				if err := os.WriteFile(filepath.Join(p.config, "ssh_host_ed25519_key.pub"), []byte(sftpTestKey(77)), 0o644); err != nil {
					t.Fatal(err)
				}
			case "outside-cgroup":
				h.cgroup = "/user.slice/session-1.scope"
			case "sshd-validation":
				h.fail = "/usr/sbin/sshd -t -f " + filepath.Join(p.config, "sshd_config")
			}
			if err := h.m.Apply(ctx, "alpha", sftpEnabled()); err == nil {
				t.Fatal("accepted corrupted SFTP state")
			}
			if h.running {
				t.Fatal("failed reconcile left SFTP running")
			}
			if h.keygens != 1 {
				t.Fatal("missing/corrupted host key was silently replaced")
			}
		})
	}
}

func TestSFTPUnclaimedStateNeverOverwritten(t *testing.T) {
	h := newSFTPHarness(t)
	p, _ := h.m.paths("alpha")
	if err := os.MkdirAll(p.config, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.config, "untouched"), []byte("unmanaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.m.Apply(t.Context(), "alpha", sftpEnabled()); !errors.Is(err, ErrOwnershipViolation) {
		t.Fatal(err)
	}
	if err := h.m.Remove(t.Context(), "alpha"); !errors.Is(err, ErrOwnershipViolation) {
		t.Fatal(err)
	}
	if h.keygens != 0 {
		t.Fatal("generated key over unowned state")
	}
}

func TestSFTPDeletionRecoveryKeepsOwnershipClaim(t *testing.T) {
	h := newSFTPHarness(t)
	ctx := t.Context()
	if err := h.m.Apply(ctx, "alpha", sftpEnabled()); err != nil {
		t.Fatal(err)
	}
	p, _ := h.m.paths("alpha")
	h.fail = "systemctl daemon-reload"
	if err := h.m.Remove(ctx, "alpha"); err == nil {
		t.Fatal("ignored reload failure")
	}
	if h.running {
		t.Fatal("delete failure left sessions alive")
	}
	if _, err := os.Stat(p.claim); err != nil {
		t.Fatal("lost durable deletion claim")
	}
	h.fail = ""
	if err := h.m.Remove(ctx, "alpha"); err != nil {
		t.Fatal("delete retry:", err)
	}
}

func TestSFTPStartCancellationStillStopsService(t *testing.T) {
	h := newSFTPHarness(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	prior := h.runner.onRun
	h.runner.onRun = func(callCtx context.Context, name string, args ...string) ([]byte, int, error) {
		if err := callCtx.Err(); err != nil {
			return nil, 1, err
		}
		out, code, err := prior(callCtx, name, args...)
		if name == "systemctl" && args[0] == "start" {
			cancel()
		}
		return out, code, err
	}
	if err := h.m.Apply(ctx, "alpha", sftpEnabled()); err == nil {
		t.Fatal("expected canceled status check")
	}
	if h.running {
		t.Fatal("request cancellation left SFTP daemon running")
	}
}

func TestSFTPSuspensionStopsBeforeDatabaseOutage(t *testing.T) {
	r, _, _, _ := newTestReconciler(t, &fakeRunner{}, newFakeBackend())
	manager, _, pg, _ := databaseTestManager()
	r.cfg.Databases = manager
	req := quotaTestRequest()
	req.DiskBytes = 0
	req.Inodes = 0
	req.Databases = []DatabaseSpec{databaseTestSpec("postgresql", "app")}
	if err := r.Apply(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	stopped := false
	f := &fakeSFTPExecutor{onStop: func() { stopped = true }}
	r.cfg.SFTP = f
	manager.Engines["postgresql"] = &suspensionDatabaseEngine{DatabaseEngine: pg, onRole: func(suspended bool) error {
		if !stopped || !suspended {
			t.Fatal("database lock attempted before SFTP stop")
		}
		return errors.New("database down")
	}}
	req.Suspended = true
	if err := r.Apply(t.Context(), req); err == nil {
		t.Fatal("expected database outage")
	}
	if !stopped {
		t.Fatal("outage blocked SFTP suspension")
	}
}

type fakeSFTPExecutor struct {
	calls  []string
	onStop func()
	status SFTPStatus
	err    error
}

func (f *fakeSFTPExecutor) Apply(_ context.Context, _ string, _ *SFTPConfig) error {
	f.calls = append(f.calls, "apply")
	return f.err
}
func (f *fakeSFTPExecutor) Stop(context.Context, string) error {
	f.calls = append(f.calls, "stop")
	if f.onStop != nil {
		f.onStop()
	}
	return f.err
}
func (f *fakeSFTPExecutor) Remove(context.Context, string) error {
	f.calls = append(f.calls, "remove")
	return f.err
}
func (f *fakeSFTPExecutor) Status(context.Context, string) (SFTPStatus, error) {
	f.calls = append(f.calls, "status")
	return f.status, f.err
}

func TestSFTPReconcilerValidationAndManagerAvailability(t *testing.T) {
	r, _, _, _ := newTestReconciler(t, &fakeRunner{}, newFakeBackend())
	req := quotaTestRequest()
	req.DiskBytes = 0
	req.Inodes = 0
	req.SFTP = sftpEnabled()
	if err := r.Apply(t.Context(), req); err == nil || !strings.Contains(err.Error(), "SFTP manager unavailable") {
		t.Fatal(err)
	}
	f := &fakeSFTPExecutor{}
	r.cfg.SFTP = f
	req.SFTP.PublicKeys = []string{sftpTestKey(1) + " comment"}
	if err := r.Apply(t.Context(), req); !errors.Is(err, ErrInvalidInput) {
		t.Fatal(err)
	}
	if len(f.calls) != 0 {
		t.Fatal("invalid config caused SFTP side effects")
	}
}

func TestSFTPSuspensionPrecedesRuntimeDatabaseAndDeletion(t *testing.T) {
	for _, reason := range []string{"explicit", "quota-overlimit", "quota-error", "unknown-runtime", "missing-runtime"} {
		t.Run(reason, func(t *testing.T) {
			backend := newFakeBackend()
			r, _, _, _ := newTestReconciler(t, &fakeRunner{}, backend)
			req := quotaTestRequest()
			req.DiskBytes = 0
			req.Inodes = 0
			if err := r.Apply(t.Context(), req); err != nil {
				t.Fatal(err)
			}
			f := &fakeSFTPExecutor{}
			r.cfg.SFTP = f
			switch reason {
			case "explicit":
				req.Suspended = true
			case "quota-overlimit":
				req.DiskBytes = 8 * 1024 * 1024
				req.Inodes = 128
				r.cfg.Quota = &fakeQuotaManager{state: QuotaStatus{DiskUsedBytes: req.DiskBytes}}
			case "quota-error":
				req.DiskBytes = 8 * 1024 * 1024
				req.Inodes = 128
				r.cfg.Quota = &fakeQuotaManager{applyErr: ErrQuotaUnavailable}
			case "unknown-runtime":
				req.Suspended = true
				req.Runtime = "unknown"
			case "missing-runtime":
				req.Suspended = true
				req.Runtime = RuntimeNode
				req.NodePort = 20001
				backend.nodeInstalled = false
			}
			_ = r.Apply(t.Context(), req)
			if len(f.calls) == 0 || f.calls[0] != "stop" {
				t.Fatal("suspension did not stop SFTP", f.calls)
			}
			for _, call := range f.calls {
				if call == "apply" {
					t.Fatal("suspension started SFTP")
				}
			}
		})
	}
	r, _, _, _ := newTestReconciler(t, &fakeRunner{}, newFakeBackend())
	req := quotaTestRequest()
	req.DiskBytes = 0
	req.Inodes = 0
	if err := r.Apply(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	f := &fakeSFTPExecutor{err: errors.New("cannot stop SFTP")}
	r.cfg.SFTP = f
	if err := r.Delete(t.Context(), DeleteAccountRequest{Username: "alpha"}); err == nil {
		t.Fatal("deleted account despite SFTP stop failure")
	}
	account, _ := ManagedAccountDir(r.cfg.ManagedRoot, "alpha")
	if _, err := ReadAndVerifyOwnershipMarker(account, "alpha"); err != nil {
		t.Fatal("SFTP failure removed account data")
	}
	if len(f.calls) != 1 || f.calls[0] != "remove" {
		t.Fatal(f.calls)
	}
}

func TestSFTPStatusEndpointUsesOwnedAccountAndSanitizedFailures(t *testing.T) {
	r, _, _, _ := newTestReconciler(t, &fakeRunner{}, newFakeBackend())
	req := quotaTestRequest()
	req.DiskBytes = 0
	req.Inodes = 0
	if err := r.Apply(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	f := &fakeSFTPExecutor{status: SFTPStatus{Available: true, Running: true, HostPublicKey: sftpTestKey(1), HostFingerprint: sftpFingerprint(sftpTestKey(1))}}
	r.cfg.SFTP = f
	for _, tc := range []struct {
		username string
		code     int
	}{{"alpha", 200}, {"../alpha", 400}, {"bravo", 409}} {
		rec := httptest.NewRecorder()
		NewHandler(r).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/sftp?username="+tc.username, nil))
		if rec.Code != tc.code {
			t.Fatal(tc.username, rec.Code, rec.Body.String())
		}
	}
	f.err = errors.New("SECRET diagnostics")
	rec := httptest.NewRecorder()
	NewHandler(r).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/sftp?username=alpha", nil))
	if rec.Code != 503 || strings.Contains(rec.Body.String(), "SECRET") || strings.Contains(rec.Body.String(), "host_public_key") {
		t.Fatal(rec.Code, rec.Body.String())
	}
}
