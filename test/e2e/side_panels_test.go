//go:build e2e && linux

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// What stands below, beside and in place of the conversation, one after the
// other in one terminal, in its two sizes and one with room beside it: only
// the parts that changed are drawn, so after each the screen must be the one
// that ctrl+l draws from nothing (cards #513 and #528).
func TestPanelsLeaveNothingBehind(t *testing.T) {
	t.Parallel()
	for _, mode := range []struct {
		name, settings string
		args           []string
		ready          string
	}{
		{"plain", "", nil, "plan mode on"},
		{"german", `"interfaceLanguage":"de",`, nil, "Planmodus an"},
		{"screen-reader", "", []string{"--ax-screen-reader"}, "Screen Reader Mode"},
	} {
		t.Run(mode.name, func(t *testing.T) {
			t.Parallel()
			w := newWalk(t)
			if mode.settings != "" {
				w.set(mode.settings)
			}
			for _, size := range [][2]int{{100, 30}, {60, 20}, {130, 30}} {
				p := w.open(size[0], append([]string{"--permission-mode", "plan"}, mode.args...)...)
				p.size(size[0], size[1])
				seen := func(name string, texts ...string) {
					t.Helper()
					p.wait(texts...)
					p.shot(mode.name + "-" + strconv.Itoa(size[0]) + "-" + name)
					if mode.name != "screen-reader" { // which writes lines and draws nothing anew
						p.drawnAnew(name)
					}
				}
				say := func(text string) { // the prompt of a screen reader has another sign
					t.Helper()
					p.sent = append(p.sent, strconv.Quote(text))
					p.mustTmux("send-keys", "-t", p.name, "-l", "--", text)
					p.wait(text)
					p.settled()
					p.keys("Enter")
				}
				panel := "helper-3 slow 600"
				if mode.name == "screen-reader" {
					panel = "helper-3"
				}
				p.wait(mode.ready)
				p.settled()
				say("hello")
				seen("start", "You said: hello")
				say("ask: Which colour is it?")
				seen("question", "Which colour is it?", "Blue")
				time.Sleep(time.Second) // keys right behind a question are not its answer
				if mode.name == "screen-reader" {
					p.keys("2")
				} else {
					p.keys("Down")
				}
				p.settled()
				seen("question-second", "Blue")
				p.keys("Enter")
				seen("answered", "You chose blue.")
				say("plan: read the file again and change it")
				seen("plan-question", "4.")
				time.Sleep(time.Second)
				p.keys("Escape")
				p.settled()
				say("/plan open")
				seen("plan", "5 - read the file again") // its fifth line: the prompt has the words too
				p.keys("Down")
				p.settled()
				seen("plan-second-line", "read the file again")
				p.keys("Escape")
				p.settled()
				say("agents 3")
				seen("agents-work", panel)
				p.keys("Down")
				p.settled()
				seen("agents-panel", panel)
				p.keys("Escape")
				p.settled()
				seen("back")
				p.keys("C-c")
				p.keys("C-c")
				p.wait("[exit ")
			}
		})
	}
}

var seconds = regexp.MustCompile(` *\d+s\s*$`)

// drawnAnew compares the screen with the same one drawn from nothing.
func (p *terminal) drawnAnew(name string) {
	p.t.Helper()
	still := func(s string) string { // without clocks, marks that turn, and the keys of a panel, which ctrl+l leaves
		var rows []string
		for row := range strings.Lines(s) {
			row = seconds.ReplaceAllString(row, "")
			if !strings.ContainsAny(row, "↑✻✽✶✳✢·⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏○●◐◓◑◒") {
				rows = append(rows, strings.TrimRight(row, " \n"))
			}
		}
		return strings.Join(rows, "\n")
	}
	rest := func() string {
		last, since := still(p.screen()), time.Now()
		p.until("the screen never came to rest", func(screen string) bool {
			if now := still(screen); now != last {
				last, since = now, time.Now()
			}
			return time.Since(since) > 3*drawn
		})
		return last
	}
	p.waitGone(passing)
	was := rest()
	p.keys("C-l")
	if now := rest(); now != was {
		p.t.Errorf("%s, before ctrl+l:\n%s\nand after it:\n%s", name, was, now)
	}
}

// set puts more into the settings of the walk.
func (w *walk) set(more string) {
	w.t.Helper()
	file := filepath.Join(w.dir, "home", ".onlybash", "settings.json")
	b, _ := os.ReadFile(file)
	w.write(file, strings.Replace(string(b), "{", "{"+more, 1))
}
