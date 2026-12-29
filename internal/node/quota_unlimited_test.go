package node

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUnlimitedQuotaRequiresExplicitFlagAndBoundedInodes(t *testing.T) {
	for _, runtime := range []string{RuntimeStatic, RuntimePHP, RuntimeNode, RuntimeJava, RuntimeDotnet} {
		req := quotaTestRequest()
		req.DiskBytes, req.DiskUnlimited, req.Runtime = 0, true, runtime
		if runtime == RuntimeNode || runtime == RuntimeJava || runtime == RuntimeDotnet {
			req.NodePort = 20001
		}
		if err := ValidateApplyRequest(&req); err != nil {
			t.Fatalf("unlimited gated runtime %s: %v", runtime, err)
		}
	}
	for _, tc := range []struct {
		disk, inodes int64
		flag         bool
	}{
		{0, 128, false}, {8388608, 128, true}, {0, 0, true}, {0, 31, true}, {0, 1000001, true}, {-1, 128, true},
	} {
		r, _, _, _ := newTestReconciler(t, &fakeRunner{}, newFakeBackend())
		r.cfg.Quota = &fakeQuotaManager{}
		req := quotaTestRequest()
		req.DiskBytes, req.Inodes, req.DiskUnlimited = tc.disk, tc.inodes, tc.flag
		if err := r.Apply(t.Context(), req); !errors.Is(err, ErrInvalidInput) || r.cfg.Backend.(*fakeBackend).ensureCalls != 0 {
			t.Fatal("unsafe unlimited payload caused side effects", tc, err)
		}
	}
	// Legacy omitted/zero limits do not silently opt into unlimited enforcement.
	r, _, _, _ := newTestReconciler(t, &fakeRunner{}, newFakeBackend())
	req := quotaTestRequest()
	req.DiskBytes, req.Inodes = 0, 0
	if err := r.Apply(t.Context(), req); err != nil {
		t.Fatal("legacy unspecified/no-manager behavior changed", err)
	}
	r.cfg.Quota = &fakeQuotaManager{}
	if err := r.Apply(t.Context(), req); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("legacy unspecified request became unlimited with enabled manager", err)
	}
	bytes, _ := json.Marshal(req)
	if strings.Contains(string(bytes), "disk_unlimited") {
		t.Fatal("false optional flag changed legacy payload")
	}
}

func TestUnlimitedQuotaRecoversDiskButPreservesInodeAndExternalLocks(t *testing.T) {
	backend := newFakeBackend()
	r, _, nginx, _ := newTestReconciler(t, &fakeRunner{}, backend)
	q := &fakeQuotaManager{state: QuotaStatus{DiskUsedBytes: 16 * 1024 * 1024, InodesUsed: 4}}
	r.cfg.Quota = q
	req := quotaTestRequest()
	for _, tc := range []struct {
		disk           int64
		unlimited      bool
		inodeUse       int64
		external       bool
		wantOver, lock bool
	}{
		{8388608, false, 4, false, true, true},
		{0, true, 4, false, false, false},
		{8388608, false, 4, false, true, true},
		{0, true, 128, false, true, true},
		{0, true, 4, true, false, true},
		{0, true, 4, false, false, false},
	} {
		req.DiskBytes, req.DiskUnlimited, req.Suspended = tc.disk, tc.unlimited, tc.external
		q.state.InodesUsed = tc.inodeUse
		over, err := r.ApplyWithQuota(t.Context(), req)
		if err != nil || over == nil || *over != tc.wantOver || backend.suspended["hp_alpha"] != tc.lock || q.state.DiskLimitBytes != tc.disk || q.state.InodesLimit != 128 {
			t.Fatal("incorrect unlimited policy transition", tc, over, err, q.state)
		}
		raw, err := os.ReadFile(filepath.Join(nginx, "hosting-native-alpha.conf"))
		if err != nil || strings.Contains(string(raw), "return 503;") != tc.lock {
			t.Fatal("web suspension disagrees with quota policy", tc, err)
		}
	}
}

func TestUnlimitedQuotaFileAllocationsAndRecoveryAvoidZeroBudget(t *testing.T) {
	r, _, _, _ := newTestReconciler(t, &fakeRunner{}, newFakeBackend())
	q := &fakeQuotaManager{state: QuotaStatus{DiskUsedBytes: 16 * 1024 * 1024, InodesUsed: 4}}
	r.cfg.Quota = q
	req := quotaTestRequest()
	req.DiskBytes, req.DiskUnlimited = 0, true
	if err := r.Apply(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	executor := &fakeFileExecutor{fn: func(context.Context) (FileReply, error) {
		return fileJSON(200, map[string]any{"area": "tmp", "path": "", "data": []any{}, "limits": map[string]any{"max_account_bytes": MaxAccountFileBytes}}), nil
	}}
	r.cfg.Files = executor
	for _, operation := range []string{"write", "mkdir", "read", "delete"} {
		file := FileRequest{Username: "alpha", Operation: operation, Area: "tmp", Path: "recovery"}
		if operation == "write" {
			file.ContentBase64 = base64.StdEncoding.EncodeToString([]byte("bounded write"))
		}
		if _, err := r.Files(t.Context(), file); err != nil {
			t.Fatal("unlimited quota became a zero-byte allocation budget", operation, err)
		}
	}
	reply, err := r.Files(t.Context(), FileRequest{Username: "alpha", Operation: "list", Area: "tmp"})
	if err != nil || !strings.Contains(string(reply.Body), `"filesystem_quota":true`) || !strings.Contains(string(reply.Body), `"max_account_bytes":33554432`) {
		t.Fatal("technical I/O budget or enforcement marker lost", err, string(reply.Body))
	}
	q.probeErr = ErrQuotaUnavailable
	if _, err := r.Files(t.Context(), FileRequest{Username: "alpha", Operation: "delete", Area: "tmp", Path: "recovery"}); err != nil {
		t.Fatal("unlimited quota outage blocked recovery", err)
	}
}
