package main

import (
	"errors"
	"runtime"
	"testing"

	"hostingnative/internal/node"
)

func TestRunNonLinuxFailsClearly(t *testing.T) {
	if runtime.GOOS == "linux" {
		t.Skip("non-Linux test only")
	}
	err := run(node.DefaultSocketPath, node.DefaultSocketGroup, node.DefaultManagedRoot, node.DefaultNginxDir, node.DefaultSystemdDir, node.DefaultRuntimeConfigRoot, node.DefaultRuntimeRunRoot)
	if !errors.Is(err, node.ErrUnsupportedOS) {
		t.Fatalf("run() on %s = %v, want ErrUnsupportedOS", runtime.GOOS, err)
	}
}
