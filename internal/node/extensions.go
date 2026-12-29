package node

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"

	"hostingnative/internal/extensions"
)

const extensionRoot = "/var/lib/hosting-native-extensions"
const extensionOwner = "hosting-native-declarative-extensions-v1"

var extensionOperationID = regexp.MustCompile(`^extop_[a-f0-9]{24}$`)
var extensionSHA = regexp.MustCompile(`^[a-f0-9]{64}$`)
var errExtensionConflict = errors.New("extension conflict or uncertain registry")

type ExtensionRequest struct {
	OperationID     string               `json:"operation_id,omitempty"`
	ID              string               `json:"id,omitempty"`
	Manifest        *extensions.Manifest `json:"manifest,omitempty"`
	Enabled         *bool                `json:"enabled,omitempty"`
	ExpectedVersion string               `json:"expected_version,omitempty"`
	Confirmation    string               `json:"confirmation,omitempty"`
}
type extensionReceipt struct {
	Fingerprint string          `json:"fingerprint"`
	Result      json.RawMessage `json:"result"`
}
type extensionState struct {
	Owner   string                       `json:"owner"`
	Plugins map[string]extensions.Plugin `json:"plugins"`
	History map[string]extensionReceipt  `json:"history"`
}

// DecodeExtensionJSON rejects duplicate, unknown, case-variant and null fields,
// including fields nested in manifests. No executable or destination fields exist.
func DecodeExtensionJSON(raw []byte, out any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	var walk func() error
	walk = func() error {
		t, e := d.Token()
		if e != nil {
			return e
		}
		if t == nil {
			return ErrInvalidInput
		}
		if delim, ok := t.(json.Delim); ok {
			switch delim {
			case '{':
				seen := map[string]bool{}
				for d.More() {
					k, e := d.Token()
					if e != nil {
						return e
					}
					s, ok := k.(string)
					if !ok || seen[s] {
						return ErrInvalidInput
					}
					seen[s] = true
					if e = walk(); e != nil {
						return e
					}
				}
				_, e = d.Token()
				return e
			case '[':
				for d.More() {
					if e := walk(); e != nil {
						return e
					}
				}
				_, e = d.Token()
				return e
			default:
				return ErrInvalidInput
			}
		}
		return nil
	}
	if e := walk(); e != nil {
		return e
	}
	if d.Decode(new(any)) != io.EOF {
		return ErrInvalidInput
	}
	// Go's decoder matches case-insensitively, so verify canonical names separately.
	var check func(json.RawMessage) error
	allowed := map[string]bool{"operation_id": true, "id": true, "manifest": true, "enabled": true, "expected_version": true, "confirmation": true, "name": true, "version": true, "description": true, "operations": true, "plugin": true, "status": true, "data": true, "created_at": true, "updated_at": true, "method": true, "path": true, "scope": true, "mutating": true, "owner": true, "plugins": true, "history": true, "fingerprint": true, "result": true}
	check = func(b json.RawMessage) error {
		b = bytes.TrimSpace(b)
		if len(b) == 0 {
			return ErrInvalidInput
		}
		if b[0] == '{' {
			var m map[string]json.RawMessage
			if json.Unmarshal(b, &m) != nil {
				return ErrInvalidInput
			}
			for k, v := range m {
				if !allowed[k] && !extensions.IDPattern.MatchString(k) && !extensionOperationID.MatchString(k) {
					return ErrInvalidInput
				}
				if e := check(v); e != nil {
					return e
				}
			}
		} else if b[0] == '[' {
			var a []json.RawMessage
			if json.Unmarshal(b, &a) != nil {
				return ErrInvalidInput
			}
			for _, v := range a {
				if e := check(v); e != nil {
					return e
				}
			}
		}
		return nil
	}
	if e := check(raw); e != nil {
		return e
	}
	d = json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if e := d.Decode(out); e != nil {
		return e
	}
	return nil
}

func extensionVersion(p extensions.Plugin) string {
	p.Version = ""
	b, _ := json.Marshal(p)
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}
func ValidateExtensionPlugin(p extensions.Plugin) error {
	if extensions.ValidateManifest(p.Manifest) != nil || p.CreatedAt.IsZero() || p.UpdatedAt.Before(p.CreatedAt) || !extensionSHA.MatchString(p.Version) || extensionVersion(p) != p.Version {
		return ErrInvalidInput
	}
	return nil
}

// RegisterExtensionRoutes registers only the declarative local registry RPC.
func RegisterExtensionRoutes(mux *http.ServeMux) { registerExtensionRoutes(mux, extensionRoot) }
func registerExtensionRoutes(mux *http.ServeMux, root string) {
	mux.HandleFunc("POST /v1/extensions/{action}", func(w http.ResponseWriter, r *http.Request) {
		raw, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 16384))
		var q ExtensionRequest
		if e != nil || DecodeExtensionJSON(raw, &q) != nil {
			http.Error(w, "invalid extension request", 400)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		result, e := runExtension(ctx, root, r.PathValue("action"), raw, q)
		if e != nil {
			status := 503
			if errors.Is(e, ErrInvalidInput) {
				status = 400
			}
			if errors.Is(e, errExtensionConflict) {
				status = 409
			}
			http.Error(w, "extension registry unavailable or conflicting", status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(result)
	})
}

func extensionLoad(root string) (extensionState, error) {
	var s extensionState
	entries, e := os.ReadDir(root)
	if e != nil {
		return s, e
	}
	for _, v := range entries {
		if v.Name() != "lock" && v.Name() != "catalog.json" {
			return s, errExtensionConflict
		}
	}
	f, e := backupOpen(filepath.Join(root, "catalog.json"))
	if e != nil {
		return s, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, 8*1024*1024+1))
	if e != nil || len(b) > 8*1024*1024 || DecodeExtensionJSON(b, &s) != nil || s.Owner != extensionOwner || s.Plugins == nil || s.History == nil || len(s.Plugins) > 20 || len(s.History) > 1024 {
		return s, errExtensionConflict
	}
	for id, p := range s.Plugins {
		if id != p.Manifest.ID || ValidateExtensionPlugin(p) != nil {
			return s, errExtensionConflict
		}
	}
	for id, r := range s.History {
		if !extensionOperationID.MatchString(id) || !extensionSHA.MatchString(r.Fingerprint) || !json.Valid(r.Result) {
			return s, errExtensionConflict
		}
		var plugin struct {
			Plugin extensions.Plugin `json:"plugin"`
		}
		if DecodeExtensionJSON(r.Result, &plugin) == nil && ValidateExtensionPlugin(plugin.Plugin) == nil {
			continue
		}
		var absent struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		}
		if DecodeExtensionJSON(r.Result, &absent) != nil || !extensions.IDPattern.MatchString(absent.ID) || absent.Status != "absent" {
			return s, errExtensionConflict
		}
	}
	return s, nil
}
func extensionSave(root string, s extensionState) error {
	b, e := json.Marshal(s)
	if e != nil {
		return e
	}
	if len(b) > 8*1024*1024 {
		return errExtensionConflict
	}
	return backupPublish(root, filepath.Join(root, "catalog.json"), b)
}

func runExtension(ctx context.Context, root, action string, raw []byte, q ExtensionRequest) (json.RawMessage, error) {
	if action != "list" && action != "install" && action != "update" && action != "delete" {
		return nil, ErrInvalidInput
	}
	if action == "list" {
		if q.OperationID != "" || q.ID != "" || q.Manifest != nil || q.Enabled != nil || q.ExpectedVersion != "" || q.Confirmation != "" {
			return nil, ErrInvalidInput
		}
	} else {
		if !extensionOperationID.MatchString(q.OperationID) || !extensions.IDPattern.MatchString(q.ID) || q.Confirmation != q.ID {
			return nil, ErrInvalidInput
		}
		if action == "install" {
			if q.Manifest == nil || extensions.ValidateManifest(*q.Manifest) != nil || q.Manifest.ID != q.ID || q.Enabled != nil || q.ExpectedVersion != "" {
				return nil, ErrInvalidInput
			}
		} else if q.Manifest != nil || !extensionSHA.MatchString(q.ExpectedVersion) || action == "update" && q.Enabled == nil || action == "delete" && q.Enabled != nil {
			return nil, ErrInvalidInput
		}
	}
	if e := backupSecureRoot(root); e != nil {
		return nil, e
	}
	entries, e := os.ReadDir(root)
	if e != nil {
		return nil, e
	}
	initialized := false
	if len(entries) == 0 {
		f, e := os.OpenFile(filepath.Join(root, "lock"), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if e == nil {
			e = f.Sync()
			f.Close()
			if e != nil {
				return nil, e
			}
			if e = backupSync(root); e != nil {
				return nil, e
			}
			initialized = true
		} else if !os.IsExist(e) {
			return nil, e
		}
	}
	unlock, e := extensionLock(ctx, filepath.Join(root, "lock"))
	if e != nil {
		return nil, e
	}
	defer unlock()
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	if initialized {
		if _, e = os.Lstat(filepath.Join(root, "catalog.json")); !os.IsNotExist(e) {
			return nil, errExtensionConflict
		}
		if e = extensionSave(root, extensionState{Owner: extensionOwner, Plugins: map[string]extensions.Plugin{}, History: map[string]extensionReceipt{}}); e != nil {
			return nil, e
		}
	}
	s, e := extensionLoad(root)
	if e != nil {
		return nil, errExtensionConflict
	}
	if action == "list" {
		data := make([]extensions.Plugin, 0, len(s.Plugins))
		for _, p := range s.Plugins {
			data = append(data, p)
		}
		sort.Slice(data, func(i, j int) bool { return data[i].Manifest.ID < data[j].Manifest.ID })
		return json.Marshal(struct {
			Data       []extensions.Plugin    `json:"data"`
			Operations []extensions.Operation `json:"operations"`
		}{data, extensions.Operations})
	}
	sum := sha256.Sum256(append([]byte(action+"\n"), raw...))
	fp := hex.EncodeToString(sum[:])
	if receipt, ok := s.History[q.OperationID]; ok {
		if receipt.Fingerprint != fp {
			return nil, errExtensionConflict
		}
		return receipt.Result, nil
	}
	if len(s.History) >= 1024 {
		return nil, errExtensionConflict
	}
	p, exists := s.Plugins[q.ID]
	var result any
	if action == "install" {
		if exists || len(s.Plugins) >= 20 {
			return nil, errExtensionConflict
		}
		now := time.Now().UTC()
		p = extensions.Plugin{Manifest: *q.Manifest, CreatedAt: now, UpdatedAt: now}
		p.Version = extensionVersion(p)
		s.Plugins[q.ID] = p
		result = map[string]any{"plugin": p}
	} else {
		if !exists || p.Version != q.ExpectedVersion {
			return nil, errExtensionConflict
		}
		if action == "delete" {
			if p.Enabled {
				return nil, errExtensionConflict
			}
			delete(s.Plugins, q.ID)
			result = map[string]string{"id": q.ID, "status": "absent"}
		} else {
			p.Enabled = *q.Enabled
			now := time.Now().UTC()
			if !now.After(p.UpdatedAt) {
				now = p.UpdatedAt.Add(time.Nanosecond)
			}
			p.UpdatedAt = now
			p.Version = extensionVersion(p)
			s.Plugins[q.ID] = p
			result = map[string]any{"plugin": p}
		}
	}
	b, e := json.Marshal(result)
	if e != nil {
		return nil, e
	}
	s.History[q.OperationID] = extensionReceipt{fp, b}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	if e = extensionSave(root, s); e != nil {
		return nil, e
	}
	return b, nil
}
