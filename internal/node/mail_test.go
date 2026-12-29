package node

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func mailTestConfig() *MailConfig {
	deadline := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	return &MailConfig{AccountID: "host_" + strings.Repeat("a", 24), Generation: 1, Port: 40001, Mailboxes: []MailboxSpec{{ID: "mbx_" + strings.Repeat("b", 24), Address: "alice@example.com", PasswordHash: "{ARGON2ID}$argon2id$v=19$m=65536,t=3,p=1$" + base64.RawStdEncoding.EncodeToString(make([]byte, 16)) + "$" + base64.RawStdEncoding.EncodeToString(make([]byte, 32)), State: "present", ProofVerified: true, ProofExpiresAt: &deadline, DomainPresent: true}}}
}

func TestMailValidation(t *testing.T) {
	if err := ValidateMailConfig(mailTestConfig()); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*MailConfig){
		func(c *MailConfig) { c.Port = 39999 }, func(c *MailConfig) { c.Port = 50000 }, func(c *MailConfig) { c.Generation = 0 }, func(c *MailConfig) { c.AccountID = "host_a" },
		func(c *MailConfig) { c.Mailboxes[0].ID = "../mail" }, func(c *MailConfig) { c.Mailboxes[0].Address = "Alice@example.com" }, func(c *MailConfig) { c.Mailboxes[0].Address = "alice@EXAMPLE.com" }, func(c *MailConfig) { c.Mailboxes[0].Address = "alice@examplé.com" }, func(c *MailConfig) { c.Mailboxes[0].Address = "a:root@example.com" }, func(c *MailConfig) { c.Mailboxes[0].Address = "a\n@example.com" }, func(c *MailConfig) { c.Mailboxes[0].State = "deleted" }, func(c *MailConfig) { c.Mailboxes[0].PasswordHash = "plaintext" }, func(c *MailConfig) {
			c.Mailboxes[0].PasswordHash = strings.Replace(c.Mailboxes[0].PasswordHash, "t=3", "t=2", 1)
		}, func(c *MailConfig) { c.Mailboxes = append(c.Mailboxes, c.Mailboxes[0]) },
	} {
		c := mailTestConfig()
		change(c)
		if err := ValidateMailConfig(c); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("invalid mail accepted: %v", err)
		}
	}
	for _, hash := range []string{"{PLAIN}secret", strings.Replace(mailTestConfig().Mailboxes[0].PasswordHash, "AAAAAAAAAAAAAAAAAAAAAA$", "AAAAAAAAAAAAAAAAAAAAAA==$", 1), strings.Replace(mailTestConfig().Mailboxes[0].PasswordHash, "$argon2id$", "$argon2i$", 1)} {
		if validMailHash(hash) {
			t.Fatal("unsafe hash accepted")
		}
	}
	for _, count := range []int{21, 41} {
		c := mailTestConfig()
		for i := 1; i < count; i++ {
			mb := c.Mailboxes[0]
			mb.ID = fmt.Sprintf("mbx_%024x", i)
			mb.Address = fmt.Sprintf("user%d@example.com", i)
			c.Mailboxes = append(c.Mailboxes, mb)
		}
		if err := ValidateMailConfig(c); err == nil {
			t.Fatal("mailbox cap ignored")
		}
	}
	c := mailTestConfig()
	c.Mailboxes[0].State = "absent"
	c.Mailboxes[0].PasswordHash = ""
	if err := ValidateMailConfig(c); err != nil {
		t.Fatal(err)
	}
}

func TestMailCanonicalFence(t *testing.T) {
	c := mailTestConfig()
	st := &mailState{AccountID: c.AccountID, Generation: c.Generation, Digest: canonicalMailDigest(c)}
	if err := checkMailFence(st, c); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*MailConfig){func(c *MailConfig) { c.Generation = 0 }, func(c *MailConfig) { c.AccountID = "host_" + strings.Repeat("f", 24) }, func(c *MailConfig) { c.Port++ }, func(c *MailConfig) { c.Mailboxes[0].ProofVerified = false }} {
		cfg := mailTestConfig()
		change(cfg)
		if err := checkMailFence(st, cfg); err == nil {
			t.Fatal("conflicting fence accepted")
		}
	}
	if err := checkMailFence(st, nil); err == nil {
		t.Fatal("omission accepted")
	}
	c.Generation++
	if err := checkMailFence(st, c); err != nil {
		t.Fatal(err)
	}
	st.Tombstone = true
	if err := checkMailFence(st, c); err == nil {
		t.Fatal("revived tombstone")
	}
	c = mailTestConfig()
	mb := c.Mailboxes[0]
	mb.ID = "mbx_" + strings.Repeat("c", 24)
	mb.Address = "bob@example.com"
	c.Mailboxes = append(c.Mailboxes, mb)
	digest := canonicalMailDigest(c)
	c.Mailboxes[0], c.Mailboxes[1] = c.Mailboxes[1], c.Mailboxes[0]
	zone := c.Mailboxes[0].ProofExpiresAt.In(time.FixedZone("other", 3600))
	c.Mailboxes[0].ProofExpiresAt = &zone
	if canonicalMailDigest(c) != digest {
		t.Fatal("ordering/timezone changed desired digest")
	}
}

func TestMailRenderHasOnlyPrivateListenersAndAbsoluteExpiry(t *testing.T) {
	c := mailTestConfig()
	conf := renderMailConfig("alpha", 40001, 12345, 12345, "/etc/hosting-native-mail/alpha", "/run/hosting-native-mail/alpha")
	for _, want := range []string{"listen = 127.0.0.1", "address = 127.0.0.1", "port = 40001", "inet_listener imap {\n    port = 0", "inet_listener pop3 {\n    port = 0", "inet_listener pop3s {\n    port = 0", "mode = 0600\n    user = root", "auth_cache_size = 0", "mail_full_filesystem_access = no", "first_valid_uid = 12345", "last_valid_uid = 12345", "first_valid_gid = 12345", "last_valid_gid = 12345", "process_limit = 2", "vsz_limit = 2G", "username_format=%u", "auth_username_format = %Lu", "user = hp_alpha", "ssl_key = </etc/letsencrypt/live/hostingmail.minhtech.com.vn/privkey.pem"} {
		if !strings.Contains(conf, want) {
			t.Errorf("missing config constraint %q", want)
		}
	}
	for _, bad := range []string{"!include", "driver = pam", "driver = passwd\n", "inet_listener lmtp", "port = 143", "port = 110", "0.0.0.0", "%n", "catchall"} {
		if strings.Contains(conf, bad) {
			t.Errorf("unsafe configuration %q", bad)
		}
	}
	unit := renderMailUnit("alpha", "/srv/hosting-native/accounts/alpha", "/etc/hosting-native-mail/alpha")
	for _, want := range []string{"Slice=hosting-native-alpha.slice", "KillMode=control-group", "ExecCondition=+/opt/hosting-native/bin/hosting-agent --mail-guard alpha", "-h protocols", "Requires=hosting-native-alpha.slice hosting-native-mail-alpha-expiry.timer", "Restart=on-failure"} {
		if !strings.Contains(unit, want) {
			t.Error(want)
		}
	}
	if strings.Contains(unit, "RuntimeMaxSec=") {
		t.Fatal("relative expiry")
	}
	timer := renderMailTimer("alpha", *c.Mailboxes[0].ProofExpiresAt)
	for _, want := range []string{"OnCalendar=2026-12-05 12:00:00 UTC", "Persistent=yes", "AccuracySec=1us", "Unit=hosting-native-mail-alpha-expiry.service"} {
		if !strings.Contains(timer, want) {
			t.Error(want)
		}
	}
	if !strings.Contains(renderMailExpiry("alpha"), "ExecStart=/usr/bin/systemctl stop hosting-native-mail-alpha.service") {
		t.Fatal("expiry does not close sessions")
	}
	for _, runtime := range []string{RuntimePHP, RuntimeNode, RuntimeJava, RuntimeDotnet} {
		unit, err := RenderAppServiceUnit(AppServiceSpec{Username: "alpha", Runtime: runtime, AccountDir: "/srv/accounts/alpha", ManagedRoot: "/srv/accounts", RuntimeConfigRoot: "/etc/runtime", PHPFPMBinary: DefaultPHPFPMBinary, NodeBinary: DefaultNodeBinary, NodePort: 20001})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(unit, "InaccessiblePaths=-/srv/accounts/alpha/mail -/etc/hosting-native-mail -/run/hosting-native-mail") {
			t.Fatal("runtime exposes mail")
		}
	}
}

type mailHarness struct {
	m            *MailManager
	runner       *fakeRunner
	running      bool
	fail         string
	canceledStop bool
}

func newMailHarness(t *testing.T) *mailHarness {
	t.Helper()
	root := sftpTestRoot(t)
	h := &mailHarness{runner: &fakeRunner{}}
	h.m = NewMailManager(MailManagerConfig{ManagedRoot: filepath.Join(root, "accounts"), ConfigRoot: filepath.Join(root, "config"), RunRoot: filepath.Join(root, "run"), SystemdDir: filepath.Join(root, "units"), Runner: h.runner, Now: func() time.Time { return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC) }})
	h.m.cfg.Quota = &fakeQuotaManager{}
	h.runner.onRun = func(ctx context.Context, name string, args ...string) ([]byte, int, error) {
		joined := strings.Join(args, " ")
		if strings.HasPrefix(joined, "stop ") {
			if ctx.Err() != nil {
				h.canceledStop = true
			}
			if args[1] == MailServiceName("alpha") {
				h.running = false
			}
		}
		if h.fail != "" && strings.Contains(name+" "+joined, h.fail) {
			return []byte("SECRET MUST NOT ESCAPE"), 1, errors.New("SECRET MUST NOT ESCAPE")
		}
		if strings.HasPrefix(joined, "enable --now hosting-native-mail-alpha.service") {
			h.running = true
		}
		if len(args) > 0 && args[0] == "show" {
			state := "inactive"
			if h.running {
				state = "active"
			}
			return []byte("ActiveState=" + state + "\nSlice=hosting-native-alpha.slice\nControlGroup=/hosting-native-alpha.slice/hosting-native-mail-alpha.service\n"), 0, nil
		}
		return nil, 0, nil
	}
	return h
}

func TestMailDurableFencesAndCleanupContext(t *testing.T) {
	h := newMailHarness(t)
	c := mailTestConfig()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := h.m.Prepare(ctx, "alpha", c); err != nil {
		t.Fatal(err)
	}
	if h.canceledStop {
		t.Fatal("canceled context used to revoke sessions")
	}
	st, err := h.m.readState("alpha")
	if err != nil || !st.Deny {
		t.Fatal(st, err)
	}
	before, _ := json.Marshal(st)
	calls := len(h.runner.recorded())
	for _, cfg := range []*MailConfig{nil, {AccountID: c.AccountID, Generation: 1, Port: 40002}, {AccountID: "host_" + strings.Repeat("f", 24), Generation: 2, Port: 40001}} {
		if err := h.m.Prepare(t.Context(), "alpha", cfg); err == nil {
			t.Fatal("accepted conflicting request")
		}
	}
	st, _ = h.m.readState("alpha")
	after, _ := json.Marshal(st)
	if string(before) != string(after) || len(h.runner.recorded()) != calls {
		t.Fatal("rejected fence caused side effects")
	}
	if err := h.m.Prepare(t.Context(), "alpha", mailTestConfig()); err != nil {
		t.Fatal(err)
	}
	if err := h.m.Remove(t.Context(), "alpha", c.AccountID, 2); err == nil {
		t.Fatal("deleted without ownership claim")
	}
	st.Tombstone = true
	st.Digest = ""
	st.Mailboxes = nil
	st.Generation = 2
	if err := h.m.saveState("alpha", st); err != nil {
		t.Fatal(err)
	}
	c.Generation = 3
	if err := h.m.Prepare(t.Context(), "alpha", c); err == nil {
		t.Fatal("revived deletion")
	}
	if err := h.m.CheckDelete("alpha", c.AccountID, 2); err != nil {
		t.Fatal(err)
	}
}

func TestMailStartupDenyAndUnclaimedUnit(t *testing.T) {
	h := newMailHarness(t)
	c := mailTestConfig()
	if err := h.m.Prepare(t.Context(), "alpha", c); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*mailState){func(s *mailState) { s.Deny = true }, func(s *mailState) { s.Tombstone = true }, func(s *mailState) { s.Deadline = nil }, func(s *mailState) { expired := h.m.cfg.Now().Add(-time.Second); s.Deadline = &expired }, func(s *mailState) { future := h.m.cfg.Now().Add(8 * 24 * time.Hour); s.Deadline = &future }} {
		st := &mailState{AccountID: c.AccountID, Generation: 1, Digest: canonicalMailDigest(c), Port: 40001, Deadline: c.Mailboxes[0].ProofExpiresAt}
		change(st)
		if err := h.m.saveState("alpha", st); err != nil {
			t.Fatal(err)
		}
		if err := h.m.Guard("alpha"); err == nil {
			t.Fatal("unsafe restart allowed")
		}
	}
	h = newMailHarness(t)
	if err := os.MkdirAll(h.m.cfg.SystemdDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.m.cfg.SystemdDir, MailServiceName("alpha")), []byte("foreign unit"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := h.m.Prepare(t.Context(), "alpha", c); !errors.Is(err, ErrOwnershipViolation) {
		t.Fatal(err)
	}
	if len(h.runner.recorded()) != 0 {
		t.Fatal("unclaimed unit was stopped")
	}
}

func TestMailPrepareValidatesBeforePersistOrStop(t *testing.T) {
	h := newMailHarness(t)
	c := mailTestConfig()
	if err := h.m.Prepare(t.Context(), "alpha", c); err != nil {
		t.Fatal(err)
	}
	dir, _, _ := h.m.paths("alpha")
	path := filepath.Join(dir, "state.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	calls := len(h.runner.recorded())
	c.Generation++
	c.Mailboxes[0].PasswordHash = "not-a-hash"
	if err := h.m.Prepare(t.Context(), "alpha", c); !errors.Is(err, ErrInvalidInput) {
		t.Fatal(err)
	}
	c.Mailboxes[0].PasswordHash = mailTestConfig().Mailboxes[0].PasswordHash
	tooFar := h.m.cfg.Now().Add(8 * 24 * time.Hour)
	c.Mailboxes[0].ProofExpiresAt = &tooFar
	if err := h.m.Prepare(t.Context(), "alpha", c); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("excessive proof deadline accepted", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) || len(h.runner.recorded()) != calls {
		t.Fatal("invalid mail mutated persisted fence or stopped service")
	}
}

func TestMailUnitOwnershipPrecedesEveryStop(t *testing.T) {
	for _, operation := range []string{"prepare", "prepare-delete", "remove"} {
		t.Run(operation, func(t *testing.T) {
			h := newMailHarness(t)
			c := mailTestConfig()
			if err := h.m.Prepare(t.Context(), "alpha", c); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(h.m.cfg.SystemdDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(h.m.cfg.SystemdDir, MailServiceName("alpha")), []byte("foreign service\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			st, _ := h.m.readState("alpha")
			before, _ := json.Marshal(st)
			calls := len(h.runner.recorded())
			var err error
			switch operation {
			case "prepare":
				c.Generation++
				err = h.m.Prepare(t.Context(), "alpha", c)
			case "prepare-delete":
				err = h.m.PrepareDelete(t.Context(), "alpha", c.AccountID, 2)
			case "remove":
				err = h.m.Remove(t.Context(), "alpha", c.AccountID, 2)
			}
			if !errors.Is(err, ErrOwnershipViolation) {
				t.Fatal(err)
			}
			st, _ = h.m.readState("alpha")
			after, _ := json.Marshal(st)
			if string(before) != string(after) || len(h.runner.recorded()) != calls {
				t.Fatal("foreign service was mutated or stopped")
			}
		})
	}
}

type fakeMailExecutor struct {
	calls                               []string
	prepareErr, errorApply, errorRemove error
	onPrepare                           func()
	onStorage                           func()
	status                              MailStatus
}

func (f *fakeMailExecutor) PrepareStorage(context.Context, string, *MailConfig) error {
	f.calls = append(f.calls, "storage")
	if f.onStorage != nil {
		f.onStorage()
	}
	return nil
}

func (f *fakeMailExecutor) Prepare(context.Context, string, *MailConfig) error {
	f.calls = append(f.calls, "prepare")
	if f.onPrepare != nil {
		f.onPrepare()
	}
	return f.prepareErr
}
func (f *fakeMailExecutor) Apply(_ context.Context, _ string, _ *MailConfig, suspended bool) error {
	f.calls = append(f.calls, fmt.Sprintf("apply:%t", suspended))
	return f.errorApply
}
func (f *fakeMailExecutor) CheckDelete(string, string, int64) error {
	f.calls = append(f.calls, "check-delete")
	return f.prepareErr
}
func (f *fakeMailExecutor) PrepareDelete(context.Context, string, string, int64) error {
	f.calls = append(f.calls, "prepare-delete")
	return f.prepareErr
}
func (f *fakeMailExecutor) Remove(context.Context, string, string, int64) error {
	f.calls = append(f.calls, "remove")
	return f.errorRemove
}
func (f *fakeMailExecutor) Status(context.Context, string) (MailStatus, error) {
	f.calls = append(f.calls, "status")
	return f.status, nil
}

func TestMailReconcilerStopsBeforeFailures(t *testing.T) {
	for _, failure := range []string{"invalid-runtime", "missing-runtime", "invalid-quota", "quota-error", "database-unavailable"} {
		t.Run(failure, func(t *testing.T) {
			backend := newFakeBackend()
			r, _, _, _ := newTestReconciler(t, &fakeRunner{}, backend)
			req := quotaTestRequest()
			req.DiskBytes = 0
			req.Inodes = 0
			if err := r.Apply(t.Context(), req); err != nil {
				t.Fatal(err)
			}
			f := &fakeMailExecutor{}
			r.cfg.Mail = f
			req.Mail = mailTestConfig()
			switch failure {
			case "invalid-runtime":
				req.Runtime = "unknown"
			case "missing-runtime":
				req.Runtime = RuntimeNode
				req.NodePort = 20001
				backend.nodeInstalled = false
			case "invalid-quota":
				req.DiskBytes = 1
				r.cfg.Quota = &fakeQuotaManager{}
			case "quota-error":
				req.DiskBytes = 8 * 1024 * 1024
				req.Inodes = 128
				r.cfg.Quota = &fakeQuotaManager{applyErr: ErrQuotaUnavailable}
			case "database-unavailable":
				req.Databases = []DatabaseSpec{{ID: "db_" + strings.Repeat("a", 24)}}
			}
			if err := r.Apply(t.Context(), req); err == nil {
				t.Fatal("failure ignored")
			}
			if len(f.calls) == 0 || f.calls[0] != "prepare" {
				t.Fatal("mail not revoked before failure", f.calls)
			}
			for _, call := range f.calls {
				if call == "apply:false" {
					t.Fatal("started after failure")
				}
			}
		})
	}
}

func TestMailStorageExistsBeforeFreshRuntimeStarts(t *testing.T) {
	runner := &fakeRunner{}
	r, root, _, _ := newTestReconciler(t, runner, newFakeBackend())
	req := quotaTestRequest()
	req.DiskBytes = 0
	req.Inodes = 0
	req.Runtime = RuntimeNode
	req.NodePort = 20001
	req.Mail = mailTestConfig()
	mailRoot := filepath.Join(root, "alpha", "mail")
	runRoot := filepath.Join(filepath.Dir(root), "mail-run")
	f := &fakeMailExecutor{onStorage: func() {
		for _, dir := range []string{mailRoot, runRoot} {
			if err := os.MkdirAll(dir, 0o711); err != nil {
				t.Fatal(err)
			}
		}
	}}
	r.cfg.Mail = f
	started := false
	restarted := false
	runner.onRun = func(_ context.Context, _ string, args ...string) ([]byte, int, error) {
		if strings.Join(args, " ") == "restart "+SystemdAppServiceName("alpha") {
			restarted = true
			for _, dir := range []string{mailRoot, runRoot} {
				if _, err := os.Stat(dir); err != nil {
					t.Fatal("runtime restarted before mail mount targets existed", err)
				}
			}
		}
		if strings.Join(args, " ") == "enable --now "+SystemdAppServiceName("alpha") {
			started = true
			for _, dir := range []string{mailRoot, runRoot} {
				if _, err := os.Stat(dir); err != nil {
					t.Fatal("runtime started before mail hiding mount existed", err)
				}
			}
			if len(f.calls) == 0 || f.calls[len(f.calls)-1] != "storage" {
				t.Fatal("mail activated before sandbox setup", f.calls)
			}
		}
		return nil, 0, nil
	}
	if err := r.Apply(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	if !started || !restarted {
		t.Fatal("runtime start not exercised")
	}
}

func TestMailReconcilerFenceBlocksAllOtherMutation(t *testing.T) {
	backend := newFakeBackend()
	r, _, _, _ := newTestReconciler(t, &fakeRunner{}, backend)
	req := quotaTestRequest()
	req.DiskBytes = 0
	req.Inodes = 0
	req.Mail = mailTestConfig()
	if err := r.Apply(t.Context(), req); err == nil {
		t.Fatal("missing manager accepted")
	}
	if backend.ensureCalls != 0 {
		t.Fatal("manager check too late")
	}
	f := &fakeMailExecutor{prepareErr: ErrOwnershipViolation}
	r.cfg.Mail = f
	if err := r.Apply(t.Context(), req); err == nil {
		t.Fatal("fence ignored")
	}
	if backend.ensureCalls != 0 {
		t.Fatal("mutated past fence")
	}
	if err := r.Delete(t.Context(), DeleteAccountRequest{Username: "alpha"}); err == nil {
		t.Fatal("delete fence ignored")
	}
	if !reflect.DeepEqual(f.calls, []string{"prepare", "check-delete"}) {
		t.Fatal(f.calls)
	}
}

func TestMailStatusEndpointAndSuspension(t *testing.T) {
	r, _, _, _ := newTestReconciler(t, &fakeRunner{}, newFakeBackend())
	req := quotaTestRequest()
	req.DiskBytes = 0
	req.Inodes = 0
	if err := r.Apply(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	f := &fakeMailExecutor{status: MailStatus{Available: true, Running: true, Port: 40001}}
	r.cfg.Mail = f
	w := httptest.NewRecorder()
	NewHandler(r).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/mail?username=alpha", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"port":40001`) {
		t.Fatal(w.Code, w.Body)
	}
	req.Mail = mailTestConfig()
	req.Mail.Suspended = true
	req.Suspended = true
	if err := r.Apply(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	if f.calls[len(f.calls)-1] != "apply:true" {
		t.Fatal(f.calls)
	}
}
