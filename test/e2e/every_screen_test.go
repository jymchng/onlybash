//go:build e2e && linux

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Every screen of the program is opened in a real terminal, drawn, and left
// with its own keys (card #522).

// sizes are a terminal as it usually opens, and a small one.
var sizes = [][2]int{{100, 30}, {60, 20}}

// size gives the terminal this many columns and rows.
func (p *terminal) size(columns, rows int) {
	p.t.Helper()
	p.mustTmux("resize-window", "-t", p.name, "-x", strconv.Itoa(columns), "-y", strconv.Itoa(rows))
}

// shot keeps the screen in the folder ONLYBASH_E2E_SHOTS, when that is set.
func (p *terminal) shot(name string) {
	dir := os.Getenv("ONLYBASH_E2E_SHOTS")
	if dir == "" {
		return
	}
	here := regexp.MustCompile(regexp.QuoteMeta(p.dir))
	for ending, flag := range map[string]string{".txt": "-p", ".ansi": "-pe"} {
		p.write(filepath.Join(dir, name+ending), here.ReplaceAllString(p.mustTmux("capture-pane", flag, "-t", p.name), "/home/ann"))
	}
}

// ended waits for the exit code, which must be this one.
func (p *terminal) ended(code string) {
	p.t.Helper()
	p.wait("[exit ")
	if s := p.screen(); !strings.Contains(s, "[exit "+code+"]") || crashed.MatchString(s) {
		p.fail("it did not end with exit code "+code, s)
	}
}

func TestEveryScreenOpens(t *testing.T) {
	t.Parallel()
	w := newWalk(t)
	w.closedOff()
	host := w.host()
	w.command("--bg", "-n", "review", "hello")
	w.command("--server", host, "--token", "token-of-the-host", "--bg", "-n", "there", "greetings")
	w.command("remote", "add", "lab", "--url", host, "--token-env", "LAB_TOKEN")
	for _, screen := range []struct {
		name, args string
		shows      []string
		leave      []string
		code       string
	}{
		{"start", "", []string{ready}, []string{"C-c", "C-c"}, "0"},
		{"attach", "attach review", []string{"You said: hello", ready}, []string{"C-z"}, "0"},
		{"attach-on-a-host", "attach lab:there", []string{"You said: greetings", ready}, []string{"C-z"}, "0"},
		{"agents", "agents", []string{"review"}, []string{"C-c", "C-c"}, "0"},
		{"resume", "--resume", []string{"Resume conversation", "review", "esc"}, []string{"Escape"}, "0"},
		{"continue", "--continue", []string{"You said:", ready}, []string{"C-c", "C-c"}, "0"},
	} {
		for _, size := range sizes {
			p := w.open(size[0], strings.Fields(screen.args)...)
			p.size(size[0], size[1])
			p.until("onlybash "+screen.args+" does not open", func(s string) bool {
				if strings.Contains(s, "[exit ") {
					p.fail("onlybash "+screen.args+" ended by itself", s)
				}
				s = oneLine(s)
				return !slices.ContainsFunc(screen.shows, func(text string) bool { return !strings.Contains(s, text) })
			})
			p.settled()
			p.shot(screen.name + "-" + strconv.Itoa(size[0]))
			for _, key := range screen.leave {
				p.keys(key)
				p.settled()
			}
			p.ended(screen.code)
		}
	}

	// The browser UI, with a link for one more device while it runs.
	p := w.open(100, "web", "--addr", "127.0.0.1:0")
	p.wait("until you press ctrl+c")
	if out, code := w.started("", "web", "link"); code != 0 || !strings.Contains(out, "#code=") {
		t.Errorf("onlybash web link: exit code %d\n%s", code, out)
	}
	p.keys("C-c")
	p.ended("0")
	w.command("stop")
	w.nothingRuns()
}

// slashLeftOut are the slash commands that are not opened, and why.
var slashLeftOut = map[string]string{
	"/exit": "ends the program: the other tests leave with it", "/quit": "is /exit",
	"/stop": "ends the program", "/background": "ends the program", "/restart": "starts another program in its place",
	"/restart-daemon": "ends the daemon under the test",
	"/login":          "signs in at the website", "/logout": "signs out there",
	"/compact": "costs a model request", "/recap": "costs a model request", "/init": "costs a model request", "/debug": "costs a model request", "/statusline": "costs a model request",
	"/fork": "costs a model request", "/btw": "costs a model request", "/subtask": "costs a model request", "/goal-max": "costs model requests",
}

func TestEverySlashCommandOpens(t *testing.T) {
	t.Parallel()
	for _, size := range sizes {
		t.Run(strconv.Itoa(size[0]), func(t *testing.T) {
			t.Parallel()
			w := newWalk(t)
			w.closedOff()
			p := w.open(100)
			p.wait(ready)
			commands := p.slashCommands()
			t.Logf("%d slash commands: %s", len(commands), strings.Join(commands, " "))
			for name := range slashLeftOut {
				if !slices.Contains(commands, name) {
					t.Errorf("slashLeftOut has %q, which is no command", name)
				}
			}
			p.size(size[0], size[1])
			p.say("hello")
			p.wait("You said: hello", ready)
			start := time.Now()
			// These two leave the conversation, and the others are to see one.
			last := func(name string) bool { return name == "/branch" || name == "/clear" }
			for _, name := range append(slices.DeleteFunc(slices.Clone(commands), last), "/branch", "/clear") {
				if slashLeftOut[name] == "" {
					p.opensSlash(name)
				}
			}
			t.Logf("%v", time.Since(start).Round(time.Millisecond))
			p.say("/exit ")
			p.ended("0")
			w.command("stop")
			w.nothingRuns()
		})
	}
}

// slashCommands are those that /help lists, in a window that is high enough
// for all.
func (p *terminal) slashCommands() (list []string) {
	p.t.Helper()
	p.size(100, 120)
	p.say("/help ")
	p.wait("Shortcuts")
	p.keys("Right")
	p.wait("/model")
	for _, m := range regexp.MustCompile(`(?m)^[ ❯]+(/[a-z-]+) `).FindAllStringSubmatch(p.settled(), -1) {
		list = append(list, m[1])
	}
	if len(list) < 40 {
		p.fail("/help lists few commands", p.screen())
	}
	p.keys("Escape")
	p.waitGone("Custom commands")
	return list
}

// opensSlash runs a slash command and closes what it opened.
func (p *terminal) opensSlash(name string) {
	p.t.Helper()
	p.say(name + " ") // the space closes the list of commands
	alive := func(screen string) bool {
		if strings.Contains(screen, "[exit ") || crashed.MatchString(screen) {
			p.fail(name+" ended the program", screen)
		}
		return true
	}
	time.Sleep(drawn) // Enter is read
	screen := p.settled()
	alive(screen)
	if misprinted.MatchString(screen) {
		p.t.Errorf("%s shows a text that is put together wrongly:\n%s", name, screen)
	}
	columns, _, _ := strings.Cut(strings.TrimSpace(p.mustTmux("display-message", "-p", "-t", p.name, "#{pane_width}")), " ")
	p.shot("slash" + strings.ReplaceAll(name, "/", "-") + "-" + columns)
	// Esc closes it, twice where it has a page in it. A letter then is in the
	// prompt again.
	for end := time.Now().Add(waitLimit); ; {
		p.keys("Escape")
		time.Sleep(drawn) // an escape and a letter at once are Alt and the letter
		p.keys("Z")
		time.Sleep(drawn)
		screen = p.settled()
		alive(screen)
		if strings.Contains(screen, "❯ Z") {
			p.keys("BSpace")
			p.waitGone("❯ Z")
			return
		}
		if time.Now().After(end) {
			p.fail("esc does not lead back to the prompt from "+name, screen)
		}
	}
}
