//go:build load && linux

package turns

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// processor is how long the threads of a process ran, and how long they were
// ready to and other programs had the processors.
type processor struct {
	ran, waited time.Duration
	slices      int64
}

func processorOf(pid int) (p processor) {
	files, _ := filepath.Glob(fmt.Sprintf("/proc/%d/task/*/schedstat", pid))
	for _, f := range files {
		raw, _ := os.ReadFile(f)
		var ran, waited, slices int64
		if n, _ := fmt.Sscan(string(raw), &ran, &waited, &slices); n == 3 {
			p.ran, p.waited, p.slices = p.ran+time.Duration(ran), p.waited+time.Duration(waited), p.slices+slices
		}
	}
	return p
}

// processorShare says, at its end, whether the daemon got the processor when it
// needed it: on a busy machine that, and not the daemon, makes the times.
func (d *daemon) processorShare() func() string {
	pids := []int{d.pid, os.Getpid()}
	was, began := []processor{processorOf(pids[0]), processorOf(pids[1])}, time.Now()
	return func() (out string) {
		for i, name := range []string{"the daemon", "the load (model, clients, way to the database)"} {
			p := processorOf(pids[i])
			ran, waited, slices := p.ran-was[i].ran, p.waited-was[i].waited, p.slices-was[i].slices
			out += fmt.Sprintf("  processor in %.0f s: %s ran %.1f s and waited %.1f s for its turn, %.1f ms each time\n",
				time.Since(began).Seconds(), name, ran.Seconds(), waited.Seconds(), float64(waited.Milliseconds())/float64(max(1, slices)))
		}
		return out
	}
}
