//go:build load && linux

package turns

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

var (
	flagDay   = flag.Int("load.day", 0, "turns of TestDay, in ten parts")
	flagDayAt = flag.Int("load.day.at", 16, "conversations that take turns at once in TestDay")

	// What people do, not the smallest turn there is.
	flagDayInput  = flag.Int("load.day.input", 0, "bytes added to each prompt of TestDay")
	flagDayChunks = flag.Int("load.day.chunks", 3, "pieces of 12 bytes of each answer in TestDay")
	flagDayCalls  = flag.Int("load.day.calls", 0, "commands each turn of TestDay runs before its answer")
	flagDayPrint  = flag.Int("load.day.print", 2000, "bytes each of them prints")
	flagDayMost   = flag.Int("load.day.max", 0, "fail when the daemon ever has more MB than this in TestDay")
)

// TestDay runs a day's turns one after the other, without a pause, and shows
// after each tenth what one turn costs and what the daemon holds: neither may
// grow with the turns before it.
func TestDay(t *testing.T) {
	if *flagDay == 0 {
		t.Skip("-load.day says how many turns")
	}
	m := newStandin(t, false, *flagDayChunks, time.Millisecond)
	m.calls, m.print = *flagDayCalls, *flagDayPrint
	d := startDaemon(t, m)
	var agent struct {
		ID string `json:"id"`
	}
	if err := d.call("POST", d.API+"/v1/agents", map[string]any{"name": "day", "model": "standin-1", "execution": map[string]any{"permission_mode": "bypassPermissions"}}, &agent); err != nil {
		t.Fatal(err)
	}
	fmt.Println("| turns | seconds | CPU per turn | written per turn | live memory | RSS | most RSS | goroutines | files | state file |")
	fmt.Println("|" + "---|---|---|---|---|---|---|---|---|---|")
	step := *flagDay / 10
	last := d.stats(true)
	for part := range 10 {
		highest := d.highest()
		began := time.Now()
		var wg sync.WaitGroup
		for i := range *flagDayAt {
			wg.Go(func() {
				// A conversation of ten turns, then a new one.
				var s *session
				for n := range step / *flagDayAt {
					if n%10 == 0 {
						s = &session{d: d, m: m, agent: agent.ID, name: fmt.Sprintf("text-%d-%d-%d", part, i, n), pad: *flagDayInput}
					}
					if _, err := s.turn(); err != nil {
						t.Error(err)
						return
					}
				}
			})
		}
		wg.Wait()
		took, most := time.Since(began), highest()
		now, n := d.stats(true), float64(step / *flagDayAt * *flagDayAt)
		size := int64(0)
		if fi, err := os.Stat(filepath.Join(d.home, ".onlybash", "daemon", "state.json")); err == nil {
			size = fi.Size()
		}
		fmt.Printf("| %d | %.0f | %.2f ms | %.0f kB | %.1f MB | %.0f MB | %d MB | %d | %d | %.1f MB |\n", (part+1)*step, took.Seconds(), (now.CPU-last.CPU)*1000/n,
			float64(now.Written-last.Written)/n/1024, float64(now.HeapLive)/(1<<20), float64(d.memory())/(1<<20), most>>20, now.Goroutines, d.files(), float64(size)/(1<<20))
		last = now
		if *flagDayMost > 0 && most>>20 > *flagDayMost {
			t.Errorf("the daemon had %d MB, more than %d", most>>20, *flagDayMost)
		}
	}
	if *flagProfiles != "" {
		d.profile("day-heap", "heap?gc=1")
	}
	// The next daemon has all of it to read.
	d.stop()
	began := time.Now()
	d.launch()
	up, most := time.Since(began), d.highWater()
	now := d.stats(true)
	fmt.Printf("| started again after %.1f s | | | | %.1f MB | %d MB | %d MB | %d | %d | |\n", up.Seconds(), float64(now.HeapLive)/(1<<20), d.memory()>>20, most>>20, now.Goroutines, d.files())
	if *flagDayMost > 0 && most>>20 > *flagDayMost {
		t.Errorf("the daemon that read all of it had %d MB, more than %d", most>>20, *flagDayMost)
	}
	if *flagProfiles != "" {
		d.profile("start-heap", "heap?gc=1")
	}
}

// highWater is the most memory that the process has had, as the system counts.
func (d *daemon) highWater() int {
	raw, _ := os.ReadFile(fmt.Sprintf("/proc/%d/status", d.pid))
	_, rest, _ := strings.Cut(string(raw), "VmHWM:")
	kb := 0
	fmt.Sscan(rest, &kb)
	return kb << 10
}

// highest watches the daemon's memory; the result ends that and is the most.
func (d *daemon) highest() (most func() int) {
	end, got := make(chan struct{}), make(chan int)
	go func() {
		most := 0
		for {
			most = max(most, d.memory())
			select {
			case <-end:
				got <- most
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
	}()
	return func() int { close(end); return <-got }
}
