package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"hostingnative/internal/extensions"
)

var gatewayAccount = regexp.MustCompile(`^host_[a-f0-9]{24}$`)
var gatewayJob = regexp.MustCompile(`^job_[a-f0-9]{24}$`)

func (s *Server) gatewayPlugin(ctx context.Context, id string) (extensions.Plugin, error) {
	var zero extensions.Plugin
	if s.AgentClient == nil {
		return zero, errors.New("registry unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "POST", "http://agent/v1/extensions/list", bytes.NewReader([]byte(`{}`)))
	req.Header.Set("Content-Type", "application/json")
	client := *s.AgentClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, e := client.Do(req)
	if e != nil {
		return zero, e
	}
	defer res.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(res.Body, 131073))
	if e != nil || len(raw) > 131072 || res.StatusCode != 200 {
		return zero, errors.New("registry unavailable")
	}
	var data struct {
		Data       []extensions.Plugin    `json:"data"`
		Operations []extensions.Operation `json:"operations"`
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&data) != nil || d.Decode(new(any)) != io.EOF || data.Data == nil || len(data.Data) > 20 {
		return zero, errors.New("invalid registry")
	}
	seen := map[string]bool{}
	for _, p := range data.Data {
		if extensions.ValidateManifest(p.Manifest) != nil || seen[p.Manifest.ID] {
			return zero, errors.New("invalid registry")
		}
		seen[p.Manifest.ID] = true
		if p.Manifest.ID == id {
			zero = p
		}
	}
	if zero.Manifest.ID == "" {
		return zero, errors.New("plugin not installed")
	}
	return zero, nil
}

func gatewayTarget(op extensions.Operation, raw string) (string, string, string, error) {
	v, e := url.ParseQuery(raw)
	if e != nil {
		return "", "", "", e
	}
	for _, values := range v {
		if len(values) != 1 {
			return "", "", "", errors.New("duplicate selector")
		}
	}
	path, account := op.Path, ""
	if op.ID == "list_accounts" {
		for key := range v {
			if key != "q" && key != "page" && key != "per_page" {
				return "", "", "", errors.New("invalid account query")
			}
		}
		return path, v.Encode(), "", nil
	}
	if strings.Contains(path, "{account_id}") {
		if len(v) != 1 || !gatewayAccount.MatchString(v.Get("account_id")) {
			return "", "", "", errors.New("account_id required")
		}
		account = v.Get("account_id")
		path = strings.ReplaceAll(path, "{account_id}", account)
	} else if strings.Contains(path, "{job_id}") {
		if len(v) != 1 || !gatewayJob.MatchString(v.Get("job_id")) {
			return "", "", "", errors.New("job_id required")
		}
		path = strings.ReplaceAll(path, "{job_id}", v.Get("job_id"))
	} else if len(v) > 0 {
		return "", "", "", errors.New("query not accepted")
	}
	return path, "", account, nil
}

func (s *Server) extensionGateway(target http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		p := current(r)
		if s.Role != "admin" || p.AccountID != "" || p.Browser || p.Session {
			problem(w, 403, "api_key_required", "global API key required; cookie and login sessions not accepted")
			return
		}
		id, operation := r.PathValue("plugin_id"), r.PathValue("operation")
		if !extensions.IDPattern.MatchString(id) {
			problem(w, 404, "not_found", "extension not found")
			return
		}
		op, ok := extensions.Lookup(operation)
		if !ok {
			problem(w, 404, "not_found", "gateway operation not found")
			return
		}
		if r.Method != op.Method {
			w.Header().Set("Allow", op.Method)
			problem(w, 405, "method_not_allowed", "method does not match declared operation")
			return
		}
		if !hasScope(p.Scopes, op.Scope) {
			problem(w, 403, "forbidden", "API key lacks required operation scope")
			return
		}
		plugin, e := s.gatewayPlugin(r.Context(), id)
		if e != nil {
			problem(w, 503, "extension_unavailable", "extension registry unavailable or extension not installed")
			return
		}
		allowed := false
		for _, name := range plugin.Manifest.Operations {
			if name == op.ID {
				allowed = true
			}
		}
		if !plugin.Enabled || !allowed {
			problem(w, 403, "operation_disabled", "extension disabled or operation not declared")
			return
		}
		path, query, aid, e := gatewayTarget(op, r.URL.RawQuery)
		if e != nil {
			problem(w, 400, "invalid_selector", e.Error())
			return
		}
		if s.Store == nil || s.Store.DB == nil {
			problem(w, 503, "audit_unavailable", "gateway audit unavailable")
			return
		}
		tx, e := s.Store.DB.BeginTx(r.Context(), nil)
		if e != nil {
			s.internal(w, e)
			return
		}
		defer tx.Rollback()
		if e = s.Store.audit(r.Context(), tx, p.ID, "extension.gateway.attempt:"+id+":"+op.ID, aid, w.Header().Get("X-Request-ID")); e != nil {
			s.internal(w, e)
			return
		}
		if e = tx.Commit(); e != nil {
			s.internal(w, e)
			return
		}
		clone := r.Clone(r.Context())
		u := *r.URL
		u.Path = path
		u.RawPath = ""
		u.RawQuery = query
		u.ForceQuery = false
		clone.URL = &u
		clone.RequestURI = u.RequestURI()
		w.Header().Set("X-Hosting-Extension", id)
		// Only a fixed operation path reaches the existing protected mux. This is
		// not an HTTP reverse proxy: no caller target URL, host or method is used.
		target.ServeHTTP(w, clone)
	}
}

func (s *Server) adminDeveloperCatalog(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.Role != "admin" || current(r).AccountID != "" || !hasScope(current(r).Scopes, "server.read") {
		problem(w, 403, "forbidden", "global server.read required")
		return
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		problem(w, 400, "invalid_query", "query not accepted")
		return
	}
	writeJSON(w, 200, map[string]any{"api_version": "v1", "operations": extensions.Operations, "gateway_template": "/api/v1/extensions/{plugin_id}/gateway/{operation}", "auth": map[string]any{"gateway_api_key_only": true, "bearer_header": true, "ip_allowlist": true, "gateway_requires_enabled_plugin": true, "manifest_does_not_grant_key_scopes": true, "idempotency_scope": "actor and canonical target endpoint"}, "capabilities": map[string]bool{"native_provisioning": true, "arbitrary_plugin_code": false, "remote_http_proxy": false, "store_billing": false, "reseller_delegation": false}})
}

func (s *Server) adminDeveloperOpenAPI(w http.ResponseWriter, r *http.Request) {
	if s.Role != "admin" || current(r).AccountID != "" || !hasScope(current(r).Scopes, "server.read") {
		problem(w, 403, "forbidden", "global server.read required")
		return
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		problem(w, 400, "invalid_query", "query not accepted")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	paths := map[string]any{}
	for _, op := range extensions.Operations {
		parameters := []any{}
		for _, name := range []string{"account_id", "job_id"} {
			if strings.Contains(op.Path, "{"+name+"}") {
				parameters = append(parameters, map[string]any{"name": name, "in": "path", "required": true, "schema": map[string]string{"type": "string"}})
			}
		}
		if op.Mutating && op.ID != "create_login_link" {
			parameters = append(parameters, map[string]any{"name": "Idempotency-Key", "in": "header", "required": true, "schema": map[string]any{"type": "string", "minLength": 8, "maxLength": 128}})
		}
		desc := map[string]any{"operationId": op.ID, "summary": strings.ReplaceAll(op.ID, "_", " "), "x-required-scope": op.Scope, "parameters": parameters, "responses": map[string]any{"200": map[string]string{"description": "Synchronous read/result when supported"}, "202": map[string]string{"description": "Mutation accepted; poll returned job_id until terminal and read back account"}, "400": map[string]string{"description": "Invalid request"}, "401": map[string]string{"description": "API key rejected"}, "403": map[string]string{"description": "Scope, IP or ownership rejected"}, "409": map[string]string{"description": "State, version or idempotency conflict"}}, "security": []map[string][]string{{"ApiKeyBearer": {}}}}
		code, description := "200", "Canonical read result"
		if op.Mutating {
			code, description = "202", "Mutation accepted; poll returned job_id and read back account"
		}
		if op.ID == "create_login_link" {
			code, description = "201", "One-time user login link, expires in 60 seconds; each call creates a new token"
		}
		desc["responses"] = map[string]any{code: map[string]string{"description": description}, "400": map[string]string{"description": "Invalid request"}, "401": map[string]string{"description": "API key rejected"}, "403": map[string]string{"description": "Scope, IP or ownership rejected"}, "409": map[string]string{"description": "State, version or idempotency conflict"}}
		desc["x-idempotency-supported"] = op.Mutating && op.ID != "create_login_link"
		if op.Mutating && op.Method != "DELETE" && op.ID != "create_login_link" {
			desc["requestBody"] = map[string]any{"required": true, "description": "Canonical provisioning payload; endpoint validation applies. This MVP schema does not enumerate every field.", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"type": "object"}}}}
		}
		m, ok := paths[op.Path].(map[string]any)
		if !ok {
			m = map[string]any{}
			paths[op.Path] = m
		}
		m[strings.ToLower(op.Method)] = desc
	}
	writeJSON(w, 200, map[string]any{"openapi": "3.1.0", "info": map[string]string{"title": "Hosting Native Provisioning API", "version": "1.0.0", "description": "MVP canonical provisioning operations. Separate admin autologin, plugin execution, billing and full request schemas are not covered."}, "paths": paths, "components": map[string]any{"securitySchemes": map[string]any{"ApiKeyBearer": map[string]string{"type": "http", "scheme": "bearer", "bearerFormat": "API key"}}}})
}
