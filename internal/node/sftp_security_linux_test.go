//go:build linux

package node

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSFTPRootOwnershipPermissionsAndLinks(t *testing.T) {
	for _, kind := range []string{"tenant-private-key", "world-readable-private-key", "group-writable-config", "hardlinked-key", "symlinked-key", "writable-jail-parent", "tenant-jail", "symlinked-bind-source"} {
		t.Run(kind, func(t *testing.T) {
			h := newSFTPHarness(t)
			if err := h.m.Apply(t.Context(), "alpha", sftpEnabled()); err != nil {
				t.Fatal(err)
			}
			p, _ := h.m.paths("alpha")
			private := filepath.Join(p.config, "ssh_host_ed25519_key")
			var err error
			switch kind {
			case "tenant-private-key":
				err = os.Chown(private, 65534, 65534)
			case "world-readable-private-key":
				err = os.Chmod(private, 0o644)
			case "group-writable-config":
				err = os.Chmod(filepath.Join(p.config, "sshd_config"), 0o664)
			case "hardlinked-key":
				err = os.Link(private, filepath.Join(p.config, "extra-link"))
			case "symlinked-key":
				err = os.Rename(private, private+".old")
				if err == nil {
					err = os.Symlink(private+".old", private)
				}
			case "writable-jail-parent":
				err = os.Chmod(h.m.cfg.JailRoot, 0o777)
				t.Cleanup(func() { _ = os.Chmod(h.m.cfg.JailRoot, 0o755) })
			case "tenant-jail":
				err = os.Chown(p.jail, 65534, 65534)
			case "symlinked-bind-source":
				source := filepath.Join(p.account, "app")
				err = os.Rename(source, source+".old")
				if err == nil {
					err = os.Symlink(source+".old", source)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			if kind != "symlinked-bind-source" {
				if _, err := h.m.Status(t.Context(), "alpha"); !errors.Is(err, ErrOwnershipViolation) {
					t.Fatalf("status accepted unsafe artifact: %v", err)
				}
			}
			if err := h.m.Apply(t.Context(), "alpha", sftpEnabled()); !errors.Is(err, ErrOwnershipViolation) {
				t.Fatalf("apply accepted unsafe artifact: %v", err)
			}
		})
	}
}

func TestSFTPAccountRootMayHaveTenantGroup(t *testing.T) {
	h := newSFTPHarness(t)
	p, _ := h.m.paths("alpha")
	if err := os.Chown(p.account, 0, 65534); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p.account, 0o751); err != nil {
		t.Fatal(err)
	}
	if err := h.m.Apply(t.Context(), "alpha", sftpEnabled()); err != nil {
		t.Fatal("valid root-owned account with tenant group rejected:", err)
	}
}

func TestSFTPInitialModesIgnoreAgentUmask(t *testing.T) {
	// The production agent unit has UMask=0027; emulate it in generated artifacts.
	h := newSFTPHarness(t)
	prior := h.runner.onRun
	h.runner.onRun = func(ctx context.Context, name string, args ...string) ([]byte, int, error) {
		out, code, err := prior(ctx, name, args...)
		if name == "/usr/bin/ssh-keygen" && args[0] == "-q" && err == nil {
			err = os.Chmod(args[len(args)-1]+".pub", 0o640)
		}
		return out, code, err
	}
	if err := h.m.Apply(t.Context(), "alpha", sftpEnabled()); err != nil {
		t.Fatal(err)
	}
	p, _ := h.m.paths("alpha")
	if err := sftpCheck(filepath.Join(p.config, "ssh_host_ed25519_key.pub"), false, 0o644); err != nil {
		t.Fatal(err)
	}
}
