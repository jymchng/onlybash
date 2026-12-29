//go:build memday && linux

package memday

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// lengthen makes a stored conversation n times as long.
func (d *day) lengthen(n int) int {
	d.t.Helper()
	all, _ := filepath.Glob(filepath.Join(d.dir, "home", ".onlybash", "sessions", "*", "memory", "transcript.json"))
	if len(all) != 1 {
		d.t.Fatalf("conversations: %q", all)
	}
	b, err := os.ReadFile(all[0])
	if err != nil {
		d.t.Fatal(err)
	}
	var file map[string]any
	if err := json.Unmarshal(b, &file); err != nil {
		d.t.Fatal(err)
	}
	entries, _ := file["entries"].([]any)
	raw, _ := json.Marshal(entries)
	var long []any
	for i := range n {
		var again []any
		_ = json.Unmarshal([]byte(strings.ReplaceAll(string(raw), "call_turn-0-", fmt.Sprintf("call_%d_turn-0-", i))), &again)
		long = append(long, again...)
	}
	file["entries"] = long
	b, _ = json.Marshal(file)
	if err := os.WriteFile(all[0], b, 0o600); err != nil {
		d.t.Fatal(err)
	}
	return len(long)
}

// TestAfterTheTranscript measures the detailed transcript of a conversation of
// 5,000 messages, and what comes right after it (card #528). The conversation
// is ten turns, stored a hundred times over. SCREEN_TIMES (10) is how often.
func TestAfterTheTranscript(t *testing.T) {
	d := newScreenDay(t)
	defer d.stopAll()
	c := d.start(0)
	c.turns(0, 10)
	time.Sleep(3 * time.Second)
	d.stopAll()
	entries := d.lengthen(number("SCREEN_LONGER", 50))
	d.args = []string{"-c"}
	c = d.start(0)
	c.wait("end-of-turn-0-9", 60*time.Second)
	time.Sleep(8 * time.Second)
	times := number("SCREEN_TIMES", 10)
	fmt.Printf("%d entries\n", entries)
	d.report("at first", "client", c.pid)

	print := func(what string, all []time.Duration, used time.Duration) {
		slices.Sort(all)
		fmt.Printf("%-42s median %5s ms  slowest %5s ms  cpu %6.0f ms each\n", what, ms(all[len(all)/2]), ms(all[len(all)-1]),
			float64(used.Milliseconds())/float64(len(all)))
	}
	open := func() time.Duration {
		c.mu.Lock()
		c.tail = nil
		c.mu.Unlock()
		begin := time.Now()
		_, _ = c.tty.WriteString("\x0f")
		c.wait("Transcript ·", 90*time.Second)
		return time.Since(begin)
	}
	var there []time.Duration
	before := cpu(c.pid)
	for range times {
		there = append(there, open())
		c.after("\x0f", 300*time.Millisecond)
	}
	print("the whole transcript is there", there, cpu(c.pid)-before)
	d.report("after "+strconv.Itoa(times)+" transcripts", "client", c.pid)

	sheets := func(state string, first func()) {
		for _, command := range []string{"/resume", "/search brown"} {
			var all []time.Duration
			before := cpu(c.pid)
			for range times {
				first()
				c.after(command, 100*time.Millisecond)
				f, _, _ := c.after("\r", 300*time.Millisecond)
				all = append(all, f)
				c.after("\x1b", 200*time.Millisecond)
				c.after("\x1b", 200*time.Millisecond)
				time.Sleep(600 * time.Millisecond)
				c.after("\x15", 100*time.Millisecond)
				time.Sleep(2 * time.Second)
			}
			print(command+" "+state, all, cpu(c.pid)-before)
		}
	}
	sheets("alone", func() {})
	sheets("after a transcript that was read", func() { open(); c.after("\x0f", 100*time.Millisecond) })
	quick := func() {
		c.after("\x0f", 50*time.Millisecond)
		c.after("\x0f", 50*time.Millisecond)
	}
	sheets("after one that was closed at once", quick)
	var used []time.Duration
	for range times {
		quick()
		before := cpu(c.pid)
		time.Sleep(5 * time.Second)
		used = append(used, cpu(c.pid)-before)
	}
	slices.Sort(used)
	fmt.Printf("processor time after a transcript was closed at once: median %s ms, most %s ms\n", ms(used[len(used)/2]), ms(used[len(used)-1]))
	d.report("at the end", "client", c.pid)
	time.Sleep(3 * time.Minute)
	fmt.Printf("three minutes later: resident %d KB\n", statusKB(c.pid, "VmRSS"))
}
