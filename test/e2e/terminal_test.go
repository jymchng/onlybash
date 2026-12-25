//go:build e2e && linux

package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// These tests see what a person sees: the real program, in tmux, with a
// stand-in model. docs/BRANCHING.md says how to run them and add one.

const ready = "← for agents" // in the footer once the prompt takes keys

// The first start in a folder that needs the person's trust: a git
// repository, or a folder with settings of its own. The question comes before
// the TUI, so the terminal would break its lines anywhere.
func TestTerminalFirstStart(t *testing.T) {
	for _, width := range []int{100, 60} {
		for _, git := range []bool{true, false} {
			t.Run(fmt.Sprintf("%d,git=%v", width, git), func(t *testing.T) {
				t.Parallel()
				w := newWalk(t)
				asked := []string{"so its settings may not be yours.", `apiKeyHelper = "print-key"`,
					"Yes uses these settings, no ignores them. Do you trust this folder? [y/n]"}
				if git {
					w.write(filepath.Join(w.project, ".git", "HEAD"), "ref: refs/heads/main\n")
					w.mkdir(filepath.Join(w.project, ".git", "objects"))
					w.mkdir(filepath.Join(w.project, ".git", "refs"))
					asked = []string{"is a git repository you have not trusted yet.",
						"OnlyBash works with its files and runs git there. A repository's own git configuration can start programs.",
						"Yes works here and does not ask again, no starts nothing. Do you trust this folder? [y/n]"}
				} else {
					w.write(filepath.Join(w.project, ".onlybash", "settings.local.json"), `{"apiKeyHelper":"print-key"}`)
				}
				p := w.open(width)
				p.wait("[y/n]")
				p.learn(strings.Join(asked, " "))
				p.wholeWords()
				p.wait(asked...)
				p.keys("y", "Enter")
				p.wait(ready)
				p.wholeWords()
				p.say("/exit ") // the space closes the slash menu, where Enter only completes
				p.wait("[exit 0]")

				p = w.open(width) // the answer is kept
				p.wait(ready)
				if s := p.settled(); strings.Contains(s, "trust") {
					p.fail("the question came again", s)
				}
			})
		}
	}
}

// A turn at 100 columns, the window at 60 and back: the same screen as before.
// And a turn at 60 columns.
func TestTerminalResize(t *testing.T) {
	t.Parallel()
	p := newWalk(t).open(100)
	p.learn(prose)
	p.wait(ready)
	p.say("tell a story")
	p.wait(prose, "120 tokens", ready)
	p.wholeWords()
	before := p.settled()

	p.resize(60, ready)
	p.waitGone("██╔═══██╗") // the wide header: the new size is drawn
	p.wholeWords()
	p.resize(100, prose, ready)
	p.wait("██╔═══██╗") // the wide header again: the narrow screen had all the texts too
	if after := p.settled(); after != before {
		p.fail("after 100, 60 and 100 columns the screen is not what it was:\n"+before, after)
	}

	p.resize(60, ready)
	p.waitGone("██╔═══██╗")
	p.say("tell a story")
	p.wait(prose, ready)
	p.wholeWords()
}

// What is on the screen already wraps again in a narrower window.
func TestTerminalRewrap(t *testing.T) {
	p := newWalk(t).open(100)
	p.learn(prose)
	p.wait(ready)
	p.say("tell a story")
	p.wait(prose, ready)
	for _, width := range []int{60, 100, 60} {
		p.resize(width, prose, ready)
		p.wholeWords()
	}
}

// In manual mode a command waits for the answer to its question.
func TestTerminalCommandQuestion(t *testing.T) {
	t.Parallel()
	w := newWalk(t)
	made := filepath.Join(w.project, "made.txt")
	p := w.open(100, "--permission-mode", "manual")
	p.wait("manual mode on", ready)
	p.say("run: touch made.txt")
	p.wait("Do you want to proceed?")
	if _, err := os.Stat(made); err == nil {
		t.Fatal("the command ran before it was allowed")
	}
	const second = "2. Yes, and don't ask again for `touch` commands this session" // longer than 60 columns
	p.learn(second)
	for _, width := range []int{100, 60, 100} {
		p.resize(width, second, "4. No, and tell OnlyBash what to do differently (esc)")
		p.wholeWords()
	}
	time.Sleep(time.Second) // a new question takes no key but esc for 0.7 s (card #276)
	p.keys("Enter")         // the first choice is yes
	p.wait("The command is done.", ready)
	if _, err := os.Stat(made); err != nil {
		t.Fatalf("the command was allowed and did not run: %v", err)
	}
}

func TestTerminalScroll(t *testing.T) {
	t.Parallel()
	p := newWalk(t).open(100)
	p.wait(ready)
	p.say("count to 80")
	p.wait("This is line 80.", ready)
	p.waitGone("This is line 40.")
	p.keys("PageUp")
	p.wait("This is line 40.", "more lines below")
	p.waitGone("This is line 80.")
	p.wholeWords()
	p.keys("PageDown")
	p.wait("This is line 80.")
	p.waitGone("more lines below")
}

// Two terminals in one conversation: the second shows what was said in the
// first, and both keep working.
func TestTerminalTwoInOneConversation(t *testing.T) {
	t.Parallel()
	w := newWalk(t)
	one := w.open(100)
	one.wait(ready)
	one.say("hello from one")
	one.wait("You said: hello from one", ready)
	two := w.open(60, "--continue")
	two.wait("You said: hello from one", ready)
	two.say("hello from two")
	two.wait("You said: hello from two", ready)
	two.wholeWords()
	one.say("one again")
	one.wait("You said: one again", ready)
	one.wholeWords()
}

func TestTerminalResume(t *testing.T) {
	t.Parallel()
	w := newWalk(t)
	p := w.open(100)
	p.wait(ready)
	p.say("about apples")
	p.wait("You said: about apples", ready)
	p.say("/exit ")
	p.wait("[exit 0]")

	p = w.open(100)
	p.wait(ready)
	p.say("about bananas")
	p.wait("You said: about bananas", ready)
	p.say("/resume ")
	p.wait("about apples")
	p.wholeWords()
	p.keys("Escape")
	p.waitGone("Resume conversation") // an escape and a / at once are Alt+/
	p.say("/resume about apples")
	p.wait("You said: about apples", ready)
	p.waitGone("You said: about bananas")
}

// -p writes the answer as the model gave it: the terminal breaks its lines,
// so that copying them gives the text without line ends, and OnlyBash adds none.
func TestTerminalPrint(t *testing.T) {
	t.Parallel()
	p := newWalk(t).open(60, "-p", "tell a story")
	p.wait("[exit 0]")
	if got, want := p.unbroken(), prose+"\n[exit 0]"; got != want {
		p.fail(fmt.Sprintf("-p wrote %q, want %q", got, want), p.screen())
	}
}

// Without a login -p says after the answer that one will be needed, and once a
// day is enough.
func TestTerminalPrintSignedOut(t *testing.T) {
	t.Parallel()
	w := newWalk(t)
	w.env = slices.DeleteFunc(w.env, func(v string) bool { return strings.HasPrefix(v, "ONLYBASH_LOGIN_TOKEN=") })
	for i := range 2 {
		p := w.open(60, "-p", "tell a story")
		p.wait("[exit 0]")
		answer, notice, _ := strings.Cut(p.unbroken(), prose)
		if answer != "" || strings.Contains(notice, "onlybash setup-token") != (i == 0) {
			p.fail(fmt.Sprintf("run %d: before the answer %q, after it %q", i, answer, notice), p.screen())
		}
	}
}

func TestBrokenWords(t *testing.T) {
	words := map[string]bool{"may": true, "not": true, "be": true, "yours.": true, "the": true, "me": true, "theme": true}
	for screen, want := range map[string]string{
		"may not be you\nrs.":         "you|rs.",
		"may not be\n  yours.":        "",
		"may not be the\nme":          "", // two words, whatever they spell
		"may not be yo\n\nurs.":       "",
		"  ⎿ may not be your  \n  s.": "your|s.",
	} {
		if got := strings.Join(brokenWords(screen, words), " "); got != want {
			t.Errorf("%q: got %q, want %q", screen, got, want)
		}
	}
}

// A closed terminal (SIGHUP) and a SIGTERM right with it, as at a logout, end
// the program at once, and it does not start the daemon again (card #263).
func TestTerminalEnds(t *testing.T) {
	t.Parallel()
	for range 6 {
		w := newWalk(t)
		p := w.open(100)
		p.wait(ready)
		p.say("tell a story")
		p.wait(prose, ready)
		for _, line := range w.processes() {
			pid, name, _ := strings.Cut(line, " ")
			if n, err := strconv.Atoi(pid); err == nil && strings.HasPrefix(name, w.exe) {
				_ = syscall.Kill(n, syscall.SIGTERM)
				if !strings.Contains(name, " server ") {
					_ = syscall.Kill(n, syscall.SIGHUP)
				}
			}
		}
		p.wait("[exit ")
		for end := time.Now().Add(5 * time.Second); ; time.Sleep(pollEvery) {
			left := slices.DeleteFunc(w.processes(), func(s string) bool { return !strings.Contains(s, " "+w.exe+" ") || strings.Contains(s, "sh -c") })
			if len(left) == 0 {
				break
			}
			if time.Now().After(end) {
				t.Fatalf("still running: %q", left)
			}
		}
	}
}

// The picker of --resume ends too, at once and with the terminal as it was,
// whichever signal comes (card #335).
func TestTerminalPickerEnds(t *testing.T) {
	t.Parallel()
	w := newWalk(t)
	p := w.open(100)
	p.wait(ready)
	p.say("tell a story")
	p.wait(prose, ready)
	p.say("/exit ")
	p.wait("[exit 0]")
	for range 6 {
		for _, s := range []syscall.Signal{syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP} {
			p := w.open(100, "--resume")
			p.wait("tell a story", "esc")
			for _, line := range w.processes() {
				pid, name, _ := strings.Cut(line, " ")
				if n, err := strconv.Atoi(pid); err == nil && strings.HasPrefix(name, w.exe+" --resume") {
					_ = syscall.Kill(n, s)
				}
			}
			p.sent = append(p.sent, "["+s.String()+"]")
			p.wait("[exit 1]")
			tty := strings.TrimSpace(w.mustTmux("display-message", "-p", "-t", p.name, "#{pane_tty}"))
			modes, err := exec.Command("stty", "-F", tty, "-a").CombinedOutput()
			if err != nil || !strings.Contains(string(modes), " icanon") || !strings.Contains(string(modes), " echo ") {
				t.Fatalf("%v left the terminal so: %v\n%s", s, err, modes)
			}
			w.mustTmux("kill-session", "-t", p.name)
		}
	}
}
