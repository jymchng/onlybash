package server

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/sandbox"
)

// peerOrigin looks at the process that holds the client's end of a loopback
// connection, and at those that started it, up to the daemon (pid self). A
// client cannot say it is another one. A process that cut itself loose from
// its parent still has the mark in its environment.
func peerOrigin(client, server string, self int) string {
	pid := socketOwner(client, server)
	if pid == 0 {
		return fromUnknown // also sshd's end of a tunnel, which belongs to root
	}
	for at := pid; at > 1; at = parentOf(at) {
		if at == self {
			if at == pid {
				return "" // a test: client and server are one process
			}
			return fromCommand
		}
		env, _ := os.ReadFile("/proc/" + strconv.Itoa(at) + "/environ")
		if bytes.Contains(append([]byte{0}, env...), []byte("\x00"+sandbox.InCommand+"=")) {
			return fromCommand
		}
	}
	return ""
}

// parentOf reads the parent from /proc/PID/stat, after the name in brackets.
func parentOf(pid int) int {
	data, _ := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	f := strings.Fields(string(data[bytes.LastIndexByte(data, ')')+1:]))
	if len(f) < 2 {
		return 0
	}
	n, _ := strconv.Atoi(f[1])
	return n
}

// socketOwner is the process with the connection from client to server open,
// 0 when it is not one that this user may look at.
func socketOwner(client, server string) int {
	from, to := procAddr(client), procAddr(server)
	if from == "" || to == "" {
		return 0
	}
	table, _ := os.ReadFile("/proc/net/tcp")
	link := ""
	for line := range strings.Lines(string(table)) {
		if f := strings.Fields(line); len(f) > 9 && f[1] == from && f[2] == to {
			link = "socket:[" + f[9] + "]"
		}
	}
	if link == "" {
		return 0
	}
	fds, _ := filepath.Glob("/proc/[0-9]*/fd/*")
	for _, fd := range fds {
		if at, err := os.Readlink(fd); err == nil && at == link {
			pid, _ := strconv.Atoi(strings.Split(fd, "/")[2])
			return pid
		}
	}
	return 0
}

// procAddr writes an IPv4 address as /proc/net/tcp does: the machine's own
// byte order for the address, then the port. The daemon listens on 127.0.0.1.
func procAddr(addr string) string {
	a, err := netip.ParseAddrPort(addr)
	if err != nil || !a.Addr().Unmap().Is4() {
		return ""
	}
	ip := a.Addr().Unmap().As4()
	b := binary.BigEndian.AppendUint32(nil, binary.NativeEndian.Uint32(ip[:]))
	b = binary.BigEndian.AppendUint16(b, a.Port())
	s := strings.ToUpper(hex.EncodeToString(b))
	return s[:8] + ":" + s[8:]
}
