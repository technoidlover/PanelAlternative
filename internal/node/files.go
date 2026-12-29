package node

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	MaxFileBytes            = 8 * 1024 * 1024
	MaxFileEditBytes        = 256 * 1024
	MaxAccountFileBytes     = 32 * 1024 * 1024
	MaxAccountFileEntries   = 4000
	MaxDirectoryFileEntries = 1000
	MaxFileRPCBytes         = 12 * 1024 * 1024
	FileRPCTimeout          = 20 * time.Second
)

type ArchiveSource struct {
	Path            string `json:"path"`
	ExpectedVersion string `json:"expected_version"`
}

type FileRequest struct {
	Username        string          `json:"username"`
	Operation       string          `json:"operation"`
	Area            string          `json:"area"`
	Path            string          `json:"path"`
	ContentBase64   string          `json:"content_base64,omitempty"`
	ExpectedSHA256  string          `json:"expected_sha256,omitempty"`
	ExpectedVersion string          `json:"expected_version,omitempty"`
	Destination     string          `json:"destination,omitempty"`
	Mode            string          `json:"mode,omitempty"`
	Sources         []ArchiveSource `json:"sources,omitempty"`
}

// FileReply is private helper framing. The agent returns Body alone to its caller.
type FileReply struct {
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body"`
}

type FileExecutor interface {
	Execute(context.Context, FileRequest, string) (FileReply, error)
}

type fileError struct {
	status int
	code   string
}

func (e *fileError) Error() string              { return e.code }
func fileFailure(status int, code string) error { return &fileError{status, code} }

func fileJSON(status int, value any) FileReply {
	data, err := json.Marshal(value)
	if err != nil {
		return FileReply{Status: 500, Body: json.RawMessage(`{"code":"internal","error":"file operation failed"}`)}
	}
	return FileReply{Status: status, Body: data}
}

func fileErrorReply(err error) FileReply {
	status, code := 500, "internal"
	var fe *fileError
	switch {
	case errors.As(err, &fe):
		status, code = fe.status, fe.code
	case isFileCapacityError(err):
		status, code = 413, "too_large"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled), errors.Is(err, ErrBusyTimeout), errors.Is(err, ErrQuotaUnavailable):
		status, code = 503, "unavailable"
	case errors.Is(err, ErrUnsupportedOS):
		status, code = 501, "unsupported"
	case errors.Is(err, ErrOwnershipViolation), errors.Is(err, os.ErrPermission):
		status, code = 403, "forbidden"
	case errors.Is(err, os.ErrNotExist):
		status, code = 404, "not_found"
	case errors.Is(err, os.ErrExist):
		status, code = 409, "conflict"
	}
	return fileJSON(status, map[string]string{"code": code, "error": "file operation failed"})
}

var fileHashPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
var fileModePattern = regexp.MustCompile(`^0[0-7]{3}$`)

func validateFilePath(path string, allowEmpty bool) error {
	if path == "" {
		if allowEmpty {
			return nil
		}
		return fileFailure(400, "invalid_path")
	}
	if len(path) > 1024 || !utf8.ValidString(path) || strings.ContainsAny(path, "\\:") {
		return fileFailure(400, "invalid_path")
	}
	parts := strings.Split(path, "/")
	if len(parts) > 32 {
		return fileFailure(400, "invalid_path")
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || len(part) > 255 {
			return fileFailure(400, "invalid_path")
		}
		for _, r := range part {
			if r < 32 || r == 127 {
				return fileFailure(400, "invalid_path")
			}
		}
	}
	return nil
}

func validateFileRequest(req FileRequest) error {
	if ValidateUsername(req.Username) != nil {
		return fileFailure(400, "invalid_request")
	}
	if req.Area != "public_html" && req.Area != "app" && req.Area != "private" && req.Area != "tmp" {
		return fileFailure(400, "invalid_path")
	}
	switch req.Operation {
	case "list", "read", "write", "mkdir", "delete", "rename", "move", "copy", "chmod", "compress", "compress_many", "archive_list", "extract", "backup_export":
	default:
		return fileFailure(400, "invalid_request")
	}
	if req.Operation == "compress_many" {
		return validateCompressManyRequest(req)
	}
	if req.Sources != nil {
		return fileFailure(400, "invalid_request")
	}
	if req.Operation == "backup_export" {
		if req.Path != "" || req.ContentBase64 != "" || req.ExpectedVersion != "" || req.ExpectedSHA256 != "" || req.Destination != "" || req.Mode != "" || req.Area == "tmp" {
			return fileFailure(400, "invalid_request")
		}
		return nil
	}
	if req.Operation == "chmod" {
		if !fileModePattern.MatchString(req.Mode) || !fileHashPattern.MatchString(req.ExpectedVersion) || req.ExpectedSHA256 != "" || req.ContentBase64 != "" || req.Destination != "" {
			return fileFailure(400, "invalid_request")
		}
	} else if req.Mode != "" {
		return fileFailure(400, "invalid_request")
	}
	if err := validateFilePath(req.Path, req.Operation == "list"); err != nil {
		return err
	}
	if req.ExpectedSHA256 != "" && !fileHashPattern.MatchString(req.ExpectedSHA256) {
		return fileFailure(400, "invalid_request")
	}
	archive := req.Operation == "compress" || req.Operation == "archive_list" || req.Operation == "extract"
	if archive && (!fileHashPattern.MatchString(req.ExpectedVersion) || req.ExpectedSHA256 != "" || req.ContentBase64 != "") {
		return fileFailure(400, "invalid_request")
	}
	if req.Operation == "compress" && !strings.HasSuffix(strings.ToLower(req.Destination), ".zip") {
		return fileFailure(400, "invalid_path")
	}
	transfer := req.Operation == "rename" || req.Operation == "move" || req.Operation == "copy" || req.Operation == "compress" || req.Operation == "extract"
	if transfer {
		if validateFilePath(req.Destination, false) != nil || req.Path == req.Destination || strings.HasPrefix(req.Destination, req.Path+"/") {
			return fileFailure(400, "invalid_path")
		}
		if !fileHashPattern.MatchString(req.ExpectedVersion) || req.ExpectedSHA256 != "" {
			return fileFailure(400, "invalid_request")
		}
		if req.Operation == "rename" && filepath.Dir(req.Path) != filepath.Dir(req.Destination) {
			return fileFailure(400, "invalid_path")
		}
	} else if req.Destination != "" {
		return fileFailure(400, "invalid_request")
	}
	if req.ExpectedVersion != "" && (!fileHashPattern.MatchString(req.ExpectedVersion) || (req.Operation != "delete" && req.Operation != "chmod" && !transfer && !archive) || req.ExpectedSHA256 != "") {
		return fileFailure(400, "invalid_request")
	}
	if req.Operation != "write" && req.ContentBase64 != "" {
		return fileFailure(400, "invalid_request")
	}
	if req.Operation != "write" && req.Operation != "delete" && req.ExpectedSHA256 != "" {
		return fileFailure(400, "invalid_request")
	}
	if len(req.ContentBase64) > base64.StdEncoding.EncodedLen(MaxFileBytes) {
		return fileFailure(413, "too_large")
	}
	return nil
}

// Batch sources share the request's area and one parent descriptor. Distinct
// sibling basenames cannot overlap in the ZIP namespace.
func validateCompressManyRequest(req FileRequest) error {
	if req.Path != "" || req.ExpectedVersion != "" || req.ExpectedSHA256 != "" || req.ContentBase64 != "" || req.Mode != "" || len(req.Sources) == 0 || len(req.Sources) > 1000 {
		return fileFailure(400, "invalid_request")
	}
	if validateFilePath(req.Destination, false) != nil || !strings.HasSuffix(strings.ToLower(req.Destination), ".zip") {
		return fileFailure(400, "invalid_path")
	}
	seen := make(map[string]bool, len(req.Sources))
	parent := filepath.Dir(req.Sources[0].Path)
	for _, source := range req.Sources {
		if err := validateFilePath(source.Path, false); err != nil {
			return err
		}
		if !fileHashPattern.MatchString(source.ExpectedVersion) {
			return fileFailure(400, "invalid_request")
		}
		if seen[source.Path] || filepath.Dir(source.Path) != parent || req.Destination == source.Path || strings.HasPrefix(req.Destination, source.Path+"/") {
			return fileFailure(400, "invalid_path")
		}
		seen[source.Path] = true
	}
	return nil
}

func decodeFileRequest(reader io.Reader) (FileRequest, error) {
	var req FileRequest
	data, err := io.ReadAll(io.LimitReader(reader, MaxFileRPCBytes+1))
	if err != nil {
		return req, fileFailure(400, "invalid_request")
	}
	if len(data) > MaxFileRPCBytes {
		return req, fileFailure(413, "too_large")
	}
	d := json.NewDecoder(strings.NewReader(string(data)))
	d.DisallowUnknownFields()
	if d.Decode(&req) != nil || d.Decode(new(any)) != io.EOF {
		return req, fileFailure(400, "invalid_request")
	}
	// A supplied null is still a sources field on the wire. Non-batch
	// operations reject it just as they reject empty and populated arrays.
	if req.Operation != "compress_many" {
		var fields struct {
			Sources json.RawMessage `json:"sources"`
		}
		if json.Unmarshal(data, &fields) != nil || fields.Sources != nil {
			return req, fileFailure(400, "invalid_request")
		}
	}
	return req, validateFileRequest(req)
}

func (r *Reconciler) Files(ctx context.Context, req FileRequest) (FileReply, error) {
	if err := validateFileRequest(req); err != nil {
		return FileReply{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, FileRPCTimeout)
	defer cancel()
	release, err := r.acquireLock(ctx)
	if err != nil {
		return FileReply{}, err
	}
	defer release()
	if err = r.cfg.Backend.EnsureSupportedOS(); err != nil {
		return FileReply{}, err
	}
	dir, err := ManagedAccountDir(r.cfg.ManagedRoot, req.Username)
	if err != nil {
		return FileReply{}, fileFailure(403, "forbidden")
	}
	claim, err := deletionClaimPath(r.cfg.ManagedRoot, req.Username)
	if err != nil {
		return FileReply{}, fileFailure(403, "forbidden")
	}
	if _, exists, err := EnsureNoSymlink(claim); err != nil || exists {
		return FileReply{}, fileFailure(403, "forbidden")
	}
	if _, err = ReadAndVerifyOwnershipMarker(dir, req.Username); err != nil {
		return FileReply{}, fileFailure(403, "forbidden")
	}
	if err = r.cfg.Backend.VerifyOwnershipSecurity(dir, filepath.Join(dir, OwnershipMarkerFile)); err != nil {
		return FileReply{}, fileFailure(403, "forbidden")
	}
	if r.cfg.Files == nil {
		return FileReply{}, fileFailure(501, "unsupported")
	}
	if r.cfg.Quota != nil && (req.Operation == "write" || req.Operation == "mkdir" || req.Operation == "copy" || req.Operation == "compress" || req.Operation == "compress_many" || req.Operation == "extract") {
		if _, err := r.cfg.Quota.Status(ctx, req.Username, dir); err != nil {
			return FileReply{}, ErrQuotaUnavailable
		}
	}
	reply, err := r.cfg.Files.Execute(ctx, req, dir)
	if err == nil && reply.Status == 200 && req.Operation == "list" && r.cfg.Quota != nil {
		status, sampleErr := r.cfg.Quota.Status(ctx, req.Username, dir)
		if sampleErr == nil && status.FilesystemQuota {
			var body map[string]json.RawMessage
			var limits map[string]any
			if json.Unmarshal(reply.Body, &body) == nil && json.Unmarshal(body["limits"], &limits) == nil && limits != nil {
				limits["filesystem_quota"] = true
				body["limits"], _ = json.Marshal(limits)
				reply.Body, _ = json.Marshal(body)
			}
		}
	}
	return reply, err
}

func handleFiles(r *Reconciler) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			reply := fileErrorReply(fileFailure(400, "invalid_request"))
			writeFileReply(w, reply)
			return
		}
		ctx, cancel := context.WithTimeout(req.Context(), FileRPCTimeout)
		defer cancel()
		in, err := decodeFileRequest(req.Body)
		var reply FileReply
		if err == nil {
			reply, err = r.Files(ctx, in)
		}
		if err != nil {
			reply = fileErrorReply(err)
		}
		if len(reply.Body) > MaxFileRPCBytes || !json.Valid(reply.Body) {
			reply = fileErrorReply(fileFailure(503, "unavailable"))
		}
		writeFileReply(w, reply)
	}
}

func writeFileReply(w http.ResponseWriter, reply FileReply) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(reply.Status)
	_, _ = w.Write(reply.Body)
}
