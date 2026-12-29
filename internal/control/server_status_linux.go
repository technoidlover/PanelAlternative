//go:build linux

package control

import (
	"io"
	"math"
	"os"

	"golang.org/x/sys/unix"
)

func readStatusProc(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 65537))
	if err != nil || len(raw) > 65536 {
		return ""
	}
	return string(raw)
}

func collectStatusPlatform(host *statusHost) {
	host.UptimeSeconds = parseStatusUptime(readStatusProc("/proc/uptime"))
	host.LoadAverage = parseStatusLoad(readStatusProc("/proc/loadavg"))
	host.Memory = parseStatusMemory(readStatusProc("/proc/meminfo"))
	host.RootFilesystem = statusUnavailable[statusFilesystem]()
	var fs unix.Statfs_t
	if unix.Statfs("/", &fs) != nil || fs.Bsize <= 0 {
		return
	}
	blockSize := uint64(fs.Bsize)
	if fs.Blocks > math.MaxUint64/blockSize || fs.Bfree > fs.Blocks || fs.Bavail > fs.Bfree {
		return
	}
	host.RootFilesystem = statusAvailable(statusFilesystem{Path: "/", TotalBytes: fs.Blocks * blockSize, FreeBytes: fs.Bfree * blockSize, AvailableBytes: fs.Bavail * blockSize})
}
