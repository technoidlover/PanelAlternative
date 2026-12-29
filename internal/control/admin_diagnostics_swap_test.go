package control

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDiagnosticSwap(t *testing.T) {
	for _, tc := range []struct {
		raw         string
		total, free uint64
	}{
		{"SwapTotal: 4096 kB\nSwapFree: 1024 kB\n", 4194304, 1048576},
		{"MemTotal: 123 kB\nSwapFree: 0 kB\nSwapTotal: 0 kB\n", 0, 0},
	} {
		v := parseDiagnosticSwap(tc.raw)
		if v.Status != "available" || v.Value == nil || v.Value.TotalBytes != tc.total || v.Value.FreeBytes != tc.free {
			t.Fatal(v)
		}
	}
	for _, raw := range []string{"", "SwapTotal: 1 kB", "SwapFree: 0 kB", "SwapTotal: 1 MB\nSwapFree: 0 kB", "SwapTotal: 0 kB\nSwapFree: 1 kB", "SwapTotal: -1 kB\nSwapFree: 0 kB", "SwapTotal: 18446744073709551615 kB\nSwapFree: 0 kB", "SwapTotal: 1 kB\nSwapFree: 0 kB\nSwapTotal: 1 kB"} {
		v := parseDiagnosticSwap(raw)
		if v.Status != "unavailable" || v.Value != nil {
			t.Fatalf("accepted %q: %+v", raw, v)
		}
	}
}
func TestDiagnosticMountSources(t *testing.T) {
	mounts, truncated := parseDiagnosticMounts("1 0 8:1 / / rw - ext4 /dev/disk\\040one rw\n2 1 0:2 / /remote rw - nfs host:/share\\134dir rw\n")
	if truncated || len(mounts) != 2 || mounts[0].Source != "/dev/disk one" || mounts[1].Source != "host:/share\\dir" {
		t.Fatal(mounts, truncated)
	}
}

func TestDiagnosticCPUSamplingMathAndMissing(t *testing.T) {
	total, cpus, ok := parseDiagnosticCPU("cpu 100 0 50 850 0 0 0 0 99 22\ncpu0 1 0 0 0\ncpu1 1 0 0 0\n")
	if !ok || total != 1000 || cpus != 2 {
		t.Fatal(total, cpus, ok)
	}
	for _, raw := range []string{"", "cpu 1 2 3 4\n", "cpu 1 2 3 4\ncpu0 1\ncpu0 1", "cpu 1 -2 3 4\ncpu0 1", "cpu 18446744073709551615 1 0 0\ncpu0 1"} {
		if _, _, ok := parseDiagnosticCPU(raw); ok {
			t.Fatalf("accepted %q", raw)
		}
	}
	before := []diagnosticProcess{{PID: 1, UID: 0, CPUTicks: 10, startTicks: 12}}
	out := diagnosticProcesses{Status: "available", Processes: []diagnosticProcess{{PID: 1, UID: 0, CPUTicks: 30, startTicks: 12}}}
	applyDiagnosticCPU(&out, before, 1000, 1200, 2, 250*time.Millisecond)
	if out.Processes[0].CPUPercent == nil || *out.Processes[0].CPUPercent != 20 || out.SampleDurationMS == nil || *out.SampleDurationMS != 250 {
		t.Fatal(out)
	}
	out.Processes[0].CPUTicks = 160
	out.Processes[0].CPUPercent = nil
	applyDiagnosticCPU(&out, before, 1000, 1200, 2, 250*time.Millisecond)
	if out.Processes[0].CPUPercent == nil || *out.Processes[0].CPUPercent != 150 {
		t.Fatal("multithread CPU limited to 100", out)
	}
	for _, p := range []diagnosticProcess{{PID: 1, UID: 0, CPUTicks: 30, startTicks: 99}, {PID: 1, UID: 0, CPUTicks: 2, startTicks: 12}, {PID: 2, UID: 0, CPUTicks: 30, startTicks: 12}, {PID: 1, UID: 0, CPUTicks: 999, startTicks: 12}} {
		v := diagnosticProcesses{Status: "available", Processes: []diagnosticProcess{p}}
		applyDiagnosticCPU(&v, before, 1000, 1200, 2, 250*time.Millisecond)
		if v.Processes[0].CPUPercent != nil || v.Status != "partial" {
			t.Fatal("fabricated CPU for reused/new/reset/invalid process", v)
		}
	}
	for _, elapsed := range []time.Duration{0, 5 * time.Second} {
		v := diagnosticProcesses{Status: "available", Processes: []diagnosticProcess{{PID: 1, CPUTicks: 10, startTicks: 12}}}
		applyDiagnosticCPU(&v, before, 1000, 1200, 2, elapsed)
		if v.SampleDurationMS != nil || v.Processes[0].CPUPercent != nil {
			t.Fatal(v)
		}
	}
}

func sampledFixtureStat(pid, ppid int, ticks uint64) string {
	f := make([]string, 22)
	for i := range f {
		f[i] = "0"
	}
	f[0] = "S"
	f[1] = fmt.Sprint(ppid)
	f[11] = fmt.Sprint(ticks)
	f[19] = "12"
	f[21] = "2"
	return fmt.Sprintf("%d (fixture comm) %s", pid, strings.Join(f, " "))
}
func TestDiagnosticSampledProcFixtureAndNoSecretReads(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "42")
	if e := os.Mkdir(dir, 0700); e != nil {
		t.Fatal(e)
	}
	put := func(path, value string) {
		t.Helper()
		if e := os.WriteFile(path, []byte(value), 0600); e != nil {
			t.Fatal(e)
		}
	}
	put(filepath.Join(root, "stat"), "cpu 100 0 50 850 0 0 0 0\ncpu0 1\ncpu1 1\n")
	put(filepath.Join(dir, "stat"), sampledFixtureStat(42, 1, 10))
	put(filepath.Join(dir, "status"), "Uid: 0 0 0 0\n")
	put(filepath.Join(dir, "cmdline"), "DONT_EXPOSE_ARGV_SECRET")
	put(filepath.Join(dir, "environ"), "DONT_EXPOSE_ENV_SECRET")
	pauses := 0
	out := collectDiagnosticProcessesSample(context.Background(), root, func(context.Context) bool {
		pauses++
		time.Sleep(110 * time.Millisecond)
		put(filepath.Join(root, "stat"), "cpu 130 0 50 1020 0 0 0 0\ncpu0 1\ncpu1 1\n")
		put(filepath.Join(dir, "stat"), sampledFixtureStat(42, 1, 30))
		return true
	})
	if pauses != 1 || len(out.Processes) != 1 || out.Processes[0].CPUPercent == nil || *out.Processes[0].CPUPercent != 20 || out.Processes[0].PPID != 1 {
		t.Fatal(out, pauses)
	}
	b, e := json.Marshal(out)
	if e != nil || strings.Contains(string(b), "SECRET") || strings.Contains(string(b), "startTicks") {
		t.Fatal(string(b), e)
	}
	put(filepath.Join(root, "stat"), "bad")
	partial := collectDiagnosticProcesses(context.Background(), root)
	if partial.Status != "partial" || partial.SampleDurationMS != nil || partial.Processes[0].CPUPercent != nil {
		t.Fatal(partial)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	if waitDiagnosticSample(ctx) || time.Since(start) > 100*time.Millisecond {
		t.Fatal("sampling ignored cancellation")
	}
}
func TestDiagnosticMeasuredIORates(t *testing.T) {
	before := []diagnosticIO{{Device: "sda", ReadBytes: 1000, WriteBytes: 2000}}
	after := []diagnosticIO{{Device: "sda", ReadBytes: 1512, WriteBytes: 3024}}
	if !applyDiagnosticIORates(after, before, 250*time.Millisecond) || *after[0].ReadBytesPerSecond != 2048 || *after[0].WriteBytesPerSecond != 4096 {
		t.Fatal(after)
	}
	idle := []diagnosticIO{{Device: "sda", ReadBytes: 1000, WriteBytes: 2000}}
	if !applyDiagnosticIORates(idle, before, 250*time.Millisecond) || *idle[0].ReadBytesPerSecond != 0 {
		t.Fatal("idle must be measured zero", idle)
	}
	for _, v := range []diagnosticIO{{Device: "sda", ReadBytes: 1, WriteBytes: 2}, {Device: "new", ReadBytes: 1, WriteBytes: 2}, {Device: "sda", ReadBytes: math.MaxUint64, WriteBytes: math.MaxUint64}} {
		rows := []diagnosticIO{v}
		if applyDiagnosticIORates(rows, before, 250*time.Millisecond) || rows[0].ReadBytesPerSecond != nil || rows[0].WriteBytesPerSecond != nil {
			t.Fatal("fabricated rates", rows)
		}
	}
	invalid := []diagnosticIO{{Device: "sda", ReadBytes: 1512, WriteBytes: 3024}}
	if applyDiagnosticIORates(invalid, before, 0) || invalid[0].ReadBytesPerSecond != nil {
		t.Fatal(invalid)
	}
}
func TestDiagnosticServerInformationAllowlist(t *testing.T) {
	info := parseDiagnosticInfo("processor : 0\nmodel name : Fixture CPU 123\nSECRET: ignored", "6.8.0-fixture\n", "PRETTY_NAME=\"Fixture Linux 24\"\nSECRET=never expose\n")
	if info.CPUModel.Value == nil || *info.CPUModel.Value != "Fixture CPU 123" || info.KernelRelease.Value == nil || *info.KernelRelease.Value != "6.8.0-fixture" || info.OSRelease.Value == nil || *info.OSRelease.Value != "Fixture Linux 24" {
		t.Fatal(info)
	}
	b, _ := json.Marshal(info)
	if strings.Contains(string(b), "SECRET") || strings.Contains(string(b), "never expose") {
		t.Fatal(string(b))
	}
	missing := parseDiagnosticInfo("", "bad\x00kernel", "PRETTY_NAME=\"unterminated\n")
	if missing.CPUModel.Value != nil || missing.KernelRelease.Value != nil || missing.OSRelease.Value != nil {
		t.Fatal(missing)
	}
	fallback := parseDiagnosticInfo("Hardware: ARM fixture", "6.1", "NAME=Fixture\nVERSION='1.2'\n")
	if fallback.OSRelease.Value == nil || *fallback.OSRelease.Value != "Fixture 1.2" {
		t.Fatal(fallback)
	}
	users := parseDiagnosticUsers("root:x:0:0:ignored:/root:/bin/sh\nrootduplicate:x:0:0::/:/bin/sh\nbad:x:NaN:0::/:/bin/sh\n")
	if len(users) != 1 || users[0] != "root" {
		t.Fatal(users)
	}
}

func TestDiagnosticProcessActionIdentityFields(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "42")
	bootfile := filepath.Join(root, "sys/kernel/random/boot_id")
	for _, p := range []string{dir, filepath.Dir(bootfile)} {
		if e := os.MkdirAll(p, 0700); e != nil {
			t.Fatal(e)
		}
	}
	for path, raw := range map[string]string{filepath.Join(dir, "stat"): sampledFixtureStat(42, 1, 10), filepath.Join(dir, "status"): "Uid: 1000 1000 1000 1000\n", bootfile: "01234567-89ab-cdef-0123-456789abcdef\n"} {
		if e := os.WriteFile(path, []byte(raw), 0600); e != nil {
			t.Fatal(e)
		}
	}
	out := readDiagnosticProcesses(context.Background(), root)
	if out.BootID == nil || *out.BootID != "01234567-89ab-cdef-0123-456789abcdef" || len(out.Processes) != 1 || out.Processes[0].StartTimeTicks != 12 {
		t.Fatal(out)
	}
	raw, _ := json.Marshal(out)
	if !strings.Contains(string(raw), `"start_time_ticks":12`) || !strings.Contains(string(raw), `"boot_id":"01234567`) {
		t.Fatal(string(raw))
	}
	if e := os.WriteFile(bootfile, []byte("invalid"), 0600); e != nil {
		t.Fatal(e)
	}
	partial := readDiagnosticProcesses(context.Background(), root)
	if partial.BootID != nil || partial.Status != "partial" {
		t.Fatal(partial)
	}
}
