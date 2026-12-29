package control

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

func parseDiagnosticServices(raw string) map[string]diagnosticService {
	out := map[string]diagnosticService{}
	for _, block := range strings.Split(strings.TrimSpace(raw), "\n\n") {
		fields := map[string]string{}
		for _, line := range strings.Split(block, "\n") {
			k, v, ok := strings.Cut(line, "=")
			if ok {
				fields[k] = v
			}
		}
		unit := fields["Id"]
		if unit == "" {
			continue
		}
		row := diagnosticService{Unit: unit, Status: "available"}
		for key, dst := range map[string]**string{"ActiveState": &row.Active, "SubState": &row.Sub, "LoadState": &row.Load} {
			if v := fields[key]; v != "" && len(v) <= 128 {
				v := v
				*dst = &v
			}
		}
		if row.Load != nil && *row.Load == "not-found" {
			row.Status = "not_found"
		} else if row.Load == nil || row.Active == nil || row.Sub == nil {
			row.Status = "unavailable"
		}
		for key, dst := range map[string]**uint64{"MainPID": &row.MainPID, "MemoryCurrent": &row.MemoryBytes} {
			n, e := strconv.ParseUint(fields[key], 10, 64)
			if e == nil && n < math.MaxUint64 {
				n := n
				*dst = &n
			}
		}
		if row.Status != "available" {
			row.MainPID = nil
			row.MemoryBytes = nil
		}
		out[unit] = row
	}
	return out
}
func diagnosticRead(path string, limit int64) string {
	f, e := os.Open(path)
	if e != nil {
		return ""
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, limit+1))
	if e != nil || int64(len(b)) > limit {
		return ""
	}
	return string(b)
}
func parseDiagnosticProcess(stat, status string, page uint64) (diagnosticProcess, error) {
	var p diagnosticProcess
	start, end := strings.Index(stat, " ("), strings.LastIndex(stat, ") ")
	if start < 1 || end <= start {
		return p, fmt.Errorf("stat")
	}
	pid, e := strconv.Atoi(stat[:start])
	if e != nil || pid <= 0 {
		return p, fmt.Errorf("pid")
	}
	f := strings.Fields(stat[end+2:])
	if len(f) < 22 {
		return p, fmt.Errorf("fields")
	}
	p.PID = pid
	p.Comm = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, stat[start+2:end])
	p.State = f[0]
	if !utf8.ValidString(p.Comm) || len(p.Comm) == 0 || len(p.Comm) > 256 || len(p.State) != 1 || !strings.Contains("RSDZTtXxKWIPN", p.State) {
		return p, fmt.Errorf("comm")
	}
	p.PPID, e = strconv.Atoi(f[1])
	if e != nil || p.PPID < 0 {
		return p, fmt.Errorf("ppid")
	}
	ut, e1 := strconv.ParseUint(f[11], 10, 64)
	st, e2 := strconv.ParseUint(f[12], 10, 64)
	rss, e3 := strconv.ParseUint(f[21], 10, 64)
	startTicks, e4 := strconv.ParseUint(f[19], 10, 64)
	p.startTicks = startTicks
	p.StartTimeTicks = startTicks
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil || startTicks > 9007199254740991 || ut > math.MaxUint64-st || page == 0 || rss > math.MaxUint64/page {
		return p, fmt.Errorf("numbers")
	}
	p.CPUTicks = ut + st
	p.RSSBytes = rss * page
	if p.CPUTicks > 9007199254740991 || p.RSSBytes > 9007199254740991 {
		return p, fmt.Errorf("unsafe counters")
	}
	found := false
	for _, line := range strings.Split(status, "\n") {
		if strings.HasPrefix(line, "Uid:") {
			f := strings.Fields(line)
			if len(f) != 5 {
				return p, fmt.Errorf("uid")
			}
			p.UID, e = strconv.ParseUint(f[1], 10, 32)
			if e != nil {
				return p, e
			}
			found = true
			break
		}
	}
	if !found {
		return p, fmt.Errorf("uid missing")
	}
	return p, nil
}
func readDiagnosticProcesses(ctx context.Context, root string) diagnosticProcesses {
	out := diagnosticProcesses{Status: "available", Processes: []diagnosticProcess{}, CPUMeasurement: "sampled_percent_one_core"}
	boot := strings.TrimSpace(diagnosticRead(filepath.Join(root, "sys/kernel/random/boot_id"), 128))
	if adminProcessBootID.MatchString(boot) {
		out.BootID = &boot
	} else {
		out.Status = "partial"
	}
	dir, e := os.Open(root)
	if e != nil {
		out.Status = "unavailable"
		return out
	}
	defer dir.Close()
	names, e := dir.Readdirnames(8193)
	if e != nil && e != io.EOF {
		out.Status = "unavailable"
		return out
	}
	if len(names) > 8192 {
		out.Truncated = true
		names = names[:8192]
	}
	pids := []int{}
	for _, name := range names {
		if n, e := strconv.Atoi(name); e == nil && n > 0 && strconv.Itoa(n) == name {
			pids = append(pids, n)
		}
	}
	sort.Ints(pids)
	users := parseDiagnosticUsers(diagnosticRead("/etc/passwd", 1<<20))
	for _, pid := range pids {
		if ctx.Err() != nil {
			out.Truncated = true
			break
		}
		out.Scanned++
		path := filepath.Join(root, strconv.Itoa(pid))
		p, e := parseDiagnosticProcess(diagnosticRead(filepath.Join(path, "stat"), 4096), diagnosticRead(filepath.Join(path, "status"), 65536), uint64(os.Getpagesize()))
		if e != nil || p.PID != pid {
			out.Skipped++
			continue
		}
		if name, ok := users[p.UID]; ok {
			name := name
			p.Username = &name
		} else {
			out.Status = "partial"
		}

		out.Processes = append(out.Processes, p)
		if len(out.Processes) == 500 {
			if out.Scanned < len(pids) {
				out.Truncated = true
			}
			break
		}
	}
	if out.Skipped > 0 || out.Truncated {
		out.Status = "partial"
	}
	if len(out.Processes) == 0 {
		out.Status = "unavailable"
	}
	return out
}
func diagnosticUnescape(v string) string {
	return strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`).Replace(v)
}

var diagnosticVirtual = map[string]bool{"proc": true, "sysfs": true, "devtmpfs": true, "devpts": true, "tmpfs": true, "cgroup": true, "cgroup2": true, "securityfs": true, "pstore": true, "debugfs": true, "tracefs": true, "configfs": true, "fusectl": true, "mqueue": true, "hugetlbfs": true, "autofs": true, "rpc_pipefs": true, "binfmt_misc": true, "nsfs": true}

func parseDiagnosticMounts(raw string) ([]diagnosticMount, bool) {
	out := []diagnosticMount{}
	seen := map[string]bool{}
	truncated := false
	for _, line := range strings.Split(raw, "\n") {
		a, b, ok := strings.Cut(line, " - ")
		if !ok {
			continue
		}
		left, right := strings.Fields(a), strings.Fields(b)
		if len(left) < 6 || len(right) < 3 || diagnosticVirtual[right[0]] {
			continue
		}
		path := diagnosticUnescape(left[4])
		source := diagnosticUnescape(right[1])
		if len(source) == 0 || len(source) > 4096 {
			continue
		}
		if !strings.HasPrefix(path, "/") || len(path) > 4096 || seen[path] {
			continue
		}
		seen[path] = true
		if len(out) == 128 {
			truncated = true
			break
		}
		out = append(out, diagnosticMount{Source: source, Path: path, Filesystem: right[0], Status: "unavailable"})
	}
	return out, truncated
}
func parseDiagnosticIO(raw string) ([]diagnosticIO, bool) {
	out := []diagnosticIO{}
	truncated := false
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		if len(f) < 14 || strings.HasPrefix(f[2], "loop") || strings.HasPrefix(f[2], "ram") {
			continue
		}
		r, e1 := strconv.ParseUint(f[5], 10, 64)
		w, e2 := strconv.ParseUint(f[9], 10, 64)
		if e1 != nil || e2 != nil || r > math.MaxUint64/512 || w > math.MaxUint64/512 || len(f[2]) > 128 {
			continue
		}
		if len(out) == 128 {
			truncated = true
			break
		}
		out = append(out, diagnosticIO{Device: f[2], ReadBytes: r * 512, WriteBytes: w * 512})
	}
	return out, truncated
}

// Stop accepting output at the limit; never buffer stderr or expose raw command errors.
type diagnosticBuffer struct{ raw []byte }

func (b *diagnosticBuffer) Write(p []byte) (int, error) {
	if len(b.raw)+len(p) > 65536 {
		return 0, fmt.Errorf("output limit")
	}
	b.raw = append(b.raw, p...)
	return len(p), nil
}

// systemctl can exit nonzero for one missing unit while reporting other units.
func applyDiagnosticServices(out *diagnosticServices, blocks map[string]diagnosticService, timedOut bool) {
	for _, unit := range diagnosticUnits {
		row, ok := blocks[unit]
		if !ok || timedOut {
			row = diagnosticService{Unit: unit, Status: "unavailable"}
		}
		if row.Status != "available" {
			out.Status = "partial"
		}
		out.Services = append(out.Services, row)
	}
}

var diagnosticUnits = []string{"hosting-panel.service", "hosting-agent.service", "nginx.service", "mariadb.service", "postgresql.service", "php8.3-fpm.service", "postfix.service", "dovecot.service", "ssh.service"}

// SwapTotal=SwapFree=0 is a genuine host with no configured swap, not missing data.
func parseDiagnosticSwap(raw string) statusMetric[diagnosticSwap] {
	values := map[string]uint64{}
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || (fields[0] != "SwapTotal:" && fields[0] != "SwapFree:") {
			continue
		}
		if len(fields) != 3 || fields[2] != "kB" {
			return statusUnavailable[diagnosticSwap]()
		}
		n, err := strconv.ParseUint(fields[1], 10, 64)
		if _, exists := values[fields[0]]; exists || err != nil || n > math.MaxUint64/1024 {
			return statusUnavailable[diagnosticSwap]()
		}
		values[fields[0]] = n * 1024
	}
	total, totalOK := values["SwapTotal:"]
	free, freeOK := values["SwapFree:"]
	if !totalOK || !freeOK || free > total {
		return statusUnavailable[diagnosticSwap]()
	}
	return statusAvailable(diagnosticSwap{TotalBytes: total, FreeBytes: free})
}

const diagnosticSampleInterval = 250 * time.Millisecond

func waitDiagnosticSample(ctx context.Context) bool {
	timer := time.NewTimer(diagnosticSampleInterval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// Both /proc/stat and /proc/PID/stat report USER_HZ ticks. Ratios avoid assuming
// a platform CLK_TCK. Guest counters are already included in user/nice.
func parseDiagnosticCPU(raw string) (uint64, int, bool) {
	var total uint64
	cpus := map[string]bool{}
	found := false
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if f[0] == "cpu" {
			if found || len(f) < 5 {
				return 0, 0, false
			}
			found = true
			limit := len(f)
			if limit > 9 {
				limit = 9
			}
			for _, v := range f[1:limit] {
				n, e := strconv.ParseUint(v, 10, 64)
				if e != nil || n > math.MaxUint64-total {
					return 0, 0, false
				}
				total += n
			}
		}
		if strings.HasPrefix(f[0], "cpu") && f[0] != "cpu" {
			suffix := strings.TrimPrefix(f[0], "cpu")
			n, e := strconv.Atoi(suffix)
			if e != nil || n < 0 || strconv.Itoa(n) != suffix || cpus[f[0]] {
				return 0, 0, false
			}
			cpus[f[0]] = true
		}
	}
	return total, len(cpus), found && len(cpus) > 0 && len(cpus) <= 65536
}

func applyDiagnosticCPU(out *diagnosticProcesses, before []diagnosticProcess, first, second uint64, cpus int, elapsed time.Duration) {
	if second <= first || cpus < 1 || elapsed < 100*time.Millisecond || elapsed > 4*time.Second {
		out.Status = "partial"
		return
	}
	duration := float64(elapsed) / float64(time.Millisecond)
	out.SampleDurationMS = &duration
	out.CPULogicalCPUs = &cpus
	byPID := map[int]diagnosticProcess{}
	for _, p := range before {
		byPID[p.PID] = p
	}
	for i := range out.Processes {
		p := &out.Processes[i]
		old, ok := byPID[p.PID]
		if !ok || old.startTicks != p.startTicks || old.UID != p.UID || p.CPUTicks < old.CPUTicks {
			out.Status = "partial"
			continue
		}
		percent := float64(p.CPUTicks-old.CPUTicks) / float64(second-first) * float64(cpus) * 100
		if math.IsNaN(percent) || math.IsInf(percent, 0) || percent > float64(cpus)*100 {
			out.Status = "partial"
			continue
		}
		p.CPUPercent = &percent
	}
}

func collectDiagnosticProcesses(ctx context.Context, root string) diagnosticProcesses {
	return collectDiagnosticProcessesSample(ctx, root, waitDiagnosticSample)
}
func collectDiagnosticProcessesSample(ctx context.Context, root string, pause func(context.Context) bool) diagnosticProcesses {
	start := time.Now()
	first, cpus, ok := parseDiagnosticCPU(diagnosticRead(filepath.Join(root, "stat"), 1<<20))
	before := readDiagnosticProcesses(ctx, root)
	if !ok || before.Status == "unavailable" {
		if before.Status != "unavailable" {
			before.Status = "partial"
		}
		return before
	}
	if !pause(ctx) {
		before.Status = "partial"
		before.Truncated = true
		return before
	}
	out := readDiagnosticProcesses(ctx, root)
	second, afterCPUs, valid := parseDiagnosticCPU(diagnosticRead(filepath.Join(root, "stat"), 1<<20))
	if !valid || cpus != afterCPUs {
		out.Status = "partial"
		return out
	}
	applyDiagnosticCPU(&out, before.Processes, first, second, cpus, time.Since(start))
	return out
}

// Use local passwd data only: NSS backends can block on remote directories.
func parseDiagnosticUsers(raw string) map[uint64]string {
	users := map[uint64]string{}
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Split(line, ":")
		if len(f) != 7 || len(f[0]) == 0 || len(f[0]) > 256 || !utf8.ValidString(f[0]) || strings.IndexFunc(f[0], func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) >= 0 {
			continue
		}
		uid, e := strconv.ParseUint(f[2], 10, 32)
		if e == nil {
			if _, ok := users[uid]; !ok {
				users[uid] = f[0]
			}
		}
	}
	return users
}

func diagnosticInfoText(raw string) statusMetric[string] {
	value := strings.TrimSpace(raw)
	if value == "" || len(value) > 256 || !utf8.ValidString(value) || strings.IndexFunc(value, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) >= 0 {
		return statusUnavailable[string]()
	}
	return statusAvailable(value)
}
func parseDiagnosticInfo(cpu, kernel, release string) diagnosticInfo {
	info := diagnosticInfo{CPUModel: statusUnavailable[string](), KernelRelease: diagnosticInfoText(kernel), OSRelease: statusUnavailable[string]()}
	for _, line := range strings.Split(cpu, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if ok && (strings.TrimSpace(k) == "model name" || strings.TrimSpace(k) == "Hardware" || strings.TrimSpace(k) == "Processor") {
			m := diagnosticInfoText(v)
			if m.Value != nil {
				info.CPUModel = m
				break
			}
		}
	}
	fields := map[string]string{}
	duplicate := map[string]bool{}
	for _, line := range strings.Split(release, "\n") {
		k, v, ok := strings.Cut(line, "=")
		if !ok || (k != "PRETTY_NAME" && k != "NAME" && k != "VERSION") {
			continue
		}
		if _, ok := fields[k]; ok {
			duplicate[k] = true
		}
		if strings.HasPrefix(v, "\"") {
			if len(v) < 2 || !strings.HasSuffix(v, "\"") {
				continue
			}
			v = v[1 : len(v)-1]
			v = strings.NewReplacer(`\"`, `"`, `\\`, `\`, `\$`, `$`, "\\`", "`").Replace(v)
		} else if strings.HasPrefix(v, "'") {
			if len(v) < 2 || !strings.HasSuffix(v, "'") {
				continue
			}
			v = v[1 : len(v)-1]
		}
		fields[k] = v
	}
	if !duplicate["PRETTY_NAME"] {
		info.OSRelease = diagnosticInfoText(fields["PRETTY_NAME"])
	}
	if info.OSRelease.Value == nil && !duplicate["NAME"] && !duplicate["VERSION"] {
		info.OSRelease = diagnosticInfoText(strings.TrimSpace(fields["NAME"] + " " + fields["VERSION"]))
	}
	return info
}

func applyDiagnosticIORates(after []diagnosticIO, before []diagnosticIO, elapsed time.Duration) bool {
	if elapsed < 100*time.Millisecond || elapsed > 4*time.Second {
		return false
	}
	prior := map[string]diagnosticIO{}
	for _, v := range before {
		prior[v.Device] = v
	}
	complete := len(before) == len(after) && len(after) > 0
	for i := range after {
		v := &after[i]
		old, ok := prior[v.Device]
		if !ok || v.ReadBytes < old.ReadBytes || v.WriteBytes < old.WriteBytes {
			complete = false
			continue
		}
		read := float64(v.ReadBytes-old.ReadBytes) / elapsed.Seconds()
		write := float64(v.WriteBytes-old.WriteBytes) / elapsed.Seconds()
		if math.IsInf(read, 0) || math.IsInf(write, 0) || read > 1<<50 || write > 1<<50 {
			complete = false
			continue
		}
		v.ReadBytesPerSecond = &read
		v.WriteBytesPerSecond = &write
	}
	return complete
}
