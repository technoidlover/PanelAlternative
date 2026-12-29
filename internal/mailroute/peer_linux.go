//go:build linux

package mailroute

import (
	"golang.org/x/sys/unix"
	"net"
)

func AuthorizePostfix(connection net.Conn, uid uint32) bool {
	c, ok := connection.(*net.UnixConn)
	if !ok {
		return false
	}
	raw, err := c.SyscallConn()
	if err != nil {
		return false
	}
	allowed := false
	err = raw.Control(func(fd uintptr) {
		credentials, e := unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
		allowed = e == nil && (credentials.Uid == 0 || credentials.Uid == uid)
	})
	return err == nil && allowed
}
