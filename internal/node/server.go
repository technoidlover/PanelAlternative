package node

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"runtime"
	"strings"
	"time"
)

const (
	// DefaultMutationTimeout bounds individual apply/delete operations.
	DefaultMutationTimeout = 25 * time.Second
)

// NewHandler builds the HTTP handler for the node agent endpoints.
func NewHandler(reconciler *Reconciler) http.Handler {
	mux := http.NewServeMux()
	RegisterExtensionRoutes(mux)
	RegisterTLSCSRRoutes(mux)
	mux.HandleFunc("POST /v1/file-backups/{action}", handleFileBackups(reconciler))
	mux.HandleFunc("GET /v1/system/{kind}", systemInspection)
	RegisterDNSRoutes(mux)
	mux.HandleFunc("POST /v1/process-actions", handleProcessActions(reconciler))
	services := defaultServiceController()
	mux.HandleFunc("POST /v1/service-actions", services.serve)
	mux.HandleFunc("GET /v1/services", serviceStatus)
	mux.HandleFunc("/v1/database-backups/", handleDatabaseBackups(reconciler))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		enforced := false
		if r.Method == http.MethodGet && reconciler.cfg.Quota != nil {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			enforced = reconciler.cfg.Quota.Probe(ctx) == nil
			cancel()
		}
		handleHealthQuota(w, r, enforced)
	})
	mux.HandleFunc("GET /v1/quota", func(w http.ResponseWriter, r *http.Request) {
		status, err := reconciler.QuotaStatus(r.Context(), r.URL.Query().Get("username"))
		if err != nil {
			code := 503
			if errors.Is(err, ErrInvalidInput) {
				code = 400
			}
			if errors.Is(err, ErrOwnershipViolation) {
				code = 403
			}
			writeError(w, code, "account filesystem quota unavailable")
			return
		}
		writeJSON(w, 200, status)
	})
	mux.HandleFunc("/v1/runtimes", handleRuntimes(reconciler))
	mux.HandleFunc("GET /v1/mail", func(w http.ResponseWriter, req *http.Request) {
		status, err := reconciler.MailStatus(req.Context(), req.URL.Query().Get("username"))
		if err != nil {
			code := http.StatusServiceUnavailable
			if errors.Is(err, ErrInvalidInput) {
				code = http.StatusBadRequest
			}
			if errors.Is(err, ErrOwnershipViolation) {
				code = http.StatusConflict
			}
			writeError(w, code, "account mail status unavailable")
			return
		}
		writeJSON(w, http.StatusOK, status)
	})
	mux.HandleFunc("GET /v1/sftp", func(w http.ResponseWriter, req *http.Request) {
		status, err := reconciler.SFTPStatus(req.Context(), req.URL.Query().Get("username"))
		if err != nil {
			code := http.StatusServiceUnavailable
			if errors.Is(err, ErrInvalidInput) {
				code = http.StatusBadRequest
			}
			if errors.Is(err, ErrOwnershipViolation) {
				code = http.StatusConflict
			}
			writeError(w, code, "account SFTP status unavailable")
			return
		}
		writeJSON(w, http.StatusOK, status)
	})
	mux.HandleFunc("/v1/database-engines", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		data := []DatabaseEngineInfo{{ID: "postgresql"}, {ID: "mariadb"}}
		if reconciler.cfg.Databases != nil {
			data = reconciler.cfg.Databases.Catalog(r.Context())
		}
		writeJSON(w, http.StatusOK, map[string]any{"data": data})
	})
	mux.HandleFunc("/v1/accounts/apply", handleApply(reconciler))
	mux.HandleFunc("/v1/accounts/delete", handleDelete(reconciler))
	mux.HandleFunc("/v1/files", handleFiles(reconciler))
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not found")
	})
	return mux
}

// NewHTTPServer constructs an http.Server configured with strict timeouts.
func NewHTTPServer(handler http.Handler) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
}

func handleHealthz(w http.ResponseWriter, r *http.Request) {
	handleHealthQuota(w, r, false)
}

func handleHealthQuota(w http.ResponseWriter, r *http.Request, enforced bool) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, HealthResponse{
		Status:            "ok",
		OS:                runtime.GOOS,
		SupportedRuntimes: []string{RuntimeStatic, RuntimePHP, RuntimeNode, RuntimeJava, RuntimeDotnet},
		Capabilities: HealthCapabilities{
			DiskQuotaEnforced:               enforced,
			PerTenantStaticCgroupAccounting: false,
		},
	})
}

func handleRuntimes(reconciler *Reconciler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		writeJSON(w, http.StatusOK, reconciler.Runtimes())
	}
}

func handleApply(reconciler *Reconciler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req ApplyAccountRequest
		if status, err := decodeStrictJSON(w, r, &req); err != nil {
			writeError(w, status, err.Error())
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), DefaultMutationTimeout)
		defer cancel()

		overLimit, err := reconciler.ApplyWithQuota(ctx, req)
		if err != nil {
			status, msg := mapReconcileError(err)
			writeError(w, status, msg)
			return
		}
		writeJSON(w, http.StatusOK, StatusResponse{Status: "applied", QuotaOverLimit: overLimit})
	}
}

func handleDelete(reconciler *Reconciler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req DeleteAccountRequest
		if status, err := decodeStrictJSON(w, r, &req); err != nil {
			writeError(w, status, err.Error())
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), DefaultMutationTimeout)
		defer cancel()

		if err := reconciler.Delete(ctx, req); err != nil {
			status, msg := mapReconcileError(err)
			writeError(w, status, msg)
			return
		}
		writeJSON(w, http.StatusOK, StatusResponse{Status: "deleted"})
	}
}

func decodeStrictJSON(w http.ResponseWriter, r *http.Request, dst any) (int, error) {
	if ct := r.Header.Get("Content-Type"); ct != "" {
		mediaType, _, err := mime.ParseMediaType(ct)
		if err != nil || mediaType != "application/json" {
			return http.StatusUnsupportedMediaType, errors.New("content-type must be application/json")
		}
	}

	r.Body = http.MaxBytesReader(w, r.Body, MaxRequestBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return http.StatusRequestEntityTooLarge, errors.New("request body too large")
		}
		if errors.Is(err, io.EOF) {
			return http.StatusBadRequest, errors.New("request body must not be empty")
		}
		return http.StatusBadRequest, fmt.Errorf("invalid JSON request: %s", sanitizeErrorText(err.Error()))
	}

	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return http.StatusBadRequest, errors.New("request body must contain a single JSON object")
	}
	return 0, nil
}

func mapReconcileError(err error) (int, string) {
	switch {
	case errors.Is(err, ErrQuotaUnavailable):
		return http.StatusServiceUnavailable, "account filesystem quota unavailable"
	case errors.Is(err, ErrInvalidInput), errors.Is(err, ErrUnsupportedRuntime):
		return http.StatusBadRequest, sanitizeErrorText(err.Error())
	case errors.Is(err, ErrOwnershipViolation):
		return http.StatusConflict, sanitizeErrorText(err.Error())
	case errors.Is(err, ErrUnsupportedOS):
		return http.StatusNotImplemented, sanitizeErrorText(err.Error())
	case errors.Is(err, ErrBusyTimeout), errors.Is(err, context.DeadlineExceeded):
		return http.StatusServiceUnavailable, sanitizeErrorText(err.Error())
	default:
		return http.StatusInternalServerError, sanitizeErrorText(err.Error())
	}
}

func sanitizeErrorText(msg string) string {
	msg = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, msg)
	msg = strings.TrimSpace(msg)
	const maxLen = 300
	if len(msg) > maxLen {
		msg = msg[:maxLen] + "..."
	}
	if msg == "" {
		return "request failed"
	}
	return msg
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, ErrorResponse{Error: sanitizeErrorText(msg)})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	data, err := json.Marshal(payload)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"failed to encode response"}`))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(data, '\n'))
}
