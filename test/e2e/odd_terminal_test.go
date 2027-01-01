//go:build e2e && linux

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// shell opens an interactive shell, as a person has around the program.
func (w *walk) shell(width, height int, env ...string) *terminal {
	w.t.Helper()
	w.panes++
	p := &terminal{walk: w, name: "s" + strconv.Itoa(w.panes)}
	args := []string{"new-session", "-d", "-s", p.name, "-x", strconv.Itoa(width), "-y", strconv.Itoa(height), "-c", w.project, "env", "PS1=shell> "}
	w.mustTmux(append(append(args, env...), "sh", "-i")...)
	p.wait("shell>")
	return p
}

func (p *terminal) command(text string) {
	p.t.Helper()
	p.mustTmux("send-keys", "-t", p.name, "-l", "--", text)
	p.keys("Enter")
}

// modes are the ones of the terminal that a program turns on and off.
func (p *terminal) modes() string {
	p.t.Helper()
	return strings.TrimSpace(p.mustTmux("display-message", "-p", "-t", p.name, "alternate #{alternate_on}, mouse #{mouse_any_flag}, cursor #{cursor_flag}, keypad #{keypad_flag}"))
}

func (p *terminal) waitModes(want string) {
	p.t.Helper()
	p.until("the terminal never came to "+want+", but to "+p.modes(), func(string) bool { return p.modes() == want })
}

// drawnRight compares the screen with one that is drawn anew.
func (p *terminal) drawnRight() {
	p.t.Helper()
	p.waitGone(passing)
	p.waitStill()
	was := p.screen()
	p.keys("C-l")
	time.Sleep(300 * time.Millisecond)
	p.waitStill()
	if now := p.screen(); now != was {
		p.t.Errorf("the screen was\n%s\nand drawn anew it is\n%s", was, now)
	}
}

// killPrograms sends s to the terminal programs, not to the daemon.
func (w *walk) killPrograms(s syscall.Signal) (pids []int) {
	w.t.Helper()
	for _, line := range w.processes() {
		if pid, name, _ := strings.Cut(line, " "); strings.TrimSpace(name) == w.exe {
			n, err := strconv.Atoi(pid)
			if err != nil {
				w.t.Fatal(err)
			}
			if s == 0 || syscall.Kill(n, s) == nil {
				pids = append(pids, n)
			}
		}
	}
	if len(pids) == 0 {
		w.t.Fatalf("the program is not among %q", w.processes())
	}
	return pids
}

// The shell has a terminal that works, however the program left it.
func TestTerminalIsLeftUsable(t *testing.T) {
	w := newWalk(t)
	p := w.shell(100, 30, "EDITOR=true", "VISUAL=true")
	before := p.modes()
	p.command(w.exe)
	p.wait("❯", "auto mode on")
	during := p.modes()

	// An editor has the terminal for a while, and the mouse works after it.
	p.typed("a line")
	p.keys("C-g")
	time.Sleep(time.Second)
	p.wait("❯ a line")
	p.waitModes(during)

	p.keys("C-z")
	p.wait("OnlyBash is suspended.")
	p.waitModes(before)
	p.command("echo back-in-$((40+2))")
	p.wait("back-in-42")
	p.command("fg")
	p.wait("❯ a line", "auto mode on")
	p.waitModes(during)
	p.keys("C-u")
	p.say("hello after it")
	p.wait("You said: hello after it")

	w.killPrograms(syscall.SIGKILL)
	p.waitModes(before)
	p.command("echo still-$((40+3))")
	p.wait("still-43")
}

// Nobody could bring back a program that has the terminal for itself.
func TestNoSuspendWithoutAShell(t *testing.T) {
	w := newWalk(t)
	w.panes++
	p := &terminal{walk: w, name: "alone"}
	w.mustTmux("new-session", "-d", "-s", p.name, "-x", "100", "-y", "30", "-c", w.project, w.exe)
	p.wait("auto mode on")
	p.keys("C-z")
	p.wait("There is no shell to go back to")
	p.say("hello")
	p.wait("You said: hello")
}

func TestOddTerminals(t *testing.T) {
	w := newWalk(t)
	for _, n := range []string{"世界-שלום-👩‍👧.md", "turned\u202egnp.md"} {
		w.write(filepath.Join(w.project, n), "x\n")
	}
	for _, c := range []struct {
		name          string
		width, height int
		env           []string
		plain         bool
	}{
		{"small", 20, 6, nil, false}, {"dumb", 100, 30, []string{"TERM=dumb"}, true}, {"no colour", 60, 30, []string{"NO_COLOR=1"}, true}, {"screen", 60, 30, []string{"TERM=screen"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := w.shell(c.width, c.height, c.env...)
			p.t = t
			p.command("clear; " + w.exe)
			p.wait("❯")
			p.say("tell it")
			if c.height > 10 { // else it has left the screen
				p.wait("You said: tell it")
			}
			p.wait("tokens")
			p.waitStill()
			t.Logf("\n%s", p.screen())
			if raw := p.mustTmux("capture-pane", "-p", "-e", "-t", p.name); c.plain && (strings.Contains(raw, "\x1b[3") || strings.Contains(raw, "\x1b[9")) {
				t.Errorf("colours:\n%q", raw)
			}
			p.say("say 世界 שלום 👩‍👧 é")
			if c.height > 10 {
				p.wait("You said: say 世界")
			}
			p.waitStill()
			t.Logf("\n%s", p.screen())
			p.drawnRight()
			p.keys("C-c")
			p.keys("C-c")
			p.wait("shell>")
		})
	}
	t.Run("names", func(t *testing.T) {
		p := w.shell(60, 30)
		p.t = t
		p.command(w.exe)
		p.wait("auto mode on")
		p.typed("@md")
		p.wait("世界-שלום-", "turned")
		p.waitStill()
		t.Logf("\n%s", p.screen())
		if strings.Contains(p.screen(), "\u202e") {
			t.Error("a name can turn the text around")
		}
		p.drawnRight()
	})
	t.Run("many sizes", func(t *testing.T) {
		p := w.shell(100, 30)
		p.t = t
		p.command(w.exe)
		p.wait("auto mode on")
		p.say("tell a story")
		p.wait("Wednesday's celebration.")
		for i := range 150 {
			p.mustTmux("resize-window", "-t", p.name, "-x", strconv.Itoa(40+i*7%80), "-y", strconv.Itoa(10+i%25))
			time.Sleep(10 * time.Millisecond)
		}
		p.resize(100, "Wednesday's celebration.", "auto mode on")
		p.waitStill() // the words were there before the last size was drawn
		p.wholeWords()
		p.keys("PPage")
		p.keys("PPage")
		p.keys("NPage")
		p.drawnRight()
	})
	t.Run("rows that were broken", func(t *testing.T) {
		p := w.shell(60, 30)
		p.t = t
		p.command(w.exe)
		p.wait("auto mode on")
		p.waitStill()
		// As a frame for 100 columns that comes when there are only 60.
		tty, err := os.OpenFile(strings.TrimSpace(p.mustTmux("display-message", "-p", "-t", p.name, "#{pane_tty}")), os.O_WRONLY|syscall.O_NOCTTY, 0)
		if err != nil {
			t.Fatal(err)
		}
		_, err = tty.WriteString("\x1b[H" + strings.Repeat("x", 60*8))
		_ = tty.Close()
		if err != nil {
			t.Fatal(err)
		}
		p.wait(strings.Repeat("x", 60))
		p.resize(100, "auto mode on")
		p.waitGone("xxx")
		p.waitStill()
		if screen, joined := p.screen(), p.unbroken(); strings.Count(screen, "\n") != strings.Count(joined, "\n") {
			t.Errorf("tmux takes rows for one line:\n%s\nthe screen is\n%s", joined, screen)
		}
	})
	t.Run("a large paste", func(t *testing.T) {
		p := w.shell(100, 30)
		p.t = t
		p.command(w.exe)
		p.wait("auto mode on")
		file := filepath.Join(w.dir, "paste")
		w.write(file, strings.Repeat("a line that is pasted, with some words in it\n", 5<<20/45))
		w.mustTmux("load-buffer", file)
		begin := time.Now()
		w.mustTmux("paste-buffer", "-p", "-t", p.name)
		p.wait("Pasted text #1")
		t.Logf("5 MB were there after %v", time.Since(begin))
		p.mustTmux("send-keys", "-t", p.name, "-l", "--", " and more")
		p.wait("lines] and more")
	})
	t.Run("tmux in tmux", func(t *testing.T) {
		p := w.shell(100, 30)
		p.t = t
		p.command(fmt.Sprintf("env -u TMUX tmux -u -f /dev/null -L inner new-session %s", w.exe))
		p.wait("auto mode on")
		p.say("tell a story")
		p.wait("Wednesday's celebration.")
		p.waitStill()
		p.wholeWords()
		p.keys("PPage")
		p.keys("PPage")
		p.keys("NPage")
		p.drawnRight()
		if _, err := os.Stat(w.project); err != nil {
			t.Fatal(err)
		}
	})
}
