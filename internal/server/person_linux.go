package server

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"math"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/jymchng/onlybash/internal/sandbox"
)

// peerOrigin looks at the process that holds the client's end of a loopback
// connection, and at those that started it, up to the daemon (pid self). A
// client cannot say it is another one. A process that cut itself loose from
// its parent still has the mark in its environment, and when it took that away,
// the daemon's limit (MarkDescendants).
func peerOrigin(client, server string, self int) string {
	pid := socketOwner(client, server)
	if pid == 0 {
		return fromUnknown // also sshd's end of a tunnel, which belongs to root
	}
	if at := ownLimit.Load(); at > 0 && pid != self && hardLimit(pid) < at {
		return fromCommand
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

// hardLimit reads that limit of a process, the highest number when it cannot.
func hardLimit(pid int) uint64 {
	data, _ := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/limits")
	for line := range strings.Lines(string(data)) {
		if rest, ok := strings.CutPrefix(line, "Max msgqueue size"); ok {
			if f := strings.Fields(rest); len(f) > 1 {
				if n, err := strconv.ParseUint(f[1], 10, 64); err == nil {
					return n
				}
			}
		}
	}
	return math.MaxUint64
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
	at := bytes.Index(table, []byte(" "+from+" "+to+" "))
	if at < 0 {
		return 0
	}
	line, _, _ := bytes.Cut(table[at:], []byte("\n"))
	f := strings.Fields(string(line))
	if len(f) < 9 {
		return 0
	}
	link := []byte("socket:[" + f[8] + "]")
	procs, err := unix.Open("/proc", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return 0
	}
	defer func() { _ = unix.Close(procs) }()
	owner := 0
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
			if n := readLinkAt(fds, fd, to[:]); n == len(link) && bytes.Equal(to[:n], link) {
				owner, _ = strconv.Atoi(dir)
			}
			return owner == 0
		})
		return owner == 0
	})
	return owner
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
