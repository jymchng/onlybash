package server

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"math"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/startedby"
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
// kernel knows who connected, sshd too. Who got the connection from that one
// later does not count.
func socketOrigin(conn *net.UnixConn, self int) string {
	pid, alive := 0, func() bool { return true }
	if raw, err := conn.SyscallConn(); err == nil {
		_ = raw.Control(func(fd uintptr) {
			if cred, err := unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED); err == nil {
				pid = int(cred.Pid)
			}
			// From Linux 6.5 on it also has a hold on the process itself: its
			// number may be another one's by now.
			at, err := unix.GetsockoptInt(int(fd), unix.SOL_SOCKET, soPeerPIDFD)
			switch {
			case err == nil:
				unix.CloseOnExec(at)
				alive = func() bool {
					defer func() { _ = unix.Close(at) }()
					err := unix.PidfdSendSignal(at, 0, nil, 0)
					return err == nil || errors.Is(err, unix.EPERM) // sshd is root's
				}
			case !errors.Is(err, unix.ENOPROTOOPT):
				alive = func() bool { return false }
			}
		})
	}
	why := fromHidden
	if pid > 0 {
		why = originOf(pid, self)
	}
	if !alive() && why == "" {
		return fromHidden
	}
	return why
}

// speakerOf is who connected to a session's control socket.
func speakerOf(conn *net.UnixConn, self int) speaker {
	pid := 0
	if raw, err := conn.SyscallConn(); err == nil {
		_ = raw.Control(func(fd uintptr) {
			if cred, err := unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED); err == nil {
				pid = int(cred.Pid)
			}
		})
	}
	// First: socketOrigin sees whether that process is still the one.
	session := commandOf(pid, self)
	who := speaker{why: socketOrigin(conn, self)}
	if who.why == fromCommand {
		who.session = session
	}
	return who
}

// peerSession is commandOf for the client's end of a loopback connection.
func peerSession(client, server string, self int) string {
	link, _ := socketOf(client, server)
	if link == "" {
		return ""
	}
	pid, fd := holder(link)
	if pid == 0 {
		return ""
	}
	session := commandOf(pid, self)
	if at, err := os.Readlink(fd); err != nil || at != link {
		return ""
	}
	return session
}

// commandOf is the session for which the daemon (self) started the command that
// pid runs below, "" when a process on the way has ended or cut itself loose.
func commandOf(pid, self int) string {
	for at := pid; at > 1 && at != self; {
		above, ok := parentOf(at)
		if !ok {
			return ""
		}
		if above == self {
			return sandbox.Owner(at)
		}
		at = above
	}
	return ""
}

// soPeerPIDFD is SO_PEERPIDFD.
const soPeerPIDFD = 77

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
	if !startedby.LimitOfDaemon(l.Max) {
		l.Max--
		l.Cur = min(l.Cur, l.Max)
		if err := unix.Setrlimit(unix.RLIMIT_MSGQUEUE, &l); err != nil {
			return
		}
	}
	ownLimit.Store(l.Max + 1)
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
		if at := bytes.Index(table, []byte(" "+from+" "+to+" ")); at >= 0 {
			line, _, _ := bytes.Cut(table[at:], []byte("\n"))
			f := strings.Fields(string(line))
			if len(f) < 9 || f[8] == "0" {
				return "", true
			}
			return "socket:[" + f[8] + "]", true
		}
	}
	a, err := netip.ParseAddrPort(client)
	return "", err == nil && a.Addr().Unmap().IsLoopback()
}

// holder is a process that has the socket open, and where; 0 when there is none
// that this user may look at.
func holder(link string) (pid int, at string) {
	want := []byte(link)
	procs, err := unix.Open("/proc", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return 0, ""
	}
	defer func() { _ = unix.Close(procs) }()
	// There are thousands of open files on a computer and this runs for each
	// connection: names stay in the buffers they were read into.
	var outer, inner [8 << 10]byte
	eachName(procs, outer[:], func(name []byte) bool {
		if name[0] < '0' || name[0] > '9' {
			return true
		}
		dir := string(name[:len(name)-1])
		fds, err := unix.Openat(procs, dir+"/fd", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
		if err != nil {
			return true // somebody else's
		}
		defer func() { _ = unix.Close(fds) }()
		eachName(fds, inner[:], func(fd []byte) bool {
			var to [64]byte
			if n := readLinkAt(fds, fd, to[:]); n == len(want) && bytes.Equal(to[:n], want) {
				pid, _ = strconv.Atoi(dir)
				at = "/proc/" + dir + "/fd/" + string(fd[:len(fd)-1])
			}
			return pid == 0
		})
		return pid == 0
	})
	return pid, at
}

// eachName calls fn with the names in an open folder, each with the 0 behind
// it, until fn returns false.
func eachName(dir int, buf []byte, fn func(name []byte) bool) {
	for {
		n, err := unix.Getdents(dir, buf)
		if err != nil || n <= 0 {
			return
		}
		// linux_dirent64: number and offset (8 bytes each), the entry's size
		// (2), its type (1), the name and a 0.
		const start = 19
		for rest := buf[:n]; len(rest) > start; {
			size := int(binary.NativeEndian.Uint16(rest[16:]))
			if size <= start || size > len(rest) {
				return
			}
			name := rest[start:size]
			end := bytes.IndexByte(name, 0)
			if end > 0 && !fn(name[:end+1]) {
				return
			}
			rest = rest[size:]
		}
	}
}

// readLinkAt reads the link name (with the 0 behind it) into to.
func readLinkAt(dir int, name, to []byte) int {
	n, _, errno := unix.Syscall6(unix.SYS_READLINKAT, uintptr(dir), uintptr(unsafe.Pointer(&name[0])), uintptr(unsafe.Pointer(&to[0])), uintptr(len(to)), 0, 0)
	if errno != 0 {
		return 0
	}
	return int(n)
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
