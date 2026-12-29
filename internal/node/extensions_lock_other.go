//go:build !linux

package node

import "context"

func extensionLock(context.Context, string) (func(), error) { return nil, ErrUnsupportedOS }
