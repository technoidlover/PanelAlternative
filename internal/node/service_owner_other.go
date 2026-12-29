//go:build !linux

package node

import "os"

func serviceJournalOwned(os.FileInfo) bool { return false }
