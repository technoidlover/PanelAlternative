//go:build linux

package control

import (
	"context"
	"time"
)

// A blocked kernel filesystem/NSS read must not hold the HTTP response open.
// The gate also bounds stranded workers if the host's mounts or NSS are broken.
var diagnosticWorkers = make(chan struct{}, 4)

func collectAdminDiagnostics(parent context.Context, kind string) (any, error) {
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	select {
	case diagnosticWorkers <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	type result struct {
		data any
		err  error
	}
	done := make(chan result, 1)
	go func() {
		defer func() { <-diagnosticWorkers }()
		data, err := runAdminDiagnostics(ctx, kind)
		done <- result{data, err}
	}()
	select {
	case value := <-done:
		return value.data, value.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
