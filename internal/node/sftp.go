package node

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	DefaultSFTPConfigRoot = "/etc/hosting-native-sftp"
	DefaultSFTPJailRoot   = "/srv/hosting-native/sftp-jails"
	MinSFTPPort           = 30000
	MaxSFTPPort           = 39999
)

type SFTPConfig struct {
	Enabled    bool     `json:"enabled"`
	Port       int      `json:"port"`
	PublicKeys []string `json:"public_keys"`
}

type SFTPStatus struct {
	Available       bool   `json:"available"`
	Running         bool   `json:"running"`
	HostPublicKey   string `json:"host_public_key"`
	HostFingerprint string `json:"host_fingerprint"`
}

type SFTPExecutor interface {
	Apply(context.Context, string, *SFTPConfig) error
	Stop(context.Context, string) error
	Remove(context.Context, string) error
	Status(context.Context, string) (SFTPStatus, error)
}

type SFTPManagerConfig struct {
	ManagedRoot string
	ConfigRoot  string
	JailRoot    string
	SystemdDir  string
	Runner      CommandRunner
}

type SFTPManager struct{ cfg SFTPManagerConfig }

func NewSFTPManager(cfg SFTPManagerConfig) *SFTPManager {
	if cfg.ManagedRoot == "" {
		cfg.ManagedRoot = DefaultManagedRoot
	}
	if cfg.ConfigRoot == "" {
		cfg.ConfigRoot = DefaultSFTPConfigRoot
	}
	if cfg.JailRoot == "" {
		cfg.JailRoot = DefaultSFTPJailRoot
	}
	if cfg.SystemdDir == "" {
		cfg.SystemdDir = DefaultSystemdDir
	}
	if cfg.Runner == nil {
		cfg.Runner = ExecCommandRunner{}
	}
	return &SFTPManager{cfg: cfg}
}

func (r *Reconciler) SFTPStatus(ctx context.Context, username string) (SFTPStatus, error) {
	if err := ValidateUsername(username); err != nil {
		return SFTPStatus{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	release, err := r.acquireLock(ctx)
	if err != nil {
		return SFTPStatus{}, err
	}
	defer release()
	if r.cfg.SFTP == nil {
		return SFTPStatus{}, fmt.Errorf("SFTP manager unavailable")
	}
	account, err := ManagedAccountDir(r.cfg.ManagedRoot, username)
	if err != nil {
		return SFTPStatus{}, err
	}
	claim, err := deletionClaimPath(r.cfg.ManagedRoot, username)
	if err != nil {
		return SFTPStatus{}, err
	}
	if _, exists, err := EnsureNoSymlink(claim); err != nil {
		return SFTPStatus{}, err
	} else if exists {
		return SFTPStatus{}, ErrOwnershipViolation
	}
	if _, err := ReadAndVerifyOwnershipMarker(account, username); err != nil {
		return SFTPStatus{}, err
	}
	if err := r.cfg.Backend.VerifyOwnershipSecurity(account, filepath.Join(account, OwnershipMarkerFile)); err != nil {
		return SFTPStatus{}, err
	}
	return r.cfg.SFTP.Status(ctx, username)
}

// ValidateSFTPPublicKey accepts exactly the canonical Ed25519 wire encoding.
func ValidateSFTPPublicKey(key string) error {
	const prefix = "ssh-ed25519 "
	if !strings.HasPrefix(key, prefix) || len(key) != len(prefix)+68 {
		return fmt.Errorf("%w: SFTP key must be canonical ssh-ed25519 without options or comments", ErrInvalidInput)
	}
	wire, err := base64.StdEncoding.Strict().DecodeString(strings.TrimPrefix(key, prefix))
	if err != nil || len(wire) != 51 || binary.BigEndian.Uint32(wire[:4]) != 11 || string(wire[4:15]) != "ssh-ed25519" || binary.BigEndian.Uint32(wire[15:19]) != 32 || base64.StdEncoding.EncodeToString(wire) != key[len(prefix):] {
		return fmt.Errorf("%w: malformed SFTP Ed25519 key", ErrInvalidInput)
	}
	return nil
}

func ValidateSFTPConfig(cfg *SFTPConfig) error {
	if cfg == nil {
		return nil
	}
	if (cfg.Port != 0 && (cfg.Port < MinSFTPPort || cfg.Port > MaxSFTPPort)) || (cfg.Enabled && cfg.Port == 0) {
		return fmt.Errorf("%w: SFTP port must be 30000..39999 (zero only when disabled)", ErrInvalidInput)
	}
	if len(cfg.PublicKeys) > 10 || (cfg.Enabled && len(cfg.PublicKeys) == 0) {
		return fmt.Errorf("%w: SFTP requires at most ten keys and at least one when enabled", ErrInvalidInput)
	}
	seen := map[string]bool{}
	for _, key := range cfg.PublicKeys {
		if err := ValidateSFTPPublicKey(key); err != nil {
			return err
		}
		if seen[key] {
			return fmt.Errorf("%w: duplicate SFTP key", ErrInvalidInput)
		}
		seen[key] = true
	}
	return nil
}

func sftpFingerprint(key string) string {
	wire, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(key, "ssh-ed25519 "))
	hash := sha256.Sum256(wire)
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(hash[:])
}

func SFTPServiceName(username string) string { return "hosting-native-sftp-" + username + ".service" }

type sftpPaths struct{ config, jail, claim, unit, account string }

func (m *SFTPManager) paths(username string) (sftpPaths, error) {
	if err := ValidateUsername(username); err != nil {
		return sftpPaths{}, err
	}
	for _, path := range []string{m.cfg.ManagedRoot, m.cfg.ConfigRoot, m.cfg.JailRoot, m.cfg.SystemdDir} {
		if !filepath.IsAbs(path) || (filepath.Separator == '/' && strings.IndexFunc(path, func(c rune) bool {
			return !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("/._-", c))
		}) >= 0) {
			return sftpPaths{}, fmt.Errorf("%w: unsafe SFTP root path", ErrInvalidInput)
		}
	}
	return sftpPaths{filepath.Join(m.cfg.ConfigRoot, username), filepath.Join(m.cfg.JailRoot, username), filepath.Join(m.cfg.JailRoot, "."+username+".owner"), filepath.Join(m.cfg.SystemdDir, SFTPServiceName(username)), filepath.Join(m.cfg.ManagedRoot, username)}, nil
}

func sftpClaim(username string) []byte { return []byte("hosting-native-sftp-v1\n" + username + "\n") }

func sftpCheck(path string, dir bool, mode os.FileMode) error {
	info, exists, err := EnsureNoSymlink(path)
	if err != nil {
		return err
	}
	if !exists || info.IsDir() != dir || (!dir && !info.Mode().IsRegular()) {
		return fmt.Errorf("%w: missing or invalid SFTP artifact %s", ErrOwnershipViolation, path)
	}
	return sftpCheckOwnership(path, info, mode)
}

// Every ancestor is protected so tenant processes cannot swap a checked leaf.
func sftpAncestors(path string, create bool) error {
	parent := filepath.Dir(path)
	if parent != path {
		if err := sftpAncestors(parent, create); err != nil {
			return err
		}
	}
	if _, err := os.Lstat(path); err != nil {
		if !os.IsNotExist(err) || !create {
			return err
		}
		if err := os.Mkdir(path, 0o755); err != nil {
			return err
		}
		if err := sftpCheck(path, true, 0); err != nil {
			return err
		}
		if err := os.Chmod(path, 0o755); err != nil {
			return err
		}
	}
	return sftpCheck(path, true, 0)
}

func (m *SFTPManager) claim(username string, p sftpPaths) (bool, error) {
	if err := sftpAncestors(m.cfg.JailRoot, false); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	_, exists, err := EnsureNoSymlink(p.claim)
	if err != nil || !exists {
		return false, err
	}
	if err := sftpCheck(p.claim, false, 0o600); err != nil {
		return false, err
	}
	raw, err := os.ReadFile(p.claim)
	if err != nil {
		return false, err
	}
	if !bytes.Equal(raw, sftpClaim(username)) {
		return false, fmt.Errorf("%w: SFTP claim mismatch", ErrOwnershipViolation)
	}
	return true, nil
}

func (m *SFTPManager) verify(username string, p sftpPaths) error {
	for _, root := range []string{m.cfg.ConfigRoot, m.cfg.JailRoot, m.cfg.SystemdDir} {
		if err := sftpAncestors(root, false); err != nil {
			return err
		}
	}
	for _, root := range []string{m.cfg.ConfigRoot, m.cfg.JailRoot} {
		if err := sftpCheck(root, true, 0o755); err != nil {
			return err
		}
	}
	for _, dir := range []string{p.config, p.jail} {
		if err := sftpCheck(dir, true, 0o755); err != nil {
			return err
		}
	}
	for _, dir := range []string{"public_html", "app", "private", "tmp"} {
		if err := sftpCheck(filepath.Join(p.jail, dir), true, 0o755); err != nil {
			return err
		}
	}
	for name, mode := range map[string]os.FileMode{"sshd_config": 0o644, "authorized_keys": 0o644, "ssh_host_ed25519_key": 0o600, "ssh_host_ed25519_key.pub": 0o644} {
		if err := sftpCheck(filepath.Join(p.config, name), false, mode); err != nil {
			return err
		}
	}
	if err := sftpCheck(p.unit, false, 0o644); err != nil {
		return err
	}
	raw, err := os.ReadFile(p.unit)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(string(raw), "# hosting-native-sftp-v1 "+username+"\n") {
		return fmt.Errorf("%w: unowned SFTP unit", ErrOwnershipViolation)
	}
	return nil
}

func (m *SFTPManager) command(ctx context.Context, name string, args ...string) error {
	_, code, err := m.cfg.Runner.Run(ctx, name, args...)
	if err != nil || code != 0 {
		return fmt.Errorf("SFTP %s failed (exit %d)", filepath.Base(name), code)
	}
	return nil
}

func (m *SFTPManager) stopped(ctx context.Context, username string) error {
	_, code, err := m.cfg.Runner.Run(ctx, "systemctl", "stop", SFTPServiceName(username))
	if (err != nil || code != 0) && code != 5 {
		return fmt.Errorf("stop SFTP failed")
	}
	_, code, err = m.cfg.Runner.Run(ctx, "systemctl", "disable", SFTPServiceName(username))
	if err != nil || code != 0 {
		// A partially created/deleted claim can legitimately have no unit yet.
		if _, exists, pathErr := EnsureNoSymlink(filepath.Join(m.cfg.SystemdDir, SFTPServiceName(username))); pathErr != nil || exists {
			return fmt.Errorf("disable SFTP failed")
		}
	}
	state, err := m.serviceState(ctx, username)
	if err != nil {
		return err
	}
	if state["ActiveState"] != "inactive" && state["ActiveState"] != "failed" {
		return fmt.Errorf("SFTP service did not stop")
	}
	return nil
}

func (m *SFTPManager) serviceState(ctx context.Context, username string) (map[string]string, error) {
	out, code, err := m.cfg.Runner.Run(ctx, "systemctl", "show", SFTPServiceName(username), "--property=LoadState,ActiveState,Slice,ControlGroup")
	if err != nil || code != 0 {
		return nil, fmt.Errorf("SFTP service state unavailable")
	}
	state := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		k, v, ok := strings.Cut(line, "=")
		if ok {
			state[k] = v
		}
	}
	if state["ActiveState"] == "" {
		return nil, fmt.Errorf("SFTP service state missing")
	}
	return state, nil
}

func (m *SFTPManager) Stop(ctx context.Context, username string) error {
	p, err := m.paths(username)
	if err != nil {
		return err
	}
	owned, err := m.claim(username, p)
	if err != nil {
		return err
	}
	if !owned {
		return m.rejectUnclaimed(p)
	}
	return m.stopped(ctx, username)
}

func (m *SFTPManager) rejectUnclaimed(p sftpPaths) error {
	for _, path := range []string{p.config, p.jail, p.unit} {
		if _, exists, err := EnsureNoSymlink(path); err != nil {
			return err
		} else if exists {
			return fmt.Errorf("%w: unclaimed SFTP artifacts", ErrOwnershipViolation)
		}
	}
	return nil
}

func (m *SFTPManager) Apply(ctx context.Context, username string, cfg *SFTPConfig) (retErr error) {
	if err := ValidateSFTPConfig(cfg); err != nil {
		return err
	}
	p, err := m.paths(username)
	if err != nil {
		return err
	}
	if cfg == nil || !cfg.Enabled {
		return m.Stop(ctx, username)
	}
	if err := m.Stop(ctx, username); err != nil {
		return err
	}
	if err := sftpAncestors(p.account, false); err != nil {
		return err
	}
	if _, err := ReadAndVerifyOwnershipMarker(p.account, username); err != nil {
		return err
	}
	if err := sftpCheck(filepath.Join(p.account, OwnershipMarkerFile), false, 0); err != nil {
		return err
	}
	for _, dir := range []string{"public_html", "app", "private", "tmp"} {
		info, exists, err := EnsureNoSymlink(filepath.Join(p.account, dir))
		if err != nil {
			return err
		}
		if !exists || !info.IsDir() {
			return fmt.Errorf("%w: SFTP source directory missing", ErrOwnershipViolation)
		}
	}
	for _, root := range []string{m.cfg.ConfigRoot, m.cfg.JailRoot, m.cfg.SystemdDir} {
		if err := sftpAncestors(root, true); err != nil {
			return err
		}
	}
	owned, err := m.claim(username, p)
	if err != nil {
		return err
	}
	if owned {
		if err := m.verify(username, p); err != nil {
			return err
		}
	} else {
		if err := m.rejectUnclaimed(p); err != nil {
			return err
		}
		if err := WriteFileExclusive(p.claim, sftpClaim(username), 0o600); err != nil {
			return err
		}
		for _, dir := range []string{p.config, p.jail} {
			if err := os.Mkdir(dir, 0o755); err != nil {
				return err
			}
			if err := os.Chmod(dir, 0o755); err != nil {
				return err
			}
		}
		for _, dir := range []string{"public_html", "app", "private", "tmp"} {
			if err := os.Mkdir(filepath.Join(p.jail, dir), 0o755); err != nil {
				return err
			}
			if err := os.Chmod(filepath.Join(p.jail, dir), 0o755); err != nil {
				return err
			}
		}
		if err := m.command(ctx, "/usr/bin/ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", filepath.Join(p.config, "ssh_host_ed25519_key")); err != nil {
			return err
		}
		pub := filepath.Join(p.config, "ssh_host_ed25519_key.pub")
		if err := sftpCheck(pub, false, 0); err != nil {
			return err
		}
		if err := os.Chmod(pub, 0o644); err != nil {
			return err
		}
	}
	// Once mutation begins, errors must never leave the previous authorized sessions alive.
	defer func() {
		if retErr != nil {
			stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
			defer cancel()
			retErr = errors.Join(retErr, m.stopped(stopCtx, username))
		}
	}()
	var keys strings.Builder
	for _, key := range cfg.PublicKeys {
		keys.WriteString("restrict " + key + "\n")
	}
	config := renderSFTPConfig(username, cfg.Port, p)
	unit := renderSFTPUnit(username, p)
	for path, data := range map[string]string{filepath.Join(p.config, "authorized_keys"): keys.String(), filepath.Join(p.config, "sshd_config"): config, p.unit: unit} {
		if err := WriteFileAtomic(path, []byte(data), 0o644); err != nil {
			return err
		}
	}
	if err := m.verify(username, p); err != nil {
		return err
	}
	if _, err := m.hostKey(ctx, p); err != nil {
		return err
	}
	if err := m.command(ctx, "/usr/sbin/sshd", "-t", "-f", filepath.Join(p.config, "sshd_config")); err != nil {
		return err
	}
	if err := m.command(ctx, "systemctl", "daemon-reload"); err != nil {
		return err
	}
	if err := m.command(ctx, "systemctl", "enable", SFTPServiceName(username)); err != nil {
		return err
	}
	if err := m.command(ctx, "systemctl", "start", SFTPServiceName(username)); err != nil {
		return err
	}
	status, err := m.Status(ctx, username)
	if err != nil {
		return err
	}
	if !status.Running {
		return fmt.Errorf("SFTP failed to become active")
	}
	return nil
}

func renderSFTPConfig(username string, port int, p sftpPaths) string {
	return fmt.Sprintf(`Port %d
ListenAddress 127.0.0.1
AddressFamily inet
HostKey %s/ssh_host_ed25519_key
PidFile /run/hosting-native-sftp-%s/sshd.pid
AllowUsers %s
AuthorizedKeysFile %s/authorized_keys
AuthorizedKeysCommand none
TrustedUserCAKeys none
StrictModes yes
UsePAM yes
PubkeyAuthentication yes
PubkeyAcceptedAlgorithms ssh-ed25519
AuthenticationMethods publickey
PasswordAuthentication no
KbdInteractiveAuthentication no
PermitEmptyPasswords no
PermitRootLogin no
HostbasedAuthentication no
IgnoreRhosts yes
PermitUserEnvironment no
PermitUserRC no
PermitTTY no
DisableForwarding yes
AllowTcpForwarding no
AllowAgentForwarding no
AllowStreamLocalForwarding no
X11Forwarding no
PermitTunnel no
GatewayPorts no
ChrootDirectory %s
Subsystem sftp internal-sftp
ForceCommand internal-sftp -d /public_html -u 0022 -P symlink,hardlink
LoginGraceTime 30
MaxAuthTries 3
MaxSessions 1
MaxStartups 3:30:10
ClientAliveInterval 60
ClientAliveCountMax 2
LogLevel VERBOSE
`, port, p.config, username, LinuxUsername(username), p.config, p.jail)
}

func renderSFTPUnit(username string, p sftpPaths) string {
	var binds strings.Builder
	for _, dir := range []string{"public_html", "app", "private", "tmp"} {
		fmt.Fprintf(&binds, "BindPaths=%s/%s:%s/%s\nReadWritePaths=%s/%s\n", p.account, dir, p.jail, dir, p.jail, dir)
	}
	return fmt.Sprintf(`# hosting-native-sftp-v1 %s
[Unit]
Description=Hosting Native SFTP for %s
After=network.target
RequiresMountsFor=%s
Requires=%s
After=%s
[Service]
Type=simple
Slice=%s
ExecStartPre=/usr/sbin/sshd -t -f %s/sshd_config
ExecStart=/usr/sbin/sshd -D -e -f %s/sshd_config
KillMode=control-group
SendSIGKILL=yes
TimeoutStopSec=10
Restart=no
UMask=0022
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateMounts=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectControlGroups=yes
RestrictSUIDSGID=yes
RestrictRealtime=yes
LockPersonality=yes
InaccessiblePaths=-/run/dbus/system_bus_socket -/run/systemd/private
RuntimeDirectory=hosting-native-sftp-%s
RuntimeDirectoryMode=0755
ReadWritePaths=/run/hosting-native-sftp-%s
%s
[Install]
WantedBy=multi-user.target
`, username, username, p.account, SystemdSliceName(username), SystemdSliceName(username), SystemdSliceName(username), p.config, p.config, username, username, binds.String())
}

func (m *SFTPManager) hostKey(ctx context.Context, p sftpPaths) (string, error) {
	pub, err := os.ReadFile(filepath.Join(p.config, "ssh_host_ed25519_key.pub"))
	if err != nil {
		return "", err
	}
	fields := strings.Fields(string(pub))
	if len(fields) < 2 {
		return "", fmt.Errorf("%w: invalid SFTP host public key", ErrOwnershipViolation)
	}
	key := fields[0] + " " + fields[1]
	if err := ValidateSFTPPublicKey(key); err != nil {
		return "", fmt.Errorf("%w: invalid SFTP host key", ErrOwnershipViolation)
	}
	out, code, err := m.cfg.Runner.Run(ctx, "/usr/bin/ssh-keygen", "-y", "-P", "", "-f", filepath.Join(p.config, "ssh_host_ed25519_key"))
	derived := strings.Fields(string(out))
	if err != nil || code != 0 || len(derived) < 2 || derived[0]+" "+derived[1] != key {
		return "", fmt.Errorf("%w: SFTP host key mismatch", ErrOwnershipViolation)
	}
	return key, nil
}

func (m *SFTPManager) Status(ctx context.Context, username string) (SFTPStatus, error) {
	p, err := m.paths(username)
	if err != nil {
		return SFTPStatus{}, err
	}
	owned, err := m.claim(username, p)
	if err != nil {
		return SFTPStatus{}, err
	}
	if !owned {
		return SFTPStatus{}, m.rejectUnclaimed(p)
	}
	if err := m.verify(username, p); err != nil {
		return SFTPStatus{}, err
	}
	key, err := m.hostKey(ctx, p)
	if err != nil {
		return SFTPStatus{}, err
	}
	state, err := m.serviceState(ctx, username)
	if err != nil {
		return SFTPStatus{}, err
	}
	if state["LoadState"] != "loaded" {
		return SFTPStatus{}, fmt.Errorf("SFTP service unit unavailable")
	}
	running := state["ActiveState"] == "active"
	if running && (state["Slice"] != SystemdSliceName(username) || !strings.HasSuffix(state["ControlGroup"], "/"+SystemdSliceName(username)+"/"+SFTPServiceName(username))) {
		return SFTPStatus{}, fmt.Errorf("SFTP service outside hosting cgroup")
	}
	return SFTPStatus{Available: true, Running: running, HostPublicKey: key, HostFingerprint: sftpFingerprint(key)}, nil
}

// Remove keeps the external claim until all artifacts are gone, permitting retry after interruption.
func (m *SFTPManager) Remove(ctx context.Context, username string) error {
	p, err := m.paths(username)
	if err != nil {
		return err
	}
	owned, err := m.claim(username, p)
	if err != nil {
		return err
	}
	if !owned {
		return m.rejectUnclaimed(p)
	}
	if err := m.stopped(ctx, username); err != nil {
		return err
	}
	for _, root := range []string{m.cfg.ConfigRoot, m.cfg.JailRoot, m.cfg.SystemdDir} {
		if err := sftpAncestors(root, false); err != nil {
			return err
		}
	}
	// Check every remaining object before deleting anything, including unexpected children.
	for _, root := range []string{p.config, p.jail, p.unit} {
		if _, exists, err := EnsureNoSymlink(root); err != nil {
			return err
		} else if !exists {
			continue
		}
		if err := filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			return sftpCheck(path, d.IsDir(), 0)
		}); err != nil {
			return err
		}
	}
	if err := os.Remove(p.unit); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := m.command(ctx, "systemctl", "daemon-reload"); err != nil {
		return err
	}
	for _, dir := range []string{p.jail, p.config} {
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
	}
	for _, root := range []string{m.cfg.ConfigRoot, m.cfg.JailRoot, m.cfg.SystemdDir} {
		if err := syncDirectory(root); err != nil {
			return err
		}
	}
	if err := os.Remove(p.claim); err != nil {
		return err
	}
	return syncDirectory(m.cfg.JailRoot)
}
