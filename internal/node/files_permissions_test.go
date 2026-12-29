package node

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestChmodMaintenanceWhileSuspendedAndQuotaUnavailable(t *testing.T) {
	r, _, _, _ := newTestReconciler(t, &fakeRunner{}, newFakeBackend())
	account := quotaTestRequest()
	account.DiskBytes, account.Inodes, account.Suspended = 0, 0, true
	if err := r.Apply(context.Background(), account); err != nil {
		t.Fatal(err)
	}
	executor := &fakeFileExecutor{}
	r.cfg.Files = executor
	q := &fakeQuotaManager{state: QuotaStatus{OverLimit: true}, probeErr: ErrQuotaUnavailable}
	r.cfg.Quota = q
	req := chmodTestRequest()
	if _, err := r.Files(context.Background(), req); err != nil {
		t.Fatal("maintenance chmod blocked", err)
	}
	if executor.calls != 1 || !reflect.DeepEqual(executor.request, req) || len(q.calls) != 0 {
		t.Fatal("chmod did not bypass allocation quota checks", executor.calls, q.calls)
	}
}

func chmodTestRequest() FileRequest {
	return FileRequest{Username: "alpha", Operation: "chmod", Area: "app", Path: "target", Mode: "0640", ExpectedVersion: strings.Repeat("a", 64)}
}

func TestChmodRequestValidation(t *testing.T) {
	for _, mode := range []string{"0000", "0001", "0644", "0755", "0777"} {
		req := chmodTestRequest()
		req.Mode = mode
		body, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := decodeFileRequest(strings.NewReader(string(body)))
		if err != nil || !reflect.DeepEqual(decoded, req) {
			t.Fatalf("mode %q: %+v, %v", mode, decoded, err)
		}
	}
	for _, mode := range []string{"", "644", "777", "0788", "1000", "1755", "2755", "4755", "7777", "00644", "0o644", " 0644", "0644\n", "-001"} {
		req := chmodTestRequest()
		req.Mode = mode
		requireFileError(t, validateFileRequest(req), 400, "invalid_request")
	}
	for name, mutate := range map[string]func(*FileRequest){
		"missing version":   func(r *FileRequest) { r.ExpectedVersion = "" },
		"short version":     func(r *FileRequest) { r.ExpectedVersion = "abc" },
		"uppercase version": func(r *FileRequest) { r.ExpectedVersion = strings.Repeat("A", 64) },
		"hash":              func(r *FileRequest) { r.ExpectedSHA256 = strings.Repeat("b", 64) },
		"content":           func(r *FileRequest) { r.ContentBase64 = "YQ==" },
		"destination":       func(r *FileRequest) { r.Destination = "other" },
	} {
		t.Run(name, func(t *testing.T) {
			req := chmodTestRequest()
			mutate(&req)
			requireFileError(t, validateFileRequest(req), 400, "invalid_request")
		})
	}
	for _, p := range []string{"", ".", "..", "../app", "/app", "a/../b"} {
		req := chmodTestRequest()
		req.Path = p
		requireFileError(t, validateFileRequest(req), 400, "invalid_path")
	}
	for _, op := range []string{"list", "read", "write", "mkdir", "delete", "rename", "move", "copy"} {
		req := chmodTestRequest()
		req.Operation = op
		req.ExpectedVersion = ""
		if op == "rename" || op == "move" || op == "copy" {
			req.ExpectedVersion = strings.Repeat("a", 64)
			req.Destination = "other"
		}
		requireFileError(t, validateFileRequest(req), 400, "invalid_request")
		req.Mode = ""
		if err := validateFileRequest(req); err != nil {
			t.Fatalf("control request for %s: %v", op, err)
		}
	}
}
