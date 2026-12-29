//go:build !linux

package mailroute

import "net"

func AuthorizePostfix(net.Conn, uint32) bool { return false }
