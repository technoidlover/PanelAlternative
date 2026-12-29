package node

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// AppServiceSpec holds the validated parameters used to render and manage an
// account's per-user systemd runtime service and configuration.
type AppServiceSpec struct {
	MailIsolation     bool
	Username          string
	Runtime           string
	Suspended         bool
	AccountDir        string
	ManagedRoot       string
	RuntimeConfigRoot string
	RuntimeRunRoot    string
	PHPFPMBinary      string
	NodeBinary        string
	NodePort          int
	Entrypoint        string
}

// RenderPHPFPMConfig renders a per-account unprivileged PHP-FPM 8.3 master+pool configuration.
func RenderPHPFPMConfig(username, accountDir, phpSocketPath, phpPIDPath string) (string, error) {
	if err := ValidateUsername(username); err != nil {
		return "", err
	}
	cleanAcc, err := cleanUnitPath(accountDir, "account directory")
	if err != nil {
		return "", err
	}
	cleanSock, err := cleanUnitPath(phpSocketPath, "PHP socket")
	if err != nil {
		return "", err
	}
	cleanPID, err := cleanUnitPath(phpPIDPath, "PHP PID file")
	if err != nil {
		return "", err
	}

	pubDir := filepath.ToSlash(filepath.Join(cleanAcc, "public_html"))
	appDir := filepath.ToSlash(filepath.Join(cleanAcc, "app"))
	privDir := filepath.ToSlash(filepath.Join(cleanAcc, "private"))

	return fmt.Sprintf(`; Managed by hosting-native for account %s. Do not edit manually.
[global]
pid = %s
error_log = %s/php-fpm.log
daemonize = no

[%s]
listen = %s
listen.mode = 0660
pm = ondemand
pm.max_children = 8
pm.process_idle_timeout = 30s
pm.max_requests = 500
chdir = %s
clear_env = yes
env[TMPDIR] = /tmp
php_admin_value[open_basedir] = %s:%s:%s:/tmp
php_admin_value[cgi.fix_pathinfo] = 0
php_admin_value[expose_php] = Off
php_admin_value[session.save_path] = %s
php_admin_value[upload_tmp_dir] = /tmp
`, username, cleanSockPath(cleanPID), privDir, username, cleanSockPath(cleanSock), pubDir, pubDir, privDir, appDir, privDir), nil
}

func cleanSockPath(p string) string {
	return filepath.ToSlash(filepath.Clean(p))
}

func cleanUnitPath(raw, label string) (string, error) {
	if !isAbsPath(raw) || strings.ContainsAny(raw, " \t\r\n\"';") {
		return "", fmt.Errorf("%w: invalid %s path", ErrInvalidInput, label)
	}
	return filepath.ToSlash(filepath.Clean(raw)), nil
}

// RenderAppServiceUnit renders the sandboxed systemd unit for PHP 8.3 or Node 24.
func RenderAppServiceUnit(spec AppServiceSpec) (string, error) {
	if err := ValidateUsername(spec.Username); err != nil {
		return "", err
	}
	if spec.Runtime != RuntimePHP && spec.Runtime != RuntimeNode && spec.Runtime != RuntimeJava && spec.Runtime != RuntimeDotnet {
		return "", fmt.Errorf("%w: runtime %q does not use an app service", ErrUnsupportedRuntime, spec.Runtime)
	}

	accDir, err := cleanUnitPath(spec.AccountDir, "account directory")
	if err != nil {
		return "", err
	}
	managedRoot, err := cleanUnitPath(spec.ManagedRoot, "managed root")
	if err != nil {
		return "", err
	}
	cfgRoot, err := cleanUnitPath(spec.RuntimeConfigRoot, "runtime config root")
	if err != nil {
		return "", err
	}
	cfgDir, err := RuntimeConfigDir(cfgRoot, spec.Username)
	if err != nil {
		return "", err
	}
	cfgDirSlash := filepath.ToSlash(cfgDir)

	appDir := filepath.ToSlash(filepath.Join(accDir, "app"))
	pubDir := filepath.ToSlash(filepath.Join(accDir, "public_html"))
	privDir := filepath.ToSlash(filepath.Join(accDir, "private"))
	tmpDir := filepath.ToSlash(filepath.Join(accDir, "tmp"))
	linuxUser := LinuxUsername(spec.Username)
	sliceName := SystemdSliceName(spec.Username)

	var execBlock string
	switch spec.Runtime {
	case RuntimePHP:
		bin, err := cleanUnitPath(spec.PHPFPMBinary, "php-fpm binary")
		if err != nil {
			return "", err
		}
		fpmConf := filepath.ToSlash(filepath.Join(cfgDir, "php-fpm.conf"))
		execBlock = fmt.Sprintf(`SocketBindDeny=any
ExecStart=%s --nodaemonize --fpm-config %s`, bin, fpmConf)
	case RuntimeNode, RuntimeJava, RuntimeDotnet:
		if spec.NodePort < MinNodePort || spec.NodePort > MaxNodePort {
			return "", fmt.Errorf("%w: node_port must be between %d and %d", ErrInvalidInput, MinNodePort, MaxNodePort)
		}
		entry := spec.Entrypoint
		if entry == "" {
			entry = defaultTCPEntrypoint(spec.Runtime)
		}
		if err := ValidateRuntimeEntrypoint(spec.Runtime, entry); err != nil {
			return "", err
		}
		binary := spec.NodeBinary
		if spec.Runtime == RuntimeJava {
			binary = DefaultJavaBinary
		}
		if spec.Runtime == RuntimeDotnet {
			binary = DefaultDotnetBinary
		}
		bin, err := cleanUnitPath(binary, "runtime binary")
		if err != nil {
			return "", err
		}
		entryPath := filepath.ToSlash(filepath.Join(appDir, entry))
		environment := "Environment=NODE_ENV=production"
		if spec.Runtime == RuntimeJava {
			environment = ""
			entryPath = "-jar " + entryPath
		}
		if spec.Runtime == RuntimeDotnet {
			environment = fmt.Sprintf("Environment=ASPNETCORE_URLS=http://127.0.0.1:%d\nEnvironment=DOTNET_NOLOGO=1\nEnvironment=DOTNET_CLI_HOME=%s", spec.NodePort, privDir)
		}
		execBlock = fmt.Sprintf(`SocketBindDeny=any
SocketBindAllow=ipv4:tcp:%d
Environment=HOST=127.0.0.1
Environment=PORT=%d
%s
ExecStart=%s %s`, spec.NodePort, spec.NodePort, environment, bin, entryPath)
	}

	return fmt.Sprintf(`# Managed by hosting-native for account %s (runtime: %s). Do not edit manually.
[Unit]
Description=Hosting Native %s runtime for %s
After=network.target
RequiresMountsFor=%s

[Service]
Type=simple
Slice=%s
User=%s
Group=%s
WorkingDirectory=%s
RuntimeDirectory=hosting-native-apps/%s
RuntimeDirectoryMode=0750
NoNewPrivileges=yes
CapabilityBoundingSet=
AmbientCapabilities=
PrivateTmp=yes
PrivateDevices=yes
ProtectHome=yes
ProtectSystem=strict
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectKernelLogs=yes
ProtectControlGroups=yes
RestrictSUIDSGID=yes
LockPersonality=yes
RestrictRealtime=yes
ProtectHostname=yes
ProtectClock=yes
ProcSubset=pid
ProtectProc=invisible
TemporaryFileSystem=%s:mode=0711
TemporaryFileSystem=%s:mode=0711
BindReadOnlyPaths=%s %s
BindPaths=%s %s %s %s
BindPaths=%s:/tmp %s:/var/tmp
ReadWritePaths=%s %s %s %s /tmp /var/tmp
InaccessiblePaths=-/etc/hosting-native -/run/hosting-native -/var/lib/postgresql
InaccessiblePaths=-%s/mail -/etc/hosting-native-mail -/run/hosting-native-mail
IPAddressDeny=any
IPAddressAllow=localhost
RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6
%s
Restart=on-failure
RestartSec=2s
TimeoutStartSec=10s
TimeoutStopSec=5s
KillMode=control-group

[Install]
WantedBy=multi-user.target
`,
		spec.Username, spec.Runtime,
		spec.Runtime, spec.Username,
		managedRoot,
		sliceName, linuxUser, linuxUser,
		appDir,
		spec.Username,
		managedRoot,
		cfgRoot,
		accDir, cfgDirSlash,
		appDir, pubDir, privDir, tmpDir,
		tmpDir, tmpDir,
		appDir, pubDir, privDir, tmpDir,
		accDir,
		execBlock,
	), nil
}

// RuntimeManager reconciles per-account PHP-FPM / Node systemd services and configs.
type RuntimeManager struct {
	SystemdDir        string
	RuntimeConfigRoot string
	RuntimeRunRoot    string
	PHPFPMBinary      string
	NodeBinary        string
	Runner            CommandRunner
	Backend           AccountBackend
}

// SuspendAppService preserves the unit/config and stops even a loaded service
// whose unit file is missing. No customer files or runtime binaries are consulted.
func (m *RuntimeManager) SuspendAppService(ctx context.Context, username string) error {
	unitPath, err := SystemdAppServicePath(m.SystemdDir, username)
	if err != nil {
		return err
	}
	_, exists, err := EnsureNoSymlink(unitPath)
	if err != nil {
		return err
	}
	unitName := SystemdAppServiceName(username)
	var stopErr, disableErr error
	if out, code, err := m.Runner.Run(ctx, "systemctl", "stop", unitName); err != nil && code != 5 {
		stopErr = fmt.Errorf("stop suspended runtime service failed: %s", sanitizeCommandOutput(out, err))
	}
	if out, _, err := m.Runner.Run(ctx, "systemctl", "disable", "--now", unitName); err != nil && exists {
		disableErr = fmt.Errorf("disable suspended runtime service failed: %s", sanitizeCommandOutput(out, err))
	}
	return errors.Join(stopErr, disableErr)
}

// ApplyAppService stops any existing account app service, writes the new runtime config
// and systemd unit, enables/starts (or disables/stops when suspended), and verifies active.
func (m *RuntimeManager) ApplyAppService(ctx context.Context, spec AppServiceSpec) error {
	unitPath, err := SystemdAppServicePath(m.SystemdDir, spec.Username)
	if err != nil {
		return err
	}
	unitName := SystemdAppServiceName(spec.Username)

	// Stop existing app service before replacing config/unit during runtime switch or update.
	_, existingUnit, err := EnsureNoSymlink(unitPath)
	if err != nil {
		return err
	}
	if existingUnit {
		if out, exitCode, stopErr := m.Runner.Run(ctx, "systemctl", "stop", unitName); stopErr != nil && exitCode != 5 {
			return fmt.Errorf("stop previous runtime service failed: %s", sanitizeCommandOutput(out, stopErr))
		}
	}

	cfgDir, err := RuntimeConfigDir(m.RuntimeConfigRoot, spec.Username)
	if err != nil {
		return err
	}
	runDir, err := RuntimeRunDir(m.RuntimeRunRoot, spec.Username)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(m.RuntimeConfigRoot, 0o711); err != nil {
		return fmt.Errorf("create runtime config root: %w", err)
	}
	if _, _, err := EnsureNoSymlink(cfgDir); err != nil {
		return err
	}
	if err := os.MkdirAll(cfgDir, 0o750); err != nil {
		return fmt.Errorf("create account runtime config dir: %w", err)
	}
	if err := m.Backend.LockdownRuntimeDir(cfgDir, spec.Username); err != nil {
		return err
	}

	fpmConfPath := filepath.Join(cfgDir, "php-fpm.conf")
	priorFPM, priorFPMMode, hadFPM, err := SnapshotFile(fpmConfPath)
	if err != nil {
		return err
	}
	if spec.Runtime == RuntimePHP {
		sockPath, err := PHPSocketPath(m.RuntimeRunRoot, spec.Username)
		if err != nil {
			return err
		}
		pidPath := filepath.Join(runDir, "php-fpm.pid")
		fpmConf, err := RenderPHPFPMConfig(spec.Username, spec.AccountDir, sockPath, pidPath)
		if err != nil {
			return err
		}
		if err := WriteFileAtomic(fpmConfPath, []byte(fpmConf), 0o640); err != nil {
			return fmt.Errorf("write php-fpm config: %w", err)
		}
		if err := m.Backend.LockdownRuntimeFile(fpmConfPath, spec.Username); err != nil {
			_ = RestoreFile(fpmConfPath, priorFPM, priorFPMMode, hadFPM)
			return err
		}
	} else if hadFPM {
		_ = os.Remove(fpmConfPath)
	}

	spec.RuntimeConfigRoot = m.RuntimeConfigRoot
	spec.RuntimeRunRoot = m.RuntimeRunRoot
	spec.PHPFPMBinary = m.PHPFPMBinary
	spec.NodeBinary = m.NodeBinary

	renderedUnit, err := RenderAppServiceUnit(spec)
	if err != nil {
		_ = RestoreFile(fpmConfPath, priorFPM, priorFPMMode, hadFPM)
		return err
	}
	if err := os.MkdirAll(m.SystemdDir, 0o755); err != nil {
		_ = RestoreFile(fpmConfPath, priorFPM, priorFPMMode, hadFPM)
		return fmt.Errorf("create systemd dir: %w", err)
	}

	priorUnit, priorUnitMode, hadUnit, err := SnapshotFile(unitPath)
	if err != nil {
		_ = RestoreFile(fpmConfPath, priorFPM, priorFPMMode, hadFPM)
		return err
	}
	if err := WriteFileAtomic(unitPath, []byte(renderedUnit), 0o644); err != nil {
		_ = RestoreFile(fpmConfPath, priorFPM, priorFPMMode, hadFPM)
		return fmt.Errorf("write runtime service unit: %w", err)
	}

	rollback := func(cause error) error {
		_, _, _ = m.Runner.Run(ctx, "systemctl", "disable", "--now", unitName)
		_ = RestoreFile(unitPath, priorUnit, priorUnitMode, hadUnit)
		_ = RestoreFile(fpmConfPath, priorFPM, priorFPMMode, hadFPM)
		_, _, _ = m.Runner.Run(ctx, "systemctl", "daemon-reload")
		return cause
	}

	if out, _, err := m.Runner.Run(ctx, "systemctl", "daemon-reload"); err != nil {
		return rollback(fmt.Errorf("systemd daemon-reload failed: %s", sanitizeCommandOutput(out, err)))
	}

	if spec.Suspended {
		if out, exitCode, err := m.Runner.Run(ctx, "systemctl", "disable", "--now", unitName); err != nil && exitCode != 5 {
			return rollback(fmt.Errorf("disable suspended runtime service failed: %s", sanitizeCommandOutput(out, err)))
		}
		return nil
	}

	if out, _, err := m.Runner.Run(ctx, "systemctl", "enable", "--now", unitName); err != nil {
		return rollback(fmt.Errorf("start runtime service failed: %s", sanitizeCommandOutput(out, err)))
	}
	if spec.MailIsolation {
		// An already-running unit needs a new mount namespace for newly created mail paths.
		if out, _, err := m.Runner.Run(ctx, "systemctl", "restart", unitName); err != nil {
			return rollback(fmt.Errorf("restart mail-isolated runtime failed: %s", sanitizeCommandOutput(out, err)))
		}
	}
	if out, _, err := m.Runner.Run(ctx, "systemctl", "is-active", "--quiet", unitName); err != nil {
		return rollback(fmt.Errorf("runtime service failed active check: %s", sanitizeCommandOutput(out, err)))
	}
	return nil
}

// RemoveAppService stops, disables, and removes only the platform-owned app unit and runtime dirs.
func (m *RuntimeManager) RemoveAppService(ctx context.Context, username string) error {
	unitPath, err := SystemdAppServicePath(m.SystemdDir, username)
	if err != nil {
		return err
	}
	unitName := SystemdAppServiceName(username)

	if out, exitCode, err := m.Runner.Run(ctx, "systemctl", "stop", unitName); err != nil && exitCode != 5 {
		return fmt.Errorf("stop runtime service failed: %s", sanitizeCommandOutput(out, err))
	}

	_, unitExists, err := EnsureNoSymlink(unitPath)
	if err != nil {
		return err
	}
	if out, _, err := m.Runner.Run(ctx, "systemctl", "disable", unitName); err != nil && unitExists {
		return fmt.Errorf("disable runtime service failed: %s", sanitizeCommandOutput(out, err))
	}
	if unitExists {
		if err := os.Remove(unitPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove runtime service unit: %w", err)
		}
	}
	if out, _, err := m.Runner.Run(ctx, "systemctl", "daemon-reload"); err != nil {
		return fmt.Errorf("systemd daemon-reload after service removal failed: %s", sanitizeCommandOutput(out, err))
	}

	cfgDir, err := RuntimeConfigDir(m.RuntimeConfigRoot, username)
	if err != nil {
		return err
	}
	if _, exists, err := EnsureNoSymlink(cfgDir); err != nil {
		return err
	} else if exists {
		if err := os.RemoveAll(cfgDir); err != nil {
			return fmt.Errorf("remove runtime config directory: %w", err)
		}
	}

	runDir, err := RuntimeRunDir(m.RuntimeRunRoot, username)
	if err != nil {
		return err
	}
	if _, exists, err := EnsureNoSymlink(runDir); err != nil {
		return err
	} else if exists {
		if err := os.RemoveAll(runDir); err != nil {
			return fmt.Errorf("remove runtime run directory: %w", err)
		}
	}
	return nil
}

// EnsureWelcomeRuntimeFiles validates Node entrypoints and creates welcome apps safely
// with O_EXCL only when the target directory is fresh and empty. Existing files are never overwritten.
func EnsureWelcomeRuntimeFiles(
	accountDir, username, runtimeID, entrypoint string,
	setOwner func(path string) error,
) error {
	if err := ValidateUsername(username); err != nil {
		return err
	}
	switch runtimeID {
	case RuntimeStatic:
		return nil
	case RuntimePHP:
		pubDir := filepath.Join(accountDir, "public_html")
		indexPath := filepath.Join(pubDir, "index.php")
		if _, exists, err := EnsureNoSymlink(indexPath); err != nil {
			return err
		} else if exists {
			return nil
		}
		entries, err := os.ReadDir(pubDir)
		if err != nil {
			return fmt.Errorf("read public_html directory: %w", err)
		}
		if len(entries) > 0 {
			return nil
		}
		content := fmt.Sprintf("<?php\nheader('Content-Type: text/plain; charset=utf-8');\necho \"Hosting Native PHP 8.3 runtime ready for account %s\\n\";\n", username)
		if err := WriteFileExclusive(indexPath, []byte(content), 0o644); err != nil {
			if errors.Is(err, os.ErrExist) {
				return nil
			}
			return fmt.Errorf("create welcome PHP index.php: %w", err)
		}
		if setOwner != nil {
			if err := setOwner(indexPath); err != nil {
				return err
			}
		}
		return nil

	case RuntimeJava, RuntimeDotnet:
		if entrypoint == "" {
			entrypoint = defaultTCPEntrypoint(runtimeID)
		}
		if err := ValidateRuntimeEntrypoint(runtimeID, entrypoint); err != nil {
			return err
		}
		info, exists, err := EnsureNoSymlinkTree(filepath.Join(accountDir, "app"), entrypoint)
		if err != nil {
			return err
		}
		if !exists || !info.Mode().IsRegular() {
			return fmt.Errorf("%w: upload prebuilt artifact under app/ before apply", ErrInvalidInput)
		}
		return nil
	case RuntimeNode:
		if entrypoint == "" {
			entrypoint = DefaultNodeEntrypoint
		}
		if err := ValidateNodeEntrypoint(entrypoint); err != nil {
			return err
		}
		appDir := filepath.Join(accountDir, "app")
		info, exists, err := EnsureNoSymlinkTree(appDir, entrypoint)
		if err != nil {
			return err
		}
		if exists {
			if !info.Mode().IsRegular() {
				return fmt.Errorf("%w: node entrypoint is not a regular file", ErrInvalidInput)
			}
			return nil
		}
		if entrypoint != DefaultNodeEntrypoint {
			return fmt.Errorf("%w: configured node entrypoint %q does not exist under app/", ErrInvalidInput, entrypoint)
		}
		entries, err := os.ReadDir(appDir)
		if err != nil {
			return fmt.Errorf("read app directory: %w", err)
		}
		if len(entries) > 0 {
			return fmt.Errorf("%w: default node entrypoint %q missing in non-empty app/", ErrInvalidInput, DefaultNodeEntrypoint)
		}
		entryPath := filepath.Join(appDir, DefaultNodeEntrypoint)
		content := fmt.Sprintf(`const http = require('node:http');

const host = process.env.HOST || '127.0.0.1';
const port = Number(process.env.PORT || 20000);

const server = http.createServer((_req, res) => {
  res.writeHead(200, { 'Content-Type': 'text/plain; charset=utf-8' });
  res.end('Hosting Native Node 24 runtime ready for account %s\n');
});

server.listen(port, host);
`, username)
		if err := WriteFileExclusive(entryPath, []byte(content), 0o644); err != nil {
			if errors.Is(err, os.ErrExist) {
				return nil
			}
			return fmt.Errorf("create welcome Node server.js: %w", err)
		}
		if setOwner != nil {
			if err := setOwner(entryPath); err != nil {
				return err
			}
		}
		return nil
	default:
		return fmt.Errorf("%w: %q is not a supported runtime", ErrUnsupportedRuntime, runtimeID)
	}
}
