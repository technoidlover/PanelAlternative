//go:build !linux

package node

func secureDatabaseStatePath(_ string, _, _ bool) error { return ErrUnsupportedOS }
