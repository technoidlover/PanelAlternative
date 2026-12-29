//go:build linux

package node

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func processChildFixture(t *testing.T) (*processController, processActionRequest, *exec.Cmd) {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("root required for root-owned registry fixture and isolated unprivileged child")
	}
	if _, e := os.Stat("/usr/bin/setpriv"); e != nil {
		t.Skip("isolated child requires util-linux setpriv")
	}
	cmd := exec.Command("/usr/bin/setpriv", "--inh-caps=-all", "--ambient-caps=-all", "--no-new-privs", "/bin/sleep", "30")
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: 65534, Gid: 65534}}
	if e := cmd.Start(); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	fd, e := unix.PidfdOpen(cmd.Process.Pid, 0)
	if errors.Is(e, unix.ENOSYS) || errors.Is(e, unix.EINVAL) {
		t.Skip("kernel has no pidfd")
	}
	if e != nil {
		t.Fatal(e)
	}
	unix.Close(fd)
	root := t.TempDir()
	proc := filepath.Join(root, "proc")
	managed := filepath.Join(root, "accounts")
	units := filepath.Join(root, "units")
	cgroups := filepath.Join(root, "cgroup")
	group := "/hosting.slice/hosting-native.slice/hosting-native-fixture.slice/hosting-native-app-fixture.service"
	put := func(path string, b []byte) {
		t.Helper()
		if e := os.MkdirAll(filepath.Dir(path), 0755); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(path, b, 0644); e != nil {
			t.Fatal(e)
		}
	}
	deadline := time.Now().Add(time.Second)
	for {
		raw, e := os.ReadFile(fmt.Sprintf("/proc/%d/status", cmd.Process.Pid))
		if e != nil {
			t.Fatal(e)
		}
		if processUnprivileged(string(raw)) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("isolated child did not drop privileges")
		}
		time.Sleep(time.Millisecond)
	}
	actualStat, e := os.ReadFile(fmt.Sprintf("/proc/%d/stat", cmd.Process.Pid))
	if e != nil {
		t.Fatal(e)
	}
	actualStatus, e := os.ReadFile(fmt.Sprintf("/proc/%d/status", cmd.Process.Pid))
	if e != nil {
		t.Fatal(e)
	}
	put(filepath.Join(proc, strconv.Itoa(cmd.Process.Pid), "stat"), actualStat)
	put(filepath.Join(proc, strconv.Itoa(cmd.Process.Pid), "status"), actualStatus)
	put(filepath.Join(proc, strconv.Itoa(cmd.Process.Pid), "cgroup"), []byte("0::"+group+"\n"))
	boot := "01234567-89ab-cdef-0123-456789abcdef"
	put(filepath.Join(proc, "sys/kernel/random/boot_id"), []byte(boot))
	if e = os.MkdirAll(filepath.Join(cgroups, strings.TrimPrefix(group, "/")), 0755); e != nil {
		t.Fatal(e)
	}
	account := filepath.Join(managed, "fixture")
	if e = os.MkdirAll(account, 0751); e != nil {
		t.Fatal(e)
	}
	uid, gid := uint32(65534), uint32(65534)
	if e = WriteOwnershipMarkerAtomic(account, "fixture", "fixture.example.test", time.Now(), &OwnershipMarker{QuotaUID: &uid, QuotaGID: &gid}); e != nil {
		t.Fatal(e)
	}
	put(filepath.Join(units, SystemdSliceName("fixture")), []byte("[Slice]\nCPUQuota=100%\n"))
	passwd := filepath.Join(root, "passwd")
	put(passwd, []byte("root:x:0:0::/root:/bin/sh\nhp_fixture:x:65534:65534::"+account+":/usr/sbin/nologin\n"))
	c := &processController{reconciler: &Reconciler{cfg: ReconcilerConfig{ManagedRoot: managed, SystemdDir: units}, lockCh: make(chan struct{}, 1)}, procRoot: proc, cgroupRoot: cgroups, passwdPath: passwd, journalRoot: filepath.Join(root, "journal")}
	start, _, e := processStat(string(actualStat))
	if e != nil {
		t.Fatal(e)
	}
	in := processActionRequest{ID: "prc_" + strings.Repeat("a", 32), Mode: "inspect", PID: cmd.Process.Pid, StartTimeTicks: start, BootID: boot, Signal: "TERM", Confirmation: strconv.Itoa(cmd.Process.Pid)}
	out, e := c.execute(context.Background(), in)
	if e != nil || out.Status != "eligible" || out.UID != 65534 || out.Username != "fixture" {
		t.Fatal(out, e)
	}
	in.Mode = "signal"
	in.UID = out.UID
	in.Username = out.Username
	in.AccountID = "host_" + strings.Repeat("a", 24)
	return c, in, cmd
}
func requireProcessFailure(t *testing.T, e error, status int) {
	t.Helper()
	var v *processActionError
	if !errors.As(e, &v) || v.status != status {
		t.Fatalf("error %v, want %d", e, status)
	}
}
func childStillAlive(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	fd, e := unix.PidfdOpen(cmd.Process.Pid, 0)
	if e != nil {
		t.Fatal(e)
	}
	defer unix.Close(fd)
	gone, e := pidfdProcessGone(fd)
	if e != nil {
		t.Fatal(e)
	}
	if gone {
		t.Fatal("fixture child unexpectedly exited")
	}
}

func TestProcessSignalIsolatedChildAndReplay(t *testing.T) {
	for _, sig := range []string{"TERM", "KILL"} {
		t.Run(sig, func(t *testing.T) {
			c, in, child := processChildFixture(t)
			in.Signal = sig
			out, e := c.execute(context.Background(), in)
			if e != nil || out.Status != "signal_delivered" {
				t.Fatal(out, e)
			}
			e = child.Wait()
			var exited *exec.ExitError
			if !errors.As(e, &exited) {
				t.Fatal("fixture did not observe expected signal", e)
			}
			status := exited.Sys().(syscall.WaitStatus)
			expected := syscall.SIGTERM
			if sig == "KILL" {
				expected = syscall.SIGKILL
			}
			if !status.Signaled() || status.Signal() != expected {
				t.Fatal(status)
			}
			replay, e := c.execute(context.Background(), in)
			if e != nil || !reflect.DeepEqual(out, replay) {
				t.Fatal("replayed a dead PID instead of journal result", replay, e)
			}
			other, changed, otherChild := processChildFixture(t)
			other.journalRoot = c.journalRoot
			changed.ID = in.ID
			_, e = other.execute(context.Background(), changed)
			requireProcessFailure(t, e, 409)
			childStillAlive(t, otherChild)
		})
	}
}
func TestProcessIdentityAndOwnershipFailClosed(t *testing.T) {
	c, in, child := processChildFixture(t)
	bad := in
	bad.StartTimeTicks++
	_, e := c.execute(context.Background(), bad)
	requireProcessFailure(t, e, 409)
	bad = in
	bad.BootID = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	_, e = c.execute(context.Background(), bad)
	requireProcessFailure(t, e, 409)
	bad = in
	bad.UID--
	_, e = c.execute(context.Background(), bad)
	requireProcessFailure(t, e, 409)
	bad = in
	bad.PID = os.Getpid()
	bad.Confirmation = strconv.Itoa(bad.PID)
	_, e = c.execute(context.Background(), bad)
	requireProcessFailure(t, e, 403)
	cg := filepath.Join(c.procRoot, strconv.Itoa(in.PID), "cgroup")
	if e = os.WriteFile(cg, []byte("0::/system.slice/hosting-panel.service\n"), 0644); e != nil {
		t.Fatal(e)
	}
	_, e = c.execute(context.Background(), in)
	requireProcessFailure(t, e, 403)
	if e = os.WriteFile(cg, []byte("0::/hosting.slice/hosting-native.slice/hosting-native-fixture.slice/hosting-native-app-fixture.service\n"), 0644); e != nil {
		t.Fatal(e)
	}
	marker := filepath.Join(c.reconciler.cfg.ManagedRoot, "fixture", OwnershipMarkerFile)
	if e = os.Chown(marker, 65534, 65534); e != nil {
		t.Fatal(e)
	}
	_, e = c.execute(context.Background(), in)
	requireProcessFailure(t, e, 403)
	childStillAlive(t, child)
}
func TestProcessInterruptedJournalNeverResends(t *testing.T) {
	c, in, child := processChildFixture(t)
	inspect := in
	inspect.Mode = "inspect"
	inspect.UID = 0
	inspect.Username = ""
	inspect.AccountID = ""
	result, e := c.execute(context.Background(), inspect)
	if e != nil {
		t.Fatal(e)
	}
	result.AccountID = in.AccountID
	result.Status = "attempting"
	path, e := c.journalPath(in)
	if e != nil {
		t.Fatal(e)
	}
	if e = claimProcessJournal(path, processActionJournal{Request: in, Result: result}); e != nil {
		t.Fatal(e)
	}
	out, e := c.execute(context.Background(), in)
	if e != nil || out.Status != "uncertain" {
		t.Fatal(out, e)
	}
	childStillAlive(t, child)
}
func TestProcessNativeRequestAndCgroupValidation(t *testing.T) {
	valid := `{"id":"prc_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","mode":"inspect","pid":123,"start_time_ticks":42,"boot_id":"01234567-89ab-cdef-0123-456789abcdef","signal":"TERM","confirmation":"123"}`
	for _, raw := range []string{strings.Replace(valid, `"signal":"TERM"`, `"signal":"INT"`, 1), strings.Replace(valid, `"confirmation":"123"`, `"confirmation":"0123"`, 1), strings.Replace(valid, `"pid":123`, `"pid":1`, 1), strings.Replace(valid, `"pid":123`, `"pid":123,"pid":124`, 1), strings.Replace(valid, `"mode":"inspect"`, `"mode":"inspect","argv":[]`, 1)} {
		_, e := decodeNativeProcess(httptest.NewRecorder(), httptest.NewRequest("POST", "/", strings.NewReader(raw)))
		requireProcessFailure(t, e, 400)
	}
	in, e := decodeNativeProcess(httptest.NewRecorder(), httptest.NewRequest("POST", "/", strings.NewReader(valid)))
	if e != nil || in.PID != 123 {
		t.Fatal(in, e)
	}
	for _, raw := range []string{"0::/system.slice/hosting-agent.service", "0::/hosting-native-fixture.slice/../system.slice", "0::/hosting-native-fixture.slice2", "1:cpu:/hosting-native-fixture.slice", "0::/hosting-native-fixture.slice/hosting-native-other.slice"} {
		if _, _, e := processCgroup(raw); e == nil {
			t.Fatalf("accepted unmanaged group %q", raw)
		}
	}
	group, name, e := processCgroup("0::/hosting.slice/hosting-native.slice/hosting-native-fixture.slice/worker.service\n")
	if e != nil || name != "fixture" || group == "" {
		t.Fatal(group, name, e)
	}
	if _, e = processUID("Uid: 0 0 0 0"); e == nil {
		t.Fatal("root allowed")
	}
	if _, e = processUID("Uid: 1000 0 1000 1000"); e == nil {
		t.Fatal("setuid target allowed")
	}
	encoded, _ := json.Marshal(processActionReply{PID: 123, Status: "signal_delivered"})
	if strings.Contains(string(encoded), "dead") || strings.Contains(string(encoded), "argv") {
		t.Fatal(string(encoded))
	}
}

func TestProcessPrivilegeEscalationGuard(t *testing.T) {
	raw := "NoNewPrivs:\t1\nCapEff:\t0000000000000000\nCapPrm:\t0000000000000000\nCapAmb:\t0000000000000000\nCapInh:\t0000000000000000\n"
	if !processUnprivileged(raw) {
		t.Fatal("hardened tenant rejected")
	}
	for _, v := range []string{strings.Replace(raw, "NoNewPrivs:\t1", "NoNewPrivs:\t0", 1), strings.Replace(raw, "CapEff:\t0000000000000000", "CapEff:\t0000000000200000", 1), strings.Replace(raw, "CapAmb:\t0000000000000000\n", "", 1), ""} {
		if processUnprivileged(v) {
			t.Fatal("privileged or unverifiable process allowed")
		}
	}
}
