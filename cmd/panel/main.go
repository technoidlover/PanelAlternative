package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"hostingnative/internal/control"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

func main() {
	admin := flag.String("admin-listen", "127.0.0.1:2087", "admin HTTPS listen address")
	user := flag.String("user-listen", "127.0.0.1:2083", "hosting-user HTTPS listen address")
	cert := flag.String("tls-cert", "", "TLS certificate path")
	key := flag.String("tls-key", "", "TLS private key path")
	publicCert := flag.String("public-tls-cert", "", "optional public SNI TLS certificate path")
	publicKey := flag.String("public-tls-key", "", "optional public SNI TLS private key path")
	socket := flag.String("agent-socket", "/run/hosting-native/agent.sock", "local agent Unix socket")
	migrate := flag.Bool("migrate", false, "apply schema and exit")
	schemaStatus := flag.Bool("schema-status", false, "inspect migration ledger as JSON without changing database; exit nonzero unless compatible")
	bootstrapStatus := flag.Bool("bootstrap-status", false, "inspect reserved bootstrap identity as JSON without credentials")
	rotateBootstrap := flag.Bool("rotate-bootstrap", false, "rotate bootstrap using bounded stdin JSON current_key/new_key; never prints secrets")
	adminUser := flag.Bool("admin-user", false, "operator admin identity set/disable/status via bounded stdin JSON")
	webDir := flag.String("web-dir", "", "built React assets directory")
	userURL := flag.String("user-url", "https://localhost:2083", "public user panel origin for login links")
	adminURL := flag.String("admin-url", "https://localhost:2087", "public admin panel origin for login links")
	flag.Parse()
	operations := 0
	for _, enabled := range []bool{*migrate, *schemaStatus, *bootstrapStatus, *rotateBootstrap, *adminUser} {
		if enabled {
			operations++
		}
	}
	if operations > 1 {
		slog.Error("choose one operator operation")
		os.Exit(1)
	}
	for _, origin := range []string{*userURL, *adminURL} {
		u, err := url.Parse(origin)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
			slog.Error("panel URLs must be HTTPS origins without credentials, path, query or fragment")
			os.Exit(1)
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		slog.Error("DATABASE_URL required")
		os.Exit(1)
	}
	startup, cancel := context.WithTimeout(ctx, 15*time.Second)
	store, e := control.Open(startup, dsn)
	cancel()
	if e != nil {
		if *schemaStatus {
			_ = json.NewEncoder(os.Stdout).Encode(control.SchemaStatus{Error: "database_unavailable"})
		}
		slog.Error("database connection failed", "error", e)
		os.Exit(1)
	}
	defer store.DB.Close()
	if *schemaStatus {
		status, err := store.SchemaStatus(ctx)
		if err != nil {
			status.Compatible = false
			status.Error = "schema_inspection_failed"
			_ = json.NewEncoder(os.Stdout).Encode(status)
			slog.Error("schema inspection failed", "error", err)
			os.Exit(1)
		}
		if err = json.NewEncoder(os.Stdout).Encode(status); err != nil {
			slog.Error("schema status output failed", "error", err)
			os.Exit(1)
		}
		if !status.Compatible {
			os.Exit(1)
		}
		return
	}
	if *migrate {
		if e = store.Migrate(ctx); e != nil {
			slog.Error("migration failed", "error", e)
			os.Exit(1)
		}
		slog.Info("schema migrated")
		return
	}
	if e = store.CheckSchema(ctx); e != nil {
		slog.Error("database schema is incompatible", "error", e)
		os.Exit(1)
	}
	if *adminUser {
		var input struct {
			Operation        string `json:"operation"`
			Username         string `json:"username"`
			Password         string `json:"password"`
			ExpectedRevision *int   `json:"expected_revision"`
		}
		raw, err := io.ReadAll(io.LimitReader(os.Stdin, 8193))
		if err != nil || len(raw) > 8192 {
			slog.Error("invalid admin user input")
			os.Exit(1)
		}
		decoder := json.NewDecoder(strings.NewReader(string(raw)))
		decoder.DisallowUnknownFields()
		var extra any
		if decoder.Decode(&input) != nil || decoder.Decode(&extra) != io.EOF {
			slog.Error("invalid admin user input")
			os.Exit(1)
		}
		var result control.AdminUserMetadata
		switch {
		case input.Operation == "status" && input.Password == "" && input.ExpectedRevision == nil:
			result, err = store.AdminUserMetadata(ctx, input.Username)
		case input.Operation == "set" && input.ExpectedRevision != nil:
			result, err = store.SetAdminUser(ctx, input.Username, input.Password, *input.ExpectedRevision)
		case input.Operation == "disable" && input.Password == "" && input.ExpectedRevision != nil:
			result, err = store.DisableAdminUser(ctx, input.Username, *input.ExpectedRevision)
		default:
			slog.Error("invalid admin user operation")
			os.Exit(1)
		}
		if err != nil {
			slog.Error("admin user operation failed; verify identity and expected revision")
			os.Exit(1)
		}
		if json.NewEncoder(os.Stdout).Encode(result) != nil {
			os.Exit(1)
		}
		return
	}
	if *bootstrapStatus {
		status, err := store.BootstrapStatus(ctx)
		if err != nil {
			slog.Error("bootstrap inspection failed")
			os.Exit(1)
		}
		if json.NewEncoder(os.Stdout).Encode(status) != nil {
			os.Exit(1)
		}
		return
	}
	if *rotateBootstrap {
		var input struct {
			CurrentKey string `json:"current_key"`
			NewKey     string `json:"new_key"`
		}
		raw, err := io.ReadAll(io.LimitReader(os.Stdin, 8193))
		if err != nil || len(raw) > 8192 {
			slog.Error("invalid bootstrap rotation input")
			os.Exit(1)
		}
		decoder := json.NewDecoder(strings.NewReader(string(raw)))
		decoder.DisallowUnknownFields()
		var extra any
		if decoder.Decode(&input) != nil || decoder.Decode(&extra) != io.EOF {
			slog.Error("invalid bootstrap rotation input")
			os.Exit(1)
		}
		result, err := store.RotateBootstrap(ctx, input.CurrentKey, input.NewKey)
		if err != nil {
			slog.Error("bootstrap rotation failed; inspect operator journal and credential state")
			os.Exit(1)
		}
		if json.NewEncoder(os.Stdout).Encode(result) != nil {
			os.Exit(1)
		}
		return
	}
	if bootstrap := os.Getenv("BOOTSTRAP_API_KEY"); bootstrap != "" {
		if e = store.Bootstrap(ctx, bootstrap); e != nil {
			slog.Error("bootstrap failed", "error", e)
			os.Exit(1)
		}
	}
	if *cert == "" || *key == "" {
		slog.Error("TLS certificate and key required")
		os.Exit(1)
	}
	tlsConfig, e := newPanelTLS(*cert, *key, *publicCert, *publicKey, []string{*adminURL, *userURL})
	if e != nil {
		slog.Error("panel TLS configuration failed", "error", e)
		os.Exit(1)
	}
	worker := control.NewWorker(store, *socket)
	go worker.Run(ctx)
	go worker.RunServiceActions(ctx)
	go worker.RunDNSOperations(ctx)
	errs := make(chan error, 2)
	servers := make([]*http.Server, 0, 2)
	for role, addr := range map[string]string{"admin": *admin, "user": *user} {
		srv := &http.Server{Addr: addr, Handler: (&control.Server{Store: store, Role: role, WebDir: *webDir, UserURL: *userURL, AdminURL: *adminURL, AgentClient: worker.Client}).Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384, TLSConfig: tlsConfig.Clone()}
		servers = append(servers, srv)
		go func() {
			slog.Info("panel listening", "role", role, "address", addr)
			errs <- srv.ListenAndServeTLS(*cert, *key)
		}()
	}
	select {
	case <-ctx.Done():
	case e = <-errs:
		if !errors.Is(e, http.ErrServerClosed) {
			slog.Error("HTTP server failed", "error", e)
		}
		stop()
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	for _, srv := range servers {
		_ = srv.Shutdown(shutdown)
	}
}
