package node

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeFileExecutor struct {
	calls   int
	home    string
	request FileRequest
	fn      func(context.Context) (FileReply, error)
}

func (f *fakeFileExecutor) Execute(ctx context.Context, req FileRequest, home string) (FileReply, error) {
	f.calls++
	f.home = home
	f.request = req
	if f.fn != nil {
		return f.fn(ctx)
	}
	return fileJSON(200, map[string]any{"area": req.Area, "path": req.Path, "data": []any{}}), nil
}
func validFileRequest() FileRequest {
	return FileRequest{Username: "alpha", Operation: "list", Area: "public_html"}
}
func requireFileError(t *testing.T, err error, status int, code string) {
	t.Helper()
	r := fileErrorReply(err)
	var v map[string]string
	if json.Unmarshal(r.Body, &v) != nil || r.Status != status || v["code"] != code {
		t.Fatalf("error %v produced %d %s; want %d/%s", err, r.Status, r.Body, status, code)
	}
}

func TestFileRequestPathsAndStrictDecode(t *testing.T) {
	for _, p := range []string{"/etc/passwd", "../private/secret", "a/../b", "a/./b", "a//b", "a/", "\\etc\\passwd", "a\x00b", "a\nb", strings.Repeat("a", 256), strings.Repeat("a/", 32) + "a", strings.Repeat("a", 1025)} {
		req := validFileRequest()
		req.Path = p
		requireFileError(t, validateFileRequest(req), 400, "invalid_path")
	}
	for _, p := range []string{"", "index.html", ".env", "nested/ファイル.txt", "app data/file name.txt"} {
		req := validFileRequest()
		req.Path = p
		if err := validateFileRequest(req); err != nil {
			t.Fatal(p, err)
		}
	}
	req := validFileRequest()
	req.Operation = "delete"
	requireFileError(t, validateFileRequest(req), 400, "invalid_path")
	req = validFileRequest()
	req.Area = "../private"
	requireFileError(t, validateFileRequest(req), 400, "invalid_path")
	req = validFileRequest()
	req.Operation = "chmod"
	requireFileError(t, validateFileRequest(req), 400, "invalid_request")
	for _, body := range []string{`{"username":"alpha","operation":"list","area":"app","path":"","root":"/etc"}`, `{"username":"alpha","operation":"list","area":"app","path":"","uid":0}`, `{"username":"alpha","operation":"list","area":"app","path":""} {}`, `null`} {
		_, err := decodeFileRequest(strings.NewReader(body))
		requireFileError(t, err, 400, "invalid_request")
	}
	_, err := decodeFileRequest(strings.NewReader(strings.Repeat(" ", MaxFileRPCBytes+1)))
	requireFileError(t, err, 413, "too_large")
	req = validFileRequest()
	req.Operation = "write"
	req.Path = "a"
	req.ContentBase64 = strings.Repeat("a", base64.StdEncoding.EncodedLen(MaxFileBytes)+1)
	requireFileError(t, validateFileRequest(req), 413, "too_large")
}

func TestFileRPCVerifiesOwnershipAndDeletionForReads(t *testing.T) {
	backend := newFakeBackend()
	r, root, _, _ := newTestReconciler(t, &fakeRunner{}, backend)
	req := validFileRequest()
	executor := &fakeFileExecutor{}
	r.cfg.Files = executor
	if _, err := r.Files(context.Background(), req); err == nil {
		t.Fatal("unowned account reached helper")
	}
	if executor.calls != 0 {
		t.Fatal("helper called for unowned account")
	}
	account := ApplyAccountRequest{Username: "alpha", Hostname: "alpha.example.test", CPUPercent: 100, MemoryBytes: 268435456, TasksMax: 64}
	if err := r.Apply(context.Background(), account); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Files(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	dir, _ := ManagedAccountDir(root, "alpha")
	if executor.calls != 1 || executor.home != dir || !reflect.DeepEqual(executor.request, req) {
		t.Fatal("wrong helper request/home")
	}
	backend.securityErr = ErrOwnershipViolation
	if _, err := r.Files(context.Background(), req); err == nil {
		t.Fatal("ignored unsafe ownership")
	}
	backend.securityErr = nil
	claim, _ := deletionClaimPath(root, "alpha")
	if err := os.WriteFile(claim, []byte("pending"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Files(context.Background(), req); err == nil {
		t.Fatal("pending deletion allowed file access")
	}
	if executor.calls != 1 {
		t.Fatal("ownership/deletion check ran after helper")
	}
}

func TestFileRPCSerializesWithLifecycleAndBoundsDeadline(t *testing.T) {
	backend := newFakeBackend()
	r, _, _, _ := newTestReconciler(t, &fakeRunner{}, backend)
	account := ApplyAccountRequest{Username: "alpha", Hostname: "alpha.example.test", CPUPercent: 100, MemoryBytes: 268435456, TasksMax: 64}
	if err := r.Apply(context.Background(), account); err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	r.cfg.Files = &fakeFileExecutor{fn: func(ctx context.Context) (FileReply, error) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > FileRPCTimeout {
			t.Error("helper deadline missing")
		}
		close(entered)
		<-release
		return fileJSON(200, map[string]string{"status": "created"}), nil
	}}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		if _, err := r.Files(context.Background(), validFileRequest()); err != nil {
			t.Error(err)
		}
	}()
	<-entered
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	err := r.Apply(ctx, account)
	cancel()
	if !errors.Is(err, ErrBusyTimeout) {
		t.Fatalf("lifecycle mutation raced file operation: %v", err)
	}
	close(release)
	wg.Wait()
}

func TestFileRPCShapeErrorsAndReplyBound(t *testing.T) {
	backend := newFakeBackend()
	r, _, _, _ := newTestReconciler(t, &fakeRunner{}, backend)
	account := ApplyAccountRequest{Username: "alpha", Hostname: "alpha.example.test", CPUPercent: 100, MemoryBytes: 268435456, TasksMax: 64}
	if err := r.Apply(context.Background(), account); err != nil {
		t.Fatal(err)
	}
	executor := &fakeFileExecutor{}
	r.cfg.Files = executor
	request := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		NewHandler(r).ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/files", strings.NewReader(body)))
		return w
	}
	good := `{"username":"alpha","operation":"list","area":"public_html","path":""}`
	w := request(good)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"area":"public_html"`) {
		t.Fatal(w.Code, w.Body.String())
	}
	w = request(strings.TrimSuffix(good, "}") + `,"gid":0}`)
	if w.Code != 400 || executor.calls != 1 {
		t.Fatal("untrusted credentials reached helper", w.Code)
	}
	executor.fn = func(context.Context) (FileReply, error) {
		return FileReply{}, errors.New("private /srv/path customer secret")
	}
	w = request(good)
	if w.Code != 500 || strings.Contains(w.Body.String(), "secret") || strings.Contains(w.Body.String(), "/srv") {
		t.Fatal("native error leaked", w.Body.String())
	}
	executor.fn = func(context.Context) (FileReply, error) {
		return FileReply{Status: 200, Body: json.RawMessage(`"` + strings.Repeat("x", MaxFileRPCBytes) + `"`)}, nil
	}
	w = request(good)
	if w.Code != 503 {
		t.Fatal("oversized reply accepted", w.Code)
	}
	// Marker and helper requests never accept credentials or filesystem roots.
	if strings.Contains(executor.home, filepath.Join("private", "..")) {
		t.Fatal("unexpected helper root")
	}
}

func TestCompressManyOwnershipAndQuotaPrecheck(t *testing.T) {
	backend := newFakeBackend()
	r, _, _, _ := newTestReconciler(t, &fakeRunner{}, backend)
	executor := &fakeFileExecutor{}
	r.cfg.Files = executor
	req := compressManyTestRequest()
	_, err := r.Files(context.Background(), req)
	requireFileError(t, err, 403, "forbidden")
	if executor.calls != 0 {
		t.Fatal("unowned batch reached helper")
	}
	account := quotaTestRequest()
	account.DiskBytes, account.Inodes = 0, 0
	if err := r.Apply(context.Background(), account); err != nil {
		t.Fatal(err)
	}
	q := &fakeQuotaManager{probeErr: ErrQuotaUnavailable}
	r.cfg.Quota = q
	_, err = r.Files(context.Background(), req)
	if !errors.Is(err, ErrQuotaUnavailable) || executor.calls != 0 {
		t.Fatal("batch bypassed quota precheck", err, executor.calls)
	}
	q.probeErr = nil
	if _, err = r.Files(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if executor.calls != 1 || !reflect.DeepEqual(executor.request, req) {
		t.Fatal("batch not forwarded intact")
	}
	backend.securityErr = ErrOwnershipViolation
	_, err = r.Files(context.Background(), req)
	requireFileError(t, err, 403, "forbidden")
	if executor.calls != 1 {
		t.Fatal("unsafe account reached helper")
	}
}
