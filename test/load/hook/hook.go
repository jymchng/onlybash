//go:build load && linux

// Package hook lets test/load count the work of the process it measures. It is
// only in binaries built with the tag load; no release has it.
//
// With ONLYBASH_LOAD_DIR set, SIGUSR1 writes the counters to
// <dir>/<pid>.json, and SIGUSR2 starts the profiles or, the second time,
// writes them to <dir>/<pid>.{cpu,mutex,block,allocs}.
package hook

import (
	"encoding/json"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/metrics"
	"runtime/pprof"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Counters only ever grow, so the difference of two says what lies between.
type Counters struct {
	N         int     // which signal this answers
	Mallocs   uint64  // heap objects allocated
	Bytes     uint64  // and their size
	CPU       float64 // seconds, user and system
	LockWait  float64 // seconds goroutines waited for a mutex
	Switches  int64   // threads that went to sleep
	Syscalls  int64   // reads and writes
	Heap      uint64  // live now
	Goroutine int     // running now
}

func init() {
	dir := os.Getenv("ONLYBASH_LOAD_DIR")
	if dir == "" {
		return
	}
	base := filepath.Join(dir, strconv.Itoa(os.Getpid()))
	ch := make(chan os.Signal, 4)
	signal.Notify(ch, syscall.SIGUSR1, syscall.SIGUSR2)
	go func() {
		n := 0
		var cpu *os.File
		for sig := range ch {
			if sig == syscall.SIGUSR1 {
				n++
				b, _ := json.Marshal(read(n))
				if os.WriteFile(base+".tmp", b, 0o600) == nil {
					_ = os.Rename(base+".tmp", base+".json")
				}
				continue
			}
			if cpu == nil {
				if cpu, _ = os.Create(base + ".cpu"); cpu != nil {
					runtime.SetMutexProfileFraction(5)
					runtime.SetBlockProfileRate(int(20 * time.Microsecond))
					_ = pprof.StartCPUProfile(cpu)
				}
				continue
			}
			pprof.StopCPUProfile()
			_ = cpu.Close()
			cpu = nil
			runtime.SetMutexProfileFraction(0)
			runtime.SetBlockProfileRate(0)
			for _, name := range []string{"mutex", "block", "allocs"} {
				if f, err := os.Create(base + "." + name); err == nil {
					_ = pprof.Lookup(name).WriteTo(f, 0)
					_ = f.Close()
				}
			}
			_ = os.WriteFile(base+".profiled", nil, 0o600)
		}
	}()
}

func read(n int) Counters {
	var st runtime.MemStats
	runtime.ReadMemStats(&st)
	c := Counters{N: n, Mallocs: st.Mallocs, Bytes: st.TotalAlloc, Heap: st.HeapAlloc, Goroutine: runtime.NumGoroutine()}
	s := []metrics.Sample{{Name: "/sync/mutex/wait/total:seconds"}}
	metrics.Read(s)
	c.LockWait = s[0].Value.Float64()
	var ru syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &ru) == nil {
		c.CPU = time.Duration(ru.Utime.Nano() + ru.Stime.Nano()).Seconds()
		c.Switches = int64(ru.Nvcsw)
	}
	b, _ := os.ReadFile("/proc/self/io")
	for l := range strings.Lines(string(b)) {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), ": "); ok && (k == "syscr" || k == "syscw") {
			i, _ := strconv.ParseInt(v, 10, 64)
			c.Syscalls += i
		}
	}
	return c
}
