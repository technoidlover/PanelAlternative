package node

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"hostingnative/internal/services"
)

type serviceActionRequest struct {
	ID      string `json:"id"`
	Service string `json:"service"`
	Action  string `json:"action"`
}
type serviceActionResult struct {
	serviceActionRequest
	Status string `json:"status"`
	Error  string `json:"error"`
}
type serviceController struct {
	root string
	mu   sync.Mutex
	run  func(context.Context, ...string) error
}

var serviceOperationID = regexp.MustCompile(`^srv_[a-f0-9]{24}$`)

func defaultServiceController() *serviceController {
	return &serviceController{root: "/var/lib/hosting-native-service-actions", run: func(ctx context.Context, args ...string) error {
		// Never pass command output to clients: systemd errors may contain service secrets.
		return exec.CommandContext(ctx, "/usr/bin/systemctl", args...).Run()
	}}
}

func (c *serviceController) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeError(w, 405, "POST required")
		return
	}
	var in serviceActionRequest
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	d.DisallowUnknownFields()
	if d.Decode(&in) != nil || d.Decode(new(any)) != io.EOF || !serviceOperationID.MatchString(in.ID) || !services.ValidAction(in.Action) {
		writeError(w, 400, "invalid service action")
		return
	}
	def, ok := services.Lookup(in.Service)
	if !ok || !services.AllowedAction(in.Service, in.Action) {
		writeError(w, 400, "service is not managed")
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := os.MkdirAll(c.root, 0700); err != nil {
		writeError(w, 503, "journal unavailable")
		return
	}
	info, err := os.Lstat(c.root)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 || !serviceJournalOwned(info) {
		writeError(w, 503, "unsafe journal directory")
		return
	}
	path := filepath.Join(c.root, in.ID+".json")
	if raw, err := readServiceJournal(path); err == nil {
		var previous serviceActionResult
		if json.Unmarshal(raw, &previous) != nil || previous.ID != in.ID || previous.Service != in.Service || previous.Action != in.Action {
			writeError(w, 409, "operation journal conflict")
			return
		}
		if previous.Status == "running" {
			previous.Status = "uncertain"
			previous.Error = "agent interrupted; inspect native service before submitting a new operation"
			if err := writeServiceResult(path, previous); err != nil {
				writeError(w, 503, "journal unavailable")
				return
			}
		}
		writeJSON(w, 200, previous)
		return
	} else if !errors.Is(err, os.ErrNotExist) {
		writeError(w, 503, "journal unavailable")
		return
	}
	result := serviceActionResult{serviceActionRequest: in, Status: "running"}
	raw, _ := json.Marshal(result)
	f, err := os.CreateTemp(c.root, ".service-start-")
	if err != nil {
		writeError(w, 503, "journal unavailable")
		return
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		writeError(w, 503, "journal persistence failed")
		return
	}
	// A hard link atomically publishes the fully synced marker without replacing
	// an existing operation if another controller has already claimed the ID.
	if err = os.Link(f.Name(), path); err != nil {
		writeError(w, 503, "journal claim failed")
		return
	}
	// Sync the directory before executing: an acknowledged action must survive restart.
	dir, err := os.Open(c.root)
	if err != nil {
		writeError(w, 503, "journal persistence failed")
		return
	}
	err = dir.Sync()
	dir.Close()
	if err != nil {
		writeError(w, 503, "journal persistence failed")
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 20*time.Second)
	defer cancel()
	err = c.run(ctx, "--no-ask-password", in.Action, def.Unit)
	result.Status = "succeeded"
	if err != nil {
		result.Status = "failed"
		result.Error = "systemd operation failed; inspect service journal on the server"
		if ctx.Err() != nil {
			result.Status = "uncertain"
			result.Error = "operation timed out; verify native service state"
		}
	}
	if err = writeServiceResult(path, result); err != nil {
		writeError(w, 503, "result persistence failed; operation outcome uncertain")
		return
	}
	writeJSON(w, 200, result)
}

func writeServiceResult(path string, result serviceActionResult) error {
	raw, err := json.Marshal(result)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".service-result-")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err = f.Write(raw); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(name, path); err != nil {
		return err
	}
	d, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

func readServiceJournal(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 4096 {
		return nil, errors.New("invalid journal file")
	}
	return io.ReadAll(io.LimitReader(f, 4097))
}

type serviceOutput struct{ data []byte }

func (b *serviceOutput) Write(p []byte) (int, error) {
	if len(b.data)+len(p) > 8192 {
		return 0, io.ErrShortWrite
	}
	b.data = append(b.data, p...)
	return len(p), nil
}

func serviceStatus(w http.ResponseWriter, r *http.Request) {
	data := make([]map[string]any, 0, len(services.Catalog))
	for _, def := range services.Catalog {
		row := map[string]any{"id": def.ID, "label": def.Label, "unit": def.Unit, "load": "unknown", "active": "unknown", "sub": "unknown", "enabled": "unknown", "status": "unavailable", "actions": []string{}}
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		var output serviceOutput
		command := exec.CommandContext(ctx, "/usr/bin/systemctl", "show", def.Unit, "--property=LoadState,ActiveState,SubState,UnitFileState,CanReload")
		command.Stdout = &output
		command.Stderr = io.Discard
		err := command.Run()
		raw := output.data
		cancel()
		if err == nil && len(raw) <= 8192 {
			p := map[string]string{}
			for _, line := range strings.Split(string(raw), "\n") {
				if k, v, ok := strings.Cut(line, "="); ok {
					p[k] = v
				}
			}
			row["load"] = p["LoadState"]
			row["active"] = p["ActiveState"]
			row["sub"] = p["SubState"]
			row["enabled"] = p["UnitFileState"]
			if p["LoadState"] == "not-found" {
				row["status"] = "not_found"
			} else if p["LoadState"] == "loaded" {
				row["status"] = "available"
				actions := []string{}
				for _, action := range []string{"start", "stop", "restart", "reload"} {
					if services.AllowedAction(def.ID, action) && (action != "reload" || p["CanReload"] == "yes") {
						actions = append(actions, action)
					}
				}
				row["actions"] = actions
			}
		}
		data = append(data, row)
	}
	writeJSON(w, 200, map[string]any{"data": data, "collected_at": time.Now().UTC()})
}
