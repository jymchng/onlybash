//go:build memday && linux

package memday

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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

// longTalk stores a conversation of 5,000 messages (ten turns, 125 times over)
// and calls run with a new client that continues it, SCREEN_RUNS times for each
// of SCREEN_VERSIONS in turn. SCREEN_BUILD is a program that puts the version
// it is told to ONLYBASH_MEMDAY_BINARY; without it there is one version, that one.
func longTalk(t *testing.T, runs int, env string, run func(version string, c *client)) {
	d := newScreenDay(t)
	defer d.stopAll()
	d.env = append(d.env, env)
	versions := strings.Fields(or(os.Getenv("SCREEN_VERSIONS"), "this"))
	build := func(version string) {
		if with := os.Getenv("SCREEN_BUILD"); with != "" {
			if out, err := exec.Command(with, version).CombinedOutput(); err != nil {
				t.Fatalf("%s %s: %v\n%s", with, version, err, out)
			}
		}
	}
	build(versions[0])
	c := d.start(0)
	c.turns(0, 10)
	time.Sleep(3 * time.Second)
	d.stopAll()
	fmt.Printf("%d entries\n", d.lengthen(number("SCREEN_LONGER", 125)))
	d.args = []string{"-c"}
	for i := range number("SCREEN_RUNS", runs) {
		for j := range versions {
			version := versions[(i+j)%len(versions)] // none is always the first
			build(version)
			c := d.start(0)
			c.wait("end-of-turn-0-9", 60*time.Second)
			d.quiet()
			run(version, c)
			d.stopAll()
		}
	}
}

// used is the processor time of the client, its daemon and what they started.
func (d *day) used() (all time.Duration) {
	for _, pid := range d.pids() {
		all += cpu(pid)
	}
	return all
}

// quiet waits until they work no more on what came before.
func (d *day) quiet() {
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); {
		was := d.used()
		time.Sleep(500 * time.Millisecond)
		if d.used()-was <= 10*time.Millisecond {
			return
		}
	}
}

func load() string {
	b, _ := os.ReadFile("/proc/loadavg")
	return strings.Fields(string(b) + " ?")[0]
}

// TestSheetsAfterTranscript: how long /resume and /search take to be there
// alone, and right after a detailed transcript that was closed while it came
// (card #528). What is still done for the closed one shows in the processor
// time and in the bytes that the client allocates.
func TestSheetsAfterTranscript(t *testing.T) {
	longTalk(t, 3, "SCREEN=1", func(version string, c *client) {
		for _, sheet := range []struct{ command, shows string }{{"/resume", "Resume conversation"}, {"/search brown", `brown +[1-9][0-9]*/[0-9]+`}} {
			for _, closed := range []bool{false, true} {
				state := "alone"
				c.d.quiet()
				allocated := c.d.heap("client", c.pid).Total
				c.d.quiet()
				own, all := cpu(c.pid), c.d.used()
				if closed {
					state = "after a closed transcript"
					_, _ = c.tty.WriteString("\x0f")
					c.seen("Reading the transcript", true)
					_, _ = c.tty.WriteString("\x0f")
					c.seen("Reading the transcript", false)
				}
				_, _ = c.tty.WriteString(sheet.command)
				c.seen("❯ "+sheet.command, true)
				time.Sleep(50 * time.Millisecond) // an Enter right behind text is part of a paste
				begin := time.Now()
				_, _ = c.tty.WriteString("\r")
				c.seen(sheet.shows, true)
				took := time.Since(begin)
				c.d.quiet()
				own, all = cpu(c.pid)-own, c.d.used()-all
				allocated = c.d.heap("client", c.pid).Total - allocated
				fmt.Printf("%-10s %-13s %-26s %5s ms  cpu client %5s ms  all %5s ms  allocated %6.1f MB  load %s\n",
					version, sheet.command, state, ms(took), ms(own), ms(all), float64(allocated)/1e6, load())
				_, _ = c.tty.WriteString("\x1b")
				c.seen(sheet.shows, false)
			}
		}
	})
}

// TestTranscriptPeak says what the detailed transcript needs at its highest,
// opened once and SCREEN_OPENS (10) times, and what is left when it is closed.
// With MEMDAY_OUT the heap profiles are kept.
func TestTranscriptPeak(t *testing.T) {
	longTalk(t, 1, "ONLYBASH_MEMDAY_PEAK=1", func(version string, c *client) {
		opens := number("SCREEN_OPENS", 10)
		for i := range opens {
			before, begin := cpu(c.pid), time.Now()
			_, _ = c.tty.WriteString("\x0f")
			c.seen("Transcript ·", true)
			took := time.Since(begin)
			time.Sleep(200 * time.Millisecond)
			used := cpu(c.pid) - before
			_, _ = c.tty.WriteString("\x0f")
			c.seen("Transcript ·", false)
			if i != 0 && i != opens-1 {
				continue
			}
			base := filepath.Join(c.d.dir, strconv.Itoa(c.pid)) + ".peak"
			var most struct{ Live, Objects, Inuse uint64 }
			b, err := os.ReadFile(base + ".json")
			if err == nil {
				err = json.Unmarshal(b, &most)
			}
			if err != nil {
				t.Fatal(err)
			}
			peak := statusKB(c.pid, "VmHWM")
			if out := os.Getenv("MEMDAY_OUT"); out != "" {
				b, _ := os.ReadFile(base + ".pprof")
				_ = os.WriteFile(filepath.Join(out, version+"-peak.pprof"), b, 0o600)
			}
			c.d.quiet()
			left := c.d.heap("client", c.pid)
			fmt.Printf("%-10s opened %2d  there after %5s ms  cpu %5s ms  most alive %5.1f MB  with garbage %5.1f MB  resident %5.1f MB  closed: alive %4.1f MB  load %s\n",
				version, i+1, ms(took), ms(used), float64(most.Live)/1e6, float64(most.Objects)/1e6, float64(peak)/1e3, float64(left.Heap)/1e6, load())
		}
	})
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
