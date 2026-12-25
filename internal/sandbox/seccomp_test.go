package sandbox

import (
	"encoding/binary"
	"testing"
)

// runBPF interprets the instructions the filter uses, checking bounds as the
// kernel's verifier does.
func runBPF(t *testing.T, prog []bpfInsn, data []byte) uint32 {
	t.Helper()
	var a uint32
	for pc := 0; pc < len(prog); pc++ {
		in := prog[pc]
		jump := func(ok bool) {
			if ok {
				pc += int(in.Jt)
			} else {
				pc += int(in.Jf)
			}
		}
		switch in.Code {
		case bpfLoad:
			a = binary.LittleEndian.Uint32(data[in.K:])
		case bpfAnd:
			a &= in.K
		case bpfJeq:
			jump(a == in.K)
		case bpfJge:
			jump(a >= in.K)
		case bpfRet:
			return in.K
		default:
			t.Fatalf("instruction %d: unknown code %#x", pc, in.Code)
		}
	}
	t.Fatal("the program ran past its end")
	return 0
}

func seccompData(arch, nr uint32, args ...uint64) []byte {
	d := make([]byte, 64)
	binary.LittleEndian.PutUint32(d[0:], nr)
	binary.LittleEndian.PutUint32(d[4:], arch)
	for i, a := range args {
		binary.LittleEndian.PutUint64(d[16+8*i:], a)
	}
	return d
}

// S60-6: the verdict of both architectures' filters, call by call.
func TestSeccompVerdicts(t *testing.T) {
	const allow, perm, nosys = uint32(retAllow), uint32(retErrno | errPERM), uint32(retErrno | errNOSYS)
	for name, s := range map[string]syscalls{"amd64": syscallsAMD64, "arm64": syscallsARM64} {
		read := map[string]uint32{"amd64": 0, "arm64": 63}[name]
		openTree, mount, ptrace := uint32(428), s.deny[2], s.deny[0]
		connect := s.net[0]
		type call struct {
			what    string
			nr      uint32
			args    []uint64
			off, on uint32 // verdict with network off and on
		}
		for _, c := range []call{
			{"read", read, nil, allow, allow},
			{"mount", mount, nil, perm, perm},
			{"open_tree", openTree, nil, perm, perm},
			{"ptrace", ptrace, nil, perm, perm},
			{"io_uring_setup", 425, nil, perm, perm},
			{"connect", connect, nil, perm, allow},
			{"clone for a process", s.clone, []uint64{17}, allow, allow},
			{"clone for a thread", s.clone, []uint64{0x3d0f00}, allow, allow},
			{"clone with a user namespace", s.clone, []uint64{0x10000000 | 17}, perm, perm},
			{"clone with a mount namespace", s.clone, []uint64{0x20000}, perm, perm},
			{"clone3", s.clone3, nil, nosys, nosys},
			{"ioctl TCGETS", s.ioctl, []uint64{0, 0x5401}, allow, allow},
			{"ioctl TIOCSTI", s.ioctl, []uint64{0, 0x5412}, perm, perm},
			{"ioctl TIOCSTI, high bits set", s.ioctl, []uint64{0, 1<<32 | 0x5412}, perm, perm},
			{"ioctl TIOCLINUX", s.ioctl, []uint64{0, 0x541c}, perm, perm},
			{"unix stream socket", s.socket, []uint64{1, 1 | 0x80000}, allow, allow},
			{"unix datagram socket", s.socket, []uint64{1, 2}, perm, allow},
			{"unix raw socket", s.socket, []uint64{1, 3}, perm, allow},
			{"inet socket", s.socket, []uint64{2, 1}, perm, allow},
			{"netlink socket", s.socket, []uint64{16, 3}, perm, allow},
			{"stream pair", s.socketpair, []uint64{1, 1 | 0x800}, allow, allow},
			{"seqpacket pair", s.socketpair, []uint64{1, 5}, allow, allow},
			{"datagram pair", s.socketpair, []uint64{1, 2}, perm, allow},
			{"send", s.sendto, []uint64{3, 9, 9, 0, 0, 0}, allow, allow},
			{"sendto an address", s.sendto, []uint64{3, 9, 9, 0, 0x7fff0010, 16}, perm, allow},
			{"sendto a high address", s.sendto, []uint64{3, 9, 9, 0, 1 << 32, 16}, perm, allow},
		} {
			for network, want := range map[bool]uint32{false: c.off, true: c.on} {
				if got := runBPF(t, s.filter(network, false), seccompData(s.audit, c.nr, c.args...)); got != want {
					t.Errorf("%s, network %t: %s: verdict %#x, want %#x", name, network, c.what, got, want)
				}
			}
		}
		for _, network := range []bool{false, true} {
			prog := s.filter(network, false)
			if got := runBPF(t, prog, seccompData(0x40000003, read)); got != retKill { // i386
				t.Errorf("%s: another architecture: %#x", name, got)
			}
			for _, nr := range append(append([]uint32{}, s.deny...), s.net...) {
				want := perm
				if network && uint32In(s.net, nr) {
					want = allow
				}
				if got := runBPF(t, prog, seccompData(s.audit, nr)); got != want {
					t.Errorf("%s, network %t: call %d: %#x, want %#x", name, network, nr, got, want)
				}
			}
			if s.x32 {
				if got := runBPF(t, prog, seccompData(s.audit, 0x40000000|read)); got != perm {
					t.Errorf("%s: x32 call: %#x", name, got)
				}
			}
		}
	}
}

func uint32In(list []uint32, v uint32) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// With a proxy a command has a network of its own: it may use that, and
// nothing that leads out of it.
func TestFilterForProxy(t *testing.T) {
	const allow, perm = retAllow, retErrno | errPERM
	for name, s := range map[string]syscalls{"amd64": syscallsAMD64, "arm64": syscallsARM64} {
		prog := s.filter(false, true)
		for _, c := range []struct {
			what string
			nr   uint32
			args []uint64
			want uint32
		}{
			{"inet", s.socket, []uint64{2, 1 | 0x80000, 6}, allow}, {"inet6", s.socket, []uint64{10, 1}, allow},
			{"unix", s.socket, []uint64{1, 1}, perm}, {"vsock", s.socket, []uint64{40, 1}, perm}, {"packet", s.socket, []uint64{17, 3}, perm},
			{"netlink route", s.socket, []uint64{16, 3, 0}, allow}, {"another netlink", s.socket, []uint64{16, 3, 15}, perm},
			{"stream pair", s.socketpair, []uint64{1, 1}, allow}, {"datagram pair", s.socketpair, []uint64{1, 2}, perm},
			{"connect", s.net[0], nil, allow}, {"io_uring", 425, nil, perm},
		} {
			if got := runBPF(t, prog, seccompData(s.audit, c.nr, c.args...)); got != uint32(c.want) {
				t.Errorf("%s: %s: %#x, want %#x", name, c.what, got, c.want)
			}
		}
	}
}
