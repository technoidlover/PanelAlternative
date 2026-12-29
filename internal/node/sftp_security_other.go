//go:build !linux

package node

import "os"

func sftpCheckOwnership(_ string, _ os.FileInfo, _ os.FileMode) error { return nil }
