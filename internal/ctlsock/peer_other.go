//go:build !linux

package ctlsock

import "net"

// samePeer relies on the socket's 0600 mode and private folder where the
// peer's credentials cannot be read portably.
func samePeer(net.Conn) bool { return true }
