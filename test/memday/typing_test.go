//go:build memday && linux

package memday

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// typing sends 200 keys, 30 in a second, as four lines of 50, and says how
// long each took to be on the screen. No key may be lost or change its place.
func (c *client) typing(what string) {
	c.d.t.Helper()
	var took []time.Duration
	for part := range 4 {
		text := strings.Repeat(string("bdfgh"[part])+"zwkpqrtvx", 5)
		sent := make([]time.Time, 0, len(text))
		seen := 0
		c.mu.Lock()
		c.see = func(at time.Time) {
			prompt := ""
			for i := range 40 {
				if row, ok := strings.CutPrefix(c.screen.Row(i), "❯\u00a0"); ok {
					prompt = row
				} else if row, ok := strings.CutPrefix(c.screen.Row(i), "❯ "); ok {
					prompt = row
				}
			}
			n := 0
			for n < len(prompt) && n < len(text) && prompt[n] == text[n] {
				n++
			}
			for ; seen < min(n, len(sent)); seen++ {
				took = append(took, at.Sub(sent[seen]))
			}
		}
		c.mu.Unlock()
		tick := time.NewTicker(time.Second / 30)
		for i := range len(text) {
			c.mu.Lock()
			sent = append(sent, time.Now())
			c.mu.Unlock()
			_, _ = c.tty.WriteString(text[i : i+1])
			<-tick.C
		}
		tick.Stop()
		for begin := time.Now(); ; time.Sleep(10 * time.Millisecond) {
			c.mu.Lock()
			n, shown := seen, c.screen.Text()
			c.mu.Unlock()
			if n == len(text) {
				break
			}
			if time.Since(begin) > 10*time.Second {
				c.d.t.Errorf("%s: %d of %d keys are there and in order:\n%s", what, n, len(text), shown)
				break
			}
		}
		c.mu.Lock()
		c.see = nil
		c.mu.Unlock()
		_, _ = c.tty.WriteString("\x15") // empties the prompt
		time.Sleep(200 * time.Millisecond)
	}
	c.times(what, took)
}

func (c *client) times(what string, took []time.Duration) {
	slices.Sort(took)
	if len(took) == 0 {
		return
	}
	fmt.Printf("%-40s %3d keys  median %4s ms  p95 %4s ms  slowest %4s ms\n", what, len(took), ms(took[len(took)/2]), ms(took[len(took)*95/100]), ms(took[len(took)-1]))
}

// TestTypingUnderLoad: card #528.
func TestTypingUnderLoad(t *testing.T) {
	d := newScreenDay(t)
	defer d.stopAll()
	project := filepath.Join(d.dir, "project-0")
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-c", "user.name=a", "-c", "user.email=a@example.com"}, args...)...)
		cmd.Dir, cmd.Env = project, d.env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	change := func(text string) {
		for i := range 300 {
			if err := os.WriteFile(filepath.Join(project, fmt.Sprintf("file%03d.go", i)), []byte(strings.Repeat(text, 50)), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	change("before\n")
	git("init", "-q")
	git("add", "-A")
	git("commit", "-qm", "one")
	// Else it asks about a folder with a repository, and starts nothing.
	trust := func(args ...string) string {
		cmd := exec.Command(d.bin, append([]string{"trust"}, args...)...)
		cmd.Dir, cmd.Env = project, d.env
		out, _ := cmd.CombinedOutput()
		return string(out)
	}
	_, hash, _ := strings.Cut(trust(), "--hash ")
	if out := trust("--hash", strings.TrimSpace(hash)); !strings.Contains(out, "Trusted.") {
		t.Fatalf("the project is not trusted: %s", out)
	}
	c := d.start(0)
	time.Sleep(4 * time.Second)
	c.typing("at rest")
	c.after("stream-please", 100*time.Millisecond)
	c.after("\r", 100*time.Millisecond)
	c.typing("while an answer streams")
	time.Sleep(5 * time.Second)
	c.after("twenty-please", 100*time.Millisecond)
	c.after("\r", 500*time.Millisecond)
	time.Sleep(time.Second)
	c.typing("while twenty agents work")
	time.Sleep(20 * time.Second)

	// In 120 columns the changes stand beside the conversation, and the letters
	// belong to the prompt from the first on.
	change("after\n")
	c.after("/diff", 200*time.Millisecond)
	_, _ = c.tty.WriteString("\r")
	c.typing("while /diff of 300 files opens")
	c.mu.Lock()
	t.Logf("\n%s", c.screen.Text())
	c.mu.Unlock()
	c.d.report("at the end", "client", c.pid)
}
