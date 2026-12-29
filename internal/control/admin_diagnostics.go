package control

import (
	"context"
	"errors"
	"net/http"
	"time"
)

var errDiagnosticsUnsupported = errors.New("diagnostics unsupported")

type adminDiagnosticsResponse struct {
	Kind        string    `json:"kind"`
	CollectedAt time.Time `json:"collected_at"`
	Data        any       `json:"data"`
}
type diagnosticService struct {
	Unit        string  `json:"unit"`
	Status      string  `json:"status"`
	Active      *string `json:"active"`
	Sub         *string `json:"sub"`
	Load        *string `json:"load"`
	MainPID     *uint64 `json:"main_pid"`
	MemoryBytes *uint64 `json:"memory_bytes"`
}
type diagnosticSwap struct {
	TotalBytes uint64 `json:"total_bytes"`
	FreeBytes  uint64 `json:"free_bytes"`
}

type diagnosticInfo struct {
	CPUModel      statusMetric[string] `json:"cpu_model"`
	KernelRelease statusMetric[string] `json:"kernel_release"`
	OSRelease     statusMetric[string] `json:"os_release"`
}

type diagnosticServices struct {
	Info     diagnosticInfo               `json:"info"`
	Swap     statusMetric[diagnosticSwap] `json:"swap"`
	Status   string                       `json:"status"`
	Host     statusHost                   `json:"host"`
	Services []diagnosticService          `json:"services"`
}
type diagnosticProcess struct {
	StartTimeTicks uint64   `json:"start_time_ticks"`
	CPUPercent     *float64 `json:"cpu_percent"`
	startTicks     uint64
	PID            int     `json:"pid"`
	PPID           int     `json:"ppid"`
	UID            uint64  `json:"uid"`
	Username       *string `json:"username"`
	Comm           string  `json:"comm"`
	State          string  `json:"state"`
	RSSBytes       uint64  `json:"rss_bytes"`
	CPUTicks       uint64  `json:"cpu_ticks"`
}
type diagnosticProcesses struct {
	BootID           *string             `json:"boot_id"`
	SampleDurationMS *float64            `json:"sample_duration_ms"`
	CPULogicalCPUs   *int                `json:"cpu_logical_cpus"`
	Status           string              `json:"status"`
	Processes        []diagnosticProcess `json:"processes"`
	Scanned          int                 `json:"scanned"`
	Skipped          int                 `json:"skipped"`
	Truncated        bool                `json:"truncated"`
	CPUMeasurement   string              `json:"cpu_measurement"`
}
type diagnosticMount struct {
	Source         string  `json:"source"`
	Path           string  `json:"path"`
	Filesystem     string  `json:"filesystem"`
	Status         string  `json:"status"`
	TotalBytes     *uint64 `json:"total_bytes"`
	FreeBytes      *uint64 `json:"free_bytes"`
	AvailableBytes *uint64 `json:"available_bytes"`
}
type diagnosticIO struct {
	ReadBytesPerSecond  *float64 `json:"read_bytes_per_second"`
	WriteBytesPerSecond *float64 `json:"write_bytes_per_second"`
	Device              string   `json:"device"`
	ReadBytes           uint64   `json:"read_bytes"`
	WriteBytes          uint64   `json:"write_bytes"`
}
type diagnosticDisks struct {
	SampleDurationMS *float64          `json:"sample_duration_ms"`
	IOMeasurement    string            `json:"io_measurement"`
	Status           string            `json:"status"`
	Mounts           []diagnosticMount `json:"mounts"`
	IO               []diagnosticIO    `json:"io"`
	IOStatus         string            `json:"io_status"`
	Truncated        bool              `json:"truncated"`
}

func (s *Server) adminDiagnostics(w http.ResponseWriter, r *http.Request) {
	if s.Role != "admin" || current(r).AccountID != "" {
		problem(w, 403, "forbidden", "global admin credentials required")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	kind := r.PathValue("kind")
	if kind != "services" && kind != "processes" && kind != "disks" {
		problem(w, 404, "not_found", "unknown diagnostic kind")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	collector := s.AdminDiagnostics
	if collector == nil {
		collector = collectAdminDiagnostics
	}
	out, err := collector(ctx, kind)
	if err != nil {
		if errors.Is(err, errDiagnosticsUnsupported) {
			problem(w, 501, "unsupported", "diagnostics require Linux")
		} else {
			problem(w, 503, "unavailable", "diagnostics could not be collected")
		}
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, out)
}
