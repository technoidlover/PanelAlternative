//go:build !linux

package node

import "os"

func mailCheckLinkOwnership(os.FileInfo) error { return nil }

func mailIdentity(string, *OwnershipMarker) (uint32, uint32, error) { return 0, 0, ErrUnsupportedOS }
func mailRootDirectory(string) error                                { return ErrUnsupportedOS }
func mailLeafDirectory(string, uint32, uint32) error                { return ErrUnsupportedOS }
func mailPurge(string, string, uint32, uint32) error                { return ErrUnsupportedOS }
