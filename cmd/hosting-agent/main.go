package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"hostingnative/internal/node"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--initialize-dns" {
		if len(os.Args) != 2 || runtime.GOOS != "linux" || os.Geteuid() != 0 {
			os.Exit(2)
		}
		if err := node.InitializeDNSRoot(); err != nil {
			log.Printf("DNS initialization failed: %v", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--mail-guard" {
		if len(os.Args) != 3 || node.NewMailManager(node.MailManagerConfig{}).Guard(os.Args[2]) != nil {
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--file-helper" {
		if len(os.Args) != 2 {
			os.Exit(2)
		}
		node.RunFileHelper(os.Stdin, os.Stdout)
		return
	}
	var (
		socketPath        = flag.String("socket", node.DefaultSocketPath, "Unix domain socket path")
		socketGrp         = flag.String("group", node.DefaultSocketGroup, "Group owner for the Unix domain socket")
		rootDir           = flag.String("root", node.DefaultManagedRoot, "Managed hosting accounts root directory")
		nginxDir          = flag.String("nginx-dir", node.DefaultNginxDir, "Directory for platform-managed Nginx vhost configs")
		systemdDir        = flag.String("systemd-dir", node.DefaultSystemdDir, "Directory for platform-managed systemd slice and app units")
		runtimeConfigRoot = flag.String("runtime-config-dir", node.DefaultRuntimeConfigRoot, "Root directory for root-owned per-account runtime configs")
		runtimeRunRoot    = flag.String("runtime-run-dir", node.DefaultRuntimeRunRoot, "Root directory for per-account runtime sockets and state")
	)
	flag.Parse()

	if err := run(*socketPath, *socketGrp, *rootDir, *nginxDir, *systemdDir, *runtimeConfigRoot, *runtimeRunRoot); err != nil {
		log.Fatalf("hosting-agent: %v", err)
	}
}

func run(socketPath, socketGroup, rootDir, nginxDir, systemdDir, runtimeConfigRoot, runtimeRunRoot string) error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("%w (current OS: %s)", node.ErrUnsupportedOS, runtime.GOOS)
	}

	sharedDatabaseManager := node.NewDatabaseManager(nil)
	reconciler, err := node.NewReconciler(node.ReconcilerConfig{
		ManagedRoot:       rootDir,
		NginxDir:          nginxDir,
		SystemdDir:        systemdDir,
		RuntimeConfigRoot: runtimeConfigRoot,
		RuntimeRunRoot:    runtimeRunRoot,
		Databases:         sharedDatabaseManager,
		DatabaseBackups:   node.NewDatabaseBackupManager(rootDir, sharedDatabaseManager),
		Files:             node.NewFileExecutor(),
		Quota:             node.NewQuotaManager(rootDir),
		SFTP:              node.NewSFTPManager(node.SFTPManagerConfig{ManagedRoot: rootDir, SystemdDir: systemdDir}),
		Mail:              node.NewMailManager(node.MailManagerConfig{ManagedRoot: rootDir, SystemdDir: systemdDir}),
	})
	if err != nil {
		return err
	}

	ln, err := node.PrepareUnixSocket(socketPath, socketGroup)
	if err != nil {
		return err
	}
	defer func() {
		_ = ln.Close()
		_ = os.Remove(socketPath)
	}()

	srv := node.NewHTTPServer(node.NewHandler(reconciler))

	errCh := make(chan error, 1)
	go func() {
		log.Printf("hosting-agent listening on unix:%s (group=%s root=%s)", socketPath, socketGroup, rootDir)
		err := srv.Serve(ln)
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	select {
	case err := <-errCh:
		return err
	case <-sigCtx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("graceful shutdown failed: %w", err)
		}
		return <-errCh
	}
}
