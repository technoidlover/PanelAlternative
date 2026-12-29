package node

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var (
	usernamePattern      = regexp.MustCompile(`^[a-z][a-z0-9]{2,23}$`)
	hostnameLabelPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
	entrypointSegPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
)

// ValidateUsername checks that username matches ^[a-z][a-z0-9]{2,23}$.
func ValidateUsername(username string) error {
	if !usernamePattern.MatchString(username) {
		return fmt.Errorf("%w: username must match ^[a-z][a-z0-9]{2,23}$", ErrInvalidInput)
	}
	return nil
}

// NormalizeAndValidateHostname validates a non-wildcard DNS hostname and returns
// its canonical lowercase form.
func NormalizeAndValidateHostname(raw string) (string, error) {
	if raw == "" || raw != strings.TrimSpace(raw) {
		return "", fmt.Errorf("%w: hostname must be non-empty without surrounding whitespace", ErrInvalidInput)
	}
	if len(raw) > 253 {
		return "", fmt.Errorf("%w: hostname exceeds 253 bytes", ErrInvalidInput)
	}
	for i := 0; i < len(raw); i++ {
		b := raw[i]
		if b < 0x20 || b > 0x7e {
			return "", fmt.Errorf("%w: hostname must contain ASCII characters only", ErrInvalidInput)
		}
		if b == '*' {
			return "", fmt.Errorf("%w: wildcard hostnames are not allowed", ErrInvalidInput)
		}
	}

	host := strings.ToLower(raw)
	if strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") {
		return "", fmt.Errorf("%w: hostname must not have leading or trailing dots", ErrInvalidInput)
	}

	labels := strings.Split(host, ".")
	if len(labels) < 2 {
		return "", fmt.Errorf("%w: hostname must be a multi-label DNS name", ErrInvalidInput)
	}
	for _, label := range labels {
		if !hostnameLabelPattern.MatchString(label) {
			return "", fmt.Errorf("%w: invalid DNS hostname label", ErrInvalidInput)
		}
	}

	tld := labels[len(labels)-1]
	hasAlpha := false
	for i := 0; i < len(tld); i++ {
		if tld[i] >= 'a' && tld[i] <= 'z' {
			hasAlpha = true
			break
		}
	}
	if !hasAlpha {
		return "", fmt.Errorf("%w: hostname TLD must not be all-numeric", ErrInvalidInput)
	}

	return host, nil
}

const MaxAliases = 20

func normalizeAliases(primary string, raw []string) ([]string, error) {
	if len(raw) > MaxAliases {
		return nil, fmt.Errorf("%w: at most %d aliases are allowed", ErrInvalidInput, MaxAliases)
	}
	aliases := slices.Clone(raw)
	seen := map[string]bool{primary: true}
	for i, value := range raw {
		host, err := NormalizeAndValidateHostname(value)
		if err != nil {
			return nil, fmt.Errorf("alias: %w", err)
		}
		if seen[host] {
			return nil, fmt.Errorf("%w: alias duplicates primary hostname or another alias", ErrInvalidInput)
		}
		seen[host] = true
		aliases[i] = host
	}
	slices.Sort(aliases)
	return aliases, nil
}

// ValidateNodeEntrypoint validates a relative Node.js entrypoint path under <accountDir>/app.
func ValidateNodeEntrypoint(raw string) error {
	if raw == "" || raw != strings.TrimSpace(raw) {
		return fmt.Errorf("%w: entrypoint must be non-empty without surrounding whitespace", ErrInvalidInput)
	}
	if len(raw) > 255 {
		return fmt.Errorf("%w: entrypoint exceeds 255 bytes", ErrInvalidInput)
	}
	if strings.HasPrefix(raw, "/") || strings.Contains(raw, `\`) || strings.Contains(raw, ":") || strings.Contains(raw, "..") {
		return fmt.Errorf("%w: entrypoint must be a relative path without parent or drive segments", ErrInvalidInput)
	}
	for i := 0; i < len(raw); i++ {
		b := raw[i]
		if b <= 0x20 || b >= 0x7f {
			return fmt.Errorf("%w: entrypoint contains invalid whitespace or control character", ErrInvalidInput)
		}
	}
	if strings.ContainsAny(raw, `'"`+"`"+`;|&$()*?{}[]!~<>`) {
		return fmt.Errorf("%w: entrypoint contains disallowed characters", ErrInvalidInput)
	}

	segments := strings.Split(raw, "/")
	for _, seg := range segments {
		if seg == "" || seg == "." || seg == ".." || !entrypointSegPattern.MatchString(seg) {
			return fmt.Errorf("%w: invalid entrypoint path segment", ErrInvalidInput)
		}
	}

	if !strings.HasSuffix(raw, ".js") && !strings.HasSuffix(raw, ".mjs") && !strings.HasSuffix(raw, ".cjs") {
		return fmt.Errorf("%w: entrypoint must end with .js, .mjs, or .cjs", ErrInvalidInput)
	}
	return nil
}

func defaultTCPEntrypoint(runtimeID string) string {
	switch runtimeID {
	case RuntimeJava:
		return DefaultJavaEntrypoint
	case RuntimeDotnet:
		return DefaultDotnetEntrypoint
	default:
		return DefaultNodeEntrypoint
	}
}

func ValidateRuntimeEntrypoint(runtimeID, raw string) error {
	if runtimeID == RuntimeNode {
		return ValidateNodeEntrypoint(raw)
	}
	extension := ".jar"
	if runtimeID == RuntimeDotnet {
		extension = ".dll"
	} else if runtimeID != RuntimeJava {
		return ErrUnsupportedRuntime
	}
	if len(raw) > 128 || !strings.HasSuffix(raw, extension) {
		return fmt.Errorf("%w: entrypoint must be <=128 bytes and end with %s", ErrInvalidInput, extension)
	}
	// Reuse the Node path grammar after replacing only the extension.
	return ValidateNodeEntrypoint(strings.TrimSuffix(raw, extension) + ".js")
}

// ValidateApplyRequest validates and normalizes an account reconciliation request.
func ValidateApplyRequest(req *ApplyAccountRequest) error {
	if req == nil {
		return fmt.Errorf("%w: request is required", ErrInvalidInput)
	}
	if err := ValidateUsername(req.Username); err != nil {
		return err
	}
	if err := ValidateSFTPConfig(req.SFTP); err != nil {
		return err
	}
	if err := ValidateDatabaseSpecs(req.Databases); err != nil {
		return err
	}
	if err := validateApplyQuotaLimits(req, true); err != nil {
		return err
	}
	host, err := NormalizeAndValidateHostname(req.Hostname)
	if err != nil {
		return err
	}
	req.Hostname = host
	req.Aliases, err = normalizeAliases(host, req.Aliases)
	if err != nil {
		return err
	}

	if req.Runtime == "" {
		req.Runtime = RuntimeStatic
	}

	switch req.Runtime {
	case RuntimeStatic:
		if req.RuntimeVersion != "" {
			return fmt.Errorf("%w: static runtime_version must be empty", ErrInvalidInput)
		}
		if req.NodePort != 0 {
			return fmt.Errorf("%w: node_port is only valid for node runtime", ErrInvalidInput)
		}
		if req.Entrypoint != "" {
			return fmt.Errorf("%w: entrypoint is only valid for node runtime", ErrInvalidInput)
		}
	case RuntimePHP:
		if req.RuntimeVersion == "" {
			req.RuntimeVersion = PHPVersion83
		} else if req.RuntimeVersion != PHPVersion83 {
			return fmt.Errorf("%w: only php runtime_version %q is supported", ErrUnsupportedRuntime, PHPVersion83)
		}
		if req.NodePort != 0 {
			return fmt.Errorf("%w: node_port is only valid for node runtime", ErrInvalidInput)
		}
		if req.Entrypoint != "" {
			return fmt.Errorf("%w: entrypoint is only valid for node runtime", ErrInvalidInput)
		}
	case RuntimeNode, RuntimeJava, RuntimeDotnet:
		version := NodeVersion24
		if req.Runtime == RuntimeJava {
			version = JavaVersion21
		}
		if req.Runtime == RuntimeDotnet {
			version = DotnetVersion10
		}
		if req.RuntimeVersion == "" {
			req.RuntimeVersion = version
		} else if req.RuntimeVersion != version {
			return fmt.Errorf("%w: only %s runtime_version %q is supported", ErrUnsupportedRuntime, req.Runtime, version)
		}
		if req.NodePort < MinNodePort || req.NodePort > MaxNodePort {
			return fmt.Errorf("%w: node_port must be between %d and %d", ErrInvalidInput, MinNodePort, MaxNodePort)
		}
		if req.Entrypoint == "" {
			req.Entrypoint = defaultTCPEntrypoint(req.Runtime)
		}
		if err := ValidateRuntimeEntrypoint(req.Runtime, req.Entrypoint); err != nil {
			return err
		}
	default:
		return fmt.Errorf("%w: %q is not a supported runtime", ErrUnsupportedRuntime, req.Runtime)
	}

	if req.CPUPercent < MinCPUPercent || req.CPUPercent > MaxCPUPercent {
		return fmt.Errorf("%w: cpu_percent must be between %d and %d", ErrInvalidInput, MinCPUPercent, MaxCPUPercent)
	}
	if req.MemoryBytes < MinMemoryBytes || req.MemoryBytes > MaxMemoryBytes {
		return fmt.Errorf("%w: memory_bytes must be between %d and %d", ErrInvalidInput, MinMemoryBytes, MaxMemoryBytes)
	}
	if req.TasksMax < MinTasksMax || req.TasksMax > MaxTasksMax {
		return fmt.Errorf("%w: tasks_max must be between %d and %d", ErrInvalidInput, MinTasksMax, MaxTasksMax)
	}
	return nil
}

// ValidateDeleteRequest validates an account deletion request.
func ValidateDeleteRequest(req *DeleteAccountRequest) error {
	if req == nil {
		return fmt.Errorf("%w: request is required", ErrInvalidInput)
	}
	return ValidateUsername(req.Username)
}

// LinuxUsername returns the namespaced Linux username for a hosting account.
func LinuxUsername(username string) string {
	return LinuxUserPrefix + username
}

// SystemdSliceName returns the systemd slice unit name for a hosting account.
func SystemdSliceName(username string) string {
	return SystemdSlicePrefix + username + ".slice"
}

// SystemdAppServiceName returns the systemd app service unit name for a hosting account.
func SystemdAppServiceName(username string) string {
	return SystemdAppPrefix + username + ".service"
}

// ManagedAccountDir returns the verified account directory directly beneath managedRoot.
func ManagedAccountDir(managedRoot, username string) (string, error) {
	if err := ValidateUsername(username); err != nil {
		return "", err
	}
	return safeChildPath(managedRoot, username)
}

// NginxVhostPath returns the verified Nginx vhost config path beneath nginxDir.
func NginxVhostPath(nginxDir, username string) (string, error) {
	if err := ValidateUsername(username); err != nil {
		return "", err
	}
	return safeChildPath(nginxDir, NginxVhostPrefix+username+".conf")
}

// SystemdSlicePath returns the verified systemd slice path beneath systemdDir.
func SystemdSlicePath(systemdDir, username string) (string, error) {
	if err := ValidateUsername(username); err != nil {
		return "", err
	}
	return safeChildPath(systemdDir, SystemdSliceName(username))
}

// SystemdAppServicePath returns the verified systemd app service unit path beneath systemdDir.
func SystemdAppServicePath(systemdDir, username string) (string, error) {
	if err := ValidateUsername(username); err != nil {
		return "", err
	}
	return safeChildPath(systemdDir, SystemdAppServiceName(username))
}

// RuntimeConfigDir returns the verified root-owned runtime config directory for username.
func RuntimeConfigDir(configRoot, username string) (string, error) {
	if err := ValidateUsername(username); err != nil {
		return "", err
	}
	return safeChildPath(configRoot, username)
}

// RuntimeRunDir returns the verified runtime state/socket directory for username.
func RuntimeRunDir(runRoot, username string) (string, error) {
	if err := ValidateUsername(username); err != nil {
		return "", err
	}
	return safeChildPath(runRoot, username)
}

// PHPSocketPath returns the verified PHP-FPM Unix socket path for username.
func PHPSocketPath(runRoot, username string) (string, error) {
	dir, err := RuntimeRunDir(runRoot, username)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "php-fpm.sock"), nil
}

func safeChildPath(baseDir, childName string) (string, error) {
	if baseDir == "" {
		return "", fmt.Errorf("%w: base directory is required", ErrInvalidInput)
	}
	if !isAbsPath(baseDir) {
		return "", fmt.Errorf("%w: base directory must be absolute", ErrInvalidInput)
	}
	cleanBase := filepath.Clean(baseDir)
	if childName == "" || childName == "." || childName == ".." || strings.ContainsAny(childName, `/\`) {
		return "", fmt.Errorf("%w: invalid child path component", ErrInvalidInput)
	}
	target := filepath.Join(cleanBase, childName)
	rel, err := filepath.Rel(cleanBase, target)
	if err != nil || rel != childName || filepath.Dir(target) != cleanBase {
		return "", fmt.Errorf("%w: resolved path escapes base directory", ErrOwnershipViolation)
	}
	return target, nil
}

func isAbsPath(p string) bool {
	return strings.HasPrefix(filepath.ToSlash(p), "/") || filepath.IsAbs(filepath.Clean(p))
}
