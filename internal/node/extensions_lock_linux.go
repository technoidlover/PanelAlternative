//go:build linux

package node

import (
	"context"
	"errors"
	"golang.org/x/sys/unix"
	"time"
)

func extensionLock(ctx context.Context, path string) (func(), error) {
	for {
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		unlock, e := lockDNS(path)
		if e == nil {
			return unlock, nil
		}
		if !errors.Is(e, unix.EWOULDBLOCK) && !errors.Is(e, unix.EAGAIN) {
			return nil, e
		}
		timer := time.NewTimer(20 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}
