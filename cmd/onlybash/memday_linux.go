//go:build memday

package main

import (
	"encoding/json"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strconv"
	"syscall"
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
