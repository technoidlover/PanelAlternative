package main

import (
	"context"
	"log"
	"net"
	"os"
	"os/signal"
	"os/user"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"hostingnative/internal/control"
	"hostingnative/internal/mailroute"
)

func main() {
	if runtime.GOOS != "linux" || os.Getenv("LISTEN_PID") != strconv.Itoa(os.Getpid()) || os.Getenv("LISTEN_FDS") != "1" {
		log.Fatal("one systemd Unix socket is required")
	}
	postfix, err := user.Lookup("postfix")
	if err != nil {
		log.Fatal("postfix identity required")
	}
	uid, err := strconv.ParseUint(postfix.Uid, 10, 32)
	if err != nil || uid == 0 {
		log.Fatal("non-root postfix identity required")
	}
	file := os.NewFile(3, "mail-policy-socket")
	listener, err := net.FileListener(file)
	file.Close()
	if err != nil || listener.Addr().Network() != "unix" || listener.Addr().String() != "/run/hosting-native-smtp/policy" {
		log.Fatal("unexpected activated listener")
	}
	defer listener.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	startup, cancel := context.WithTimeout(ctx, 10*time.Second)
	store, err := control.Open(startup, os.Getenv("DATABASE_URL"))
	cancel()
	if err != nil {
		log.Fatal("policy database unavailable")
	}
	defer store.DB.Close()
	server := mailroute.PolicyServer{Check: (mailroute.Store{DB: store.DB}).CheckRecipients, Authorize: func(c net.Conn) bool { return mailroute.AuthorizePostfix(c, uint32(uid)) }}
	if err = server.Serve(ctx, listener); err != nil {
		log.Fatal("mail policy listener failed")
	}
}
