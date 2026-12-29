package node

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func aliasRequest() ApplyAccountRequest {
	return ApplyAccountRequest{Username: "alpha", Hostname: "Alpha.Example.Test", Aliases: []string{"Z.example.test", "WWW.example.test"}, CPUPercent: 100, MemoryBytes: MinMemoryBytes, TasksMax: 64}
}

func TestAliasConflictWarningRollsBackBeforeReload(t *testing.T) {
	dir := t.TempDir()
	filename, err := NginxVhostPath(dir, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filename, []byte("previous config"), 0640); err != nil {
		t.Fatal(err)
	}
	_, priorMode, _, err := SnapshotFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	runner := &fakeRunner{onRun: func(_ context.Context, name string, args ...string) ([]byte, int, error) {
		if name == "nginx" {
			return []byte(`nginx: [warn] conflicting server name "alias.example.test" on 0.0.0.0:80, ignored`), 0, nil
		}
		t.Fatal("must not reload a conflicting vhost", name, args)
		return nil, 1, errors.New("unexpected command")
	}}
	m := NginxManager{Dir: dir, Runner: runner}
	err = m.ApplyRuntimeVhost(t.Context(), NginxVhostSpec{Username: "alpha", Hostname: "alpha.example.test", Aliases: []string{"alias.example.test"}, PublicHTMLDir: "/srv/hosting-native/accounts/alpha/public_html", Runtime: RuntimeStatic})
	if err == nil {
		t.Fatal("accepted ignored server_name")
	}
	data, mode, exists, err := SnapshotFile(filename)
	if err != nil || !exists || string(data) != "previous config" || mode.Perm() != priorMode.Perm() {
		t.Fatal("rollback failed", string(data), mode, err)
	}
}

func invalidAliasSets() [][]string {
	sets := [][]string{{"WWW.example.test", "www.example.test"}, {"ALPHA.EXAMPLE.TEST"}}
	for _, host := range []string{"", " www.example.test", "www.example.test ", "*.example.test", "127.0.0.1", "[::1]", "example.test:80", "https://example.test", "example.test.", "a_b.example.test", "a..example.test", "-a.example.test", "a-.example.test", "example.123", "example.test/path", `example.test\evil`, "example.test;id", "example.test\nserver{}", "ex ample.test", "é.example.test", "a\texample.test", "$(id).example.test", strings.Repeat("a", 64) + ".test", strings.Repeat("a.", 126) + "test"} {
		sets = append(sets, []string{host})
	}
	tooMany := make([]string, 21)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("alias%d.example.test", i)
	}
	return append(sets, tooMany)
}

func TestAliasesNormalizeAndJSONCompatibility(t *testing.T) {
	req := aliasRequest()
	input := req.Aliases
	original := slices.Clone(input)
	if err := ValidateApplyRequest(&req); err != nil {
		t.Fatal(err)
	}
	if req.Hostname != "alpha.example.test" || !slices.Equal(req.Aliases, []string{"www.example.test", "z.example.test"}) {
		t.Fatal(req)
	}
	if !slices.Equal(input, original) {
		t.Fatal("normalization mutated caller's aliases")
	}
	for _, aliases := range [][]string{nil, {}, {"xn--bcher-kva.example"}} {
		req = aliasRequest()
		req.Aliases = aliases
		if err := ValidateApplyRequest(&req); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		if len(aliases) == 0 && strings.Contains(string(raw), `"aliases"`) {
			t.Fatal("empty aliases must preserve legacy payload", string(raw))
		}
		var decoded ApplyAccountRequest
		if err := json.Unmarshal(raw, &decoded); err != nil || !slices.Equal(req.Aliases, decoded.Aliases) {
			t.Fatal("alias JSON roundtrip", err)
		}
	}
	req = aliasRequest()
	req.Aliases = make([]string, 20)
	for i := range req.Aliases {
		req.Aliases[i] = fmt.Sprintf("alias%d.example.test", i)
	}
	if err := ValidateApplyRequest(&req); err != nil || len(req.Aliases) != 20 {
		t.Fatal("20 aliases plus primary must be accepted", err)
	}
}

func TestAliasesInvalidBeforeAnySideEffects(t *testing.T) {
	for i, aliases := range invalidAliasSets() {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			for _, suspended := range []bool{false, true} {
				runner, backend := &fakeRunner{}, newFakeBackend()
				r, root, nginxDir, systemdDir := newTestReconciler(t, runner, backend)
				q := &fakeQuotaManager{}
				r.cfg.Quota = q
				req := quotaTestRequest()
				req.Aliases, req.Suspended = aliases, suspended
				if err := r.Apply(t.Context(), req); !errors.Is(err, ErrInvalidInput) {
					t.Fatalf("accepted %q: %v", aliases, err)
				}
				if len(q.calls) != 0 || len(runner.recorded()) != 0 || backend.ensureCalls != 0 || backend.lockdownCalls != 0 {
					t.Fatal("invalid aliases caused side effects")
				}
				for _, path := range []string{root, nginxDir, systemdDir, r.cfg.RuntimeConfigRoot, r.cfg.RuntimeRunRoot} {
					if _, err := os.Stat(path); !os.IsNotExist(err) {
						t.Fatalf("invalid aliases created %s: %v", path, err)
					}
				}
			}
		})
	}
}

func TestAliasesRenderAllRuntimesAndSuspension(t *testing.T) {
	for _, runtimeID := range []string{RuntimeStatic, RuntimePHP, RuntimeNode, RuntimeJava, RuntimeDotnet} {
		for _, suspended := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%t", runtimeID, suspended), func(t *testing.T) {
				spec := NginxVhostSpec{Username: "alpha", Hostname: "Alpha.Example.Test", Aliases: aliasRequest().Aliases, Runtime: runtimeID, Suspended: suspended, PublicHTMLDir: t.TempDir(), PHPSocketPath: filepath.Join(t.TempDir(), "php.sock"), NodePort: 20001}
				raw, err := RenderNginxVhost(spec)
				if err != nil {
					t.Fatal(err)
				}
				if strings.Count(raw, "server_name ") != 1 || !strings.Contains(raw, "server_name alpha.example.test www.example.test z.example.test;") || strings.Count(raw, "server {") != 1 {
					t.Fatal(raw)
				}
				if suspended && (!strings.Contains(raw, "return 503;") || strings.Contains(raw, "proxy_pass") || strings.Contains(raw, "fastcgi_pass") || strings.Contains(raw, "root ")) {
					t.Fatal("suspended alias can reach runtime", raw)
				}
				spec.Aliases = nil
				legacy, err := RenderNginxVhost(spec)
				if err != nil || strings.Replace(raw, "alpha.example.test www.example.test z.example.test", "alpha.example.test", 1) != legacy {
					t.Fatal("aliases changed runtime behavior", err)
				}
				for _, invalid := range invalidAliasSets() {
					spec.Aliases = invalid
					if _, err := RenderNginxVhost(spec); !errors.Is(err, ErrInvalidInput) {
						t.Fatalf("renderer accepted %q: %v", invalid, err)
					}
				}
			})
		}
	}
}

func assertAliasVhost(t *testing.T, dir string, aliases bool, suspended bool) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "hosting-native-alpha.conf"))
	if err != nil {
		t.Fatal(err)
	}
	names := "server_name alpha.example.test;"
	if aliases {
		names = "server_name alpha.example.test www.example.test z.example.test;"
	}
	if !strings.Contains(string(raw), names) || strings.Contains(string(raw), "return 503;") != suspended {
		t.Fatalf("unexpected alias/state config:\n%s", raw)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "hosting-native-alpha.conf" {
		t.Fatal("aliases must use a single username-based vhost", entries, err)
	}
}

func TestAliasesReconcileSwitchSuspendRemoveAndDelete(t *testing.T) {
	backend := newFakeBackend()
	r, root, nginxDir, _ := newTestReconciler(t, &fakeRunner{}, backend)
	r.cfg.Backend = managedTestBackend{backend}
	r.runtime.Backend = r.cfg.Backend
	req := aliasRequest()
	if err := r.Apply(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	markerPath := filepath.Join(root, req.Username, OwnershipMarkerFile)
	marker, err := os.ReadFile(markerPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, runtimeID := range []string{RuntimeStatic, RuntimePHP, RuntimeNode, RuntimeJava, RuntimeDotnet, RuntimeStatic} {
		req.Runtime, req.NodePort = runtimeID, 0
		if runtimeID == RuntimeNode || runtimeID == RuntimeJava || runtimeID == RuntimeDotnet {
			req.NodePort = 20001
			if err := os.WriteFile(filepath.Join(root, req.Username, "app", defaultTCPEntrypoint(runtimeID)), []byte("customer artifact"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		for _, suspended := range []bool{false, true, false} {
			req.Suspended = suspended
			if err := r.Apply(t.Context(), req); err != nil {
				t.Fatal(runtimeID, suspended, err)
			}
			assertAliasVhost(t, nginxDir, true, suspended)
		}
	}
	req.Aliases = nil
	if err := r.Apply(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	assertAliasVhost(t, nginxDir, false, false)
	after, err := os.ReadFile(markerPath)
	if err != nil || string(marker) != string(after) {
		t.Fatal("aliases changed primary ownership marker", err)
	}
	req.Aliases = aliasRequest().Aliases
	if err := r.Apply(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	if err := r.Delete(t.Context(), DeleteAccountRequest{Username: req.Username}); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(nginxDir)
	if err != nil || len(entries) != 0 {
		t.Fatal("delete retained alias routing", entries, err)
	}
}

func TestAliasesSuspensionFailurePaths(t *testing.T) {
	for _, reason := range []string{"quota_error", "quota_disk", "quota_inodes", "ensure_error", "quota_ensure_error", "marker_error", "legacy_quota_unavailable", "runtime_stop_error"} {
		t.Run(reason, func(t *testing.T) {
			backend, runner := newFakeBackend(), &fakeRunner{}
			r, root, nginxDir, _ := newTestReconciler(t, runner, backend)
			req := aliasRequest()
			if err := r.Apply(t.Context(), req); err != nil {
				t.Fatal(err)
			}
			q := &fakeQuotaManager{}
			failure := errors.New("injected failure")
			wantErr := false
			if strings.HasPrefix(reason, "quota_") || reason == "marker_error" {
				r.cfg.Quota = q
				req.DiskBytes, req.Inodes = 8*1024*1024, 128
			}
			switch reason {
			case "quota_error":
				q.probeErr, q.applyErr, wantErr = ErrQuotaUnavailable, failure, true
			case "quota_disk":
				q.state.DiskUsedBytes = req.DiskBytes
			case "quota_inodes":
				q.state.InodesUsed = req.Inodes
			case "ensure_error", "quota_ensure_error":
				backend.ensureErr, wantErr = failure, true
				req.Suspended = reason == "ensure_error"
			case "marker_error":
				q.onApply = func() {
					if err := os.Remove(filepath.Join(root, req.Username, OwnershipMarkerFile)); err != nil {
						t.Fatal(err)
					}
				}
				wantErr = true
			case "legacy_quota_unavailable":
				req.DiskBytes, req.Inodes, req.Suspended, wantErr = 8*1024*1024, 128, true, true
			case "runtime_stop_error":
				req.Suspended, wantErr = true, true
				runner.onRun = func(_ context.Context, name string, args ...string) ([]byte, int, error) {
					if name == "systemctl" && slices.Equal(args, []string{"stop", SystemdAppServiceName(req.Username)}) {
						return nil, 1, failure
					}
					return nil, 0, nil
				}
			}
			if err := r.Apply(t.Context(), req); (err != nil) != wantErr {
				t.Fatalf("error=%v, wantErr=%t", err, wantErr)
			}
			assertAliasVhost(t, nginxDir, true, true)
		})
	}
}

func TestAliasesNginxRollback(t *testing.T) {
	for _, operation := range []string{"add", "remove_alias", "suspend", "delete", "new"} {
		for _, failureAt := range []string{"validate", "reload"} {
			t.Run(operation+"/"+failureAt, func(t *testing.T) {
				backend, runner := newFakeBackend(), &fakeRunner{}
				r, root, nginxDir, systemdDir := newTestReconciler(t, runner, backend)
				req := aliasRequest()
				req.Runtime = RuntimePHP
				if operation != "new" {
					if err := r.Apply(t.Context(), req); err != nil {
						t.Fatal(err)
					}
				}
				paths := []string{filepath.Join(nginxDir, "hosting-native-alpha.conf"), filepath.Join(systemdDir, SystemdAppServiceName(req.Username)), filepath.Join(r.cfg.RuntimeConfigRoot, req.Username, "php-fpm.conf"), filepath.Join(root, req.Username, "public_html", "index.php")}
				type snapshot struct {
					data   []byte
					mode   os.FileMode
					exists bool
				}
				before := make([]snapshot, len(paths))
				for i, path := range paths {
					data, mode, exists, err := SnapshotFile(path)
					if err != nil {
						t.Fatal(err)
					}
					if operation != "new" && !exists {
						t.Fatalf("rollback fixture missing %s", path)
					}
					before[i] = snapshot{data, mode, exists}
				}
				if operation == "add" {
					req.Aliases = append(req.Aliases, "new.example.test")
				}
				if operation == "remove_alias" {
					req.Aliases = nil
				}
				if operation == "suspend" {
					req.Suspended = true
				}
				validationCalls, reloadCalls := 0, 0
				runner.onRun = func(_ context.Context, name string, args ...string) ([]byte, int, error) {
					if name == "nginx" && slices.Equal(args, []string{"-t"}) {
						validationCalls++
						if failureAt == "validate" {
							return nil, 1, errors.New("invalid nginx config")
						}
					}
					if name == "systemctl" && slices.Equal(args, []string{"reload", "nginx"}) {
						reloadCalls++
						return nil, 1, errors.New("nginx reload failed")
					}
					return nil, 0, nil
				}
				var err error
				if operation == "delete" {
					err = r.Delete(t.Context(), DeleteAccountRequest{Username: req.Username})
				} else {
					err = r.Apply(t.Context(), req)
				}
				if err == nil {
					t.Fatal("nginx failure was hidden")
				}
				if validationCalls != 1 || (failureAt == "validate" && reloadCalls != 0) || (failureAt == "reload" && reloadCalls != 1) {
					t.Fatal("incorrect validation/reload order", validationCalls, reloadCalls)
				}
				for i, path := range paths {
					if operation == "new" && i > 0 {
						continue
					}
					data, mode, exists, err := SnapshotFile(path)
					if err != nil || !reflect.DeepEqual(snapshot{data, mode, exists}, before[i]) {
						t.Fatalf("rollback changed %s: %v", path, err)
					}
				}
			})
		}
	}
}
