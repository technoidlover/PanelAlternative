package node

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestRuntimeApplyRequestValidation(t *testing.T) {
	base := func() ApplyAccountRequest {
		return ApplyAccountRequest{
			Username:    "example01",
			Hostname:    "example.test",
			CPUPercent:  100,
			MemoryBytes: 268435456,
			TasksMax:    64,
		}
	}

	// Valid PHP 8.3 defaults and explicit version
	phpDefault := base()
	phpDefault.Runtime = RuntimePHP
	if err := ValidateApplyRequest(&phpDefault); err != nil {
		t.Fatalf("php default version failed: %v", err)
	}
	if phpDefault.RuntimeVersion != PHPVersion83 {
		t.Errorf("php RuntimeVersion = %q, want %q", phpDefault.RuntimeVersion, PHPVersion83)
	}

	// Valid Node 24 defaults and custom relative entrypoints
	for _, ep := range []string{"", "server.js", "dist/index.mjs", "build/main_1.cjs"} {
		nodeReq := base()
		nodeReq.Runtime = RuntimeNode
		nodeReq.RuntimeVersion = NodeVersion24
		nodeReq.NodePort = 20001
		nodeReq.Entrypoint = ep
		if err := ValidateApplyRequest(&nodeReq); err != nil {
			t.Errorf("valid node entrypoint %q failed: %v", ep, err)
		}
		if ep == "" && nodeReq.Entrypoint != DefaultNodeEntrypoint {
			t.Errorf("empty entrypoint did not default to %q", DefaultNodeEntrypoint)
		}
	}

	invalid := []struct {
		name    string
		mutate  func(*ApplyAccountRequest)
		wantErr error
	}{
		{"static_version_rejected", func(r *ApplyAccountRequest) { r.RuntimeVersion = "1" }, ErrInvalidInput},
		{"static_node_port_rejected", func(r *ApplyAccountRequest) { r.NodePort = 20001 }, ErrInvalidInput},
		{"static_entrypoint_rejected", func(r *ApplyAccountRequest) { r.Entrypoint = "server.js" }, ErrInvalidInput},
		{"php_wrong_version", func(r *ApplyAccountRequest) { r.Runtime = RuntimePHP; r.RuntimeVersion = "8.2" }, ErrUnsupportedRuntime},
		{"php_node_port_rejected", func(r *ApplyAccountRequest) { r.Runtime = RuntimePHP; r.NodePort = 20001 }, ErrInvalidInput},
		{"php_entrypoint_rejected", func(r *ApplyAccountRequest) { r.Runtime = RuntimePHP; r.Entrypoint = "server.js" }, ErrInvalidInput},
		{"node_wrong_version", func(r *ApplyAccountRequest) { r.Runtime = RuntimeNode; r.RuntimeVersion = "22"; r.NodePort = 20001 }, ErrUnsupportedRuntime},
		{"node_port_missing", func(r *ApplyAccountRequest) { r.Runtime = RuntimeNode; r.NodePort = 0 }, ErrInvalidInput},
		{"node_port_low", func(r *ApplyAccountRequest) { r.Runtime = RuntimeNode; r.NodePort = 19999 }, ErrInvalidInput},
		{"node_port_high", func(r *ApplyAccountRequest) { r.Runtime = RuntimeNode; r.NodePort = 30000 }, ErrInvalidInput},
		{"node_abs_entrypoint", func(r *ApplyAccountRequest) {
			r.Runtime = RuntimeNode
			r.NodePort = 20001
			r.Entrypoint = "/app/server.js"
		}, ErrInvalidInput},
		{"node_parent_traversal", func(r *ApplyAccountRequest) {
			r.Runtime = RuntimeNode
			r.NodePort = 20001
			r.Entrypoint = "../server.js"
		}, ErrInvalidInput},
		{"node_dot_segment", func(r *ApplyAccountRequest) {
			r.Runtime = RuntimeNode
			r.NodePort = 20001
			r.Entrypoint = "./server.js"
		}, ErrInvalidInput},
		{"node_nested_dotdot", func(r *ApplyAccountRequest) {
			r.Runtime = RuntimeNode
			r.NodePort = 20001
			r.Entrypoint = "a/../server.js"
		}, ErrInvalidInput},
		{"node_backslash", func(r *ApplyAccountRequest) {
			r.Runtime = RuntimeNode
			r.NodePort = 20001
			r.Entrypoint = `dist\server.js`
		}, ErrInvalidInput},
		{"node_whitespace", func(r *ApplyAccountRequest) {
			r.Runtime = RuntimeNode
			r.NodePort = 20001
			r.Entrypoint = "my server.js"
		}, ErrInvalidInput},
		{"node_shell_chars", func(r *ApplyAccountRequest) {
			r.Runtime = RuntimeNode
			r.NodePort = 20001
			r.Entrypoint = "server.js;id"
		}, ErrInvalidInput},
		{"node_quote", func(r *ApplyAccountRequest) {
			r.Runtime = RuntimeNode
			r.NodePort = 20001
			r.Entrypoint = "server'a.js"
		}, ErrInvalidInput},
		{"node_bad_ext", func(r *ApplyAccountRequest) { r.Runtime = RuntimeNode; r.NodePort = 20001; r.Entrypoint = "server.ts" }, ErrInvalidInput},
	}

	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			r := base()
			tc.mutate(&r)
			err := ValidateApplyRequest(&r)
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("ValidateApplyRequest(%s) = %v, want %v", tc.name, err, tc.wantErr)
			}
		})
	}
}

func TestRenderNginxRuntimeVhostsAndSecurity(t *testing.T) {
	pubDir := filepath.Join(t.TempDir(), "public_html")
	sockPath := filepath.Join(t.TempDir(), "php-fpm.sock")

	staticConf, err := RenderNginxVhost(NginxVhostSpec{
		Username:      "example01",
		Hostname:      "example.test",
		PublicHTMLDir: pubDir,
		Runtime:       RuntimeStatic,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"X-Hosting-Native-Account example01 always",
		"X-Hosting-Native-State active always",
		"X-Hosting-Native-Runtime static always",
		"disable_symlinks on;",
		`location ~* \.(?:php[0-9]?|phtml|phar)$`,
		"deny all;",
	} {
		if !strings.Contains(staticConf, want) {
			t.Errorf("static vhost missing %q:\n%s", want, staticConf)
		}
	}

	phpConf, err := RenderNginxVhost(NginxVhostSpec{
		Username:      "example01",
		Hostname:      "example.test",
		PublicHTMLDir: pubDir,
		Runtime:       RuntimePHP,
		PHPSocketPath: sockPath,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"X-Hosting-Native-Runtime php always",
		"disable_symlinks on;",
		`location ~ \.php$`,
		"try_files $uri =404;",
		"fastcgi_param SCRIPT_FILENAME $realpath_root$fastcgi_script_name;",
		"fastcgi_pass unix:",
	} {
		if !strings.Contains(phpConf, want) {
			t.Errorf("php vhost missing %q:\n%s", want, phpConf)
		}
	}

	nodeConf, err := RenderNginxVhost(NginxVhostSpec{
		Username: "example01",
		Hostname: "example.test",
		Runtime:  RuntimeNode,
		NodePort: 20001,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"X-Hosting-Native-Runtime node always",
		"proxy_pass http://127.0.0.1:20001;",
		"proxy_hide_header X-Hosting-Native-Account;",
		"proxy_hide_header X-Hosting-Native-State;",
		"proxy_hide_header X-Hosting-Native-Runtime;",
	} {
		if !strings.Contains(nodeConf, want) {
			t.Errorf("node vhost missing %q:\n%s", want, nodeConf)
		}
	}

	suspConf, err := RenderNginxVhost(NginxVhostSpec{
		Username:  "example01",
		Hostname:  "example.test",
		Runtime:   RuntimeNode,
		NodePort:  20001,
		Suspended: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(suspConf, "X-Hosting-Native-State suspended always") ||
		!strings.Contains(suspConf, "X-Hosting-Native-Runtime node always") ||
		!strings.Contains(suspConf, "return 503;") ||
		strings.Contains(suspConf, "proxy_pass") {
		t.Fatalf("unexpected suspended node vhost:\n%s", suspConf)
	}
}

func TestRenderPHPFPMAndSystemdAppUnits(t *testing.T) {
	base := t.TempDir()
	managedRoot := filepath.Join(base, "accounts")
	accDir := filepath.Join(managedRoot, "example01")
	cfgRoot := filepath.Join(base, "runtime-config")
	runRoot := filepath.Join(base, "runtime-run")

	fpmConf, err := RenderPHPFPMConfig(
		"example01",
		accDir,
		filepath.Join(runRoot, "example01", "php-fpm.sock"),
		filepath.Join(runRoot, "example01", "php-fpm.pid"),
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"daemonize = no",
		"/private/php-fpm.log",
		"php_admin_value[session.save_path] =",
		"listen.mode = 0660",
		"php_admin_value[cgi.fix_pathinfo] = 0",
		"php_admin_value[open_basedir] =",
	} {
		if !strings.Contains(fpmConf, want) {
			t.Errorf("php-fpm.conf missing %q:\n%s", want, fpmConf)
		}
	}
	if strings.Contains(fpmConf, "\nuser =") || strings.Contains(fpmConf, "\ngroup =") {
		t.Errorf("unprivileged per-user FPM master must not set root user/group directives:\n%s", fpmConf)
	}

	nodeUnit, err := RenderAppServiceUnit(AppServiceSpec{
		Username:          "example01",
		Runtime:           RuntimeNode,
		AccountDir:        accDir,
		ManagedRoot:       managedRoot,
		RuntimeConfigRoot: cfgRoot,
		RuntimeRunRoot:    runRoot,
		NodeBinary:        DefaultNodeBinary,
		NodePort:          20001,
		Entrypoint:        "dist/app.mjs",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Slice=hosting-native-example01.slice",
		"User=hp_example01",
		"Group=hp_example01",
		"NoNewPrivileges=yes",
		"CapabilityBoundingSet=",
		"PrivateTmp=yes",
		"PrivateDevices=yes",
		"ProtectHome=yes",
		"ProtectSystem=strict",
		"ProtectKernelTunables=yes",
		"ProtectControlGroups=yes",
		"RestrictSUIDSGID=yes",
		"ProcSubset=pid",
		"ProtectProc=invisible",
		"TemporaryFileSystem=",
		"BindReadOnlyPaths=",
		"BindPaths=",
		"InaccessiblePaths=-/etc/hosting-native -/run/hosting-native -/var/lib/postgresql",
		"IPAddressDeny=any",
		"IPAddressAllow=localhost",
		"SocketBindDeny=any",
		"SocketBindAllow=ipv4:tcp:20001",
		"Environment=HOST=127.0.0.1",
		"Environment=PORT=20001",
		"ExecStart=/opt/hosting-native/runtimes/node24/bin/node ",
		"WantedBy=multi-user.target",
	} {
		if !strings.Contains(nodeUnit, want) {
			t.Errorf("node systemd unit missing %q:\n%s", want, nodeUnit)
		}
	}
}

func TestMissingRuntimeBinaryLeavesNoSideEffects(t *testing.T) {
	runner := &fakeRunner{}
	backend := newFakeBackend()
	backend.phpInstalled = false
	rec, root, nginxDir, systemdDir := newTestReconciler(t, runner, backend)

	err := rec.Apply(context.Background(), ApplyAccountRequest{
		Username:    "example01",
		Hostname:    "example.test",
		CPUPercent:  100,
		MemoryBytes: 268435456,
		TasksMax:    64,
		Runtime:     RuntimePHP,
	})
	if !errors.Is(err, ErrUnsupportedRuntime) {
		t.Fatalf("Apply with missing php binary = %v, want ErrUnsupportedRuntime", err)
	}
	if backend.ensureCalls != 0 {
		t.Fatalf("EnsureAccount must not be called when runtime binary is missing")
	}
	if len(runner.recorded()) != 0 {
		t.Fatalf("no commands should run when runtime binary is missing, got %+v", runner.recorded())
	}
	for _, p := range []string{
		filepath.Join(root, "example01"),
		filepath.Join(nginxDir, "hosting-native-example01.conf"),
		filepath.Join(systemdDir, "hosting-native-app-example01.service"),
	} {
		if _, statErr := os.Stat(p); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("unexpected side effect created at %s", p)
		}
	}
}

func TestPHPLifecycleSwitchNodeStaticSuspendAndDelete(t *testing.T) {
	runner := &fakeRunner{}
	backend := newFakeBackend()
	rec, root, nginxDir, systemdDir := newTestReconciler(t, runner, backend)

	// 1. Fresh PHP 8.3 apply
	if err := rec.Apply(context.Background(), ApplyAccountRequest{
		Username:    "example01",
		Hostname:    "example.test",
		CPUPercent:  100,
		MemoryBytes: 268435456,
		TasksMax:    64,
		Runtime:     RuntimePHP,
	}); err != nil {
		t.Fatalf("PHP Apply failed: %v", err)
	}

	phpIndex := filepath.Join(root, "example01", "public_html", "index.php")
	rawPHP, err := os.ReadFile(phpIndex)
	if err != nil {
		t.Fatalf("expected welcome index.php: %v", err)
	}
	if !strings.Contains(string(rawPHP), "example01") || !strings.Contains(string(rawPHP), "PHP 8.3") {
		t.Errorf("unexpected welcome index.php content: %s", rawPHP)
	}
	if backend.phpSocketAccessCalls != 1 {
		t.Errorf("expected EnsurePHPSocketAccess once, got %d", backend.phpSocketAccessCalls)
	}

	// Custom user content in index.php must never be overwritten on re-apply.
	customPHP := []byte("<?php echo 'custom app';\n")
	if err := os.WriteFile(phpIndex, customPHP, 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. Switch PHP -> Node 24
	if err := rec.Apply(context.Background(), ApplyAccountRequest{
		Username:    "example01",
		Hostname:    "example.test",
		CPUPercent:  100,
		MemoryBytes: 268435456,
		TasksMax:    64,
		Runtime:     RuntimeNode,
		NodePort:    20001,
	}); err != nil {
		t.Fatalf("Node Apply failed: %v", err)
	}

	// Verify old service was stopped before replacement and new service checked active.
	calls := runner.recorded()
	sawStop := false
	sawEnableNow := false
	sawIsActive := false
	for _, c := range calls {
		if c.name == "systemctl" && slices.Equal(c.args, []string{"stop", "hosting-native-app-example01.service"}) {
			sawStop = true
		}
		if c.name == "systemctl" && slices.Equal(c.args, []string{"enable", "--now", "hosting-native-app-example01.service"}) {
			sawEnableNow = true
		}
		if c.name == "systemctl" && slices.Equal(c.args, []string{"is-active", "--quiet", "hosting-native-app-example01.service"}) {
			sawIsActive = true
		}
	}
	if !sawStop || !sawEnableNow || !sawIsActive {
		t.Fatalf("expected stop, enable --now, and is-active --quiet; got calls: %+v", calls)
	}

	nodeEntry := filepath.Join(root, "example01", "app", "server.js")
	rawNode, err := os.ReadFile(nodeEntry)
	if err != nil {
		t.Fatalf("expected welcome server.js: %v", err)
	}
	if !strings.Contains(string(rawNode), "127.0.0.1") || !strings.Contains(string(rawNode), "example01") {
		t.Errorf("unexpected welcome server.js:\n%s", rawNode)
	}
	// Existing PHP file must remain untouched when switching runtimes.
	afterSwitchPHP, err := os.ReadFile(phpIndex)
	if err != nil || string(afterSwitchPHP) != string(customPHP) {
		t.Fatalf("switching runtime modified existing public_html/index.php")
	}

	// 3. Suspend Node app -> disables on boot and stops unit
	if err := rec.Apply(context.Background(), ApplyAccountRequest{
		Username:    "example01",
		Hostname:    "example.test",
		Suspended:   true,
		CPUPercent:  100,
		MemoryBytes: 268435456,
		TasksMax:    64,
		Runtime:     RuntimeNode,
		NodePort:    20001,
	}); err != nil {
		t.Fatalf("Suspend Node Apply failed: %v", err)
	}
	sawDisableNow := false
	for _, c := range runner.recorded() {
		if c.name == "systemctl" && slices.Equal(c.args, []string{"disable", "--now", "hosting-native-app-example01.service"}) {
			sawDisableNow = true
		}
	}
	if !sawDisableNow {
		t.Fatalf("suspended app must run systemctl disable --now so it does not run on boot")
	}

	// 4. Switch Node -> Static -> removes app service & blocks .php in nginx
	if err := rec.Apply(context.Background(), ApplyAccountRequest{
		Username:    "example01",
		Hostname:    "example.test",
		CPUPercent:  100,
		MemoryBytes: 268435456,
		TasksMax:    64,
		Runtime:     RuntimeStatic,
	}); err != nil {
		t.Fatalf("Switch to Static failed: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(systemdDir, "hosting-native-app-example01.service")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("app service unit should be removed after switching to static")
	}
	vhostRaw, err := os.ReadFile(filepath.Join(nginxDir, "hosting-native-example01.conf"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(vhostRaw), "X-Hosting-Native-Runtime static always") ||
		!strings.Contains(string(vhostRaw), `location ~* \.(?:php[0-9]?|phtml|phar)$`) {
		t.Fatalf("static vhost after php->static switch must deny PHP source exposure:\n%s", vhostRaw)
	}

	// 5. Non-default missing entrypoint fails clearly
	if err := rec.Apply(context.Background(), ApplyAccountRequest{
		Username:    "example01",
		Hostname:    "example.test",
		CPUPercent:  100,
		MemoryBytes: 268435456,
		TasksMax:    64,
		Runtime:     RuntimeNode,
		NodePort:    20001,
		Entrypoint:  "dist/missing.mjs",
	}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for missing non-default entrypoint, got %v", err)
	}

	// 6. Delete cleans up app unit, runtime dirs, slice, user, and account dir idempotently
	if err := rec.Delete(context.Background(), DeleteAccountRequest{Username: "example01"}); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if err := rec.Delete(context.Background(), DeleteAccountRequest{Username: "example01"}); err != nil {
		t.Fatalf("idempotent Delete failed: %v", err)
	}
}

func TestFailedRuntimeStartupIsNotReportedApplied(t *testing.T) {
	runner := &fakeRunner{
		onRun: func(_ context.Context, name string, args ...string) ([]byte, int, error) {
			if name == "systemctl" && slices.Equal(args, []string{"is-active", "--quiet", "hosting-native-app-example01.service"}) {
				return []byte("inactive"), 3, errors.New("exit 3")
			}
			return nil, 0, nil
		},
	}
	backend := newFakeBackend()
	rec, _, nginxDir, systemdDir := newTestReconciler(t, runner, backend)

	err := rec.Apply(context.Background(), ApplyAccountRequest{
		Username:    "example01",
		Hostname:    "example.test",
		CPUPercent:  100,
		MemoryBytes: 268435456,
		TasksMax:    64,
		Runtime:     RuntimeNode,
		NodePort:    20001,
	})
	if err == nil {
		t.Fatal("expected Apply to fail when systemd active check fails")
	}
	if _, statErr := os.Stat(filepath.Join(systemdDir, "hosting-native-app-example01.service")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("failed startup should roll back newly written app service unit")
	}
	if _, statErr := os.Stat(filepath.Join(nginxDir, "hosting-native-example01.conf")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("nginx vhost should not be written when app service startup fails")
	}
}

func TestNonLinuxRuntimesCatalog(t *testing.T) {
	if runtime.GOOS == "linux" {
		t.Skip("non-Linux test only")
	}
	catalog := (LinuxAccountBackend{}).ProbeRuntimes(DefaultPHPFPMBinary, DefaultNodeBinary)
	if len(catalog) != 5 {
		t.Fatalf("expected 5 catalog items, got %d", len(catalog))
	}
	if !catalog[0].Installed || catalog[1].Installed || catalog[2].Installed || catalog[3].Installed || catalog[4].Installed {
		t.Fatalf("non-Linux cannot report php/node installed: %+v", catalog)
	}
	if err := (LinuxAccountBackend{}).CheckRuntimeInstalled(RuntimePHP, DefaultPHPFPMBinary, DefaultNodeBinary); !errors.Is(err, ErrUnsupportedOS) {
		t.Errorf("CheckRuntimeInstalled(php) = %v, want ErrUnsupportedOS", err)
	}
}
