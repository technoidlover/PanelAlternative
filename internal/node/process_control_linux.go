//go:build linux

package node

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"

	"golang.org/x/sys/unix"
)

var processActionID = regexp.MustCompile(`^prc_[a-f0-9]{32}$`)
var processBootID = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)
var processAccountID = regexp.MustCompile(`^host_[a-f0-9]{24}$`)

type processActionRequest struct {
	ID             string `json:"id"`
	Mode           string `json:"mode"`
	PID            int    `json:"pid"`
	StartTimeTicks uint64 `json:"start_time_ticks"`
	BootID         string `json:"boot_id"`
	Signal         string `json:"signal"`
	Confirmation   string `json:"confirmation"`
	UID            uint32 `json:"uid,omitempty"`
	Username       string `json:"username,omitempty"`
	AccountID      string `json:"account_id,omitempty"`
}
type processActionReply struct {
	OperationID    string `json:"operation_id"`
	PID            int    `json:"pid"`
	StartTimeTicks uint64 `json:"start_time_ticks"`
	BootID         string `json:"boot_id"`
	Signal         string `json:"signal"`
	UID            uint32 `json:"uid"`
	Username       string `json:"username"`
	AccountID      string `json:"account_id,omitempty"`
	Status         string `json:"status"`
	Code           string `json:"code,omitempty"`
}
type processActionJournal struct {
	Request processActionRequest `json:"request"`
	Result  processActionReply   `json:"result"`
}
type processActionError struct {
	status int
	code   string
}

func (e *processActionError) Error() string        { return e.code }
func processFailure(status int, code string) error { return &processActionError{status, code} }

type processController struct {
	reconciler  *Reconciler
	procRoot    string
	cgroupRoot  string
	passwdPath  string
	journalRoot string
}

// Parent mounts this ONLY on the existing group-restricted agent Unix socket.
func handleProcessActions(r *Reconciler) http.HandlerFunc {
	c := &processController{reconciler: r, procRoot: "/proc", cgroupRoot: "/sys/fs/cgroup", passwdPath: "/etc/passwd", journalRoot: "/var/lib/hosting-native-process-actions"}
	return c.serve
}
func processRead(path string, limit int64) ([]byte, error) {
	f, e := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, limit+1))
	if e != nil || int64(len(b)) > limit {
		return nil, processFailure(503, "process_metadata_unavailable")
	}
	return b, nil
}
func decodeNativeProcess(w http.ResponseWriter, r *http.Request) (processActionRequest, error) {
	var in processActionRequest
	raw, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	if e != nil {
		return in, processFailure(400, "invalid_request")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	token, e := d.Token()
	if e != nil || token != json.Delim('{') {
		return in, processFailure(400, "invalid_request")
	}
	seen := map[string]bool{}
	for d.More() {
		key, e := d.Token()
		name, ok := key.(string)
		if e != nil || !ok || seen[name] {
			return in, processFailure(400, "invalid_request")
		}
		seen[name] = true
		switch name {
		case "id", "mode", "pid", "start_time_ticks", "boot_id", "signal", "confirmation", "uid", "username", "account_id":
		default:
			return in, processFailure(400, "invalid_request")
		}
		if d.Decode(new(json.RawMessage)) != nil {
			return in, processFailure(400, "invalid_request")
		}
	}
	if _, e = d.Token(); e != nil || d.Decode(new(any)) != io.EOF {
		return in, processFailure(400, "invalid_request")
	}
	if json.Unmarshal(raw, &in) != nil || !processActionID.MatchString(in.ID) || in.PID <= 1 || in.PID > 2147483647 || in.StartTimeTicks == 0 || in.StartTimeTicks > 9007199254740991 || !processBootID.MatchString(in.BootID) || (in.Signal != "TERM" && in.Signal != "KILL") || in.Confirmation != strconv.Itoa(in.PID) {
		return in, processFailure(400, "invalid_request")
	}
	if in.Mode == "inspect" {
		if len(seen) != 7 {
			return in, processFailure(400, "invalid_request")
		}
	} else if in.Mode == "signal" {
		if len(seen) != 10 || in.UID < 1000 || ValidateUsername(in.Username) != nil || !processAccountID.MatchString(in.AccountID) {
			return in, processFailure(400, "invalid_request")
		}
	} else {
		return in, processFailure(400, "invalid_request")
	}
	return in, nil
}

// Verify every ancestor; root-owned sticky directories (e.g. /tmp in isolated
// tests) cannot let another UID replace a root-owned descendant.
func secureProcessPath(path string, dir bool) error {
	path = filepath.Clean(path)
	if !filepath.IsAbs(path) {
		return processFailure(403, "untrusted_registry")
	}
	for current := path; ; current = filepath.Dir(current) {
		info, e := os.Lstat(current)
		if e != nil {
			return processFailure(403, "untrusted_registry")
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok || st.Uid != 0 || info.Mode()&os.ModeSymlink != 0 {
			return processFailure(403, "untrusted_registry")
		}
		if current == path {
			if (dir && !info.IsDir()) || (!dir && !info.Mode().IsRegular()) || info.Mode().Perm()&0022 != 0 {
				return processFailure(403, "untrusted_registry")
			}
		}
		if current != path && (!info.IsDir() || (info.Mode().Perm()&0022 != 0 && info.Mode()&os.ModeSticky == 0)) {
			return processFailure(403, "untrusted_registry")
		}
		if filepath.Dir(current) == current {
			break
		}
	}
	return nil
}
func processCgroup(raw string) (string, string, error) {
	var group string
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		if strings.HasPrefix(line, "0::") {
			if group != "" {
				return "", "", processFailure(403, "unmanaged_process")
			}
			group = strings.TrimPrefix(line, "0::")
		}
	}
	if group == "" || !strings.HasPrefix(group, "/") || filepath.Clean(group) != group || len(group) > 4096 || strings.IndexFunc(group, unicode.IsControl) >= 0 {
		return "", "", processFailure(403, "unmanaged_process")
	}
	username := ""
	for _, part := range strings.Split(group, "/") {
		if strings.HasPrefix(part, SystemdSlicePrefix) && strings.HasSuffix(part, ".slice") {
			name := strings.TrimSuffix(strings.TrimPrefix(part, SystemdSlicePrefix), ".slice")
			if ValidateUsername(name) != nil || username != "" {
				return "", "", processFailure(403, "unmanaged_process")
			}
			username = name
		}
	}
	if username == "" {
		return "", "", processFailure(403, "unmanaged_process")
	}
	return group, username, nil
}
func processStat(raw string) (uint64, string, error) {
	first, last := strings.Index(raw, " ("), strings.LastIndex(raw, ") ")
	if first < 1 || last <= first {
		return 0, "", processFailure(409, "process_identity_changed")
	}
	f := strings.Fields(raw[last+2:])
	if len(f) < 20 || f[0] == "Z" || f[0] == "X" {
		return 0, "", processFailure(410, "process_gone")
	}
	start, e := strconv.ParseUint(f[19], 10, 64)
	if e != nil || start == 0 {
		return 0, "", processFailure(409, "process_identity_changed")
	}
	return start, raw[first+2 : last], nil
}
func processUID(raw string) (uint32, error) {
	for _, line := range strings.Split(raw, "\n") {
		if strings.HasPrefix(line, "Uid:") {
			f := strings.Fields(line)
			if len(f) != 5 {
				break
			}
			uid, e := strconv.ParseUint(f[1], 10, 32)
			if e != nil || uid < 1000 {
				return 0, processFailure(403, "protected_process")
			}
			for _, v := range f[2:] {
				n, e := strconv.ParseUint(v, 10, 32)
				if e != nil || n != uid {
					return 0, processFailure(403, "protected_process")
				}
			}
			return uint32(uid), nil
		}
	}
	return 0, processFailure(403, "protected_process")
}

// NoNewPrivs is monotonic: a verified tenant cannot race the final UID check
// by execing a setuid/file-capability binary. Privileged tenant helpers are not
// eligible for this deliberately bounded manager.
func processUnprivileged(raw string) bool {
	required := map[string]bool{"NoNewPrivs:": false, "CapEff:": false, "CapPrm:": false, "CapAmb:": false, "CapInh:": false}
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		if _, ok := required[f[0]]; !ok {
			continue
		}
		if f[0] == "NoNewPrivs:" {
			if f[1] != "1" {
				return false
			}
		} else {
			n, e := strconv.ParseUint(f[1], 16, 64)
			if e != nil || n != 0 {
				return false
			}
		}
		required[f[0]] = true
	}
	for _, ok := range required {
		if !ok {
			return false
		}
	}
	return true
}
func (c *processController) authorize(in processActionRequest) (processActionReply, error) {
	out := processActionReply{OperationID: in.ID, PID: in.PID, StartTimeTicks: in.StartTimeTicks, BootID: in.BootID, Signal: in.Signal, AccountID: in.AccountID, Status: "eligible"}
	boot, e := processRead(filepath.Join(c.procRoot, "sys/kernel/random/boot_id"), 128)
	if e != nil {
		return out, processFailure(503, "process_metadata_unavailable")
	}
	if strings.TrimSpace(string(boot)) != in.BootID {
		return out, processFailure(409, "boot_identity_changed")
	}
	path := filepath.Join(c.procRoot, strconv.Itoa(in.PID))
	stat, e := processRead(filepath.Join(path, "stat"), 4096)
	if e != nil {
		if !errors.Is(e, os.ErrNotExist) {
			return out, processFailure(503, "process_metadata_unavailable")
		}
		return out, processFailure(410, "process_gone")
	}
	if !strings.HasPrefix(string(stat), strconv.Itoa(in.PID)+" (") {
		return out, processFailure(409, "process_identity_changed")
	}
	start, comm, e := processStat(string(stat))
	if e != nil {
		return out, e
	}
	if start != in.StartTimeTicks {
		return out, processFailure(409, "process_identity_changed")
	}
	switch comm {
	case "panel", "hosting-agent", "systemd", "init", "sshd":
		return out, processFailure(403, "protected_process")
	}
	status, e := processRead(filepath.Join(path, "status"), 65536)
	if e != nil {
		if !errors.Is(e, os.ErrNotExist) {
			return out, processFailure(503, "process_metadata_unavailable")
		}
		return out, processFailure(410, "process_gone")
	}
	uid, e := processUID(string(status))
	if !processUnprivileged(string(status)) {
		return out, processFailure(403, "protected_process")
	}
	if e != nil {
		return out, e
	}
	raw, e := processRead(filepath.Join(path, "cgroup"), 65536)
	if e != nil {
		return out, processFailure(403, "unmanaged_process")
	}
	group, name, e := processCgroup(string(raw))
	if e != nil {
		return out, e
	}
	if e = secureProcessPath(filepath.Join(c.cgroupRoot, strings.TrimPrefix(group, "/")), true); e != nil {
		return out, e
	}
	accountDir, e := ManagedAccountDir(c.reconciler.cfg.ManagedRoot, name)
	if e != nil {
		return out, processFailure(403, "unmanaged_process")
	}
	if e = secureProcessPath(accountDir, true); e != nil {
		return out, e
	}
	markerPath := filepath.Join(accountDir, OwnershipMarkerFile)
	if e = secureProcessPath(markerPath, false); e != nil {
		return out, e
	}
	markerInfo, e := os.Lstat(markerPath)
	if e != nil || markerInfo.Size() > 8192 {
		return out, processFailure(403, "untrusted_registry")
	}
	marker, e := ReadAndVerifyOwnershipMarker(accountDir, name)
	if e != nil || marker.QuotaUID == nil || *marker.QuotaUID != uid {
		return out, processFailure(403, "unmanaged_process")
	}
	claim, e := deletionClaimPath(c.reconciler.cfg.ManagedRoot, name)
	if e != nil {
		return out, processFailure(403, "unmanaged_process")
	}
	if _, e = os.Lstat(claim); !errors.Is(e, os.ErrNotExist) {
		return out, processFailure(403, "account_deleting")
	}
	unit, e := SystemdSlicePath(c.reconciler.cfg.SystemdDir, name)
	if e != nil {
		return out, processFailure(403, "unmanaged_process")
	}
	if e = secureProcessPath(unit, false); e != nil {
		return out, e
	}
	if e = secureProcessPath(c.passwdPath, false); e != nil {
		return out, e
	}
	passwd, e := processRead(c.passwdPath, 1<<20)
	if e != nil {
		return out, processFailure(503, "registry_unavailable")
	}
	matches := 0
	for _, line := range strings.Split(string(passwd), "\n") {
		f := strings.Split(line, ":")
		if len(f) != 7 {
			continue
		}
		n, e := strconv.ParseUint(f[2], 10, 32)
		if e != nil || uint32(n) != uid {
			continue
		}
		if f[0] != LinuxUsername(name) || filepath.Clean(f[5]) != accountDir {
			return out, processFailure(403, "protected_process")
		}
		matches++
	}
	if matches != 1 {
		return out, processFailure(403, "unmanaged_process")
	}
	if in.Mode == "signal" && (uid != in.UID || name != in.Username) {
		return out, processFailure(409, "process_identity_changed")
	}
	out.UID = uid
	out.Username = name
	return out, nil
}
func pidfdProcessGone(fd int) (bool, error) {
	for attempts := 0; attempts < 3; attempts++ {
		p := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		n, e := unix.Poll(p, 0)
		if errors.Is(e, unix.EINTR) {
			continue
		}
		if e != nil || p[0].Revents&(unix.POLLNVAL|unix.POLLERR) != 0 {
			return false, processFailure(503, "process_metadata_unavailable")
		}
		return n > 0 && p[0].Revents&(unix.POLLIN|unix.POLLHUP) != 0, nil
	}
	return false, processFailure(503, "process_metadata_unavailable")
}

func (c *processController) journalPath(in processActionRequest) (string, error) {
	if e := os.MkdirAll(c.journalRoot, 0700); e != nil {
		return "", processFailure(503, "journal_unavailable")
	}
	if e := secureProcessPath(c.journalRoot, true); e != nil {
		return "", e
	}
	info, e := os.Stat(c.journalRoot)
	if e != nil || info.Mode().Perm()&0077 != 0 {
		return "", processFailure(503, "journal_unavailable")
	}
	return filepath.Join(c.journalRoot, in.ID+".json"), nil
}
func readProcessJournal(path string) (processActionJournal, error) {
	var entry processActionJournal
	if _, e := os.Lstat(path); e != nil {
		return entry, e
	}
	if e := secureProcessPath(path, false); e != nil {
		return entry, e
	}
	raw, e := processRead(path, 8192)
	if e != nil {
		return entry, e
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&entry) != nil || d.Decode(new(any)) != io.EOF {
		return entry, processFailure(503, "journal_invalid")
	}
	return entry, nil
}
func claimProcessJournal(path string, entry processActionJournal) error {
	raw, e := json.Marshal(entry)
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(path), ".process-start-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(raw); e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	if e = os.Link(f.Name(), path); e != nil {
		return e
	}
	return syncDirectory(filepath.Dir(path))
}
func saveProcessJournal(path string, entry processActionJournal) error {
	b, e := json.Marshal(entry)
	if e != nil {
		return e
	}
	if e = WriteFileAtomic(path, b, 0600); e != nil {
		return e
	}
	return syncDirectory(filepath.Dir(path))
}
func (c *processController) execute(ctx context.Context, in processActionRequest) (processActionReply, error) {
	var zero processActionReply
	if os.Geteuid() != 0 || in.PID <= 1 || in.PID == os.Getpid() || in.PID == os.Getppid() {
		return zero, processFailure(403, "protected_process")
	}
	release, e := c.reconciler.acquireLock(ctx)
	if e != nil {
		return zero, processFailure(503, "agent_busy")
	}
	defer release()
	journal := ""
	if in.Mode == "signal" {
		journal, e = c.journalPath(in)
		if e != nil {
			return zero, e
		}
		old, e := readProcessJournal(journal)
		if e == nil {
			if old.Request != in {
				return zero, processFailure(409, "operation_conflict")
			}
			switch old.Result.Status {
			case "signal_delivered", "rejected", "uncertain":
				return old.Result, nil
			case "attempting":
				old.Result.Status = "uncertain"
				old.Result.Code = "outcome_uncertain"
				if saveProcessJournal(journal, old) != nil {
					return zero, processFailure(503, "journal_unavailable")
				}
				return old.Result, nil
			default:
				return zero, processFailure(503, "journal_invalid")
			}
		} else if !errors.Is(e, os.ErrNotExist) {
			return zero, e
		}
	}
	// Open first. Even if the numeric PID is subsequently recycled, only this
	// descriptor can receive a signal, and a dead descriptor fails closed.
	fd, e := unix.PidfdOpen(in.PID, 0)
	if e != nil {
		if errors.Is(e, unix.ENOSYS) || errors.Is(e, unix.EINVAL) {
			return zero, processFailure(501, "pidfd_unavailable")
		}
		if errors.Is(e, unix.ESRCH) {
			return zero, processFailure(410, "process_gone")
		}
		return zero, processFailure(403, "process_access_denied")
	}
	defer unix.Close(fd)
	if gone, e := pidfdProcessGone(fd); e != nil {
		return zero, e
	} else if gone {
		return zero, processFailure(410, "process_gone")
	}
	result, e := c.authorize(in)
	if e != nil {
		return zero, e
	}
	if gone, e := pidfdProcessGone(fd); e != nil {
		return zero, e
	} else if gone {
		return zero, processFailure(410, "process_gone")
	}
	if in.Mode == "inspect" {
		return result, nil
	}
	entry := processActionJournal{Request: in, Result: result}
	entry.Result.Status = "attempting"
	if claimProcessJournal(journal, entry) != nil {
		return zero, processFailure(503, "journal_unavailable")
	}
	// Recheck UID, boot, account claim and cgroup immediately before delivery.
	if _, e = c.authorize(in); e == nil {
		var gone bool
		gone, e = pidfdProcessGone(fd)
		if e == nil && gone {
			e = processFailure(410, "process_gone")
		}
		if e == nil {
			sig := unix.SIGTERM
			if in.Signal == "KILL" {
				sig = unix.SIGKILL
			}
			e = unix.PidfdSendSignal(fd, sig, nil, 0)
		}
	}

	result.Status = "signal_delivered"
	if e != nil {
		result.Status = "rejected"
		result.Code = "signal_rejected"
		var failure *processActionError
		if errors.As(e, &failure) {
			result.Code = failure.code
		}
		if errors.Is(e, unix.ESRCH) {
			result.Code = "process_gone"
		}
		if errors.Is(e, unix.ENOSYS) {
			result.Code = "pidfd_unavailable"
		}
	}
	entry.Result = result
	if saveProcessJournal(journal, entry) != nil {
		result.Status = "uncertain"
		result.Code = "outcome_uncertain"
	}
	return result, nil
}
func (c *processController) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != "POST" {
		w.Header().Set("Allow", "POST")
		writeJSON(w, 405, map[string]string{"code": "method_not_allowed"})
		return
	}
	in, e := decodeNativeProcess(w, r)
	if e != nil {
		var failure *processActionError
		errors.As(e, &failure)
		writeJSON(w, failure.status, map[string]string{"code": failure.code})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	result, e := c.execute(ctx, in)
	if e != nil {
		var failure *processActionError
		if !errors.As(e, &failure) {
			failure = &processActionError{503, "process_action_unavailable"}
		}
		writeJSON(w, failure.status, map[string]string{"code": failure.code})
		return
	}
	writeJSON(w, 200, result)
}
