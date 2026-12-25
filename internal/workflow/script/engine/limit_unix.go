//go:build unix

package engine

import "syscall"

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
