package server

import (
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ownJob is the job of the daemon, or 0.
var ownJob atomic.Uintptr

var (
	getExtendedTCPTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")
	isProcessInJob      = windows.NewLazySystemDLL("kernel32.dll").NewProc("IsProcessInJob")
)

// MarkDescendants puts this process into a job without limits. Every process
// below it is in the job as well and cannot leave it. It is for the per-user
// daemon, once.
func MarkDescendants() {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return
	}
	if err := windows.AssignProcessToJobObject(job, windows.CurrentProcess()); err != nil {
		_ = windows.CloseHandle(job)
		return
	}
	ownJob.Store(uintptr(job))
}

// peerOrigin looks whether the process that holds the client's end of a
// loopback connection is in the daemon's job (pid self is the daemon).
func peerOrigin(client, server string, self int) string {
	job := ownJob.Load()
	if job == 0 {
		return ""
	}
	pid := socketOwner(client, server)
	if pid == 0 {
		if a, err := netip.ParseAddrPort(client); err == nil && a.Addr().Unmap().IsLoopback() {
			return fromHidden // closed already, or its process let go of it
		}
		return ""
	}
	return jobOrigin(pid, job, self)
}

// jobOrigin looks whether a process is in the daemon's job.
func jobOrigin(pid uint32, job uintptr, self int) string {
	if int(pid) == self {
		return ""
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return fromHidden // it ended: another one may have the connection
	}
	if err != nil {
		return ""
	}
	defer func() { _ = windows.CloseHandle(h) }()
	var in int32
	if ok, _, _ := isProcessInJob.Call(uintptr(h), job, uintptr(unsafe.Pointer(&in))); ok != 0 && in != 0 {
		return fromCommand
	}
	return ""
}

// sioPeerPID is SIO_AF_UNIX_GETPEERPID.
const sioPeerPID = 0x58000100

// speakerOf is who connected to a session's control socket. For which session
// it speaks is not looked for here.
func speakerOf(conn *net.UnixConn, self int) speaker {
	job := ownJob.Load()
	if job == 0 {
		return speaker{}
	}
	pid := peerPID(conn)
	if pid == 0 {
		return speaker{why: fromHidden}
	}
	return speaker{why: jobOrigin(pid, job, self)}
}

// peerPID is the process that connected, 0 when Windows does not say.
func peerPID(conn *net.UnixConn) (pid uint32) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return 0
	}
	_ = raw.Control(func(fd uintptr) {
		var n uint32
		if windows.WSAIoctl(windows.Handle(fd), sioPeerPID, nil, 0, (*byte)(unsafe.Pointer(&pid)), 4, &n, nil, 0) != nil {
			pid = 0
		}
	})
	return pid
}

// socketOwner is the process with the IPv4 connection from client to server,
// 0 when there is none.
func socketOwner(client, server string) uint32 {
	from, err := netip.ParseAddrPort(client)
	to, err2 := netip.ParseAddrPort(server)
	if err != nil || err2 != nil || !from.Addr().Unmap().Is4() || !to.Addr().Unmap().Is4() {
		return 0
	}
	const connections = 4 // TCP_TABLE_OWNER_PID_CONNECTIONS
	const row = 24        // state, local address, port, remote address, port, process
	size := uint32(64 << 10)
	for range 5 {
		buf := make([]byte, size)
		r, _, _ := getExtendedTCPTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, windows.AF_INET, connections, 0)
		if windows.Errno(r) == windows.ERROR_INSUFFICIENT_BUFFER {
			size += 4 << 10
			continue
		}
		if r != 0 {
			return 0
		}
		n := int(binary.LittleEndian.Uint32(buf))
		for i := 0; i < n && 4+(i+1)*row <= len(buf); i++ {
			e := buf[4+i*row:]
			if tcpEnd(e[4:]) == netip.AddrPortFrom(from.Addr().Unmap(), from.Port()) && tcpEnd(e[12:]) == netip.AddrPortFrom(to.Addr().Unmap(), to.Port()) {
				return binary.LittleEndian.Uint32(e[20:])
			}
		}
		return 0
	}
	return 0
}

// tcpEnd reads an address and a port, both in the order of the network.
func tcpEnd(b []byte) netip.AddrPort {
	return netip.AddrPortFrom(netip.AddrFrom4([4]byte(b[:4])), binary.BigEndian.Uint16(b[4:]))
}

// peerSession is not looked for here.
func peerSession(string, string, int) string { return "" }
