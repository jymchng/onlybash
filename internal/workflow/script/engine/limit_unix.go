//go:build unix

package engine

import (
	"syscall"

	"golang.org/x/sys/unix"
)

// closeInherited closes the files that came along with this process's start.
// OnlyBash opens none for its children, but passes on, as any program does,
// those that it was itself started with. Go's own have close-on-exec set.
func closeInherited() {
	most := 1 << 16
	var limit syscall.Rlimit
	if syscall.Getrlimit(syscall.RLIMIT_NOFILE, &limit) == nil && limit.Cur < 1<<16 {
		most = int(limit.Cur)
	}
	for fd := 3; fd < most; fd++ {
		if flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0); err == nil && flags&unix.FD_CLOEXEC == 0 {
			_ = unix.Close(fd)
		}
	}
}

// limitProcess asks the system to hold this process to its limits: one large
// text is made faster than watchMemory looks. macOS keeps only the limit of
// CPU time.
func limitProcess(memory int64) {
	if memory > 0 {
		limit := uint64(memory) * 2
		_ = syscall.Setrlimit(syscall.RLIMIT_DATA, &syscall.Rlimit{Cur: limit, Max: limit})
	}
	_ = syscall.Setrlimit(syscall.RLIMIT_CPU, &syscall.Rlimit{Cur: 600, Max: 600})
	_ = syscall.Setrlimit(syscall.RLIMIT_CORE, &syscall.Rlimit{})
}
