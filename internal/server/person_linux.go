package server

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"math"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"

	"golang.org/x/sys/unix"

	"github.com/jymchng/onlybash/internal/sandbox"
)

// peerOrigin looks at the process that holds the client's end of a loopback
// connection, and at those that started it, up to the daemon (pid self). A
// client cannot say it is another one, and one that nobody is seen to hold is
// not taken for the person's as long as a program that hides may do so.
func peerOrigin(client, server string, self int) string {
	link, seen := socketOf(client, server)
	switch {
	case !seen:
		return fromUnknown
	case link == "":
		return fromHidden // closed already
	}
	pid, fd := holder(link)
	if pid == 0 {
		// Also sshd's end of a tunnel, which belongs to root, or that of a
		// proxy before a server for others. A program can have the connection
		// open where nobody can look, but then it runs: the person's daemon
		// asks for that, twice, as one may begin meanwhile.
		if ownLimit.Load() > 0 && (anyBelow(self) || anyBelow(self)) {
			return fromHidden
		}
		return fromUnknown
	}
	why := originOf(pid, self)
	if at, err := os.Readlink(fd); why == "" && (err != nil || at != link) {
		return fromHidden // it ended or let go while it was looked at
	}
	return why
}

// socketOrigin is peerOrigin for a connection to the daemon's own socket: the
// kernel knows who connected, sshd too.
func socketOrigin(conn *net.UnixConn, self int) string {
	pid := 0
	if raw, err := conn.SyscallConn(); err == nil {
		_ = raw.Control(func(fd uintptr) {
			if cred, err := unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED); err == nil {
				pid = int(cred.Pid)
			}
		})
	}
	if pid <= 0 {
		return fromHidden
	}
	return originOf(pid, self)
}

// originOf says whether a command, a hook or an MCP server started a process. A
// process that cut itself loose from its parent still has the mark in its
// environment, and when it took that away, the daemon's limit (MarkDescendants).
func originOf(pid, self int) string {
	if pid == self {
		return "" // a test: client and server are one process
	}
	most, ok := hardLimit(pid)
	if !ok {
		return fromHidden
	}
	if at := ownLimit.Load(); at > 0 && most < at {
		return fromCommand
	}
	again := 0
	for at := pid; at > 1; {
		if at == self {
			return fromCommand
		}
		env, _ := os.ReadFile("/proc/" + strconv.Itoa(at) + "/environ")
		if bytes.Contains(append([]byte{0}, env...), []byte("\x00"+sandbox.InCommand+"=")) {
			return fromCommand
		}
		above, ok := parentOf(at)
		if !ok && (at == pid || again == 3) {
			return fromHidden
		}
		if !ok { // that one has ended: the process has another parent now
			above, again = pid, again+1
		}
		at = above
	}
	return ""
}

// anyBelow reports whether a program runs that a command, a hook or an MCP
// server started. What it asks for can be read of every process.
func anyBelow(self int) bool {
	all, _ := os.ReadDir("/proc")
	for _, e := range all {
		if pid, err := strconv.Atoi(e.Name()); err == nil && pid != self && !zombie(pid) && originOf(pid, self) == fromCommand {
			return true
		}
	}
	return false
}

// zombie reports a process that only waits to be collected.
func zombie(pid int) bool {
	f := statOf(pid)
	return len(f) < 18 || f[0] == "Z" && f[17] == "1" // its state, its threads
}

// ownLimit is one more than the hard limit that MarkDescendants set, or 0.
var ownLimit atomic.Uint64

// MarkDescendants takes one byte from the hard limit of this process for
// message queues, which OnlyBash does not use. Every process below it inherits
// that, whatever it does to its environment and to its parents, and without
// special rights none can raise it again. The programs of the person are not
// below the daemon and have the limit it was started with. It is for the
// per-user daemon, once. One that was started below another daemon, as by
// /restart-daemon, has the limit already and keeps it, so it still knows the
// programs that the other one's agents left running: limits are whole
// kilobytes, or none.
func MarkDescendants() {
	var l unix.Rlimit
	if err := unix.Getrlimit(unix.RLIMIT_MSGQUEUE, &l); err != nil || l.Max == 0 {
		return
	}
	if !marked(l.Max) {
		l.Max--
		l.Cur = min(l.Cur, l.Max)
		if err := unix.Setrlimit(unix.RLIMIT_MSGQUEUE, &l); err != nil {
			return
		}
	}
	ownLimit.Store(l.Max + 1)
}

// marked reports whether a limit is one that MarkDescendants set.
func marked(most uint64) bool {
	return most == unix.RLIM_INFINITY-1 || most != unix.RLIM_INFINITY && (most+1)%1024 == 0
}

// hardLimit reads that limit of a process, the highest number for none, and
// whether there is such a process.
func hardLimit(pid int) (uint64, bool) {
	data, _ := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/limits")
	for line := range strings.Lines(string(data)) {
		if rest, ok := strings.CutPrefix(line, "Max msgqueue size"); ok {
			if f := strings.Fields(rest); len(f) > 1 {
				if n, err := strconv.ParseUint(f[1], 10, 64); err == nil {
					return n, true
				}
			}
		}
	}
	return math.MaxUint64, len(data) > 0
}

// statOf reads /proc/PID/stat after the name in brackets: the state, the parent
// and so on, nil when there is no such process.
func statOf(pid int) []string {
	data, _ := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	return strings.Fields(string(data[bytes.LastIndexByte(data, ')')+1:]))
}

func parentOf(pid int) (int, bool) {
	f := statOf(pid)
	if len(f) < 2 {
		return 0, false
	}
	n, err := strconv.Atoi(f[1])
	return n, err == nil
}

// socketOf is the client's end of the connection as links to it are written, ""
// when it is closed. seen is false when that end is not on this computer.
func socketOf(client, server string) (link string, seen bool) {
	from, to := procAddr(client), procAddr(server)
	if from == "" || to == "" {
		return "", false
	}
	for range 3 { // a line can be missing when connections come and go
		table, _ := os.ReadFile("/proc/net/tcp")
		for line := range strings.Lines(string(table)) {
			if f := strings.Fields(line); len(f) > 9 && f[1] == from && f[2] == to {
				if f[9] == "0" {
					return "", true
				}
				return "socket:[" + f[9] + "]", true
			}
		}
	}
	a, err := netip.ParseAddrPort(client)
	return "", err == nil && a.Addr().Unmap().IsLoopback()
}

// holder is a process that has the socket open, and where; 0 when there is none
// that this user may look at.
func holder(link string) (pid int, fd string) {
	fds, _ := filepath.Glob("/proc/[0-9]*/fd/*")
	for _, fd := range fds {
		if at, err := os.Readlink(fd); err == nil && at == link {
			pid, _ := strconv.Atoi(strings.Split(fd, "/")[2])
			return pid, fd
		}
	}
	return 0, ""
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
