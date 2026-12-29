package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"reflect"
	"time"

	"hostingnative/internal/extensions"
	"hostingnative/internal/node"
)

func init() { knownScopes["plugins.read"] = true; knownScopes["plugins.manage"] = true }

type ExtensionCatalog struct {
	Data       []extensions.Plugin    `json:"data"`
	Operations []extensions.Operation `json:"operations"`
}

var errAdminExtensionConflict = errors.New("native extension conflict")

// RegisterAdminExtensionRoutes belongs on the authenticated admin mux.
func (s *Server) RegisterAdminExtensionRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/extensions", require("plugins.read", s.adminExtensions))
	mux.HandleFunc("POST /api/v1/admin/extensions", require("plugins.manage", s.adminExtensions))
	mux.HandleFunc("PATCH /api/v1/admin/extensions/{plugin_id}", require("plugins.manage", s.adminExtensions))
	mux.HandleFunc("DELETE /api/v1/admin/extensions/{plugin_id}", require("plugins.manage", s.adminExtensions))
}

func extensionNodeOperationID(actor, key, fp string) string {
	b, _ := json.Marshal([]string{actor, key, fp})
	return "extop_" + hash(string(b))[:24]
}

func (s *Server) adminExtensions(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	p := current(r)
	scope := "plugins.manage"
	if r.Method == "GET" {
		scope = "plugins.read"
	}
	if s.Role != "admin" || p.AccountID != "" || !hasScope(p.Scopes, scope) {
		problem(w, 403, "forbidden", "global "+scope+" required")
		return
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		problem(w, 400, "invalid_query", "query parameters not accepted")
		return
	}
	if r.Method == "GET" {
		out, e := s.extensionCatalog(r.Context())
		if e != nil {
			problem(w, 503, "extensions_unavailable", "native registry unavailable")
			return
		}
		writeJSON(w, 200, out)
		return
	}
	if p.Browser && (!sameOrigin(r) || !validCSRF(p.CSRFToken, r.Header.Get("X-CSRF-Token"))) {
		problem(w, 403, "csrf_failed", "same-origin request and CSRF required")
		return
	}
	if ct := r.Header.Get("Content-Type"); ct != "" {
		media, _, e := mime.ParseMediaType(ct)
		if e != nil || media != "application/json" {
			problem(w, 415, "invalid_content_type", "application/json required")
			return
		}
	}
	raw, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 16384))
	if e != nil {
		problem(w, 400, "invalid_request", "body exceeds 16 KiB")
		return
	}
	q, action, e := decodeAdminExtension(r.Method, r.PathValue("plugin_id"), raw)
	if e != nil {
		problem(w, 400, "invalid_request", "valid declarative extension, exact confirmation and version required")
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	tx, key, fp := s.syncMutationTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	q.OperationID = extensionNodeOperationID(p.ID, key, fp)
	out, e := s.extensionRPC(r.Context(), action, q)
	if e != nil {
		status := 503
		if errors.Is(e, errAdminExtensionConflict) {
			status = 409
		}
		problem(w, status, "extensions_unavailable", "registry action not confirmed; retry with the same Idempotency-Key")
		return
	}
	s.finishSyncMutation(w, r, tx, key, fp, "extension."+action+":"+q.ID, "", 200, json.RawMessage(out))
}

func decodeAdminExtension(method, id string, raw []byte) (node.ExtensionRequest, string, error) {
	q := node.ExtensionRequest{ID: id}
	action := ""
	switch method {
	case "POST":
		var in struct {
			Manifest     *extensions.Manifest `json:"manifest"`
			Confirmation string               `json:"confirmation"`
		}
		if node.DecodeExtensionJSON(raw, &in) != nil || in.Manifest == nil || extensions.ValidateManifest(*in.Manifest) != nil || in.Confirmation != in.Manifest.ID {
			return q, action, errors.New("invalid manifest")
		}
		q.ID = in.Manifest.ID
		q.Manifest = in.Manifest
		q.Confirmation = in.Confirmation
		action = "install"
	case "PATCH":
		var in struct {
			Enabled         *bool  `json:"enabled"`
			ExpectedVersion string `json:"expected_version"`
			Confirmation    string `json:"confirmation"`
		}
		if node.DecodeExtensionJSON(raw, &in) != nil || in.Enabled == nil {
			return q, action, errors.New("invalid update")
		}
		q.Enabled = in.Enabled
		q.ExpectedVersion = in.ExpectedVersion
		q.Confirmation = in.Confirmation
		action = "update"
	case "DELETE":
		var in struct {
			ExpectedVersion string `json:"expected_version"`
			Confirmation    string `json:"confirmation"`
		}
		if node.DecodeExtensionJSON(raw, &in) != nil {
			return q, action, errors.New("invalid delete")
		}
		q.ExpectedVersion = in.ExpectedVersion
		q.Confirmation = in.Confirmation
		action = "delete"
	default:
		return q, action, errors.New("invalid method")
	}
	if !extensions.IDPattern.MatchString(q.ID) || q.Confirmation != q.ID || action != "install" && !validExtensionVersion(q.ExpectedVersion) {
		return q, action, errors.New("invalid confirmation or revision")
	}
	return q, action, nil
}

func validExtensionVersion(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'f' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

func (s *Server) extensionCatalog(ctx context.Context) (ExtensionCatalog, error) {
	var out ExtensionCatalog
	b, e := s.extensionRPC(ctx, "list", node.ExtensionRequest{})
	if e != nil {
		return out, e
	}
	e = node.DecodeExtensionJSON(b, &out)
	return out, e
}

func (s *Server) extensionRPC(ctx context.Context, action string, q node.ExtensionRequest) ([]byte, error) {
	if s.AgentClient == nil {
		return nil, errors.New("agent unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	b, _ := json.Marshal(q)
	req, e := http.NewRequestWithContext(ctx, "POST", "http://agent/v1/extensions/"+action, bytes.NewReader(b))
	if e != nil {
		return nil, e
	}
	req.Header.Set("Content-Type", "application/json")
	client := *s.AgentClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, e := client.Do(req)
	if e != nil {
		return nil, e
	}
	defer res.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(res.Body, 131073))
	if e != nil || len(raw) > 131072 {
		return nil, errors.New("invalid extension response")
	}
	if res.StatusCode == 409 {
		return nil, errAdminExtensionConflict
	}
	if res.StatusCode != 200 {
		return nil, errors.New("native registry unavailable")
	}
	switch action {
	case "list":
		var out ExtensionCatalog
		if node.DecodeExtensionJSON(raw, &out) != nil || out.Data == nil || len(out.Data) > 20 || !reflect.DeepEqual(out.Operations, extensions.Operations) {
			return nil, errors.New("invalid extension catalogue")
		}
		seen := map[string]bool{}
		for _, p := range out.Data {
			if node.ValidateExtensionPlugin(p) != nil || seen[p.Manifest.ID] {
				return nil, errors.New("invalid extension plugin")
			}
			seen[p.Manifest.ID] = true
		}
	case "install", "update":
		var out struct {
			Plugin extensions.Plugin `json:"plugin"`
		}
		if node.DecodeExtensionJSON(raw, &out) != nil || node.ValidateExtensionPlugin(out.Plugin) != nil || out.Plugin.Manifest.ID != q.ID {
			return nil, errors.New("invalid plugin receipt")
		}
		if action == "install" && (out.Plugin.Enabled || q.Manifest == nil || !reflect.DeepEqual(out.Plugin.Manifest, *q.Manifest)) || action == "update" && (q.Enabled == nil || out.Plugin.Enabled != *q.Enabled || out.Plugin.Version == q.ExpectedVersion) {
			return nil, errors.New("invalid mutation receipt")
		}
	case "delete":
		var out struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		}
		if node.DecodeExtensionJSON(raw, &out) != nil || out.ID != q.ID || out.Status != "absent" {
			return nil, errors.New("invalid deletion receipt")
		}
	default:
		return nil, errors.New("invalid extension action")
	}
	return raw, nil
}
