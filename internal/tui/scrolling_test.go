package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func screenRows(u *mouser) []string { return strings.Split(ansi.Strip(u.m.View()), "\n") }

func fiveAnswers(t *testing.T, width int) *mouser {
	var history []string
	for i := range 5 {
		history = append(history, RenderUserTurn(&Options{}, fmt.Sprintf("prompt %d, which is a little longer than others", i)), anAnswer(strings.Repeat(fmt.Sprintf("answer %d\n\n", i), 15)))
	}
	u := newMouser(t, width, history...)
	return u
}

func TestScrollKeys(t *testing.T) {
	for _, vim := range []bool{false, true} {
		u := fiveAnswers(t, 100)
		if vim {
			u.m.setEditorMode("vim")
			u.send(kEsc)
		}
		half, most := u.m.viewportHeight()/2, u.m.maxScroll()
		for _, step := range []struct {
			key  tea.KeyType
			want int
		}{{tea.KeyPgUp, half}, {tea.KeyPgUp, 2 * half}, {tea.KeyPgDown, half}, {tea.KeyCtrlHome, most}, {tea.KeyPgDown, most - half}, {tea.KeyCtrlEnd, 0},
			{tea.KeyCtrlPgUp, u.m.viewportHeight() - 2}, {tea.KeyCtrlPgDown, 0}, {tea.KeyCtrlShiftUp, 1}, {tea.KeyCtrlShiftDown, 0}} {
			if u.send(tea.KeyMsg{Type: step.key}); u.m.scroll != step.want {
				t.Fatalf("vim %v, %s: %d lines up, want %d", vim, tea.KeyMsg{Type: step.key}, u.m.scroll, step.want)
			}
		}
	}
	// A question leaves them alone.
	m := waitingModel()
	m.history = []string{strings.Repeat("a line\n", 200)}
	m = arriving(t, m, "tsk_1")
	_ = m.View()
	if m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyCtrlHome}); m.scroll != m.maxScroll() || m.question == nil {
		t.Fatalf("with a question ctrl+home goes %d lines up", m.scroll)
	}
	if m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyCtrlEnd}); m.scroll != 0 || m.question == nil {
		t.Fatalf("with a question ctrl+end stays %d lines up", m.scroll)
	}
}

func TestScrollActionsCanBeBound(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	if err := os.WriteFile(filepath.Join(os.Getenv("ONLYBASH_HOME"), "keybindings.json"), []byte(`{"bindings":[{"context":"Scroll","bindings":{
		"alt+t":"scroll:top","alt+e":"scroll:bottom","alt+f":"scroll:fullPageUp","alt+g":"scroll:fullPageDown","alt+u":"scroll:lineUp","alt+n":"scroll:lineDown"}}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if not := KeybindingProblems(); len(not) != 0 {
		t.Fatalf("without effect: %q", not)
	}
	f, err := readKeybindings()
	if err != nil {
		t.Fatal(err)
	}
	u := fiveAnswers(t, 100)
	u.m.keymap = f.keys
	for _, step := range []struct {
		key  string
		want int
	}{{"t", u.m.maxScroll()}, {"e", 0}, {"u", 1}, {"n", 0}, {"f", u.m.viewportHeight() - 2}, {"g", 0}} {
		if u.send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(step.key), Alt: true}); u.m.scroll != step.want {
			t.Fatalf("alt+%s: %d lines up, want %d", step.key, u.m.scroll, step.want)
		}
	}
	u.m.scroll = 20
	if rows := strings.Join(screenRows(u), "\n"); !strings.Contains(rows, "alt+e to follow") {
		t.Errorf("the last row does not name the key:\n%s", rows)
	}
}

// Scrolled up, the first row says whose answer this is, and a click goes to
// that prompt.
func TestPromptAboveTheView(t *testing.T) {
	for _, width := range []int{100, 40} {
		u := fiveAnswers(t, width)
		if row := screenRows(u)[0]; strings.Contains(row, "prompt") {
			t.Fatalf("at the end: %q", row)
		}
		for u.m.scroll < u.m.maxScroll() {
			u.send(tea.KeyMsg{Type: tea.KeyCtrlShiftUp})
			u.send(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp})
			u.m.View()
			lines := u.m.displayLines()
			start, _ := viewRange(len(lines), u.m.viewportHeight(), u.m.scroll)
			want := ""
			for _, l := range lines[:start] {
				if l = stripANSI(l); strings.HasPrefix(l, "❯ ") {
					want = strings.TrimSpace(l)
				}
			}
			row := strings.TrimSpace(screenRows(u)[0])
			if want != "" && row != want {
				t.Fatalf("width %d, %d up: the first row is %q, want %q", width, u.m.scroll, row, want)
			}
		}
		u.m.scroll = 5
		u.m.View()
		u.click(3, 0)
		if rows := screenRows(u); !strings.HasPrefix(rows[1], "❯ prompt 4") {
			t.Fatalf("a click goes to %q", rows[1])
		}
		if u.marked() != "" || u.copied != "" {
			t.Error("it marks something too")
		}
	}
}

func TestNewMessagesAreCounted(t *testing.T) {
	u := fiveAnswers(t, 100)
	last := func() string { rows := screenRows(u); return rows[u.m.viewportHeight()-1] }
	add := func(text string) {
		u.send(bgMsg(func(m *model) tea.Cmd { m.history = append(m.history, text); return nil }))
	}
	u.send(tea.KeyMsg{Type: tea.KeyPgUp})
	if l := last(); !strings.Contains(l, "more lines below · ctrl+end to follow") {
		t.Fatalf("%q", l)
	}
	add(anAnswer("one\n\nmore of it"))
	if l := last(); !strings.Contains(l, "↓ 1 new message · ctrl+end to follow") {
		t.Fatalf("%q", l)
	}
	add(anAnswer("two"))
	add(RenderCost(&Options{}, "Brewed", 5e9, 10, 0, 0, 0, 0))
	add(anAnswer("three"))
	if l := last(); !strings.Contains(l, "3 new messages") {
		t.Fatalf("%q", l)
	}
	u.click(5, u.m.viewportHeight()-1)
	if u.m.scroll != 0 {
		t.Fatalf("a click leaves the view %d lines up", u.m.scroll)
	}
	if u.send(tea.KeyMsg{Type: tea.KeyPgUp}); strings.Contains(last(), "new message") {
		t.Errorf("seen, and still counted: %q", last())
	}
}
