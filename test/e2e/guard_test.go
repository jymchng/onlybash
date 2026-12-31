//go:build e2e && linux

package e2e

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// guards are the shells that wait to put a terminal in order: each a child of
// its program, by the text a person sees of them in ps.
func (w *walk) guards() (pids []int) {
	w.t.Helper()
	all, _ := filepath.Glob("/proc/[0-9]*/cmdline")
	for _, file := range all {
		b, _ := os.ReadFile(file)
		if !strings.Contains(string(b), "OnlyBash puts this terminal in order") {
			continue
		}
		pid, _ := strconv.Atoi(filepath.Base(filepath.Dir(file)))
		if tty, _ := os.Readlink(filepath.Join(filepath.Dir(file), "fd", "3")); w.terminals()[tty] {
			pids = append(pids, pid)
		}
	}
	return pids
}

// terminals are those of the panes of this walk.
func (w *walk) terminals() map[string]bool {
	out, _ := w.tmux("list-panes", "-a", "-F", "#{pane_tty}")
	ttys := map[string]bool{}
	for _, t := range append(strings.Fields(out), w.gone...) {
		ttys[t], ttys[t+" (deleted)"] = true, true
	}
	return ttys
}

func (w *walk) waitGuards(when string, want int) []int {
	w.t.Helper()
	var got []int
	for end := time.Now().Add(waitLimit); time.Now().Before(end); time.Sleep(pollEvery) {
		if got = w.guards(); len(got) == want {
			return got
		}
	}
	w.t.Fatalf("%s: shells that wait: %v, want %d", when, got, want)
	return nil
}

// The shell that puts the terminal in order after a kill is one, holds nothing
// but the terminal, knows nothing of the person, and ends with its program
// whatever ends that.
func TestShellThatWaitsForAKill(t *testing.T) {
	w := newWalk(t)
	for _, end := range []struct {
		name string
		do   func(p *terminal)
	}{
		{"ctrl+c twice", func(p *terminal) { p.keys("C-c"); p.keys("C-c"); p.wait("shell>") }},
		{"kill -9", func(p *terminal) { w.killPrograms(syscall.SIGKILL) }},
		{"kill", func(p *terminal) { w.killPrograms(syscall.SIGTERM) }},
		{"the terminal closes", func(p *terminal) { w.mustTmux("kill-session", "-t", p.name) }},
	} {
		p := w.shell(100, 30)
		w.gone = append(w.gone, strings.TrimSpace(w.mustTmux("display-message", "-p", "-t", p.name, "#{pane_tty}")))
		p.command(w.exe)
		p.wait("auto mode on")
		pid := w.waitGuards(end.name, 1)[0]
		dir := "/proc/" + strconv.Itoa(pid)
		if env, _ := os.ReadFile(dir + "/environ"); string(env) != "PATH=/usr/bin:/bin\x00" {
			t.Errorf("its environment is %q", env)
		}
		// It is below the person's program and not the daemon, and has not the
		// mark that a daemon gives to what it starts (startedby).
		program := strconv.Itoa(w.killPrograms(0)[0])
		if status, _ := os.ReadFile(dir + "/status"); !strings.Contains(string(status), "\nPPid:\t"+program+"\n") {
			t.Errorf("it is not below %s:\n%s", program, status)
		}
		if own, person := limit(pid), limit(os.Getpid()); own != person {
			t.Errorf("its limit for message queues is %q, the person's %q", own, person)
		}
		files, _ := os.ReadDir(dir + "/fd")
		for _, f := range files {
			to, _ := os.Readlink(dir + "/fd/" + f.Name())
			if to != "/dev/null" && !strings.HasPrefix(to, "pipe:") && !strings.HasPrefix(to, "/dev/pts/") {
				t.Errorf("it holds %s", to)
			}
		}
		if end.name == "ctrl+c twice" { // the shell has the terminal: nothing waits
			p.keys("C-z")
			p.wait("OnlyBash is suspended.")
			w.waitGuards("suspended", 0)
			p.command("fg")
			p.wait("auto mode on")
			w.waitGuards("back", 1)
		}
		end.do(p)
		w.waitGuards("after "+end.name, 0)
	}
}

func limit(pid int) string {
	b, _ := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/limits")
	_, rest, _ := strings.Cut(string(b), "Max msgqueue size")
	line, _, _ := strings.Cut(rest, "\n")
	return strings.Join(strings.Fields(line), " ")
}
