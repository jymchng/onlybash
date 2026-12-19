//go:build linux

package ctlsock

import (
	"net"
	"os"

	"golang.org/x/sys/unix"
)

// samePeer reports whether the process on the other end runs as this
// process's user (SO_PEERCRED), on top of the socket's 0600 mode.
func samePeer(conn net.Conn) bool {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return false
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return false
	}
	same := false
	_ = raw.Control(func(fd uintptr) {
		cred, err := unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
		same = err == nil && int(cred.Uid) == os.Getuid()
	})
	return same
}
