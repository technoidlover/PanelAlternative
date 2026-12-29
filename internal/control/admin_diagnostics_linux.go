//go:build linux

package control

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"runtime"
	"time"

	"golang.org/x/sys/unix"
)

func runAdminDiagnostics(ctx context.Context, kind string) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var data any
	switch kind {
	case "services":
		data = collectDiagnosticServices(ctx)
	case "processes":
		data = collectDiagnosticProcesses(ctx, "/proc")
	case "disks":
		data = collectDiagnosticDisks(ctx, "/proc/self/mountinfo", "/proc/diskstats")
	default:
		return nil, fmt.Errorf("unknown diagnostic kind")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return adminDiagnosticsResponse{kind, time.Now().UTC(), data}, nil
}

func collectDiagnosticServices(parent context.Context) diagnosticServices {
	out := diagnosticServices{Status: "available", Services: []diagnosticService{}, Host: statusHost{OS: runtime.GOOS, Architecture: runtime.GOARCH, LogicalCPUs: runtime.NumCPU(), Hostname: statusUnavailable[string]()}}
	if name, err := os.Hostname(); err == nil {
		out.Host.Hostname = statusAvailable(name)
	}
	collectStatusPlatform(&out.Host)
	out.Info = parseDiagnosticInfo(diagnosticRead("/proc/cpuinfo", 1<<20), diagnosticRead("/proc/sys/kernel/osrelease", 1024), diagnosticRead("/etc/os-release", 65536))
	out.Swap = parseDiagnosticSwap(diagnosticRead("/proc/meminfo", 65536))
	if out.Info.CPUModel.Value == nil || out.Info.KernelRelease.Value == nil || out.Info.OSRelease.Value == nil || out.Swap.Value == nil || out.Host.LoadAverage.Value == nil || out.Host.Memory.Value == nil || out.Host.RootFilesystem.Value == nil {
		out.Status = "partial"
	}
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	args := []string{"show", "--no-pager", "--property=Id,LoadState,ActiveState,SubState,MainPID,MemoryCurrent"}
	args = append(args, diagnosticUnits...)
	cmd := exec.CommandContext(ctx, "/usr/bin/systemctl", args...)
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin"}
	cmd.WaitDelay = 100 * time.Millisecond
	var buf diagnosticBuffer
	cmd.Stdout = &buf
	_ = cmd.Run()
	blocks := parseDiagnosticServices(string(buf.raw))
	applyDiagnosticServices(&out, blocks, ctx.Err() != nil)
	return out
}
func collectDiagnosticDisks(ctx context.Context, mountfile, statsfile string) diagnosticDisks {
	return collectDiagnosticDisksSample(ctx, mountfile, statsfile, waitDiagnosticSample)
}
func collectDiagnosticDisksSample(ctx context.Context, mountfile, statsfile string, pause func(context.Context) bool) diagnosticDisks {
	raw := diagnosticRead(mountfile, 1<<20)
	mounts, truncated := parseDiagnosticMounts(raw)
	// One timed window for every device; keep cumulative counters for context.
	out := diagnosticDisks{IOMeasurement: "sampled_bytes_per_second", Status: "available", Mounts: mounts, IO: []diagnosticIO{}, IOStatus: "unavailable", Truncated: truncated}
	if raw == "" || len(mounts) == 0 {
		out.Status = "unavailable"
	}
	for i := range out.Mounts {
		if ctx.Err() != nil {
			out.Truncated = true
			out.Status = "partial"
			break
		}
		m := &out.Mounts[i]
		var fs unix.Statfs_t
		// Only local mount types: network/FUSE statfs can block indefinitely in the kernel.
		local := map[string]bool{"ext2": true, "ext3": true, "ext4": true, "xfs": true, "btrfs": true, "zfs": true, "overlay": true, "squashfs": true, "vfat": true, "exfat": true, "ntfs3": true, "f2fs": true}
		if !local[m.Filesystem] || unix.Statfs(m.Path, &fs) != nil || fs.Bsize <= 0 || fs.Blocks > math.MaxUint64/uint64(fs.Bsize) || fs.Bfree > fs.Blocks || fs.Bavail > fs.Bfree {
			out.Status = "partial"
			continue
		}
		total, free, avail := fs.Blocks*uint64(fs.Bsize), fs.Bfree*uint64(fs.Bsize), fs.Bavail*uint64(fs.Bsize)
		m.Status = "available"
		m.TotalBytes = &total
		m.FreeBytes = &free
		m.AvailableBytes = &avail
	}
	sampleStart := time.Now()
	beforeRaw := diagnosticRead(statsfile, 1<<20)
	before, firstTruncated := parseDiagnosticIO(beforeRaw)
	out.Truncated = out.Truncated || firstTruncated
	if beforeRaw != "" && len(before) > 0 && pause(ctx) {
		afterRaw := diagnosticRead(statsfile, 1<<20)
		after, lastTruncated := parseDiagnosticIO(afterRaw)
		elapsed := time.Since(sampleStart)
		out.IO = after
		out.Truncated = out.Truncated || lastTruncated
		complete := applyDiagnosticIORates(out.IO, before, elapsed)
		if elapsed >= 100*time.Millisecond && elapsed <= 4*time.Second {
			duration := float64(elapsed) / float64(time.Millisecond)
			out.SampleDurationMS = &duration
		}
		sampled := 0
		for _, v := range out.IO {
			if v.ReadBytesPerSecond != nil && v.WriteBytesPerSecond != nil {
				sampled++
			}
		}
		if sampled > 0 {
			if out.Status == "unavailable" {
				out.Status = "partial"
			}
			out.IOStatus = "partial"
			if complete && !firstTruncated && !lastTruncated {
				out.IOStatus = "available"
			}
		}
	} else {
		out.IO = before
	}
	if out.IOStatus != "available" || out.Truncated {
		if out.Status == "available" {
			out.Status = "partial"
		}
	}

	return out
}
