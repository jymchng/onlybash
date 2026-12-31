//go:build memday

package main

import (
	"encoding/json"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/metrics"
	"runtime/pprof"
	"strconv"
	"syscall"
	"time"
)

// Only for test/memday (build tag memday; no release has it): on SIGUSR1 the
// process collects its garbage and writes its heap numbers, profile and goroutines to
// ONLYBASH_MEMDAY_DIR.
func init() {
	dir := os.Getenv("ONLYBASH_MEMDAY_DIR")
	if dir == "" {
		return
	}
	runtime.MemProfileRate = 64 << 10
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGUSR1)
	if os.Getenv("ONLYBASH_MEMDAY_PEAK") != "" {
		go heapPeak(filepath.Join(dir, strconv.Itoa(os.Getpid())))
	}
	go func() {
		for range ch {
			runtime.GC()
			runtime.GC()
			var st runtime.MemStats
			runtime.ReadMemStats(&st)
			base := filepath.Join(dir, strconv.Itoa(os.Getpid()))
			if f, err := os.Create(base + ".pprof"); err == nil {
				_ = pprof.Lookup("heap").WriteTo(f, 0)
				_ = f.Close()
			}
			if f, err := os.Create(base + ".goroutines"); err == nil {
				_ = pprof.Lookup("goroutine").WriteTo(f, 1)
				_ = f.Close()
			}
			b, _ := json.Marshal(map[string]uint64{
				"heap": st.HeapAlloc, "total": st.TotalAlloc, "mallocs": st.Mallocs, "goroutines": uint64(runtime.NumGoroutine()),
			})
			if os.WriteFile(base+".tmp", b, 0o600) == nil {
				_ = os.Rename(base+".tmp", base+".json")
			}
		}
	}()
}

// heapPeak writes to BASE.peak.json the most that was alive at the end of a
// collection, the most there was with the garbage, and the most the heap took
// from the system. BASE.peak.pprof is what was alive when that was the most.
func heapPeak(base string) {
	now := []metrics.Sample{{Name: "/gc/heap/live:bytes"}, {Name: "/memory/classes/heap/objects:bytes"}, {Name: "/memory/classes/heap/unused:bytes"}}
	var alive, objects, inUse uint64
	for ; ; time.Sleep(5 * time.Millisecond) {
		metrics.Read(now)
		live, all, unused := now[0].Value.Uint64(), now[1].Value.Uint64(), now[2].Value.Uint64()
		if live <= alive && all <= objects && all+unused <= inUse {
			continue
		}
		if live > alive+alive/20 {
			if f, err := os.Create(base + ".peak.pprof"); err == nil {
				_ = pprof.Lookup("heap").WriteTo(f, 0)
				_ = f.Close()
			}
		}
		alive, objects, inUse = max(alive, live), max(objects, all), max(inUse, all+unused)
		b, _ := json.Marshal(map[string]uint64{"live": alive, "objects": objects, "inuse": inUse})
		_ = os.WriteFile(base+".peak.json", b, 0o600)
	}
}
