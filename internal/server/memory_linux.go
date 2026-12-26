package server

import "syscall"

// totalMemory is the computer's memory in bytes, 0 when it cannot be read.
func totalMemory() uint64 {
	var i syscall.Sysinfo_t
	if syscall.Sysinfo(&i) != nil {
		return 0
	}
	return uint64(i.Totalram) * uint64(i.Unit)
}
