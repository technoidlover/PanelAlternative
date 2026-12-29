package node

import (
	"errors"
	"io/fs"
	"time"
)

const (
	// DefaultSocketPath is the production Unix domain socket path for the node agent.
	DefaultSocketPath = "/run/hosting-native/agent.sock"
	// DefaultSocketGroup is the system group permitted to connect to the agent socket.
	DefaultSocketGroup = "hosting-panel"
	// DefaultSocketMode restricts socket access to root and the hosting-panel group.
	DefaultSocketMode fs.FileMode = 0o660

	// DefaultManagedRoot is the parent directory for platform-owned hosting accounts.
	DefaultManagedRoot = "/srv/hosting-native/accounts"
	// DefaultNginxDir is the directory for platform-managed Nginx vhost files.
	DefaultNginxDir = "/etc/nginx/conf.d"
	// DefaultSystemdDir is the directory for platform-managed systemd unit files.
	DefaultSystemdDir = "/etc/systemd/system"
	// DefaultRuntimeConfigRoot stores root-owned per-account runtime configs, separate from /etc/hosting-native.
	DefaultRuntimeConfigRoot = "/etc/hosting-native-runtime"
	// DefaultRuntimeRunRoot stores per-account app runtime directories and PHP sockets.
	DefaultRuntimeRunRoot = "/run/hosting-native-apps"

	// Fixed native runtime executable paths.
	DefaultPHPFPMBinary = "/usr/sbin/php-fpm8.3"
	DefaultNodeBinary   = "/opt/hosting-native/runtimes/node24/bin/node"
	DefaultJavaBinary   = "/usr/lib/jvm/java-21-openjdk-amd64/bin/java"
	DefaultDotnetBinary = "/usr/bin/dotnet"

	// LinuxUserPrefix namespaces all platform-created Linux accounts.
	LinuxUserPrefix = "hp_"
	// NginxVhostPrefix namespaces all platform-managed Nginx vhost configs.
	NginxVhostPrefix = "hosting-native-"
	// SystemdSlicePrefix namespaces all platform-managed systemd slice units.
	SystemdSlicePrefix = "hosting-native-"
	// SystemdAppPrefix namespaces all platform-managed systemd app service units.
	SystemdAppPrefix = "hosting-native-app-"

	// OwnershipMarkerFile marks a directory as created and owned by hosting-native.
	OwnershipMarkerFile = ".hosting-native-owner"
	// OwnershipManagedBy identifies the platform inside the ownership marker.
	OwnershipManagedBy = "hosting-native"

	// Supported runtime IDs and fixed versions.
	RuntimeStatic           = "static"
	RuntimePHP              = "php"
	RuntimeNode             = "node"
	RuntimeJava             = "java"
	RuntimeDotnet           = "dotnet"
	JavaVersion21           = "21"
	DotnetVersion10         = "10.0"
	DefaultJavaEntrypoint   = "app.jar"
	DefaultDotnetEntrypoint = "App.dll"
	PHPVersion83            = "8.3"
	NodeVersion24           = "24"
	DefaultNodeEntrypoint   = "server.js"

	// Resource limit bounds defined by the Linux agent contract.
	MinCPUPercent  = 1
	MaxCPUPercent  = 1600
	MinMemoryBytes = int64(64 * 1024 * 1024)        // 64 MiB
	MaxMemoryBytes = int64(16 * 1024 * 1024 * 1024) // 16 GiB
	MinTasksMax    = 16
	MaxTasksMax    = 4096
	MinNodePort    = 20000
	MaxNodePort    = 29999

	// MaxRequestBodyBytes caps inbound JSON request bodies.
	MaxRequestBodyBytes = 64 * 1024
)

var (
	// ErrInvalidInput indicates a malformed or out-of-range client request.
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnsupportedRuntime indicates an unsupported runtime or missing runtime binary.
	ErrUnsupportedRuntime = errors.New("unsupported runtime")
	// ErrOwnershipViolation indicates an unmanaged, mismatched, or symlinked resource.
	ErrOwnershipViolation = errors.New("ownership verification failed")
	// ErrUnsupportedOS indicates a Linux-only operation invoked on another OS.
	ErrUnsupportedOS = errors.New("operation is only supported on Linux")
	// ErrBusyTimeout indicates the request timed out waiting for the mutation lock.
	ErrBusyTimeout = errors.New("agent busy: timed out waiting for mutation lock")
)

// ApplyAccountRequest is the JSON payload for POST /v1/accounts/apply.
type ApplyAccountRequest struct {
	AccountID      string         `json:"account_id"`
	Generation     int64          `json:"generation"`
	Mail           *MailConfig    `json:"mail,omitempty"`
	SFTP           *SFTPConfig    `json:"sftp,omitempty"`
	DiskBytes      int64          `json:"disk_bytes"`
	DiskUnlimited  bool           `json:"disk_unlimited,omitempty"`
	Inodes         int64          `json:"inodes"`
	Databases      []DatabaseSpec `json:"databases,omitempty"`
	Username       string         `json:"username"`
	Hostname       string         `json:"hostname"`
	Aliases        []string       `json:"aliases,omitempty"`
	Suspended      bool           `json:"suspended"`
	CPUPercent     int            `json:"cpu_percent"`
	MemoryBytes    int64          `json:"memory_bytes"`
	TasksMax       int            `json:"tasks_max"`
	Runtime        string         `json:"runtime,omitempty"`
	RuntimeVersion string         `json:"runtime_version,omitempty"`
	NodePort       int            `json:"node_port,omitempty"`
	Entrypoint     string         `json:"entrypoint,omitempty"`
}

// DeleteAccountRequest is the JSON payload for POST /v1/accounts/delete.
type DeleteAccountRequest struct {
	AccountID  string `json:"account_id"`
	Generation int64  `json:"generation"`
	Username   string `json:"username"`
}

// StatusResponse represents a successful mutation response.
type StatusResponse struct {
	Status         string `json:"status"`
	QuotaOverLimit *bool  `json:"quota_over_limit,omitempty"`
}

// ErrorResponse represents a sanitized error response without secrets.
type ErrorResponse struct {
	Error string `json:"error"`
}

// HealthCapabilities advertises what the node agent currently enforces.
type HealthCapabilities struct {
	DiskQuotaEnforced               bool `json:"disk_quota_enforced"`
	PerTenantStaticCgroupAccounting bool `json:"per_tenant_static_cgroup_accounting"`
}

// HealthResponse is returned by GET /healthz.
type HealthResponse struct {
	Status            string             `json:"status"`
	OS                string             `json:"os"`
	SupportedRuntimes []string           `json:"supported_runtimes"`
	Capabilities      HealthCapabilities `json:"capabilities"`
}

// RuntimeInfo describes one platform-supported runtime in GET /v1/runtimes.
type RuntimeInfo struct {
	ID        string `json:"id"`
	Version   string `json:"version"`
	Installed bool   `json:"installed"`
}

// RuntimesResponse is returned by GET /v1/runtimes.
type RuntimesResponse struct {
	Data []RuntimeInfo `json:"data"`
}

// OwnershipMarker records platform ownership metadata for a managed account directory.
type OwnershipMarker struct {
	QuotaUID   *uint32   `json:"quota_uid,omitempty"`
	QuotaGID   *uint32   `json:"quota_gid,omitempty"`
	ManagedBy  string    `json:"managed_by"`
	Username   string    `json:"username"`
	LinuxUser  string    `json:"linux_user"`
	Hostname   string    `json:"hostname"`
	AccountDir string    `json:"account_dir"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}
