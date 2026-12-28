package tui

// What only breaks when features meet (card #472).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
)

func (u *mouser) wheel(text string, button tea.MouseButton) {
	u.Helper()
	x, y := u.at(text)
	u.send(tea.MouseMsg{Action: tea.MouseActionPress, Button: button, X: x, Y: y})
}

// A click on a file above a "!" line takes it into the line. It must not run
// the line, which names a whole folder until then.
func TestClickOnAPathOfAShellLine(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"one.txt", "two.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	u := newMouser(t, 100)
	u.m.opts.Workspace = dir
	u.typed("!rm ./")
	u.m.shellAid.listed(shellPathsMsg{dir: "./", paths: listShellPaths(dir)})
	u.wheel("./one.txt", tea.MouseButtonWheelDown)
	if u.m.shellAid.sel != 1 {
		t.Error("the wheel does not move the list")
	}
	u.press("./two.txt", 1)
	if !u.m.shellMode || u.m.shellRunning || u.m.input.Value() != "rm ./two.txt " {
		t.Errorf("shell mode %v, runs %v, line %q", u.m.shellMode, u.m.shellRunning, u.m.input.Value())
	}
}

func TestMouseInTheListOfPrompts(t *testing.T) {
	u := newMouser(t, 100)
	u.m.inputHistory = []string{"the first", "the second", "the third"}
	u.key(tea.KeyMsg{Type: tea.KeyCtrlR})
	u.wheel("the second", tea.MouseButtonWheelDown)
	if u.m.histSearch == nil || u.m.histSearch.sel != 1 {
		t.Fatal("the wheel does not move the list")
	}
	u.press("the first", 1)
	if u.m.histSearch != nil || u.m.input.Value() != "the first" {
		t.Errorf("open %v, prompt %q", u.m.histSearch != nil, u.m.input.Value())
	}
}

// The wheel over a sheet with a text scrolls that text, not what is behind.
func TestWheelOverAText(t *testing.T) {
	u := newMouser(t, 100, strings.Repeat("said before\n", 60))
	u.m.aside.asked = []*sideExchange{{question: "why", answer: strings.Repeat("a line\n\n", 60)}}
	u.m.openSide()
	u.wheel("❯ why", tea.MouseButtonWheelDown)
	if u.m.info.scroll != scrollLines || u.m.scroll != 0 {
		t.Errorf("the answer is at %d, the conversation at %d", u.m.info.scroll, u.m.scroll)
	}
	u.wheel("a line", tea.MouseButtonWheelUp)
	if u.m.info.scroll != 0 {
		t.Errorf("back: %d", u.m.info.scroll)
	}
	u.key(keyRunes("c"))
	if v := stripANSI(u.m.View()); !strings.Contains(v, "Copied the answer") {
		t.Errorf("the sheet does not say that it copied:\n%s", v)
	}
}

// A question that comes while a file is read beside the conversation does not
// take ↓ and Esc from it.
func TestQuestionWhileAFileIsRead(t *testing.T) {
	u := aReader(t, 120, "See `internal/long_one.go:20`.")
	u.follow("internal/long_one", 1)
	allow := q("Go on?", "Bash", false, "Yes", "No")
	allow["kind"] = core.QuestionPermission
	u.m.openQuestions(questionEvent(allow))
	u.m.settleQuestion()
	u.m.View()
	at := u.m.side.file.at
	u.key(kDown)
	if u.m.question == nil || u.m.question.cursor[0] != 0 || u.m.side.file.at != at+1 {
		t.Error("↓ went to the question")
	}
	if v := stripANSI(u.m.View()); !strings.Contains(v, "Press esc to answer") {
		t.Errorf("no word of it:\n%s", v)
	}
	u.key(kEsc)
	if u.m.question == nil || u.m.side.file != nil {
		t.Fatal("Esc did not close the file, or it declined the question")
	}
	if !u.m.questionReady() || !time.Now().Before(u.m.question.pauseEnds) {
		t.Error("the question comes without its pause")
	}

	// A click on it gives it the keys, and answers nothing yet.
	u.click(0, 0)
	u.follow("internal/long_one", 1)
	u.press("2. No", 1)
	if u.m.question == nil || !u.m.questionReady() || u.m.question.cursor[0] != 0 {
		t.Error("the click on the question")
	}
}

// Ctrl+X F says why nothing opens, also where the window is wide enough.
func TestNoFileBesideInThisMode(t *testing.T) {
	u := aReader(t, 120, "See `internal/long_one.go`.")
	ctrlXF := func() string {
		u.m.toast = ""
		u.key(tea.KeyMsg{Type: tea.KeyCtrlX}, keyRunes("f"))
		return u.m.toast
	}
	u.m.opts.RemoteServer = true
	if got := ctrlXF(); !strings.Contains(got, "server's machine") || u.m.side.file != nil {
		t.Errorf("%q", got)
	}
	u.m.opts.RemoteServer, u.m.opts.ScreenReader = false, "env"
	if got := ctrlXF(); !strings.Contains(got, "in this mode") || u.m.side.file != nil {
		t.Errorf("%q", got)
	}
}
