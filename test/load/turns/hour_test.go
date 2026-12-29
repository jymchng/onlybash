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
	flagHour     = flag.Duration("load.hour", 0, "how long TestHour goes on")
	flagHourAt   = flag.Int("load.hour.at", 16, "conversations at once in TestHour")
	flagHourRest = flag.Duration("load.hour.rest", 8*time.Second, "from one turn of a conversation to its next in TestHour")
	flagHourMost = flag.Int("load.hour.most", 500, "TestHour ends when the daemon has more MB than this")
	flagHourFree = flag.Int("load.hour.free", 1024, "and when the computer has fewer MB available")
)

// TestHour has people at work for an hour: conversations of ten turns with a
// pause after each, then new ones. It shows what the daemon holds as time goes.
func TestHour(t *testing.T) {
	if *flagHour == 0 {
		t.Skip("-load.hour says how long")
	}
	m := newStandin(t, false, 3, time.Millisecond)
	d := startDaemon(t, m)
	fmt.Printf("daemon pid %d\n", d.pid)
	var agent struct {
		ID string `json:"id"`
	}
	if err := d.call("POST", d.API+"/v1/agents", map[string]any{"name": "hour", "model": "standin-1"}, &agent); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	turns, talks, over := 0, 0, false
	stop := func() bool { mu.Lock(); defer mu.Unlock(); return over }
	var wg sync.WaitGroup
	for i := range *flagHourAt {
		wg.Go(func() {
			time.Sleep(*flagHourRest * time.Duration(i) / time.Duration(*flagHourAt))
			var s *session
			for n := 0; !stop(); n++ {
				if n%10 == 0 {
					s = &session{d: d, m: m, agent: agent.ID, name: fmt.Sprintf("hour-%d-%d", i, n)}
				}
				began := time.Now()
				if _, err := s.turn(); err != nil {
					t.Error(err)
					return
				}
				mu.Lock()
				turns++
				if n%10 == 0 {
					talks++
				}
				mu.Unlock()
				for time.Since(began) < *flagHourRest && !stop() {
					time.Sleep(200 * time.Millisecond)
				}
			}
		})
	}
	fmt.Println("| minutes | turns | conversations | CPU so far | live memory | RSS | goroutines | files | state file |")
	fmt.Println("|---|---|---|---|---|---|---|---|---|")
	began, row := time.Now(), time.Duration(0)
	for {
		at := time.Since(began)
		mb := d.memory() >> 20
		var free int
		if raw, err := os.ReadFile("/proc/meminfo"); err == nil {
			free = available(string(raw))
		}
		end := at >= *flagHour || mb > *flagHourMost || free < *flagHourFree
		if at >= row || end {
			row += *flagHour / 12
			now, size := d.stats(true), int64(0)
			if fi, err := os.Stat(filepath.Join(d.home, ".onlybash", "daemon", "state.json")); err == nil {
				size = fi.Size()
			}
			mu.Lock()
			fmt.Printf("| %.0f | %d | %d | %.0f s | %.1f MB | %d MB | %d | %d | %.1f MB |\n", at.Minutes(), turns, talks, now.CPU, float64(now.HeapLive)/(1<<20), d.memory()>>20, now.Goroutines, d.files(), float64(size)/(1<<20))
			mu.Unlock()
		}
		if end {
			fmt.Printf("ended after %s: daemon %d MB, %d MB available\n", at.Round(time.Second), mb, free)
			break
		}
		time.Sleep(time.Second)
	}
	if *flagProfiles != "" {
		d.profile("hour-heap", "heap?gc=1")
		d.profile("hour-goroutines", "goroutine?debug=1")
	}
	mu.Lock()
	over = true
	mu.Unlock()
	wg.Wait()
}

// available reads MemAvailable, in MB.
func available(meminfo string) int {
	var kb int
	for line := range strings.Lines(meminfo) {
		if n, _ := fmt.Sscanf(line, "MemAvailable: %d kB", &kb); n == 1 {
			return kb >> 10
		}
	}
	return 1 << 30
}
