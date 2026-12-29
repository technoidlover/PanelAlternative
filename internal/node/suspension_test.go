package node

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type suspensionDatabaseEngine struct {
	DatabaseEngine
	onRole func(bool) error
}

func (e *suspensionDatabaseEngine) EnsureRole(ctx context.Context, user string, suspended bool, owned []string) error {
	if e.onRole != nil {
		if err := e.onRole(suspended); err != nil {
			return err
		}
	}
	return e.DatabaseEngine.EnsureRole(ctx, user, suspended, owned)
}

func TestSuspensionAttemptsBothDatabaseEnginesDuringOutage(t *testing.T) {
	manager, _, pg, maria := databaseTestManager()
	pgSpec := databaseTestSpec("postgresql", "app")
	mariaSpec := databaseTestSpec("mariadb", "app")
	mariaSpec.ID = "db_" + strings.Repeat("b", 24)
	if err := manager.Apply(t.Context(), "alpha", []DatabaseSpec{pgSpec, mariaSpec}, false); err != nil {
		t.Fatal(err)
	}
	failure := errors.New("postgresql unavailable")
	manager.Engines["postgresql"] = &suspensionDatabaseEngine{DatabaseEngine: pg, onRole: func(bool) error { return failure }}
	if err := manager.Apply(t.Context(), "alpha", nil, true); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if !maria.locked["hp_alpha"] {
		t.Fatal("PostgreSQL outage prevented locking MariaDB")
	}
}

func TestSuspensionLocksWebAndRuntimeBeforeDatabaseFailure(t *testing.T) {
	for _, runtimeID := range []string{RuntimeStatic, RuntimePHP, RuntimeNode} {
		t.Run(runtimeID, func(t *testing.T) {
			ctx := context.Background()
			backend := newFakeBackend()
			runner := &fakeRunner{}
			r, root, nginxDir, _ := newTestReconciler(t, runner, backend)
			manager, store, pg, _ := databaseTestManager()
			engine := &suspensionDatabaseEngine{DatabaseEngine: pg}
			manager.Engines["postgresql"] = engine
			r.cfg.Databases = manager
			req := ApplyAccountRequest{Username: "alpha", Hostname: "alpha.example.test", CPUPercent: 100, MemoryBytes: 268435456, TasksMax: 64, Runtime: runtimeID, Databases: []DatabaseSpec{databaseTestSpec("postgresql", "app")}}
			if runtimeID == RuntimeNode {
				req.NodePort = 20001
			}
			if err := r.Apply(ctx, req); err != nil {
				t.Fatal(err)
			}
			accountDir, _ := ManagedAccountDir(root, req.Username)
			unitPath, _ := SystemdAppServicePath(r.cfg.SystemdDir, req.Username)
			configDir, _ := RuntimeConfigDir(r.cfg.RuntimeConfigRoot, req.Username)
			fpmPath := filepath.Join(configDir, "php-fpm.conf")
			beforeUnit, _ := os.ReadFile(unitPath)
			beforeFPM, _ := os.ReadFile(fpmPath)
			if runtimeID == RuntimeNode {
				if err := os.Remove(filepath.Join(accountDir, "app", DefaultNodeEntrypoint)); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(accountDir, "app", "customer.txt"), []byte("keep customer content"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			contentCalls, socketCalls := backend.runtimeContentCalls, backend.phpSocketAccessCalls
			backend.nodeInstalled = false
			backend.phpInstalled = false
			stopped, disabled, reloaded, sliceStopped := false, false, false, false
			runtimeUnit := SystemdAppServiceName(req.Username)
			runner.onRun = func(_ context.Context, name string, args ...string) ([]byte, int, error) {
				if name == "systemctl" {
					if reflect.DeepEqual(args, []string{"stop", runtimeUnit}) {
						stopped = true
					}
					if reflect.DeepEqual(args, []string{"disable", "--now", runtimeUnit}) {
						disabled = true
					}
					if reflect.DeepEqual(args, []string{"stop", SystemdSliceName(req.Username)}) {
						sliceStopped = true
					}
					if reflect.DeepEqual(args, []string{"reload", "nginx"}) {
						raw, err := os.ReadFile(filepath.Join(nginxDir, "hosting-native-alpha.conf"))
						if err != nil {
							t.Fatal(err)
						}
						reloaded = strings.Contains(string(raw), "return 503;") && strings.Contains(string(raw), "X-Hosting-Native-State suspended always")
					}
					if len(args) > 0 && (args[0] == "start" || args[0] == "enable") {
						t.Fatalf("suspension started a service: %v", args)
					}
				}
				return nil, 0, nil
			}
			dbFailure := errors.New("database service unavailable")
			reachedDatabase := false
			engine.onRole = func(suspended bool) error {
				reachedDatabase = true
				if !suspended || !stopped || !disabled || !reloaded || !sliceStopped || !backend.suspended["hp_alpha"] {
					t.Fatalf("database reached before local suspension: suspended=%v stop=%v disable=%v web=%v slice=%v", suspended, stopped, disabled, reloaded, sliceStopped)
				}
				return dbFailure
			}
			req.Suspended = true
			// Omission still reconciles the external manifest, including suspension.
			req.Databases = nil
			if err := r.Apply(ctx, req); !errors.Is(err, dbFailure) {
				t.Fatalf("database failure must remain a job error: %v", err)
			}
			if !reachedDatabase {
				t.Fatal("suspension was blocked by missing runtime/content")
			}
			if backend.runtimeContentCalls != contentCalls || backend.phpSocketAccessCalls != socketCalls {
				t.Fatal("suspension consulted/recreated runtime content or sockets")
			}
			afterUnit, _ := os.ReadFile(unitPath)
			afterFPM, _ := os.ReadFile(fpmPath)
			if string(beforeUnit) != string(afterUnit) || string(beforeFPM) != string(afterFPM) {
				t.Fatal("suspension altered saved app unit/config")
			}
			if runtimeID == RuntimeNode {
				if _, err := os.Stat(filepath.Join(accountDir, "app", DefaultNodeEntrypoint)); !os.IsNotExist(err) {
					t.Fatal("suspension recreated missing customer entrypoint")
				}
				content, err := os.ReadFile(filepath.Join(accountDir, "app", "customer.txt"))
				if err != nil || string(content) != "keep customer content" {
					t.Fatal("customer files changed", err)
				}
			}
			if store.data["alpha"] == nil {
				t.Fatal("database failure discarded manifest")
			}
			// Retry suspension after the DB recovers; never restore app availability here.
			engine.onRole = nil
			if err := r.Apply(ctx, req); err != nil {
				t.Fatal(err)
			}
			if !pg.locked["hp_alpha"] {
				t.Fatal("retry did not lock DB identity")
			}
		})
	}
}

func TestSuspensionMissingCustomEntrypointAndBinary(t *testing.T) {
	backend := newFakeBackend()
	runner := &fakeRunner{}
	r, root, _, _ := newTestReconciler(t, runner, backend)
	req := ApplyAccountRequest{Username: "alpha", Hostname: "alpha.example.test", CPUPercent: 100, MemoryBytes: 268435456, TasksMax: 64, Runtime: RuntimeNode, NodePort: 20001}
	if err := r.Apply(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	backend.nodeInstalled = false
	req.Suspended = true
	req.Entrypoint = "customer/missing.js"
	before := backend.runtimeContentCalls
	if err := r.Apply(context.Background(), req); err != nil {
		t.Fatalf("missing runtime/custom entrypoint blocked suspension: %v", err)
	}
	if backend.runtimeContentCalls != before {
		t.Fatal("suspension inspected customer entrypoint")
	}
	dir, _ := ManagedAccountDir(root, "alpha")
	if _, err := os.Stat(filepath.Join(dir, "app", "customer", "missing.js")); !os.IsNotExist(err) {
		t.Fatal("custom entrypoint was created")
	}
	req.Suspended = false
	if err := r.Apply(context.Background(), req); !errors.Is(err, ErrUnsupportedRuntime) {
		t.Fatal("active provisioning lost binary validation", err)
	}
}

func TestSuspensionStillBlocksWebWhenRuntimeStopFails(t *testing.T) {
	backend := newFakeBackend()
	runner := &fakeRunner{}
	r, _, nginxDir, _ := newTestReconciler(t, runner, backend)
	req := ApplyAccountRequest{Username: "alpha", Hostname: "alpha.example.test", CPUPercent: 100, MemoryBytes: 268435456, TasksMax: 64}
	if err := r.Apply(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	runner.onRun = func(_ context.Context, name string, args ...string) ([]byte, int, error) {
		if name == "systemctl" && reflect.DeepEqual(args, []string{"stop", SystemdAppServiceName("alpha")}) {
			return nil, 1, errors.New("stop failed")
		}
		return nil, 0, nil
	}
	req.Suspended = true
	if err := r.Apply(context.Background(), req); err == nil {
		t.Fatal("runtime stop error hidden")
	}
	raw, err := os.ReadFile(filepath.Join(nginxDir, "hosting-native-alpha.conf"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "return 503;") {
		t.Fatal("runtime failure prevented Nginx suspension")
	}
}
