//go:build linux

package node

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestMailRootDirectoryWithAgentUmask(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("root ownership check")
	}
	previous := syscall.Umask(0o027)
	defer syscall.Umask(previous)
	path := filepath.Join(t.TempDir(), "mail")
	if err := mailRootDirectory(path); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm() != 0o711 {
		t.Fatal("agent umask changed mail root mode", err)
	}
}

func TestMailPurgeAcceptsDovecotReadonlyMetadata(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dovecot-uidvalidity.fixture")
	if err := os.WriteFile(path, []byte("fixture"), 0o444); err != nil {
		t.Fatal(err)
	}
	st, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = mailDataCheck(st, uint32(os.Getuid()), uint32(os.Getgid())); err != nil {
		t.Fatal("normal Dovecot readonly metadata rejected", err)
	}
	if err = os.Chmod(path, 0o660); err != nil {
		t.Fatal(err)
	}
	st, err = os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mailDataCheck(st, uint32(os.Getuid()), uint32(os.Getgid())) == nil {
		t.Fatal("group-writable data accepted")
	}
}
