package control

import (
	"context"
	"math"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// A nil value means the measurement could not be obtained, rather than zero.
type statusMetric[T any] struct {
	Status string `json:"status"`
	Value  *T     `json:"value"`
}

func statusAvailable[T any](v T) statusMetric[T] {
	return statusMetric[T]{Status: "available", Value: &v}
}
func statusUnavailable[T any]() statusMetric[T] { return statusMetric[T]{Status: "unavailable"} }

type statusMemory struct {
	TotalBytes     uint64 `json:"total_bytes"`
	AvailableBytes uint64 `json:"available_bytes"`
}
type statusFilesystem struct {
	Path           string `json:"path"`
	TotalBytes     uint64 `json:"total_bytes"`
	FreeBytes      uint64 `json:"free_bytes"`
	AvailableBytes uint64 `json:"available_bytes"`
}
type statusHost struct {
	Hostname       statusMetric[string]           `json:"hostname"`
	OS             string                         `json:"os"`
	Architecture   string                         `json:"architecture"`
	LogicalCPUs    int                            `json:"logical_cpus"`
	UptimeSeconds  statusMetric[float64]          `json:"uptime_seconds"`
	LoadAverage    statusMetric[[3]float64]       `json:"load_average"`
	Memory         statusMetric[statusMemory]     `json:"memory"`
	RootFilesystem statusMetric[statusFilesystem] `json:"root_filesystem"`
}
type statusProcess struct {
	GoHeapAllocBytes uint64 `json:"go_heap_alloc_bytes"`
	GoHeapSysBytes   uint64 `json:"go_heap_sys_bytes"`
	Goroutines       int    `json:"goroutines"`
}
type statusPool struct {
	Open      int   `json:"open"`
	InUse     int   `json:"in_use"`
	Idle      int   `json:"idle"`
	MaxOpen   int   `json:"max_open"`
	WaitCount int64 `json:"wait_count"`
}
type statusDatabase struct {
	Status      string      `json:"status"`
	Connections *statusPool `json:"connections"`
}
type statusAccounts struct {
	Active    int64 `json:"active"`
	Deleted   int64 `json:"deleted"`
	Suspended int64 `json:"suspended"`
}
type statusJobs struct {
	Queued  int64 `json:"queued"`
	Running int64 `json:"running"`
	Failed  int64 `json:"failed"`
}
type serverStatusResponse struct {
	CollectedAt time.Time                    `json:"collected_at"`
	Host        statusHost                   `json:"host"`
	Process     statusProcess                `json:"process"`
	Database    statusDatabase               `json:"database"`
	Accounts    statusMetric[statusAccounts] `json:"accounts"`
	Jobs        statusMetric[statusJobs]     `json:"jobs"`
	Agent       struct {
		Status string `json:"status"`
	} `json:"agent"`
}

func (s *Server) serverStatus(w http.ResponseWriter, r *http.Request) {
	if s.Role != "admin" || current(r).AccountID != "" {
		problem(w, http.StatusForbidden, "forbidden", "global admin credentials required")
		return
	}
	out := serverStatusResponse{
		Host:     statusHost{OS: runtime.GOOS, Architecture: runtime.GOARCH, LogicalCPUs: runtime.NumCPU(), Hostname: statusUnavailable[string]()},
		Database: statusDatabase{Status: "unavailable"},
		Accounts: statusUnavailable[statusAccounts](), Jobs: statusUnavailable[statusJobs](),
	}
	if name, err := os.Hostname(); err == nil && name != "" {
		out.Host.Hostname = statusAvailable(name)
	}
	collectStatusPlatform(&out.Host)
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	out.Process = statusProcess{GoHeapAllocBytes: mem.HeapAlloc, GoHeapSysBytes: mem.HeapSys, Goroutines: runtime.NumGoroutine()}
	if s.Store != nil && s.Store.DB != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		db := s.Store.DB
		stats := db.Stats()
		out.Database.Connections = &statusPool{Open: stats.OpenConnections, InUse: stats.InUse, Idle: stats.Idle, MaxOpen: stats.MaxOpenConnections, WaitCount: stats.WaitCount}
		if db.PingContext(ctx) == nil {
			out.Database.Status = "available"
			var accounts statusAccounts
			// Active means ready without restrictions; suspended excludes deleted accounts.
			if db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE lifecycle='ready' AND jsonb_array_length(restrictions)=0), count(*) FILTER (WHERE lifecycle='deleted'), count(*) FILTER (WHERE lifecycle NOT IN ('deleted','deleting') AND jsonb_array_length(restrictions)>0) FROM accounts`).Scan(&accounts.Active, &accounts.Deleted, &accounts.Suspended) == nil {
				out.Accounts = statusAvailable(accounts)
			}
			var jobs statusJobs
			if db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE status='queued'), count(*) FILTER (WHERE status='running'), count(*) FILTER (WHERE status='failed') FROM jobs`).Scan(&jobs.Queued, &jobs.Running, &jobs.Failed) == nil {
				out.Jobs = statusAvailable(jobs)
			}
		}
		cancel()
	}
	out.Agent.Status = s.serverAgentHealth(r.Context())
	out.CollectedAt = time.Now().UTC()
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) serverAgentHealth(parent context.Context) string {
	if s.AgentClient == nil {
		return "unconfigured"
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent/healthz", nil)
	if err != nil {
		return "unavailable"
	}
	// Preserve the configured transport but never follow redirects to another endpoint.
	client := *s.AgentClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Do(req)
	if err != nil {
		return "unavailable"
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "unavailable"
	}
	return "available"
}

func statusNonnegative(s string) (float64, bool) {
	n, err := strconv.ParseFloat(s, 64)
	return n, err == nil && !math.IsNaN(n) && !math.IsInf(n, 0) && n >= 0
}

func parseStatusUptime(raw string) statusMetric[float64] {
	f := strings.Fields(raw)
	if len(f) != 2 {
		return statusUnavailable[float64]()
	}
	n, ok := statusNonnegative(f[0])
	_, idleOK := statusNonnegative(f[1])
	if !ok || !idleOK {
		return statusUnavailable[float64]()
	}
	return statusAvailable(n)
}

func parseStatusLoad(raw string) statusMetric[[3]float64] {
	f := strings.Fields(raw)
	if len(f) != 5 {
		return statusUnavailable[[3]float64]()
	}
	var loads [3]float64
	for i := range loads {
		v, ok := statusNonnegative(f[i])
		if !ok {
			return statusUnavailable[[3]float64]()
		}
		loads[i] = v
	}
	tasks := strings.Split(f[3], "/")
	if len(tasks) != 2 {
		return statusUnavailable[[3]float64]()
	}
	running, runningErr := strconv.ParseUint(tasks[0], 10, 64)
	total, totalErr := strconv.ParseUint(tasks[1], 10, 64)
	_, pidErr := strconv.ParseUint(f[4], 10, 64)
	if runningErr != nil || totalErr != nil || pidErr != nil || running > total {
		return statusUnavailable[[3]float64]()
	}
	return statusAvailable(loads)
}

func parseStatusMemory(raw string) statusMetric[statusMemory] {
	values := map[string]uint64{}
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 || (f[0] != "MemTotal:" && f[0] != "MemAvailable:") {
			continue
		}
		if len(f) != 3 || f[2] != "kB" {
			return statusUnavailable[statusMemory]()
		}
		n, err := strconv.ParseUint(f[1], 10, 64)
		if _, exists := values[f[0]]; exists || err != nil || n > math.MaxUint64/1024 {
			return statusUnavailable[statusMemory]()
		}
		values[f[0]] = n * 1024
	}
	total, totalOK := values["MemTotal:"]
	available, availableOK := values["MemAvailable:"]
	if !totalOK || !availableOK || total == 0 || available > total {
		return statusUnavailable[statusMemory]()
	}
	return statusAvailable(statusMemory{TotalBytes: total, AvailableBytes: available})
}
