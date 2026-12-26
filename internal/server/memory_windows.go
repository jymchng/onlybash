package server

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// totalMemory is the computer's memory in bytes, 0 when it cannot be read.
func totalMemory() uint64 {
	var s struct { // MEMORYSTATUSEX
		length, load uint32
		total        uint64
		_            [6]uint64
	}
	s.length = uint32(unsafe.Sizeof(s))
	if ok, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx").Call(uintptr(unsafe.Pointer(&s))); ok == 0 {
		return 0
	}
	return s.total
}
