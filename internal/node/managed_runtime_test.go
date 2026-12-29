package node

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestManagedRuntimeVersions(t *testing.T) {
	for _, tc := range []struct {
		runtimeID, output string
		want              bool
	}{
		{RuntimeJava, "openjdk version \"21.0.9\" 2025-10-21\nOpenJDK Runtime Environment", true},
		{RuntimeJava, "java version \"21\"", true},
		{RuntimeJava, "openjdk version \"21.0.13.1\"", true},
		{RuntimeJava, "openjdk version \"210.0.1\"", false},
		{RuntimeJava, "openjdk version \"22.0.1\"", false},
		{RuntimeJava, "openjdk version \"21-ea\"", false},
		{RuntimeDotnet, "Microsoft.AspNetCore.App 10.0.15 [/usr/share/dotnet/shared/Microsoft.AspNetCore.App]\n", true},
		{RuntimeDotnet, "Microsoft.NETCore.App 10.0.1 [/usr/share/dotnet/shared/Microsoft.NETCore.App]", false},
		{RuntimeDotnet, "Microsoft.AspNetCore.App 9.0.1 [/usr/share/dotnet/shared/Microsoft.AspNetCore.App]", false},
		{RuntimeDotnet, "Microsoft.AspNetCore.App 10.0.0-preview.1 [/usr/share/dotnet/shared/Microsoft.AspNetCore.App]", false},
		{RuntimeDotnet, "10.0.100", false},
	} {
		if got := matchesManagedRuntime(tc.runtimeID, []byte(tc.output)); got != tc.want {
			t.Errorf("%s %q: got %v, want %v", tc.runtimeID, tc.output, got, tc.want)
		}
	}
}

func TestManagedRuntimeValidationAndSandbox(t *testing.T) {
	for _, runtimeID := range []string{RuntimeJava, RuntimeDotnet} {
		t.Run(runtimeID, func(t *testing.T) {
			req := ApplyAccountRequest{Username: "example01", Hostname: "example.test", Runtime: runtimeID, NodePort: 20001, CPUPercent: 100, MemoryBytes: MinMemoryBytes, TasksMax: 64}
			if err := ValidateApplyRequest(&req); err != nil {
				t.Fatal(err)
			}
			if req.Entrypoint != defaultTCPEntrypoint(runtimeID) {
				t.Fatal(req)
			}
			version := JavaVersion21
			binary := DefaultJavaBinary
			command := "-jar "
			if runtimeID == RuntimeDotnet {
				version = DotnetVersion10
				binary = DefaultDotnetBinary
				command = ""
			}
			if req.RuntimeVersion != version {
				t.Fatal(req)
			}
			bad := req
			bad.RuntimeVersion = "9"
			if !errors.Is(ValidateApplyRequest(&bad), ErrUnsupportedRuntime) {
				t.Fatal("accepted wrong version")
			}
			for _, entry := range []string{"../" + req.Entrypoint, "a..b/" + req.Entrypoint, "/" + req.Entrypoint, "dir\\" + req.Entrypoint, "%n/" + req.Entrypoint, "$(id)/" + req.Entrypoint, "a\n/" + req.Entrypoint, strings.ToUpper(req.Entrypoint), strings.Repeat("a", 129) + req.Entrypoint} {
				if ValidateRuntimeEntrypoint(runtimeID, entry) == nil {
					t.Errorf("accepted %q", entry)
				}
			}
			spec := AppServiceSpec{Username: req.Username, Runtime: runtimeID, AccountDir: "/srv/accounts/example01", ManagedRoot: "/srv/accounts", RuntimeConfigRoot: "/etc/runtime", NodePort: req.NodePort, Entrypoint: req.Entrypoint}
			unit, err := RenderAppServiceUnit(spec)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"ExecStart=" + binary + " " + command + "/srv/accounts/example01/app/" + req.Entrypoint, "User=hp_example01", "Slice=hosting-native-example01.slice", "PrivateTmp=yes", "ProtectControlGroups=yes", "KillMode=control-group", "BindPaths=/srv/accounts/example01/tmp:/tmp", "SocketBindDeny=any", "SocketBindAllow=ipv4:tcp:20001", "IPAddressDeny=any", "IPAddressAllow=localhost", "Environment=HOST=127.0.0.1", "Environment=PORT=20001"} {
				if !strings.Contains(unit, want) {
					t.Errorf("missing %q", want)
				}
			}
			if runtimeID == RuntimeDotnet && !strings.Contains(unit, "Environment=ASPNETCORE_URLS=http://127.0.0.1:20001") {
				t.Fatal(unit)
			}
			conf, err := RenderNginxVhost(NginxVhostSpec{Username: req.Username, Hostname: req.Hostname, Runtime: runtimeID, NodePort: req.NodePort})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(conf, "X-Hosting-Native-Runtime "+runtimeID+" always") || !strings.Contains(conf, "proxy_pass http://127.0.0.1:20001") {
				t.Fatal(conf)
			}
			conf, err = RenderNginxVhost(NginxVhostSpec{Username: req.Username, Hostname: req.Hostname, Runtime: runtimeID, Suspended: true})
			if err != nil || !strings.Contains(conf, "return 503") || strings.Contains(conf, "proxy_pass") {
				t.Fatalf("suspension: %s %v", conf, err)
			}
			account := t.TempDir()
			if err := os.Mkdir(filepath.Join(account, "app"), 0755); err != nil {
				t.Fatal(err)
			}
			if EnsureWelcomeRuntimeFiles(account, req.Username, runtimeID, "", nil) == nil {
				t.Fatal("missing compiled artifact accepted")
			}
			entries, _ := os.ReadDir(filepath.Join(account, "app"))
			if len(entries) != 0 {
				t.Fatal("created welcome artifact")
			}
		})
	}
}

func TestManagedRuntimeTransitionStopsPreviousProcess(t *testing.T) {
	root := t.TempDir()
	runner := &fakeRunner{}
	m := RuntimeManager{SystemdDir: filepath.Join(root, "systemd"), RuntimeConfigRoot: filepath.Join(root, "config"), RuntimeRunRoot: filepath.Join(root, "run"), Runner: runner, Backend: newFakeBackend()}
	for _, runtimeID := range []string{RuntimeJava, RuntimeDotnet} {
		spec := AppServiceSpec{Username: "example01", Runtime: runtimeID, AccountDir: filepath.Join(root, "accounts", "example01"), ManagedRoot: filepath.Join(root, "accounts"), NodePort: 20001}
		before := len(runner.recorded())
		if err := m.ApplyAppService(context.Background(), spec); err != nil {
			t.Fatal(err)
		}
		calls := runner.recorded()[before:]
		stop, reload, start, active := -1, -1, -1, -1
		for i, c := range calls {
			if slices.Equal(c.args, []string{"daemon-reload"}) {
				reload = i
			}
			if slices.Equal(c.args, []string{"stop", SystemdAppServiceName(spec.Username)}) {
				stop = i
			}
			if slices.Equal(c.args, []string{"enable", "--now", SystemdAppServiceName(spec.Username)}) {
				start = i
			}
			if slices.Equal(c.args, []string{"is-active", "--quiet", SystemdAppServiceName(spec.Username)}) {
				active = i
			}
		}
		if reload < 0 || start <= reload || active <= start || (runtimeID == RuntimeDotnet && (stop < 0 || stop >= reload)) {
			t.Fatalf("previous process not stopped before reload/start/active check: %+v", calls)
		}
		data, err := os.ReadFile(filepath.Join(m.SystemdDir, SystemdAppServiceName(spec.Username)))
		if err != nil || !strings.Contains(string(data), "runtime: "+runtimeID) {
			t.Fatalf("wrong unit: %s %v", data, err)
		}
	}
}

type managedTestBackend struct{ *fakeBackend }

func (b managedTestBackend) CheckRuntimeInstalled(runtimeID, php, node string) error {
	if runtimeID == RuntimeJava || runtimeID == RuntimeDotnet {
		return nil
	}
	return b.fakeBackend.CheckRuntimeInstalled(runtimeID, php, node)
}

func TestManagedRuntimeReconcileLifecycle(t *testing.T) {
	runner := &fakeRunner{}
	backend := newFakeBackend()
	rec, root, nginxDir, systemdDir := newTestReconciler(t, runner, backend)
	rec.cfg.Backend = managedTestBackend{backend}
	rec.runtime.Backend = rec.cfg.Backend
	req := ApplyAccountRequest{Username: "example01", Hostname: "example.test", CPUPercent: 100, MemoryBytes: MinMemoryBytes, TasksMax: 64, Runtime: RuntimeStatic}
	ctx := context.Background()
	if err := rec.Apply(ctx, req); err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(root, req.Username, "app")
	for _, runtimeID := range []string{RuntimeJava, RuntimeDotnet} {
		req.Runtime = runtimeID
		req.NodePort = 20001
		if err := rec.Apply(ctx, req); err == nil {
			t.Fatal("accepted missing artifact")
		}
		artifact := filepath.Join(app, defaultTCPEntrypoint(runtimeID))
		if err := os.WriteFile(artifact, []byte("uploaded artifact"), 0644); err != nil {
			t.Fatal(err)
		}
		if err := rec.Apply(ctx, req); err != nil {
			t.Fatal(err)
		}
		vhost, err := os.ReadFile(filepath.Join(nginxDir, NginxVhostPrefix+req.Username+".conf"))
		if err != nil || !strings.Contains(string(vhost), "X-Hosting-Native-Runtime "+runtimeID+" always") {
			t.Fatalf("%s %v", vhost, err)
		}
		if err := os.Remove(artifact); err != nil {
			t.Fatal(err)
		}
		req.Suspended = true
		contentCalls := backend.runtimeContentCalls
		if err := rec.Apply(ctx, req); err != nil {
			t.Fatal(err)
		}
		if backend.runtimeContentCalls != contentCalls {
			t.Fatal("suspension consulted customer artifacts")
		}
		vhost, err = os.ReadFile(filepath.Join(nginxDir, NginxVhostPrefix+req.Username+".conf"))
		if err != nil || !strings.Contains(string(vhost), "return 503") {
			t.Fatalf("%s %v", vhost, err)
		}
		if err := os.WriteFile(artifact, []byte("uploaded artifact"), 0644); err != nil {
			t.Fatal(err)
		}
		req.Suspended = false
		if err := rec.Apply(ctx, req); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(app, DefaultNodeEntrypoint), []byte("existing Node app"), 0644); err != nil {
		t.Fatal(err)
	}
	req.Runtime = RuntimeNode
	if err := rec.Apply(ctx, req); err != nil {
		t.Fatal(err)
	}
	req.Runtime = RuntimeStatic
	req.NodePort = 0
	if err := rec.Apply(ctx, req); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(systemdDir, SystemdAppServiceName(req.Username))); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("static transition retained service", err)
	}
	if err := rec.Delete(ctx, DeleteAccountRequest{Username: req.Username}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, req.Username)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("delete retained account", err)
	}
}
