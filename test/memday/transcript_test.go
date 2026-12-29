//go:build memday && linux

package memday

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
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
// is ten turns, stored 125 times over. SCREEN_TIMES (10) is how often.
func TestAfterTheTranscript(t *testing.T) {
	d := newScreenDay(t)
	defer d.stopAll()
	c := d.start(0)
	c.turns(0, 10)
	time.Sleep(3 * time.Second)
	d.stopAll()
	entries := d.lengthen(number("SCREEN_LONGER", 125))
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

	// quiet waits until the client works no more on what came before.
	quiet := func() {
		for end := time.Now().Add(30 * time.Second); time.Now().Before(end); {
			was := cpu(c.pid)
			time.Sleep(500 * time.Millisecond)
			if cpu(c.pid)-was <= 10*time.Millisecond {
				return
			}
		}
	}
	sheets := func(state string, first func()) {
		for _, sheet := range []struct{ command, shows string }{{"/resume", "Resume conversation"}, {"/search brown", `brown +[1-9][0-9]*/[0-9]+`}} {
			var all []time.Duration
			var used time.Duration
			for range times {
				quiet()
				before := cpu(c.pid)
				first()
				_, _ = c.tty.WriteString(sheet.command)
				c.seen("❯ "+sheet.command, true)
				time.Sleep(50 * time.Millisecond) // an Enter right behind text is part of a paste
				begin := time.Now()
				_, _ = c.tty.WriteString("\r")
				c.seen(sheet.shows, true)
				all = append(all, time.Since(begin))
				quiet()
				used += cpu(c.pid) - before
				_, _ = c.tty.WriteString("\x1b")
				c.seen(sheet.shows, false)
			}
			print(sheet.command+" "+state, all, used)
		}
	}
	sheets("alone", func() {})
	sheets("after a transcript that was read", func() {
		open()
		_, _ = c.tty.WriteString("\x0f")
		c.seen("Transcript ·", false)
	})
	quick := func() {
		_, _ = c.tty.WriteString("\x0f")
		c.seen("Reading the transcript", true)
		_, _ = c.tty.WriteString("\x0f")
		c.seen("Reading the transcript", false)
	}
	sheets("after one that was closed at once", quick)
	var used []time.Duration
	for range times {
		quiet()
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

// seen waits until a match of the expression is on the screen, or is there no longer.
func (c *client) seen(text string, there bool) {
	c.d.t.Helper()
	expr := regexp.MustCompile(text)
	for begin := time.Now(); ; time.Sleep(2 * time.Millisecond) {
		c.mu.Lock()
		screen := strings.ReplaceAll(c.screen.Text(), "\u00a0", " ")
		c.mu.Unlock()
		if expr.MatchString(screen) == there {
			return
		}
		if time.Since(begin) > 60*time.Second {
			c.d.t.Fatalf("%q on the screen: not %v within a minute:\n%s", text, there, screen)
		}
	}
}

// TestTranscriptPeak says what the detailed transcript of 5,000 messages needs
// at its highest, three times in a new client: opened once, and ten times.
func TestTranscriptPeak(t *testing.T) {
	d := newScreenDay(t)
	defer d.stopAll()
	d.env = append(d.env, "ONLYBASH_MEMDAY_PEAK=1")
	c := d.start(0)
	c.turns(0, 10)
	time.Sleep(3 * time.Second)
	d.stopAll()
	entries := d.lengthen(number("SCREEN_LONGER", 125))
	d.args = []string{"-c"}
	for run := range number("SCREEN_RUNS", 3) {
		c = d.start(0)
		c.wait("end-of-turn-0-9", 60*time.Second)
		time.Sleep(5 * time.Second)
		for i := range 10 {
			_, _ = c.tty.WriteString("\x0f")
			c.seen("Transcript ·", true)
			time.Sleep(200 * time.Millisecond)
			_, _ = c.tty.WriteString("\x0f")
			c.seen("Transcript ·", false)
			if i != 0 && i != 9 {
				continue
			}
			base := filepath.Join(d.dir, strconv.Itoa(c.pid)) + ".peak"
			var most struct{ Live, Objects, Inuse uint64 }
			b, err := os.ReadFile(base + ".json")
			if err == nil {
				err = json.Unmarshal(b, &most)
			}
			if err != nil {
				t.Fatal(err)
			}
			fmt.Printf("%d entries, run %d, opened %2d times: at most alive %6.1f MB, with garbage %6.1f MB, in use %6.1f MB, resident %6.1f MB\n", entries, run+1, i+1,
				float64(most.Live)/1e6, float64(most.Objects)/1e6, float64(most.Inuse)/1e6, float64(statusKB(c.pid, "VmHWM"))/1e3)
			if out := os.Getenv("MEMDAY_OUT"); out != "" {
				b, _ := os.ReadFile(base + ".pprof")
				_ = os.WriteFile(filepath.Join(out, fmt.Sprintf("peak-%d-%d.pprof", run+1, i+1)), b, 0o600)
			}
		}
		d.report("after ten", "client", c.pid)
		d.stopAll()
	}
}
