package sandbox

// The system call filter, as data: both architectures' programs are built
// and tested everywhere and installed only on Linux.

// bpfInsn is one classic BPF instruction (struct sock_filter).
type bpfInsn struct {
	Code   uint16
	Jt, Jf uint8
	K      uint32
}

const (
	bpfLoad  = 0x20 // A = data[K]
	bpfJeq   = 0x15
	bpfJge   = 0x35
	bpfAnd   = 0x54 // A &= K
	bpfRet   = 0x06
	retAllow = 0x7fff0000
	retKill  = 0x80000000
	retErrno = 0x00050000

	errPERM  = 1
	errNOSYS = 38

	offNr   = 0
	offArch = 4
	offArgs = 16

	afUnix        = 1
	afInet        = 2
	afInet6       = 10
	afNetlink     = 16
	sockStream    = 1
	sockSeqpacket = 5

	// Every clone flag that makes a namespace.
	cloneNamespaces = 0x00020000 | 0x02000000 | 0x04000000 | 0x08000000 | 0x10000000 | 0x20000000 | 0x40000000

	ioctlTIOCSTI   = 0x5412
	ioctlTIOCLINUX = 0x541c
)

// syscalls are one architecture's numbers.
type syscalls struct {
	audit uint32
	x32   bool     // the architecture has a second ABI, marked by bit 30
	deny  []uint32 // never allowed
	net   []uint32 // not allowed with network off

	clone, clone3, ioctl       uint32
	socket, socketpair, sendto uint32
}

// denied since Linux 5.x with one number everywhere: io_uring_setup, _enter,
// _register, open_tree, move_mount, fsopen, fsconfig, fsmount, fspick,
// pidfd_getfd, mount_setattr, open_tree_attr.
var denyCommon = []uint32{425, 426, 427, 428, 429, 430, 431, 432, 433, 438, 442, 467}

var (
	syscallsAMD64 = syscalls{
		audit: 0xc000003e, x32: true,
		// ptrace, pivot_root, mount, umount2, add_key, request_key, keyctl,
		// unshare, setns, process_vm_readv, process_vm_writev, bpf
		deny: append([]uint32{101, 155, 165, 166, 248, 249, 250, 272, 308, 310, 311, 321}, denyCommon...),
		// connect, accept, bind, listen, accept4, sendmmsg
		net:   []uint32{42, 43, 49, 50, 288, 307},
		clone: 56, clone3: 435, ioctl: 16, socket: 41, socketpair: 53, sendto: 44,
	}
	syscallsARM64 = syscalls{
		audit: 0xc00000b7,
		deny:  append([]uint32{117, 41, 40, 39, 217, 218, 219, 97, 268, 270, 271, 280}, denyCommon...),
		net:   []uint32{203, 202, 200, 201, 242, 269},
		clone: 220, clone3: 435, ioctl: 29, socket: 198, socketpair: 199, sendto: 206,
	}
)

// filter builds the program. Denied calls fail with EPERM; a call through
// another architecture's entry (a 32-bit program) ends the process, since its
// numbers mean something else. proxy, with network off, is for a command with
// a network of its own: it may use that one, and no Unix socket but a pair,
// since those could lead out.
func (s syscalls) filter(network, proxy bool) []bpfInsn {
	ret := func(v uint32) bpfInsn { return bpfInsn{Code: bpfRet, K: v} }
	eperm := ret(retErrno | errPERM)
	arg := func(i int) bpfInsn { return bpfInsn{Code: bpfLoad, K: uint32(offArgs + 8*i)} } // low half
	p := []bpfInsn{
		{Code: bpfLoad, K: offArch},
		{Code: bpfJeq, Jt: 1, K: s.audit},
		ret(retKill),
		{Code: bpfLoad, K: offNr},
	}
	if s.x32 {
		p = append(p, bpfInsn{Code: bpfJge, Jf: 1, K: 0x40000000}, eperm)
	}
	// on runs block, which must end in a return, for one call.
	on := func(nr uint32, block ...bpfInsn) {
		p = append(p, bpfInsn{Code: bpfJeq, Jf: uint8(len(block)), K: nr})
		p = append(p, block...)
	}
	for _, nr := range s.deny {
		on(nr, eperm)
	}
	// A new user namespace would bring capabilities back. clone3 passes its
	// flags in memory, which a filter cannot read; "not implemented" makes C
	// libraries fall back to clone.
	on(s.clone, arg(0), bpfInsn{Code: bpfAnd, K: cloneNamespaces}, bpfInsn{Code: bpfJeq, Jt: 1, K: 0}, eperm, ret(retAllow))
	on(s.clone3, ret(retErrno|errNOSYS))
	// Typing into the terminal the server was started from.
	on(s.ioctl, arg(1), bpfInsn{Code: bpfJeq, Jt: 1, K: ioctlTIOCSTI}, bpfInsn{Code: bpfJeq, Jf: 1, K: ioctlTIOCLINUX}, eperm, ret(retAllow))
	// Only connected Unix sockets. A datagram one could be given any
	// address with sendmsg, whose arguments a filter cannot read.
	connected := []bpfInsn{
		arg(1), {Code: bpfAnd, K: 0xf},
		{Code: bpfJeq, Jt: 2, K: sockStream},
		{Code: bpfJeq, Jt: 1, K: sockSeqpacket},
		eperm, ret(retAllow),
	}
	switch {
	case network:
	case proxy:
		// Of netlink only the first protocol, which lists the own addresses.
		on(s.socket, arg(0),
			bpfInsn{Code: bpfJeq, Jt: 5, K: afInet}, bpfInsn{Code: bpfJeq, Jt: 4, K: afInet6},
			bpfInsn{Code: bpfJeq, Jf: 2, K: afNetlink}, arg(2), bpfInsn{Code: bpfJeq, Jt: 1, K: 0},
			eperm, ret(retAllow))
		on(s.socketpair, connected...)
	default:
		for _, nr := range s.net {
			on(nr, eperm)
		}
		on(s.socket, append([]bpfInsn{arg(0), {Code: bpfJeq, Jt: 1, K: afUnix}, eperm}, connected...)...)
		on(s.socketpair, connected...)
		// send() is sendto() without an address, used on socket pairs.
		on(s.sendto, arg(4), bpfInsn{Code: bpfJeq, Jt: 1, K: 0}, eperm,
			bpfInsn{Code: bpfLoad, K: offArgs + 8*4 + 4}, bpfInsn{Code: bpfJeq, Jt: 1, K: 0}, eperm, ret(retAllow))
	}
	return append(p, ret(retAllow))
}
