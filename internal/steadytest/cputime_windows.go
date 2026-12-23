package steadytest

import (
	"syscall"
	"time"
	"unsafe"
)

var queryProcessCycleTime = syscall.NewLazyDLL("kernel32.dll").NewProc("QueryProcessCycleTime")

// cpuTime is the processor time this process has used, as if the processor
// ran at 2 GHz: only the ratio of two times counts. GetProcessTimes would
// charge a whole clock tick of 16 ms to whatever runs when the tick comes, so
// a try can cost a tick or two less than it took.
func cpuTime() time.Duration {
	h, err := syscall.GetCurrentProcess()
	if err != nil {
		panic(err)
	}
	var cycles uint64
	if ok, _, err := queryProcessCycleTime.Call(uintptr(h), uintptr(unsafe.Pointer(&cycles))); ok == 0 {
		panic(err)
	}
	return time.Duration(cycles / 2)
}
