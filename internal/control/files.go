package control

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"reflect"
	"regexp"
	"strings"
	"time"
)

const fileRPCMax = 12 * 1024 * 1024

var fileSlots = make(chan struct{}, 2)
var fileDigest = regexp.MustCompile(`^[a-f0-9]{64}$`)
var filePermissionMode = regexp.MustCompile(`^0[0-7]{3}$`)

type archiveSource struct {
	Path            string `json:"path"`
	ExpectedVersion string `json:"expected_version"`
}

type fileRequest struct {
	Area            string          `json:"area"`
	Path            string          `json:"path"`
	Content         string          `json:"content_base64,omitempty"`
	Expected        string          `json:"expected_sha256,omitempty"`
	ExpectedVersion string          `json:"expected_version,omitempty"`
	Operation       string          `json:"operation,omitempty"`
	Destination     string          `json:"destination,omitempty"`
	Mode            string          `json:"mode,omitempty"`
	Sources         []archiveSource `json:"sources,omitempty"`
}

func (s *Server) files(w http.ResponseWriter, r *http.Request) {
	select {
	case fileSlots <- struct{}{}:
		defer func() { <-fileSlots }()
	default:
		problem(w, 429, "busy", "file service busy; retry later")
		return
	}
	aid := r.PathValue("id")
	if !canAccount(current(r), aid) {
		problem(w, 404, "not_found", "hosting not found")
		return
	}
	operation := "list"
	switch {
	case r.Method == "PUT":
		operation = "write"
	case r.Method == "POST":
		operation = "mkdir"
	case r.Method == "DELETE":
		operation = "delete"
	case r.Pattern == "GET /api/v1/hosting-accounts/{id}/files/content":
		operation = "read"
	case r.Pattern == "GET /api/v1/hosting-accounts/{id}/files/archive":
		operation = "archive_list"
	}
	var in fileRequest
	operationRoute := r.Pattern == "POST /api/v1/hosting-accounts/{id}/files/operations"
	transfer := false
	sourcesProvided := false
	if operation == "write" || operation == "mkdir" {
		r.Body = http.MaxBytesReader(w, r.Body, fileRPCMax)
		d := json.NewDecoder(r.Body)
		d.DisallowUnknownFields()
		wire := struct {
			*fileRequest
			Sources json.RawMessage `json:"sources"`
		}{fileRequest: &in}
		if e := d.Decode(&wire); e != nil {
			var size *http.MaxBytesError
			if errors.As(e, &size) {
				problem(w, 413, "too_large", "file request too large")
			} else {
				problem(w, 400, "invalid_request", "invalid file request")
			}
			return
		}
		if d.Decode(new(any)) != io.EOF {
			problem(w, 400, "invalid_request", "one JSON object required")
			return
		}
		sourcesProvided = wire.Sources != nil
		if sourcesProvided {
			sourceDecoder := json.NewDecoder(bytes.NewReader(wire.Sources))
			sourceDecoder.DisallowUnknownFields()
			if sourceDecoder.Decode(&in.Sources) != nil {
				problem(w, 400, "invalid_request", "invalid archive sources")
				return
			}
		}
		if operationRoute {
			if in.Operation != "rename" && in.Operation != "move" && in.Operation != "copy" && in.Operation != "chmod" && in.Operation != "compress" && in.Operation != "extract" && in.Operation != "compress_many" {
				problem(w, 400, "invalid_request", "invalid file operation")
				return
			}
			operation = in.Operation
			transfer = operation != "chmod" && operation != "compress_many"
		} else if in.Operation != "" || in.Destination != "" || in.Mode != "" || sourcesProvided {
			problem(w, 400, "invalid_request", "unexpected file operation fields")
			return
		}
	} else {
		q, parseErr := url.ParseQuery(r.URL.RawQuery)
		if parseErr != nil {
			problem(w, 400, "invalid_request", "invalid file query")
			return
		}
		for key, v := range q {
			allowed := key == "area" || key == "path" || key == "expected_sha256" && operation == "delete" || key == "expected_version" && (operation == "delete" || operation == "archive_list")
			if len(v) != 1 || !allowed {
				problem(w, 400, "invalid_request", "invalid file query")
				return
			}
		}
		in.Area = q.Get("area")
		in.Path = q.Get("path")
		in.Expected = q.Get("expected_sha256")
		in.ExpectedVersion = q.Get("expected_version")
	}
	if in.Area != "public_html" && in.Area != "app" && in.Area != "private" && in.Area != "tmp" {
		problem(w, 400, "invalid_path", "invalid file area")
		return
	}
	if len(in.Path) > 1024 || len(in.Expected) > 0 && !fileDigest.MatchString(in.Expected) {
		problem(w, 400, "invalid_request", "invalid path or expected hash")
		return
	}
	if operation == "compress_many" {
		if in.Path != "" || in.Expected != "" || in.ExpectedVersion != "" || !validArchiveSources(in.Sources, in.Destination) {
			problem(w, 400, "invalid_request", "batch ZIP requires sibling sources with current versions and a new ZIP destination")
			return
		}
	} else if sourcesProvided {
		problem(w, 400, "invalid_request", "sources only accepted for batch compression")
		return
	}
	if transfer && (!validTransferPath(in.Path) || !validTransferPath(in.Destination) || in.Path == in.Destination || strings.HasPrefix(in.Destination, in.Path+"/") || operation == "rename" && path.Dir(in.Path) != path.Dir(in.Destination)) {
		problem(w, 400, "invalid_path", "invalid source or destination")
		return
	}
	if transfer && (!fileDigest.MatchString(in.ExpectedVersion) || in.Expected != "") {
		problem(w, 400, "invalid_request", "current source metadata version required")
		return
	}
	if operation == "compress" && !strings.HasSuffix(strings.ToLower(in.Destination), ".zip") {
		problem(w, 400, "invalid_request", "only ZIP compression is supported")
		return
	}
	if operation == "archive_list" && (!validTransferPath(in.Path) || !fileDigest.MatchString(in.ExpectedVersion)) {
		problem(w, 400, "invalid_request", "archive preview requires a path and current version")
		return
	}
	permission := operation == "chmod"
	if permission && (!validTransferPath(in.Path) || !filePermissionMode.MatchString(in.Mode) || in.Destination != "" || !fileDigest.MatchString(in.ExpectedVersion) || in.Expected != "") || !permission && in.Mode != "" {
		problem(w, 400, "invalid_request", "permissions require a relative path, current version and mode 0000 through 0777")
		return
	}
	if in.ExpectedVersion != "" && (!fileDigest.MatchString(in.ExpectedVersion) || operation != "delete" && operation != "archive_list" && !transfer && !permission || in.Expected != "") {
		problem(w, 400, "invalid_request", "invalid expected version")
		return
	}
	if operation != "write" && in.Content != "" {
		problem(w, 400, "invalid_request", "content only accepted for writes")
		return
	}
	if operation == "write" {
		if len(in.Content) > 11184812 {
			problem(w, 413, "too_large", "maximum file size is 8 MiB")
			return
		}
		raw, e := base64.StdEncoding.Strict().DecodeString(in.Content)
		if e != nil {
			problem(w, 400, "invalid_request", "invalid base64 content")
			return
		}
		if len(raw) > 8388608 {
			problem(w, 413, "too_large", "maximum file size is 8 MiB")
			return
		}
	}
	tx, e := s.Store.DB.BeginTx(r.Context(), nil)
	if e != nil {
		s.internal(w, e)
		return
	}
	defer tx.Rollback()
	query := `SELECT ` + accountColumns + ` FROM accounts WHERE id=$1`
	if !safeMethod(r.Method) {
		query += ` FOR UPDATE`
	}
	a, e := scanAccount(tx.QueryRowContext(r.Context(), query, aid))
	if errors.Is(e, sql.ErrNoRows) {
		problem(w, 404, "not_found", "hosting not found")
		return
	}
	if e != nil {
		s.internal(w, e)
		return
	}
	if a.Lifecycle == "deleting" || a.Lifecycle == "deleted" {
		problem(w, 409, "conflict", "hosting is deleting or deleted")
		return
	}
	if !safeMethod(r.Method) {
		if a.Lifecycle != "ready" && a.Lifecycle != "failed" {
			problem(w, 409, "conflict", "hosting not ready for file mutation")
			return
		}
		if e = ensureIdle(r.Context(), tx, a); e != nil {
			s.mutationError(w, e)
			return
		}
	}
	if s.AgentClient == nil {
		problem(w, 503, "unavailable", "file agent unavailable")
		return
	}
	payload := map[string]any{"username": a.Username, "operation": operation, "area": in.Area, "path": in.Path}
	if transfer {
		payload["destination"] = in.Destination
	}
	if operation == "compress_many" {
		delete(payload, "path")
		payload["destination"] = in.Destination
		payload["sources"] = in.Sources
	}
	if permission {
		payload["mode"] = in.Mode
	}
	if operation == "write" {
		payload["content_base64"] = in.Content
	}
	if in.Expected != "" {
		payload["expected_sha256"] = in.Expected
	}
	if in.ExpectedVersion != "" {
		payload["expected_version"] = in.ExpectedVersion
	}
	body, _ := json.Marshal(payload)
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, "POST", "http://agent/v1/files", bytes.NewReader(body))
	if e != nil {
		s.internal(w, e)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	response, e := s.AgentClient.Do(req)
	if e != nil {
		problem(w, 503, "unavailable", "file agent unavailable")
		return
	}
	defer response.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(response.Body, fileRPCMax+1))
	if e != nil || len(raw) > fileRPCMax {
		problem(w, 503, "unavailable", "invalid file agent response")
		return
	}
	if response.StatusCode != 200 {
		var failure struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(raw, &failure)
		codes := map[string]int{"invalid_path": 400, "invalid_request": 400, "forbidden": 403, "not_found": 404, "conflict": 409, "too_large": 413, "unsupported": 501, "unavailable": 503}
		if status, ok := codes[failure.Code]; ok && status == response.StatusCode {
			problem(w, status, failure.Code, "file operation rejected: "+failure.Code)
		} else {
			problem(w, 503, "unavailable", "file agent operation failed")
		}
		return
	}
	if !validFileResponse(raw, operation, in) {
		problem(w, 503, "unavailable", "invalid file agent response")
		return
	}
	if !safeMethod(r.Method) {
		if e = s.Store.audit(r.Context(), tx, current(r).ID, "files."+operation, aid, w.Header().Get("X-Request-ID")); e != nil {
			s.internal(w, e)
			return
		}
	}
	if e = tx.Commit(); e != nil {
		s.internal(w, e)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(200)
	_, _ = w.Write(raw)
}

func validFileResponse(raw []byte, operation string, in fileRequest) bool {
	var v struct {
		Area        string          `json:"area"`
		Path        string          `json:"path"`
		Status      string          `json:"status"`
		SHA         string          `json:"sha256"`
		Content     string          `json:"content_base64"`
		Size        int64           `json:"size"`
		Data        json.RawMessage `json:"data"`
		Limits      json.RawMessage `json:"limits"`
		Destination string          `json:"destination"`
		Mode        string          `json:"mode"`
		Sources     []archiveSource `json:"sources"`
	}
	if json.Unmarshal(raw, &v) != nil {
		return false
	}
	switch operation {
	case "list":
		var entries []json.RawMessage
		return v.Area == in.Area && v.Path == in.Path && len(v.Limits) > 0 && json.Unmarshal(v.Data, &entries) == nil && entries != nil && len(entries) <= 1000
	case "read":
		if v.Area != in.Area || v.Path != in.Path || !fileDigest.MatchString(v.SHA) || v.Size < 0 || v.Size > 8388608 {
			return false
		}
		b, e := base64.StdEncoding.Strict().DecodeString(v.Content)
		return e == nil && int64(len(b)) == v.Size && hash(string(b)) == v.SHA
	case "write":
		b, e := base64.StdEncoding.Strict().DecodeString(in.Content)
		return e == nil && v.Status == "written" && v.SHA == hash(string(b)) && v.Size == int64(len(b)) && v.Size <= 8388608
	case "mkdir":
		return v.Status == "created"
	case "delete":
		return v.Status == "deleted"
	case "rename", "move", "copy":
		return v.Area == in.Area && v.Path == in.Path && v.Destination == in.Destination && v.Status == map[string]string{"rename": "renamed", "move": "moved", "copy": "copied"}[operation]
	case "chmod":
		return v.Area == in.Area && v.Path == in.Path && v.Mode == in.Mode && filePermissionMode.MatchString(v.Mode) && v.Status == "permissions_changed"
	case "compress", "extract":
		return v.Area == in.Area && v.Path == in.Path && v.Destination == in.Destination && v.Status == map[string]string{"compress": "compressed", "extract": "extracted"}[operation]
	case "archive_list":
		return validArchivePreview(raw, in)
	case "compress_many":
		return validArchiveSources(in.Sources, in.Destination) && v.Status == "compressed" && v.Area == in.Area && v.Destination == in.Destination && v.Path == "" && reflect.DeepEqual(v.Sources, in.Sources)
	}
	return false
}

func validArchiveSources(sources []archiveSource, destination string) bool {
	if len(sources) < 1 || len(sources) > 1000 || !validTransferPath(destination) || !strings.HasSuffix(strings.ToLower(destination), ".zip") {
		return false
	}
	parent := path.Dir(sources[0].Path)
	seen := map[string]bool{}
	for _, source := range sources {
		if !validTransferPath(source.Path) || !fileDigest.MatchString(source.ExpectedVersion) || seen[source.Path] || path.Dir(source.Path) != parent || destination == source.Path || strings.HasPrefix(destination, source.Path+"/") {
			return false
		}
		seen[source.Path] = true
	}
	return true
}

func validArchivePreview(raw []byte, in fileRequest) bool {
	var reply struct {
		Area    string `json:"area"`
		Path    string `json:"path"`
		Version string `json:"version"`
		Format  string `json:"format"`
		Entries []struct {
			Path string `json:"path"`
			Type string `json:"type"`
			Size int64  `json:"size"`
		} `json:"entries"`
		Total int64 `json:"total_bytes"`
	}
	if json.Unmarshal(raw, &reply) != nil || reply.Area != in.Area || reply.Path != in.Path || reply.Version != in.ExpectedVersion || reply.Format != "zip" || reply.Entries == nil || len(reply.Entries) > 1000 {
		return false
	}
	total := int64(0)
	seen := map[string]string{}
	for _, entry := range reply.Entries {
		if !validTransferPath(entry.Path) || seen[entry.Path] != "" || entry.Size < 0 || entry.Size > 8*1024*1024 || entry.Type != "file" && entry.Type != "directory" || entry.Type == "directory" && entry.Size != 0 {
			return false
		}
		seen[entry.Path] = entry.Type
		total += entry.Size
	}
	for name := range seen {
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			if seen[parent] == "file" {
				return false
			}
		}
	}
	return total == reply.Total && total <= 32*1024*1024
}

func validTransferPath(value string) bool {
	if value == "" || len(value) > 1024 || strings.ContainsAny(value, "\\:") {
		return false
	}
	parts := strings.Split(value, "/")
	if len(parts) > 32 {
		return false
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || len(part) > 255 {
			return false
		}
		for _, char := range part {
			if char < 32 || char == 127 {
				return false
			}
		}
	}
	return true
}
