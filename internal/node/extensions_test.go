package node

import (
	"bytes"
	"context"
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

	"hostingnative/internal/extensions"
)

func extensionTestManifest() extensions.Manifest {
	return extensions.Manifest{ID: "demo-api", Name: "Demo", Version: "1.0.0", Description: "Declarative", Operations: []string{"list_accounts"}}
}
func extensionTestRoot(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "linux" || os.Geteuid() != 0 {
		t.Skip("requires Linux root")
	}
	p, e := os.MkdirTemp("/root", "hosting-extensions-test-")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { os.RemoveAll(p) })
	return p
}
func extensionTestCall(root, action string, q ExtensionRequest) (json.RawMessage, error) {
	b, _ := json.Marshal(q)
	return runExtension(context.Background(), root, action, b, q)
}
func extensionTestPlugin(t *testing.T, b []byte) extensions.Plugin {
	t.Helper()
	var out struct {
		Plugin extensions.Plugin `json:"plugin"`
	}
	if json.Unmarshal(b, &out) != nil || ValidateExtensionPlugin(out.Plugin) != nil {
		t.Fatal("invalid plugin", string(b))
	}
	return out.Plugin
}

func TestExtensionStrictInput(t *testing.T) {
	for _, s := range []string{`null`, `[]`, `{} {}`, `{"id":null}`, `{"id":"aaa","id":"bbb"}`, `{"ID":"aaa"}`, `{"target":"https://evil.test"}`, `{"manifest":{"id":"aaa","name":"x","version":"1.0.0","operations":["list_accounts"],"script":"x"}}`, `{"manifest":{"id":"aaa","id":"bbb"}}`} {
		var q ExtensionRequest
		if DecodeExtensionJSON([]byte(s), &q) == nil {
			t.Fatalf("accepted %s", s)
		}
	}
	var q ExtensionRequest
	if DecodeExtensionJSON([]byte(`{}`), &q) != nil {
		t.Fatal("empty list rejected")
	}
	m := extensionTestManifest()
	m.Operations = []string{"shell"}
	q = ExtensionRequest{OperationID: "extop_" + strings.Repeat("a", 24), ID: m.ID, Manifest: &m, Confirmation: m.ID}
	if _, e := extensionTestCall("unused", "install", q); !errors.Is(e, ErrInvalidInput) {
		t.Fatal(e)
	}
	now := time.Now().UTC()
	p := extensions.Plugin{Manifest: extensionTestManifest(), CreatedAt: now, UpdatedAt: now}
	p.Version = extensionVersion(p)
	if ValidateExtensionPlugin(p) != nil {
		t.Fatal("invalid hash")
	}
	p.Enabled = true
	if ValidateExtensionPlugin(p) == nil {
		t.Fatal("revision did not bind enabled")
	}
}

func TestExtensionLifecycleReplayCAS(t *testing.T) {
	root := extensionTestRoot(t)
	m := extensionTestManifest()
	q := ExtensionRequest{OperationID: "extop_" + strings.Repeat("a", 24), ID: m.ID, Manifest: &m, Confirmation: m.ID}
	first, e := extensionTestCall(root, "install", q)
	if e != nil {
		t.Fatal(e)
	}
	p := extensionTestPlugin(t, first)
	if p.Enabled {
		t.Fatal("default enabled")
	}
	again, e := extensionTestCall(root, "install", q)
	if e != nil || !bytes.Equal(first, again) {
		t.Fatal("replay changed", e)
	}
	raw, _ := json.Marshal(q)
	raw = append(raw, ' ')
	if _, e = runExtension(context.Background(), root, "install", raw, q); !errors.Is(e, errExtensionConflict) {
		t.Fatal("nonexact replay accepted", e)
	}
	on := true
	q = ExtensionRequest{OperationID: "extop_" + strings.Repeat("b", 24), ID: m.ID, Enabled: &on, ExpectedVersion: p.Version, Confirmation: m.ID}
	updated, e := extensionTestCall(root, "update", q)
	if e != nil {
		t.Fatal(e)
	}
	enabled := extensionTestPlugin(t, updated)
	if !enabled.Enabled || enabled.Version == p.Version {
		t.Fatal("CAS revision unchanged")
	}
	q.OperationID = "extop_" + strings.Repeat("c", 24)
	if _, e = extensionTestCall(root, "update", q); !errors.Is(e, errExtensionConflict) {
		t.Fatal("stale update accepted", e)
	}
	del := ExtensionRequest{OperationID: "extop_" + strings.Repeat("d", 24), ID: m.ID, ExpectedVersion: enabled.Version, Confirmation: m.ID}
	if _, e = extensionTestCall(root, "delete", del); !errors.Is(e, errExtensionConflict) {
		t.Fatal("enabled delete", e)
	}
	off := false
	q.Enabled = &off
	q.ExpectedVersion = enabled.Version
	disabledRaw, e := extensionTestCall(root, "update", q)
	if e != nil {
		t.Fatal(e)
	}
	disabled := extensionTestPlugin(t, disabledRaw)
	del.ExpectedVersion = disabled.Version
	deleted, e := extensionTestCall(root, "delete", del)
	if e != nil || string(deleted) != `{"id":"demo-api","status":"absent"}` {
		t.Fatal(string(deleted), e)
	}
	again, e = extensionTestCall(root, "install", ExtensionRequest{OperationID: "extop_" + strings.Repeat("a", 24), ID: m.ID, Manifest: &m, Confirmation: m.ID})
	if e != nil || !bytes.Equal(first, again) {
		t.Fatal("historical replay changed", e)
	}
	listed, e := extensionTestCall(root, "list", ExtensionRequest{})
	if e != nil || !bytes.Contains(listed, []byte(`"data":[]`)) {
		t.Fatal(string(listed), e)
	}
}

func TestExtensionStorageGuards(t *testing.T) {
	for _, kind := range []string{"unmanaged", "partial", "symlink", "hardlink", "public", "owner", "journal", "receipt", "foreign-owner", "root-mode", "orphan"} {
		t.Run(kind, func(t *testing.T) {
			root := extensionTestRoot(t)
			if kind == "unmanaged" {
				os.WriteFile(filepath.Join(root, "foreign"), []byte("keep"), 0600)
			} else {
				if _, e := extensionTestCall(root, "list", ExtensionRequest{}); e != nil {
					t.Fatal(e)
				}
				p := filepath.Join(root, "catalog.json")
				switch kind {
				case "partial":
					os.Remove(p)
				case "symlink":
					outside := filepath.Join(extensionTestRoot(t), "catalog.json")
					if e := os.Rename(p, outside); e != nil {
						t.Fatal(e)
					}
					if e := os.Symlink(outside, p); e != nil {
						t.Fatal(e)
					}
				case "hardlink":
					if e := os.Link(p, filepath.Join(extensionTestRoot(t), "catalog.json")); e != nil {
						t.Fatal(e)
					}
				case "public":
					os.Chmod(p, 0644)
				case "owner":
					os.WriteFile(p, []byte(`{"owner":"foreign","plugins":{},"history":{}}`), 0600)
				case "journal":
					os.WriteFile(p, []byte(`{"owner":"`+extensionOwner+`","plugins":{},"history":{"extop_aaaaaaaaaaaaaaaaaaaaaaaa":{"fingerprint":"bad","result":{}}}}`), 0600)
				case "receipt":
					os.WriteFile(p, []byte(`{"owner":"`+extensionOwner+`","plugins":{},"history":{"extop_aaaaaaaaaaaaaaaaaaaaaaaa":{"fingerprint":"`+strings.Repeat("a", 64)+`","result":{"id":"demo-api","status":"ready"}}}}`), 0600)
				case "foreign-owner":
					if e := os.Chown(p, 65534, 65534); e != nil {
						t.Fatal(e)
					}
				case "root-mode":
					if e := os.Chmod(root, 0755); e != nil {
						t.Fatal(e)
					}
				case "orphan":
					os.WriteFile(filepath.Join(root, ".ledger-orphan"), []byte("uncertain"), 0600)
				}
			}
			if _, e := extensionTestCall(root, "list", ExtensionRequest{}); e == nil {
				t.Fatal("unsafe registry accepted")
			}
		})
	}
	root := extensionTestRoot(t)
	if _, e := extensionTestCall(root, "list", ExtensionRequest{}); e != nil {
		t.Fatal(e)
	}
	unlock, e := extensionLock(context.Background(), filepath.Join(root, "lock"))
	if e != nil {
		t.Fatal(e)
	}
	defer unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	if _, e := runExtension(ctx, root, "list", []byte(`{}`), ExtensionRequest{}); !errors.Is(e, context.DeadlineExceeded) {
		t.Fatal("lock did not respect context", e)
	}
}

func TestExtensionCapacity(t *testing.T) {
	root := extensionTestRoot(t)
	for i := 0; i < 20; i++ {
		m := extensionTestManifest()
		m.ID = fmt.Sprintf("demo-%02d", i)
		q := ExtensionRequest{OperationID: fmt.Sprintf("extop_%024x", i), ID: m.ID, Manifest: &m, Confirmation: m.ID}
		if _, e := extensionTestCall(root, "install", q); e != nil {
			t.Fatal(e)
		}
	}
	m := extensionTestManifest()
	q := ExtensionRequest{OperationID: "extop_" + strings.Repeat("f", 24), ID: m.ID, Manifest: &m, Confirmation: m.ID}
	if _, e := extensionTestCall(root, "install", q); !errors.Is(e, errExtensionConflict) {
		t.Fatal("plugin cap", e)
	}
	s, e := extensionLoad(root)
	if e != nil {
		t.Fatal(e)
	}
	for len(s.History) < 1024 {
		id := fmt.Sprintf("extop_%024x", len(s.History))
		s.History[id] = extensionReceipt{strings.Repeat("a", 64), json.RawMessage(`{"id":"demo-api","status":"absent"}`)}
	}
	if e = extensionSave(root, s); e != nil {
		t.Fatal(e)
	}
	on := true
	p := s.Plugins["demo-00"]
	q = ExtensionRequest{OperationID: "extop_" + strings.Repeat("f", 24), ID: p.Manifest.ID, ExpectedVersion: p.Version, Enabled: &on, Confirmation: p.Manifest.ID}
	if _, e = extensionTestCall(root, "update", q); !errors.Is(e, errExtensionConflict) {
		t.Fatal("history cap", e)
	}
}

func TestExtensionNativeRoutesBounds(t *testing.T) {
	mux := http.NewServeMux()
	registerExtensionRoutes(mux, "unused")
	for _, body := range []string{strings.Repeat(" ", 16385), `{"script":"run"}`, `{"enabled":null}`} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/v1/extensions/install", strings.NewReader(body))
		mux.ServeHTTP(w, r)
		if w.Code != 400 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}
