//go:build linux

package node

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"
)

const minManagedUID = 1000

func syncDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

// ExecCommandRunner runs system binaries directly via exec.CommandContext (no shell).
type ExecCommandRunner struct{}

// Run executes name with args using exec.CommandContext and returns combined output and exit code.
func (ExecCommandRunner) Run(ctx context.Context, name string, args ...string) ([]byte, int, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return out, 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return out, exitErr.ExitCode(), err
	}
	return out, -1, err
}

// LinuxAccountBackend implements AccountBackend for native Linux hosts.
type LinuxAccountBackend struct {
	Runner CommandRunner
	Quota  QuotaManager
}

// EnsureSupportedOS succeeds on Linux.
func (LinuxAccountBackend) EnsureSupportedOS() error {
	return nil
}

// ProbeRuntimes checks fixed executable paths on Linux and returns the runtime catalog.
func (LinuxAccountBackend) ProbeRuntimes(phpBinary, nodeBinary string) []RuntimeInfo {
	return []RuntimeInfo{
		{ID: RuntimeStatic, Version: "", Installed: true},
		{ID: RuntimePHP, Version: PHPVersion83, Installed: isExecutableBinary(phpBinary)},
		{ID: RuntimeNode, Version: NodeVersion24, Installed: isExecutableBinary(nodeBinary)},
		{ID: RuntimeJava, Version: JavaVersion21, Installed: probeManagedRuntime(RuntimeJava)},
		{ID: RuntimeDotnet, Version: DotnetVersion10, Installed: probeManagedRuntime(RuntimeDotnet)},
	}
}

// CheckRuntimeInstalled verifies that the requested runtime's fixed binary exists and is executable.
func (LinuxAccountBackend) CheckRuntimeInstalled(runtimeID, phpBinary, nodeBinary string) error {
	switch runtimeID {
	case RuntimeStatic:
		return nil
	case RuntimePHP:
		if !isExecutableBinary(phpBinary) {
			return fmt.Errorf("%w: php %s executable %s is not installed", ErrUnsupportedRuntime, PHPVersion83, phpBinary)
		}
		return nil
	case RuntimeNode:
		if !isExecutableBinary(nodeBinary) {
			return fmt.Errorf("%w: node %s executable %s is not installed", ErrUnsupportedRuntime, NodeVersion24, nodeBinary)
		}
		return nil
	case RuntimeJava, RuntimeDotnet:
		if !probeManagedRuntime(runtimeID) {
			return fmt.Errorf("%w: required %s runtime is not installed", ErrUnsupportedRuntime, runtimeID)
		}
		return nil

	default:
		return fmt.Errorf("%w: %q is not a supported runtime", ErrUnsupportedRuntime, runtimeID)
	}
}

func isExecutableBinary(path string) bool {
	if path == "" || !filepath.IsAbs(filepath.Clean(path)) {
		return false
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	return info.Mode().Perm()&0o111 != 0
}

// UserExists reports whether the named Linux user exists in the system user database.
func (LinuxAccountBackend) UserExists(_ context.Context, linuxUser string) (bool, error) {
	_, err := user.Lookup(linuxUser)
	if err == nil {
		return true, nil
	}
	var unknown user.UnknownUserError
	if errors.As(err, &unknown) {
		return false, nil
	}
	return false, err
}

// VerifyOwnershipSecurity verifies that accountDir and markerPath are non-symlinks,
// owned by root (UID 0), and not writable by group or others so the hosting UID
// cannot replace or tamper with the ownership marker.
func (LinuxAccountBackend) VerifyOwnershipSecurity(accountDir, markerPath string) error {
	dirInfo, dirExists, err := EnsureNoSymlink(accountDir)
	if err != nil {
		return err
	}
	if !dirExists || !dirInfo.IsDir() {
		return fmt.Errorf("%w: account directory missing or not a directory", ErrOwnershipViolation)
	}
	dirStat, ok := dirInfo.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("%w: unable to inspect account directory ownership", ErrOwnershipViolation)
	}
	if dirStat.Uid != 0 {
		return fmt.Errorf("%w: account directory must be owned by root", ErrOwnershipViolation)
	}
	if dirInfo.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("%w: account directory must not be group/world writable", ErrOwnershipViolation)
	}

	markerInfo, markerExists, err := EnsureNoSymlink(markerPath)
	if err != nil {
		return err
	}
	if !markerExists || !markerInfo.Mode().IsRegular() {
		return fmt.Errorf("%w: ownership marker missing or not a regular file", ErrOwnershipViolation)
	}
	markerStat, ok := markerInfo.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("%w: unable to inspect ownership marker metadata", ErrOwnershipViolation)
	}
	if markerStat.Uid != 0 || markerStat.Gid != 0 {
		return fmt.Errorf("%w: ownership marker must be owned by root:root", ErrOwnershipViolation)
	}
	if markerInfo.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("%w: ownership marker must not be group/world writable", ErrOwnershipViolation)
	}
	return nil
}

// LockdownMarker enforces root ownership and non-replaceable permissions on accountDir
// and markerPath.
func (LinuxAccountBackend) LockdownMarker(accountDir, markerPath string) error {
	if _, _, err := EnsureNoSymlink(accountDir); err != nil {
		return err
	}
	if _, _, err := EnsureNoSymlink(markerPath); err != nil {
		return err
	}
	if err := os.Chown(accountDir, 0, -1); err != nil {
		return fmt.Errorf("chown account directory owner to root: %w", err)
	}
	if err := os.Chmod(accountDir, 0o751); err != nil {
		return fmt.Errorf("chmod account directory: %w", err)
	}
	if err := os.Chown(markerPath, 0, 0); err != nil {
		return fmt.Errorf("chown ownership marker to root: %w", err)
	}
	if err := os.Chmod(markerPath, 0o644); err != nil {
		return fmt.Errorf("chmod ownership marker: %w", err)
	}
	return nil
}

// LockdownRuntimeDir ensures a per-account runtime config directory is root-owned
// and readable only by root and the account's primary group (0750).
func (LinuxAccountBackend) LockdownRuntimeDir(dir, username string) error {
	if _, _, err := EnsureNoSymlink(dir); err != nil {
		return err
	}
	u, err := user.Lookup(LinuxUsername(username))
	if err != nil {
		return fmt.Errorf("lookup linux user for runtime dir: %w", err)
	}
	_, gid, err := parseVerifiedIDs(u)
	if err != nil {
		return err
	}
	if err := os.Chown(dir, 0, gid); err != nil {
		return fmt.Errorf("chown runtime config dir: %w", err)
	}
	if err := os.Chmod(dir, 0o750); err != nil {
		return fmt.Errorf("chmod runtime config dir: %w", err)
	}
	return nil
}

// LockdownRuntimeFile ensures a per-account runtime config file is root-owned
// and readable by the account's primary group (0640).
func (LinuxAccountBackend) LockdownRuntimeFile(file, username string) error {
	if _, _, err := EnsureNoSymlink(file); err != nil {
		return err
	}
	u, err := user.Lookup(LinuxUsername(username))
	if err != nil {
		return fmt.Errorf("lookup linux user for runtime file: %w", err)
	}
	_, gid, err := parseVerifiedIDs(u)
	if err != nil {
		return err
	}
	if err := os.Chown(file, 0, gid); err != nil {
		return fmt.Errorf("chown runtime config file: %w", err)
	}
	if err := os.Chmod(file, 0o640); err != nil {
		return fmt.Errorf("chmod runtime config file: %w", err)
	}
	return nil
}

// EnsureAccount creates or reconciles the namespaced Linux account, account directory,
// and writable public_html, app, and private directories.
func (b LinuxAccountBackend) EnsureAccount(
	ctx context.Context,
	managedRoot, username, linuxUser, accountDir, publicHTMLDir string,
	suspended bool,
) error {
	if err := ValidateUsername(username); err != nil {
		return err
	}
	if linuxUser != LinuxUsername(username) {
		return fmt.Errorf("%w: unexpected linux username", ErrOwnershipViolation)
	}
	if err := os.MkdirAll(managedRoot, 0o711); err != nil {
		return fmt.Errorf("create managed root: %w", err)
	}

	markerPath := filepath.Join(accountDir, OwnershipMarkerFile)
	if _, err := ReadAndVerifyOwnershipMarker(accountDir, username); err != nil {
		return err
	}
	if err := b.VerifyOwnershipSecurity(accountDir, markerPath); err != nil {
		return err
	}

	// Refuse early if an existing Linux user has a non-matching home directory or reserved UID/GID.
	if existing, lookupErr := user.Lookup(linuxUser); lookupErr == nil {
		if err := verifyLinuxUserOwnership(existing, accountDir); err != nil {
			return err
		}
	} else {
		var unknown user.UnknownUserError
		if !errors.As(lookupErr, &unknown) {
			return fmt.Errorf("lookup linux user: %w", lookupErr)
		}
	}

	u, err := lookupOrCreateLinuxUser(ctx, b.Runner, linuxUser, accountDir)
	if err != nil {
		return err
	}

	uid, gid, err := parseVerifiedIDs(u)
	if err != nil {
		return err
	}
	if b.Quota != nil {
		if err := b.Quota.Claim(ctx, username, accountDir, uint32(uid), uint32(gid)); err != nil {
			return err
		}
	}

	// Keep accountDir owned by root:<gid> mode 0751 so the hosting user cannot
	// remove or replace the root-owned ownership marker, while Nginx workers can
	// traverse into public_html.
	if err := os.Chmod(accountDir, 0o751); err != nil {
		return fmt.Errorf("chmod account directory: %w", err)
	}
	if err := os.Chown(accountDir, 0, gid); err != nil {
		return fmt.Errorf("chown account directory: %w", err)
	}

	if err := ensureOwnedDir(publicHTMLDir, uid, gid, 0o755); err != nil {
		return err
	}
	if err := ensureOwnedDir(filepath.Join(accountDir, "app"), uid, gid, 0o750); err != nil {
		return err
	}
	if err := ensureOwnedDir(filepath.Join(accountDir, "private"), uid, gid, 0o750); err != nil {
		return err
	}
	if err := ensureAccountTmp(accountDir, uid, gid); err != nil {
		return err
	}

	expireVal := ""
	if suspended {
		expireVal = "1"
	}
	if out, _, err := b.Runner.Run(ctx, "usermod", "--expiredate", expireVal, linuxUser); err != nil {
		return fmt.Errorf("update user suspension state: %s", sanitizeCommandOutput(out, err))
	}
	return nil
}

func ensureOwnedDir(dirPath string, uid, gid int, mode os.FileMode) error {
	info, exists, err := EnsureNoSymlink(dirPath)
	if err != nil {
		return err
	}
	if exists && !info.IsDir() {
		return fmt.Errorf("%w: %s exists and is not a directory", ErrOwnershipViolation, filepath.Base(dirPath))
	}
	if !exists {
		if err := os.Mkdir(dirPath, mode); err != nil {
			return fmt.Errorf("create %s directory: %w", filepath.Base(dirPath), err)
		}
	}
	if err := os.Chmod(dirPath, mode); err != nil {
		return fmt.Errorf("chmod %s directory: %w", filepath.Base(dirPath), err)
	}
	if err := os.Chown(dirPath, uid, gid); err != nil {
		return fmt.Errorf("chown %s directory: %w", filepath.Base(dirPath), err)
	}
	return nil
}

func ensureAccountTmp(home string, uid, gid int) error {
	parent, err := os.Lstat(home)
	if err != nil {
		return err
	}
	st, ok := parent.Sys().(*syscall.Stat_t)
	if !ok || !parent.IsDir() || st.Uid != 0 || parent.Mode().Perm()&0o022 != 0 {
		return ErrOwnershipViolation
	}
	path := filepath.Join(home, "tmp")
	info, exists, err := EnsureNoSymlink(path)
	if err != nil {
		return err
	}
	if exists {
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok || !info.IsDir() || st.Uid != uint32(uid) || st.Gid != uint32(gid) || info.Mode().Perm() != 0o700 {
			return ErrOwnershipViolation
		}
		return nil
	}
	if err = os.Mkdir(path, 0o700); err != nil {
		return err
	}
	return os.Chown(path, uid, gid)
}

// EnsureRuntimeContent verifies entrypoints and creates welcome files safely with O_EXCL
// owned by the hosting UID/GID when the target directory is fresh and empty.
func (LinuxAccountBackend) EnsureRuntimeContent(
	_ context.Context,
	username, linuxUser, accountDir, runtimeID, entrypoint string,
) error {
	u, err := user.Lookup(linuxUser)
	if err != nil {
		return fmt.Errorf("lookup linux user for runtime content: %w", err)
	}
	uid, gid, err := parseVerifiedIDs(u)
	if err != nil {
		return err
	}
	if err := verifyLinuxUserOwnership(u, accountDir); err != nil {
		return err
	}
	if runtimeID == RuntimeJava || runtimeID == RuntimeDotnet {
		return validateManagedArtifact(accountDir, runtimeID, entrypoint, uint32(uid))
	}

	return EnsureWelcomeRuntimeFiles(accountDir, username, runtimeID, entrypoint, func(path string) error {
		if err := os.Chown(path, uid, gid); err != nil {
			return fmt.Errorf("chown runtime welcome file: %w", err)
		}
		return nil
	})
}

// EnsurePHPSocketAccess ensures the runtime dir exists (0750, uid:gid) and grants
// www-data membership in this hosting account's primary group via structured usermod args.
func (b LinuxAccountBackend) EnsurePHPSocketAccess(ctx context.Context, username, linuxUser, runtimeRunRoot string) error {
	if _, err := user.Lookup("www-data"); err != nil {
		return fmt.Errorf("lookup www-data user for PHP socket access: %w", err)
	}
	u, err := user.Lookup(linuxUser)
	if err != nil {
		return fmt.Errorf("lookup linux user for PHP socket access: %w", err)
	}
	uid, gid, err := parseVerifiedIDs(u)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(runtimeRunRoot, 0o711); err != nil {
		return fmt.Errorf("create runtime run root: %w", err)
	}
	runDir, err := RuntimeRunDir(runtimeRunRoot, username)
	if err != nil {
		return err
	}
	if err := ensureOwnedDir(runDir, uid, gid, 0o750); err != nil {
		return err
	}

	if out, _, err := b.Runner.Run(ctx, "usermod", "--append", "--groups", linuxUser, "www-data"); err != nil {
		return fmt.Errorf("grant www-data membership in %s group: %s", linuxUser, sanitizeCommandOutput(out, err))
	}
	return nil
}

// DeleteUser removes www-data from the hosting group if present, then removes the
// namespaced Linux user after verifying UID and home directory match.
func (b LinuxAccountBackend) DeleteUser(ctx context.Context, linuxUser, accountDir string) error {
	u, err := user.Lookup(linuxUser)
	if err != nil {
		var unknown user.UnknownUserError
		if errors.As(err, &unknown) {
			return nil
		}
		return fmt.Errorf("lookup user: %w", err)
	}
	if err := verifyLinuxUserOwnership(u, accountDir); err != nil {
		return err
	}

	// Remove www-data from the per-account group so userdel cleans up the group cleanly.
	if _, err := user.Lookup("www-data"); err == nil {
		_, _, _ = b.Runner.Run(ctx, "gpasswd", "--delete", "www-data", linuxUser)
	}

	if out, exitCode, err := b.Runner.Run(ctx, "userdel", linuxUser); err != nil && exitCode != 6 {
		return fmt.Errorf("delete linux user failed: %s", sanitizeCommandOutput(out, err))
	}
	return nil
}

func lookupOrCreateLinuxUser(ctx context.Context, runner CommandRunner, linuxUser, accountDir string) (*user.User, error) {
	u, err := user.Lookup(linuxUser)
	if err == nil {
		if err := verifyLinuxUserOwnership(u, accountDir); err != nil {
			return nil, err
		}
		return u, nil
	}
	var unknown user.UnknownUserError
	if !errors.As(err, &unknown) {
		return nil, fmt.Errorf("lookup linux user: %w", err)
	}

	shell := detectNologinShell()
	out, _, err := runner.Run(
		ctx,
		"useradd",
		"--home-dir", filepath.Clean(accountDir),
		"--no-create-home",
		"--shell", shell,
		"--user-group",
		linuxUser,
	)
	if err != nil {
		return nil, fmt.Errorf("create linux user failed: %s", sanitizeCommandOutput(out, err))
	}

	u, err = user.Lookup(linuxUser)
	if err != nil {
		return nil, fmt.Errorf("lookup created linux user: %w", err)
	}
	if err := verifyLinuxUserOwnership(u, accountDir); err != nil {
		return nil, err
	}
	return u, nil
}

func verifyLinuxUserOwnership(u *user.User, accountDir string) error {
	if _, _, err := parseVerifiedIDs(u); err != nil {
		return err
	}
	if filepath.Clean(u.HomeDir) != filepath.Clean(accountDir) {
		return fmt.Errorf("%w: existing linux user home directory mismatch", ErrOwnershipViolation)
	}
	return nil
}

func parseVerifiedIDs(u *user.User) (int, int, error) {
	uid, err := strconv.Atoi(u.Uid)
	if err != nil || uid < minManagedUID {
		return 0, 0, fmt.Errorf("%w: linux account UID must be >= %d", ErrOwnershipViolation, minManagedUID)
	}
	gid, err := strconv.Atoi(u.Gid)
	if err != nil || gid < minManagedUID {
		return 0, 0, fmt.Errorf("%w: linux account GID must be >= %d", ErrOwnershipViolation, minManagedUID)
	}
	return uid, gid, nil
}

func detectNologinShell() string {
	for _, candidate := range []string{"/usr/sbin/nologin", "/sbin/nologin", "/bin/false"} {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return "/usr/sbin/nologin"
}

// PrepareUnixSocket creates the group-restricted Unix domain socket with mode 0660.
func PrepareUnixSocket(socketPath, groupName string) (net.Listener, error) {
	if socketPath == "" {
		return nil, fmt.Errorf("%w: socket path is required", ErrInvalidInput)
	}
	cleanSock := filepath.Clean(socketPath)
	if !filepath.IsAbs(cleanSock) {
		return nil, fmt.Errorf("%w: socket path must be absolute", ErrInvalidInput)
	}

	gid := -1
	if groupName != "" {
		grp, err := user.LookupGroup(groupName)
		if err != nil {
			return nil, fmt.Errorf("lookup socket group %q: %w", groupName, err)
		}
		parsed, err := strconv.Atoi(grp.Gid)
		if err != nil {
			return nil, fmt.Errorf("invalid gid for group %q: %w", groupName, err)
		}
		gid = parsed
	}

	sockDir := filepath.Dir(cleanSock)
	if err := os.MkdirAll(sockDir, 0o750); err != nil {
		return nil, fmt.Errorf("create socket directory: %w", err)
	}
	if err := os.Chmod(sockDir, 0o750); err != nil {
		return nil, fmt.Errorf("chmod socket directory: %w", err)
	}
	if gid >= 0 {
		if err := os.Chown(sockDir, -1, gid); err != nil {
			return nil, fmt.Errorf("chown socket directory: %w", err)
		}
	}

	if info, err := os.Lstat(cleanSock); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("%w: existing non-socket path at %s", ErrOwnershipViolation, cleanSock)
		}
		if err := os.Remove(cleanSock); err != nil {
			return nil, fmt.Errorf("remove stale socket: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("stat socket path: %w", err)
	}

	ln, err := net.Listen("unix", cleanSock)
	if err != nil {
		return nil, fmt.Errorf("listen on unix socket: %w", err)
	}
	if gid >= 0 {
		if err := os.Chown(cleanSock, -1, gid); err != nil {
			_ = ln.Close()
			_ = os.Remove(cleanSock)
			return nil, fmt.Errorf("chown unix socket: %w", err)
		}
	}
	if err := os.Chmod(cleanSock, DefaultSocketMode); err != nil {
		_ = ln.Close()
		_ = os.Remove(cleanSock)
		return nil, fmt.Errorf("chmod unix socket: %w", err)
	}
	return ln, nil
}
