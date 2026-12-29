//go:build linux

package control

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiagnosticServiceParser(t *testing.T) {
	rows := parseDiagnosticServices("Id=nginx.service\nLoadState=loaded\nActiveState=active\nSubState=running\nMainPID=42\nMemoryCurrent=0\n\nId=ssh.service\nLoadState=not-found\nActiveState=inactive\nSubState=dead\nMainPID=0\nMemoryCurrent=18446744073709551615\n")
	if r := rows["nginx.service"]; r.Status != "available" || r.MainPID == nil || *r.MainPID != 42 || r.MemoryBytes == nil || *r.MemoryBytes != 0 {
		t.Fatal(r)
	}
	if r := rows["ssh.service"]; r.Status != "not_found" || r.MainPID != nil || r.MemoryBytes != nil {
		t.Fatal(r)
	}
	if r := parseDiagnosticServices("Id=nginx.service\n")["nginx.service"]; r.Status != "unavailable" {
		t.Fatal(r)
	}
	var b diagnosticBuffer
	if _, err := b.Write(make([]byte, 65537)); err == nil || len(b.raw) != 0 {
		t.Fatal("unbounded output")
	}
}
func diagnosticStat(pid int) string {
	fields := strings.Fields("S 1 0 0 0 0 0 0 0 0 0 23 7 0 0 0 0 0 0 1 0 2")
	return fmt.Sprintf("%d (name ) with spaces) %s", pid, strings.Join(fields, " "))
}
func TestDiagnosticProcessParserAndFixture(t *testing.T) {
	p, err := parseDiagnosticProcess(diagnosticStat(42), "Uid:\t1000\t1000\t1000\t1000\n", 4096)
	if err != nil || p.PID != 42 || p.PPID != 1 || p.Comm != "name ) with spaces" || p.UID != 1000 || p.CPUTicks != 30 || p.RSSBytes != 8192 {
		t.Fatal(p, err)
	}
	for _, raw := range []string{"", "42 (bad) S", strings.Replace(diagnosticStat(42), "23 7", "-1 7", 1)} {
		if _, err := parseDiagnosticProcess(raw, "Uid: 1 1 1 1", 4096); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
	root := t.TempDir()
	for _, pid := range []int{20, 3, 1} {
		dir := filepath.Join(root, fmt.Sprint(pid))
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(dir, "stat"), []byte(diagnosticStat(pid)), 0600)
		os.WriteFile(filepath.Join(dir, "status"), []byte("Uid: 0 0 0 0\n"), 0600)
	}
	os.Mkdir(filepath.Join(root, "4"), 0700)
	out := collectDiagnosticProcesses(context.Background(), root)
	if len(out.Processes) != 3 || out.Processes[0].PID != 1 || out.Processes[1].PID != 3 || out.Processes[2].PID != 20 || out.Skipped != 1 || out.Scanned != 4 {
		t.Fatal(out)
	}
	for i := 5; i < 510; i++ {
		dir := filepath.Join(root, fmt.Sprint(i))
		os.Mkdir(dir, 0700)
		os.WriteFile(filepath.Join(dir, "stat"), []byte(diagnosticStat(i)), 0600)
		os.WriteFile(filepath.Join(dir, "status"), []byte("Uid: 0 0 0 0\n"), 0600)
	}
	out = collectDiagnosticProcesses(context.Background(), root)
	if len(out.Processes) != 500 || !out.Truncated {
		t.Fatal(len(out.Processes), out.Truncated)
	}
}
func TestDiagnosticMountAndIOFixtures(t *testing.T) {
	raw := "1 0 8:1 / / rw - ext4 /dev/sda1 rw\n2 1 0:1 / /proc rw - proc proc rw\n3 1 8:1 / /space\\040and\\134slash rw - xfs /dev/sdb rw\n4 1 0:2 / /remote rw - nfs host:/ rw\n"
	mounts, truncated := parseDiagnosticMounts(raw)
	if len(mounts) != 3 || truncated || mounts[1].Path != "/space and\\slash" {
		t.Fatal(mounts, truncated)
	}
	var many strings.Builder
	for i := 0; i < 130; i++ {
		fmt.Fprintf(&many, "1 0 8:1 / /mount%d rw - ext4 /dev/a rw\n", i)
	}
	m, truncated := parseDiagnosticMounts(many.String())
	if len(m) != 128 || !truncated {
		t.Fatal(len(m), truncated)
	}
	ioRows, _ := parseDiagnosticIO("8 0 sda 1 0 2 3 4 0 5 6 0 0 0\n7 0 loop0 1 0 2 3 4 0 5 6 0 0 0\n8 1 bad 1 0 -1 3 4 0 5 6 0 0 0\n")
	if len(ioRows) != 1 || ioRows[0].ReadBytes != 1024 || ioRows[0].WriteBytes != 2560 {
		t.Fatal(ioRows)
	}

}

func TestDiagnosticMixedServiceOutput(t *testing.T) {
	rows := parseDiagnosticServices("Id=nginx.service\nLoadState=loaded\nActiveState=active\nSubState=running\nMainPID=42\nMemoryCurrent=123\n\nId=ssh.service\nLoadState=not-found\nActiveState=inactive\nSubState=dead\n")
	out := diagnosticServices{Status: "available", Services: []diagnosticService{}}
	applyDiagnosticServices(&out, rows, false)
	if len(out.Services) != 9 || out.Status != "partial" || out.Services[2].Status != "available" || out.Services[8].Status != "not_found" || out.Services[0].Status != "unavailable" {
		t.Fatal(out)
	}
}
func TestDiagnosticCommControls(t *testing.T) {
	raw := strings.Replace(diagnosticStat(1), "name ) with spaces", "na\nme\x1b\t", 1)
	p, err := parseDiagnosticProcess(raw, "Uid: 0 0 0 0", 4096)
	if err != nil || p.Comm != "name" {
		t.Fatal(p, err)
	}
}
