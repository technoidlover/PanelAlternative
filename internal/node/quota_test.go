package node

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeQuotaManager struct {
	state                        QuotaStatus
	probeErr, applyErr, clearErr error
	onApply                      func()
	onClear                      func()
	calls                        []string
}

func (f *fakeQuotaManager) Probe(context.Context) error {
	f.calls = append(f.calls, "probe")
	return f.probeErr
}
func (f *fakeQuotaManager) Claim(context.Context, string, string, uint32, uint32) error { return nil }
func (f *fakeQuotaManager) Apply(_ context.Context, _ string, _ string, disk, inodes int64) (QuotaStatus, error) {
	f.calls = append(f.calls, "apply")
	if f.onApply != nil {
		f.onApply()
	}
	if f.applyErr != nil {
		return QuotaStatus{}, f.applyErr
	}
	f.state.FilesystemQuota = true
	f.state.DiskLimitBytes = disk
	f.state.InodesLimit = inodes
	f.state.OverLimit = quotaStatusOver(f.state.DiskUsedBytes, disk, f.state.InodesUsed, inodes)
	f.state.SampledAt = time.Now().UTC()
	return f.state, nil
}
func (f *fakeQuotaManager) Status(context.Context, string, string) (QuotaStatus, error) {
	f.calls = append(f.calls, "status")
	if f.probeErr != nil {
		return QuotaStatus{}, f.probeErr
	}
	return f.state, nil
}
func (f *fakeQuotaManager) Clear(context.Context, string, string, *OwnershipMarker) error {
	f.calls = append(f.calls, "clear")
	if f.onClear != nil {
		f.onClear()
	}
	return f.clearErr
}
func quotaTestRequest() ApplyAccountRequest {
	return ApplyAccountRequest{Username: "alpha", Hostname: "alpha.example.test", CPUPercent: 100, MemoryBytes: 268435456, TasksMax: 64, DiskBytes: 8 * 1024 * 1024, Inodes: 128}
}

func TestQuotaLimitsValidateBeforeSideEffects(t *testing.T) {
	for _, limits := range [][2]int64{{0, 128}, {8 * 1024 * 1024, 0}, {8*1024*1024 - 1024, 32}, {8*1024*1024 + 1, 128}, {8*1024*1024*1024 + 1024, 128}, {8 * 1024 * 1024, 31}, {8 * 1024 * 1024, 1000001}} {
		r, _, _, _ := newTestReconciler(t, &fakeRunner{}, newFakeBackend())
		r.cfg.Quota = &fakeQuotaManager{}
		req := quotaTestRequest()
		req.DiskBytes, req.Inodes = limits[0], limits[1]
		if err := r.Apply(context.Background(), req); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("accepted limits %v: %v", limits, err)
		}
		if r.cfg.Backend.(*fakeBackend).ensureCalls != 0 {
			t.Fatal("bad limits caused side effects")
		}
	}
	r, _, _, _ := newTestReconciler(t, &fakeRunner{}, newFakeBackend())
	if err := r.Apply(context.Background(), quotaTestRequest()); !errors.Is(err, ErrQuotaUnavailable) {
		t.Fatal("positive limits accepted without manager", err)
	}
	r.cfg.Quota = &fakeQuotaManager{}
	req := quotaTestRequest()
	req.DiskBytes = 0
	req.Inodes = 0
	if err := r.Apply(context.Background(), req); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("enabled manager accepted unspecified limits", err)
	}
}

func TestQuotaEffectiveSuspensionAndIndependentExternalLock(t *testing.T) {
	backend := newFakeBackend()
	r, _, nginxDir, _ := newTestReconciler(t, &fakeRunner{}, backend)
	q := &fakeQuotaManager{}
	r.cfg.Quota = q
	req := quotaTestRequest()
	outcome, err := r.ApplyWithQuota(context.Background(), req)
	if err != nil || outcome == nil || *outcome {
		t.Fatal("initial quota apply", outcome, err)
	}
	q.state.DiskUsedBytes = req.DiskBytes
	// A missing Node binary/entrypoint must not block quota-induced suspension.
	req.Runtime = RuntimeNode
	req.NodePort = 20001
	req.Entrypoint = "missing/customer.js"
	backend.nodeInstalled = false
	outcome, err = r.ApplyWithQuota(context.Background(), req)
	if err != nil || outcome == nil || !*outcome {
		t.Fatal("quota did not cause suspension", outcome, err)
	}
	raw, err := os.ReadFile(filepath.Join(nginxDir, "hosting-native-alpha.conf"))
	if err != nil || !strings.Contains(string(raw), "return 503;") || !backend.suspended["hp_alpha"] {
		t.Fatal("overlimit remained active", err)
	}
	q.state.DiskUsedBytes = 0
	req.Suspended = true
	outcome, err = r.ApplyWithQuota(context.Background(), req)
	if err != nil || outcome == nil || *outcome || !backend.suspended["hp_alpha"] {
		t.Fatal("quota recovery removed external restriction", outcome, err)
	}
	req.Runtime = RuntimeStatic
	req.NodePort = 0
	req.Entrypoint = ""
	req.Suspended = false
	if outcome, err = r.ApplyWithQuota(context.Background(), req); err != nil || outcome == nil || *outcome || backend.suspended["hp_alpha"] {
		t.Fatal("account did not recover", outcome, err)
	}
	q.state.InodesUsed = req.Inodes
	if outcome, err = r.ApplyWithQuota(context.Background(), req); err != nil || outcome == nil || !*outcome {
		t.Fatal("inode boundary did not suspend", outcome, err)
	}
}

func TestQuotaFailureStillSuspendsWebAppAndDatabase(t *testing.T) {
	for _, external := range []bool{false, true} {
		t.Run(map[bool]string{false: "quota_failure", true: "external_suspend"}[external], func(t *testing.T) {
			backend := newFakeBackend()
			runner := &fakeRunner{}
			r, _, nginxDir, _ := newTestReconciler(t, runner, backend)
			manager, _, pg, _ := databaseTestManager()
			r.cfg.Databases = manager
			q := &fakeQuotaManager{}
			r.cfg.Quota = q
			req := quotaTestRequest()
			req.Databases = []DatabaseSpec{databaseTestSpec("postgresql", "app")}
			if err := r.Apply(context.Background(), req); err != nil {
				t.Fatal(err)
			}
			q.applyErr = ErrQuotaUnavailable
			q.probeErr = ErrQuotaUnavailable
			req.Suspended = external
			if err := r.Apply(context.Background(), req); !errors.Is(err, ErrQuotaUnavailable) {
				t.Fatal("quota failure hidden", err)
			}
			raw, err := os.ReadFile(filepath.Join(nginxDir, "hosting-native-alpha.conf"))
			if err != nil || !strings.Contains(string(raw), "return 503;") || !backend.suspended["hp_alpha"] || !pg.locked["hp_alpha"] {
				t.Fatal("quota failure left resources available", err)
			}
			stopped, disabled := false, false
			for _, c := range runner.recorded() {
				if c.name == "systemctl" && len(c.args) > 1 && c.args[len(c.args)-1] == SystemdAppServiceName("alpha") {
					stopped = stopped || c.args[0] == "stop"
					disabled = disabled || c.args[0] == "disable"
				}
			}
			if !stopped || !disabled {
				t.Fatal("runtime not stopped/disabled")
			}
		})
	}
}

func TestQuotaDeleteClearsAfterHomeBeforeUserAndRecovers(t *testing.T) {
	backend := newFakeBackend()
	r, root, _, _ := newTestReconciler(t, &fakeRunner{}, backend)
	q := &fakeQuotaManager{}
	r.cfg.Quota = q
	req := quotaTestRequest()
	if err := r.Apply(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	home, _ := ManagedAccountDir(root, "alpha")
	claim, _ := deletionClaimPath(root, "alpha")
	q.onClear = func() {
		if _, err := os.Stat(home); !os.IsNotExist(err) {
			t.Fatal("quota cleared before home removed", err)
		}
		if _, err := os.Stat(claim); err != nil {
			t.Fatal("quota cleared without durable claim", err)
		}
		if backend.users["hp_alpha"] != home {
			t.Fatal("Linux user removed before quota clear")
		}
	}
	q.clearErr = ErrQuotaUnavailable
	if err := r.Delete(context.Background(), DeleteAccountRequest{Username: "alpha"}); !errors.Is(err, ErrQuotaUnavailable) {
		t.Fatal("quota clearing failure hidden", err)
	}
	if backend.deleteCalls != 0 {
		t.Fatal("failed quota clear released UID")
	}
	q.clearErr = nil
	if err := r.Delete(context.Background(), DeleteAccountRequest{Username: "alpha"}); err != nil {
		t.Fatal("missing-home recovery failed", err)
	}
	if backend.deleteCalls != 1 {
		t.Fatal("recovery did not remove user")
	}
	if _, err := os.Stat(claim); !os.IsNotExist(err) {
		t.Fatal("completed deletion kept claim", err)
	}
}

func TestQuotaHTTPOutcomeUsageAndCapabilityProbe(t *testing.T) {
	r, _, _, _ := newTestReconciler(t, &fakeRunner{}, newFakeBackend())
	q := &fakeQuotaManager{state: QuotaStatus{DiskUsedBytes: 8 * 1024 * 1024}}
	r.cfg.Quota = q
	body, _ := json.Marshal(quotaTestRequest())
	w := httptest.NewRecorder()
	NewHandler(r).ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/accounts/apply", strings.NewReader(string(body))))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"quota_over_limit":true`) {
		t.Fatal("missing same-operation outcome", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	NewHandler(r).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/quota?username=alpha", nil))
	var status QuotaStatus
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &status) != nil || !status.FilesystemQuota || !status.OverLimit || status.DBAccounting || status.MailAccounting || status.SampledAt.IsZero() {
		t.Fatal("incorrect usage status", w.Code, w.Body.String())
	}
	q.probeErr = ErrQuotaUnavailable
	w = httptest.NewRecorder()
	NewHandler(r).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"disk_quota_enforced":false`) {
		t.Fatal("failed probe claimed quota", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	NewHandler(r).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/quota?username=alpha", nil))
	if w.Code != 503 {
		t.Fatal("unavailable quota returned fake usage", w.Code, w.Body.String())
	}
	r.cfg.Quota = nil
	if _, err := r.QuotaStatus(context.Background(), "alpha"); !errors.Is(err, ErrQuotaUnavailable) {
		t.Fatal("disabled quota claimed support", err)
	}
}

func TestQuotaTmpRuntimeBindsAndFourthFileArea(t *testing.T) {
	req := FileRequest{Username: "alpha", Operation: "list", Area: "tmp"}
	if err := validateFileRequest(req); err != nil {
		t.Fatal("fourth area rejected", err)
	}
	unit, err := RenderAppServiceUnit(AppServiceSpec{Username: "alpha", Runtime: RuntimeNode, AccountDir: "/srv/hosting-native/accounts/alpha", ManagedRoot: "/srv/hosting-native/accounts", RuntimeConfigRoot: "/etc/hosting-native-runtime", RuntimeRunRoot: "/run/hosting-native-apps", NodeBinary: DefaultNodeBinary, NodePort: 20001, Entrypoint: "server.js"})
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{"/srv/hosting-native/accounts/alpha/tmp:/tmp", "/srv/hosting-native/accounts/alpha/tmp:/var/tmp", "ReadWritePaths="} {
		if !strings.Contains(unit, required) {
			t.Fatal("missing quota tmp bind", required)
		}
	}
	if strings.Contains(unit, "private/tmp:/tmp") {
		t.Fatal("unsafe tenant-replaceable tmp source")
	}
}

func TestQuotaUnavailableLegacySuspendStillBlocksWeb(t *testing.T) {
	backend := newFakeBackend()
	r, _, nginxDir, _ := newTestReconciler(t, &fakeRunner{}, backend)
	req := quotaTestRequest()
	req.DiskBytes = 0
	req.Inodes = 0
	if err := r.Apply(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	req.DiskBytes = 8 * 1024 * 1024
	req.Inodes = 128
	req.Suspended = true
	if err := r.Apply(context.Background(), req); !errors.Is(err, ErrQuotaUnavailable) {
		t.Fatal("missing quota error hidden", err)
	}
	raw, err := os.ReadFile(filepath.Join(nginxDir, "hosting-native-alpha.conf"))
	if err != nil || !strings.Contains(string(raw), "return 503;") || !backend.suspended["hp_alpha"] {
		t.Fatal("missing quota manager bypassed suspension", err)
	}
}

func TestQuotaFileListCapabilityAndRecoveryDuringOutage(t *testing.T) {
	r, _, _, _ := newTestReconciler(t, &fakeRunner{}, newFakeBackend())
	req := quotaTestRequest()
	req.DiskBytes = 0
	req.Inodes = 0
	if err := r.Apply(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	executor := &fakeFileExecutor{fn: func(context.Context) (FileReply, error) {
		return fileJSON(200, map[string]any{"area": "tmp", "path": "", "data": []any{}, "limits": map[string]any{"filesystem_quota": false, "max_account_bytes": MaxAccountFileBytes}}), nil
	}}
	r.cfg.Files = executor
	q := &fakeQuotaManager{state: QuotaStatus{FilesystemQuota: true}}
	r.cfg.Quota = q
	in := FileRequest{Username: "alpha", Operation: "list", Area: "tmp"}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	reply, err := r.Files(ctx, in)
	if err != nil || !strings.Contains(string(reply.Body), `"filesystem_quota":true`) || !strings.Contains(string(reply.Body), `"max_account_bytes":33554432`) {
		t.Fatal("live capability/budget incorrect", string(reply.Body), err)
	}
	q.probeErr = ErrQuotaUnavailable
	for _, operation := range []string{"write", "mkdir"} {
		in.Operation = operation
		in.Path = "new"
		if _, err := r.Files(ctx, in); !errors.Is(err, ErrQuotaUnavailable) {
			t.Fatal("quota outage accepted allocation", operation, err)
		}
	}
	calls := executor.calls
	for _, operation := range []string{"read", "delete"} {
		in.Operation = operation
		in.Path = "recovery"
		if _, err := r.Files(ctx, in); err != nil {
			t.Fatal("quota outage blocked recovery", operation, err)
		}
	}
	if executor.calls != calls+2 {
		t.Fatal("recovery did not reach UID helper")
	}
}
