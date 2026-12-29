//go:build linux

package node

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestManagedArtifactRootedSafety(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("requires root to construct root-owned account and tenant-owned app")
	}
	for _, runtimeID := range []string{RuntimeJava, RuntimeDotnet} {
		for _, kind := range []string{"valid", "nested", "missing", "directory", "symlink", "parent-symlink", "hardlink", "foreign-uid", "foreign-directory", "fifo"} {
			t.Run(runtimeID+"/"+kind, func(t *testing.T) {
				account := t.TempDir()
				app := filepath.Join(account, "app")
				if err := os.Mkdir(app, 0755); err != nil {
					t.Fatal(err)
				}
				const uid = 12345
				if err := os.Chown(app, uid, uid); err != nil {
					t.Fatal(err)
				}
				entry := defaultTCPEntrypoint(runtimeID)
				target := filepath.Join(app, entry)
				write := func(p string, owner int) {
					t.Helper()
					if err := os.WriteFile(p, []byte("prebuilt"), 0644); err != nil {
						t.Fatal(err)
					}
					if err := os.Chown(p, owner, owner); err != nil {
						t.Fatal(err)
					}
				}
				switch kind {
				case "valid":
					write(target, uid)
				case "nested", "foreign-directory":
					if err := os.Mkdir(filepath.Join(app, "dist"), 0755); err != nil {
						t.Fatal(err)
					}
					if kind == "nested" {
						if err := os.Chown(filepath.Join(app, "dist"), uid, uid); err != nil {
							t.Fatal(err)
						}
					}
					entry = "dist/" + entry
					write(filepath.Join(app, entry), uid)
				case "directory":
					if err := os.Mkdir(target, 0755); err != nil {
						t.Fatal(err)
					}
				case "symlink":
					write(filepath.Join(app, "real"), uid)
					if err := os.Symlink("real", target); err != nil {
						t.Fatal(err)
					}
				case "parent-symlink":
					outside := t.TempDir()
					write(filepath.Join(outside, entry), uid)
					if err := os.Symlink(outside, filepath.Join(app, "dist")); err != nil {
						t.Fatal(err)
					}
					entry = "dist/" + entry
				case "hardlink":
					write(target, uid)
					if err := os.Link(target, filepath.Join(app, "alias")); err != nil {
						t.Fatal(err)
					}
				case "foreign-uid":
					write(target, uid+1)
				case "fifo":
					if err := syscall.Mkfifo(target, 0600); err != nil {
						t.Fatal(err)
					}
					if err := os.Chown(target, uid, uid); err != nil {
						t.Fatal(err)
					}
				}
				err := validateManagedArtifact(account, runtimeID, entry, uid)
				if (err == nil) != (kind == "valid" || kind == "nested") {
					t.Fatalf("validation: %v", err)
				}
			})
		}
	}
}

func TestTrustedRuntimeBinaryRejectsTenantPath(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "java")
	if err := os.WriteFile(binary, []byte("not executed"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0777); err != nil {
		t.Fatal(err)
	}
	if trustedRuntimeBinary(binary) {
		t.Fatal("accepted writable binary ancestor")
	}
}
