//go:build linux

package control

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDiagnosticDiskCollectionFixture(t *testing.T) {
	raw := "1 0 8:1 / / rw - ext4 /dev/sda1 rw\n3 1 8:1 / /not-present-diagnostic-mount rw - xfs /dev/sdb rw\n4 1 0:2 / /remote rw - nfs host:/ rw\n"
	root := t.TempDir()
	mountfile := filepath.Join(root, "mountinfo")
	statsfile := filepath.Join(root, "diskstats")
	os.WriteFile(mountfile, []byte(raw), 0600)
	os.WriteFile(statsfile, []byte("8 0 sda 1 0 2 3 4 0 5 6 0 0 0\n"), 0600)
	out := collectDiagnosticDisks(context.Background(), mountfile, statsfile)
	if out.Status != "partial" || out.Mounts[0].Status != "available" || out.Mounts[2].Status != "unavailable" || out.Mounts[2].TotalBytes != nil || out.IOStatus != "available" {
		t.Fatal(out)
	}
}

func TestDiagnosticTimedDiskFixtureRatesAndReset(t *testing.T) {
	root := t.TempDir()
	mountfile := filepath.Join(root, "mountinfo")
	statsfile := filepath.Join(root, "diskstats")
	put := func(path, raw string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put(mountfile, "1 0 8:1 / / rw - ext4 /dev/sda1 rw\n")
	put(statsfile, "8 0 sda 1 0 2 3 4 0 5 6 0 0 0\n")
	pauses := 0
	out := collectDiagnosticDisksSample(context.Background(), mountfile, statsfile, func(context.Context) bool {
		pauses++
		time.Sleep(110 * time.Millisecond)
		put(statsfile, "8 0 sda 1 0 4 3 4 0 9 6 0 0 0\n")
		return true
	})
	if pauses != 1 || out.IOStatus != "available" || out.SampleDurationMS == nil || len(out.IO) != 1 || out.IO[0].ReadBytesPerSecond == nil || out.IO[0].WriteBytesPerSecond == nil {
		t.Fatal(out, pauses)
	}
	seconds := *out.SampleDurationMS / 1000
	if math.Abs(*out.IO[0].ReadBytesPerSecond-1024/seconds) > 0.0001 || math.Abs(*out.IO[0].WriteBytesPerSecond-2048/seconds) > 0.0001 {
		t.Fatal(out)
	}
	reset := collectDiagnosticDisksSample(context.Background(), mountfile, statsfile, func(context.Context) bool {
		time.Sleep(110 * time.Millisecond)
		put(statsfile, "8 0 sda 1 0 1 3 4 0 1 6 0 0 0\n")
		return true
	})
	if reset.Status != "partial" || reset.IOStatus != "unavailable" || reset.IO[0].ReadBytesPerSecond != nil || reset.IO[0].WriteBytesPerSecond != nil {
		t.Fatal(reset)
	}
	put(statsfile, "invalid")
	missing := collectDiagnosticDisksSample(context.Background(), mountfile, statsfile, func(context.Context) bool { t.Fatal("sampled invalid counters"); return true })
	if missing.Status != "partial" || missing.IOStatus != "unavailable" || missing.SampleDurationMS != nil {
		t.Fatal(missing)
	}
}
