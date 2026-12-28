package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// runBig runs what cmd leads to and gives how many big entries were laid out.
func runBig(t *testing.T, m model, cmd tea.Cmd) (model, int) {
	t.Helper()
	big, cmds := 0, []tea.Cmd{cmd}
	for len(cmds) > 0 {
		c := cmds[0]
		cmds = cmds[1:]
		if c == nil {
			continue
		}
		msg := c()
		switch msg := msg.(type) {
		case tea.BatchMsg:
			cmds = append(cmds, msg...)
			continue
		case bigLaidMsg:
			big++
		case reflowMsg:
		default:
			continue
		}
		next, c := m.Update(msg)
		m = next.(model)
		cmds = append(cmds, c)
	}
	return m, big
}

// A new size does not wait for an entry of hundreds of kilobytes: it is laid
// out beside the program, once for many sizes, and then looks as if the
// window had always had that size (card #480).
func TestBigEntryIsLaidOutBesideTheProgram(t *testing.T) {
	o := styledOpts()
	entry := RenderAssistant(&o, strings.Repeat("Some `code` and **bold** words that a narrow window has to wrap, and more.\n", 5000), flowWidth)
	at := func(w int) model {
		m := sized(newModel(o), tea.WindowSizeMsg{Width: w, Height: 30})
		m.history = append(m.history, "a first entry\n", entry, "a last entry\n")
		_ = m.View()
		return m
	}
	for _, scroll := range []int{0, 2000} {
		m := at(120)
		m.scroll = scroll
		laid := m.rc.laid
		next, first := m.Update(tea.WindowSizeMsg{Width: 60, Height: 30})
		m = next.(model)
		if m.rc.entries[len(m.rc.entries)-2].width != 120 || m.rc.laid != laid {
			t.Fatal("the resize laid the big entry out itself")
		}
		if rows := strings.Count(m.View(), "\n") + 1; rows > 30 {
			t.Fatalf("%d rows in a window of 30", rows)
		}
		for w := 61; w <= 70; w++ {
			next, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: 30})
			if m = next.(model); m.layoutBig() != nil {
				t.Fatal("a second layout was started beside the first")
			}
		}
		// The first came back for a width that is no longer wanted.
		m, n := runBig(t, m, first)
		if n != 2 {
			t.Errorf("%d layouts for eleven sizes, want 2", n)
		}
		if want := at(70); scroll == 0 && m.View() != want.View() {
			t.Errorf("after the layout:\n%s\nwant:\n%s", m.View(), want.View())
		} else if len(m.displayLines()) != len(want.displayLines()) {
			t.Errorf("%d lines, want %d", len(m.displayLines()), len(want.displayLines()))
		}
		if scroll > 0 && m.scroll <= 0 {
			t.Error("the view left its place")
		}
	}
}

// A space with an accent is something to see: found by FuzzLayout.
func TestSpaceWithAnAccentStays(t *testing.T) {
	for _, text := range []string{"00000000 \u0301000", "00000000000 \u0301000", "0000 000 \u0301 000 \u0301"} {
		out := layoutText(text, 11)
		if n := strings.Count(out, " \u0301"); n != strings.Count(text, "\u0301") {
			t.Errorf("%q became %q", text, out)
		}
		for _, row := range strings.Split(out, "\n") {
			if w := textWidth(row); w > 11 {
				t.Errorf("%d cells of 11: %q", w, row)
			}
		}
	}
}
