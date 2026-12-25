package script

import (
	"fmt"
	"os"
	"time"
)

// ownProgram is this very program, also after an update has replaced its file.
func ownProgram() string { return "/proc/self/exe" }

// watchMemory calls over when the process pid takes more than limit bytes.
func watchMemory(pid int, limit int64, done <-chan struct{}, over func()) {
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return
		case <-tick.C:
		}
		b, err := os.ReadFile(fmt.Sprintf("/proc/%d/statm", pid))
		if err != nil {
			return
		}
		var size, resident int64
		if _, err := fmt.Sscan(string(b), &size, &resident); err == nil && resident*int64(os.Getpagesize()) > limit {
			over()
			return
		}
	}
}
