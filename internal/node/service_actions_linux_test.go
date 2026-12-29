package node

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Opt-in root acceptance uses only a newly created transient fixture service.
// The production allowlist remains fixed; the injected runner asserts the
// resolved production argv before substituting the fixture's unit name.
func TestServiceNativeFixtureLifecycle(t *testing.T) {
	if os.Getenv("NODE_SERVICE_NATIVE_TEST") != "1" {
		t.Skip("opt-in systemd fixture")
	}
	if os.Geteuid() != 0 {
		t.Fatal("native fixture requires root")
	}
	f, err := os.CreateTemp("/run/systemd/system", "hp-service-test-*.service")
	if err != nil {
		t.Fatal(err)
	}
	unit := filepath.Base(f.Name())
	path := f.Name()
	_, err = f.WriteString("[Unit]\nDescription=Hosting Native isolated service acceptance\n[Service]\nType=simple\nExecStart=/usr/bin/sleep infinity\n")
	f.Close()
	if err != nil {
		os.Remove(path)
		t.Fatal(err)
	}
	ctl := func(args ...string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return exec.CommandContext(ctx, "/usr/bin/systemctl", args...).Run()
	}
	t.Cleanup(func() { _ = ctl("stop", unit); _ = os.Remove(path); _ = ctl("daemon-reload") })
	if err = ctl("daemon-reload"); err != nil {
		t.Fatal(err)
	}
	c := &serviceController{root: filepath.Join(t.TempDir(), "journal"), run: func(ctx context.Context, args ...string) error {
		if len(args) != 3 || args[0] != "--no-ask-password" || args[2] != "mariadb.service" {
			t.Fatalf("unexpected managed argv %v", args)
		}
		return exec.CommandContext(ctx, "/usr/bin/systemctl", args[0], args[1], unit).Run()
	}}
	for i, action := range []string{"start", "restart", "stop"} {
		body := fmt.Sprintf(`{"id":"srv_%024x","service":"mariadb","action":"%s"}`, i+1, action)
		w := httptest.NewRecorder()
		c.serve(w, httptest.NewRequest("POST", "/", strings.NewReader(body)))
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"succeeded"`) {
			t.Fatal(w.Code, w.Body.String())
		}
		active := ctl("is-active", "--quiet", unit) == nil
		if active != (action != "stop") {
			t.Fatal("native service state differs", action, active)
		}
	}
}

func TestServiceActionDurableReplay(t *testing.T) {
	root := filepath.Join(t.TempDir(), "journal")
	calls := 0
	c := &serviceController{root: root, run: func(_ context.Context, args ...string) error {
		calls++
		if strings.Join(args, " ") != "--no-ask-password reload nginx.service" {
			t.Fatalf("unsafe command %v", args)
		}
		return nil
	}}
	body := `{"id":"srv_0123456789abcdef01234567","service":"nginx","action":"reload"}`
	for i := 0; i < 2; i++ {
		w := httptest.NewRecorder()
		c.serve(w, httptest.NewRequest("POST", "/", strings.NewReader(body)))
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"succeeded"`) {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	// A new controller process reads the persisted response without executing again.
	restarted := &serviceController{root: root, run: func(context.Context, ...string) error { t.Fatal("reexecuted"); return nil }}
	w := httptest.NewRecorder()
	restarted.serve(w, httptest.NewRequest("POST", "/", strings.NewReader(body)))
	if w.Code != 200 || calls != 1 {
		t.Fatal(w.Code, calls)
	}
	w = httptest.NewRecorder()
	restarted.serve(w, httptest.NewRequest("POST", "/", strings.NewReader(strings.ReplaceAll(strings.ReplaceAll(body, "reload", "restart"), "nginx", "mariadb"))))
	if w.Code != 409 {
		t.Fatal(w.Code)
	}
}

func TestServiceActionCrashIsUncertain(t *testing.T) {
	root := filepath.Join(t.TempDir(), "journal")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	in := serviceActionRequest{ID: "srv_0123456789abcdef01234567", Service: "nginx", Action: "reload"}
	raw, _ := json.Marshal(serviceActionResult{serviceActionRequest: in, Status: "running"})
	if err := os.WriteFile(filepath.Join(root, in.ID+".json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	c := &serviceController{root: root, run: func(context.Context, ...string) error { t.Fatal("reexecuted interrupted command"); return nil }}
	body, _ := json.Marshal(in)
	w := httptest.NewRecorder()
	c.serve(w, httptest.NewRequest("POST", "/", strings.NewReader(string(body))))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"uncertain"`) {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestServiceActionAllowlistAndSecretErrors(t *testing.T) {
	calls := 0
	c := &serviceController{root: filepath.Join(t.TempDir(), "journal"), run: func(context.Context, ...string) error { calls++; return errors.New("PASSWORD=secretvalue") }}
	for _, body := range []string{
		`{"id":"../escape","service":"nginx","action":"restart"}`,
		`{"id":"srv_0123456789abcdef01234567","service":"hosting-panel","action":"restart"}`,
		`{"id":"srv_0123456789abcdef01234567","service":"nginx;id","action":"restart"}`,
		`{"id":"srv_0123456789abcdef01234567","service":"nginx","action":"enable"}`,
		`{"id":"srv_0123456789abcdef01234567","service":"nginx","action":"reload","argv":[]}`,
	} {
		w := httptest.NewRecorder()
		c.serve(w, httptest.NewRequest("POST", "/", strings.NewReader(body)))
		if w.Code != 400 {
			t.Fatal(w.Code, body)
		}
	}
	if calls != 0 {
		t.Fatal("invalid request executed")
	}
	w := httptest.NewRecorder()
	c.serve(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"id":"srv_0123456789abcdef01234567","service":"mariadb","action":"restart"}`)))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"failed"`) || strings.Contains(w.Body.String(), "secretvalue") {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestServiceActionRejectsUnsafeJournalRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "journal")
	if err := os.Mkdir(root, 0755); err != nil {
		t.Fatal(err)
	}
	c := &serviceController{root: root, run: func(context.Context, ...string) error { t.Fatal("unsafe root executed"); return nil }}
	w := httptest.NewRecorder()
	c.serve(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"id":"srv_0123456789abcdef01234567","service":"nginx","action":"reload"}`)))
	if w.Code != 503 {
		t.Fatal(w.Code)
	}
}
