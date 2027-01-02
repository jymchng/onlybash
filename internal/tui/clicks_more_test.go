package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
)

// Paths in a call are links, as those in an answer (card #472).
func TestPathsInCalls(t *testing.T) {
	u := aReader(t, 140, "")
	u.m.history = nil
	call := func(id, name, command, preview string) {
		u.m.startToolRow(id, name, command, preview)
		u.m.endToolRow(id, "  ⎿  ok\n", false)
	}
	call("1", "bash", "", "sed -n '40,50p' internal/long_one.go > none.txt && cat ./sub/here.txt")
	u.m.history = append(u.m.history, "words\n")
	call("2", "read", "", "sub/here.txt")
	u.m.history = append(u.m.history, "words\n")
	call("3", "bash", "", "ls")
	call("4", "bash", "", "wc Makefile internal/long_one.go:9")
	var got []string
	for _, p := range strings.Split(u.m.View(), "\x1b[4m")[1:] {
		text, _, _ := strings.Cut(p, "\x1b[24m")
		got = append(got, stripANSI(text))
	}
	if want := "internal/long_one.go|./sub/here.txt|sub/here.txt|internal/long_one.go:9"; strings.Join(got, "|") != want {
		t.Errorf("underlined %q, want %q", strings.Join(got, "|"), want)
	}
	u.follow("internal/long_one.go > ", 3)
	if f := u.m.side.file; f == nil || f.name != "internal/long_one.go" {
		t.Fatalf("not opened: %+v", f)
	}
	u.key(kEsc)
	if got := stripANSI(linkedCall(&Options{}, "read", "a/b.go")); got != "● Read(a/b.go)\n" {
		t.Errorf("%q", got)
	}
	// What was cut may be the start of another name.
	if got := dimPaths(newStyles(false), "cat src/ab.c…"); strings.Contains(got, mdPathPen) {
		t.Errorf("a cut name: %q", got)
	}
}

func TestClickOnSliders(t *testing.T) {
	u := newMouser(t, 100)
	t.Setenv("ONLYBASH_AUTOCOMPACT_TOKENS", "")
	u.m.openAutocompactSheet()
	u.press("300k", 1)
	if s := u.m.autocompact; s == nil || s.sel != 3 {
		t.Fatalf("/autocompact: %+v", s)
	}
	x, y := u.at("700k") // the line above the names
	u.click(x+1, y-1)
	if s := u.m.autocompact; s == nil || s.sel != 7 {
		t.Fatalf("on the line: %+v", s)
	}
	u.key(kEsc)

	u.m.info = &infoSheet{tabs: []string{"Effort"}, effort: &effortSlider{levels: config.EffortLevels, takenAs: config.EffortLevels, sel: 1, withUltracode: true}}
	v := u.m.info.effort
	u.press("low", 1)
	if v.sel != 0 || v.ultra {
		t.Errorf("low: %+v", v)
	}
	x, y = u.at("high")
	u.click(x+1, y-1)
	if v.sel != 2 || v.ultra {
		t.Errorf("above high: %+v", v)
	}
	u.press("Ultracode", 2)
	if !v.ultra || v.sel != 2 {
		t.Errorf("the switch: %+v", v)
	}
	if u.m.info == nil {
		t.Error("a click saved it")
	}
}

func TestMouseInTheHub(t *testing.T) {
	u := newMouser(t, 100)
	u.m.opts.Client, u.m.opts.Opening = client.New("http://127.0.0.1:1"), func(context.Context, *client.Client, string, *OwnFlags) (string, error) { return "", nil }
	row := func(id string, state core.TaskState) hubSession {
		return hubSession{SessionID: id, TaskID: "t_" + id, Name: "agent-" + id, State: state, Started: time.Now()}
	}
	open := func() {
		u.m.overlay = &overlayState{loaded: true, sessions: []hubSession{row("done", core.TaskCompleted), row("busy", core.TaskRunning), row("asks", core.TaskWaitingApproval)}}
		u.m.clicked().chose = time.Time{}
	}
	open()
	u.wheel("agent-busy", tea.MouseButtonWheelDown)
	if u.m.overlay.sel != 1 {
		t.Errorf("the wheel: %d", u.m.overlay.sel)
	}
	u.press("agent-done", 1)
	if !u.m.moving {
		t.Error("not opened")
	}
	u.m.moving = false

	// With a task typed Enter would start it: the click only goes there.
	open()
	u.m.viewKey = ""
	u.m.overlay.input = "a new task"
	u.press("agent-done", 1)
	if o := u.m.overlay; o == nil || o.input != "a new task" || o.sel != 2 {
		t.Errorf("with a task typed: %+v", o)
	}
	open()
	u.m.overlay.replying, u.m.overlay.replyText = true, "yes"
	u.press("agent-done", 1)
	if o := u.m.overlay; o == nil || !o.replying || o.replyText != "yes" || o.sel != 0 {
		t.Errorf("with a reply typed: %+v", o)
	}
}
