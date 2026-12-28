package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

const eightColumns = `Here it is:

| City | January | February | March | April | May | June | July |
|---|---|---|---|---|---|---|---|
| Berlin | first of all | second to none | third in line | fourth estate | fifth element | sixth sense | seventh heaven |
| 東京都 | ichi ichi ichi | ni ni ni ni ni | san san san san | shi shi shi shi | go go go go go | roku roku roku | shichi shichi |

And **more** text.`

func tableModel(t *testing.T, text string, width int) *model {
	t.Helper()
	prev := lipgloss.ColorProfile()
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })
	lipgloss.SetColorProfile(termenv.ANSI256)
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	o := plainOpts()
	o.Plain = false
	m := newModel(o)
	m.styles, m.plain = newStyles(false), false // the output is no terminal
	m.width, m.height = width, 40
	m.history = []string{RenderAssistant(&m.opts, text, flowWidth)}
	return &m
}

func (m *model) screenRows() []string {
	return strings.Split(strings.TrimRight(m.bodyView(m.viewportHeight(), ""), "\n"), "\n")
}

func rowWith(t *testing.T, rows []string, text string) int {
	t.Helper()
	for i, r := range rows {
		if strings.Contains(stripANSI(r), text) {
			return i
		}
	}
	t.Fatalf("no %q in\n%s", text, stripANSI(strings.Join(rows, "\n")))
	return 0
}

// Card #488: a table of eight columns in a window of 60 keeps its width. The
// first column stays, the mouse moves the others, and a sign at the edge says
// that there is more.
func TestWideTableGoesSideways(t *testing.T) {
	m := tableModel(t, eightColumns, 60)
	rows := m.screenRows()
	for _, r := range rows {
		if w := lipgloss.Width(r); w > 60 {
			t.Errorf("%d columns: %q", w, stripANSI(r))
		}
		if strings.Contains(r, slideOpen) {
			t.Errorf("the mark reaches the terminal: %q", r)
		}
	}
	y := rowWith(t, rows, "Berlin")
	if s := stripANSI(rows[y]); !strings.Contains(s, "│ Berlin │ first of all") || !strings.HasSuffix(s, "›") || strings.Contains(s, "‹") {
		t.Errorf("at first: %q", s)
	}
	turn := func(button tea.MouseButton, shift bool, y int) {
		m.handleMouse(tea.MouseMsg{X: 20, Y: y, Action: tea.MouseActionPress, Button: button, Shift: shift})
	}
	turn(tea.MouseButtonWheelDown, true, y)
	turn(tea.MouseButtonWheelRight, false, y+1)
	rows = m.screenRows()
	if s := stripANSI(rows[y]); !strings.HasPrefix(s, "  │ Berlin │‹") || !strings.HasSuffix(s, "›") || strings.Contains(s, "first of") {
		t.Errorf("after two turns: %q", s)
	}
	for range 40 {
		turn(tea.MouseButtonWheelRight, false, y)
	}
	rows = m.screenRows()
	for _, city := range []string{"Berlin", "東京都"} {
		if s := stripANSI(rows[rowWith(t, rows, city)]); !strings.HasSuffix(s, "│") || lipgloss.Width(s) != 60 {
			t.Errorf("at the end, %d columns: %q", lipgloss.Width(s), s)
		}
	}
	if s := stripANSI(rows[y]); !strings.HasSuffix(s, "seventh heaven │") {
		t.Errorf("the last column: %q", s)
	}
	turn(tea.MouseButtonWheelUp, true, y)
	if s := stripANSI(m.screenRows()[y]); !strings.HasSuffix(s, "›") {
		t.Errorf("back: %q", s)
	}
	if turn(tea.MouseButtonWheelRight, false, rowWith(t, rows, "more")); m.scroll != 0 {
		t.Error("beside the table it scrolls")
	}
	// A wider window has room for it.
	m.width = 200
	if s := stripANSI(strings.Join(m.screenRows(), "\n")); strings.ContainsAny(s, "‹›") || !strings.Contains(s, "seventh heaven") {
		t.Errorf("in 200 columns:\n%s", s)
	}
}

// Marking takes the whole cells, also what is not on the screen, and a mark
// that starts in what moved is where the mouse is.
func TestWideTableCopy(t *testing.T) {
	m := tableModel(t, eightColumns, 60)
	y := rowWith(t, m.screenRows(), "Berlin")
	for range 40 {
		m.handleMouse(tea.MouseMsg{X: 20, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelRight})
	}
	x := lipgloss.Width(strings.SplitN(stripANSI(m.screenRows()[y]), "seventh", 2)[0]) + 1
	for range 2 {
		m.handleMouse(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
		m.sel.dragging = false
	}
	if got := m.selectedText(); got != "seventh" {
		t.Errorf("a double click marks %q", got)
	}
	if s := m.screenRows()[y]; !strings.Contains(s, "\x1b[7mseventh") {
		t.Errorf("not shown as marked: %q", s)
	}
	m.handleMouse(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	if got := m.selectedText(); !strings.Contains(got, "Berlin") || !strings.Contains(got, "first of all") || !strings.Contains(got, "seventh heaven") {
		t.Errorf("the line is %q", got)
	}
}

// Who has no mouse, a screen reader or the variable has the cells wrapped, as
// before; so has the transcript view, and a table that fits with 12 columns.
func TestTablesThatFit(t *testing.T) {
	fits := func(name string, m *model) {
		t.Helper()
		if s := stripANSI(strings.Join(m.screenRows(), "\n")); strings.ContainsAny(s, "‹›") || !strings.Contains(s, "heaven") {
			t.Errorf("%s:\n%s", name, s)
		}
	}
	for name, value := range map[string]string{"ONLYBASH_HORIZONTAL_SCROLL": "0", "ONLYBASH_DISABLE_MOUSE": "1"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, value)
			fits(name, tableModel(t, eightColumns, 60))
		})
	}
	m := tableModel(t, eightColumns, 60)
	m.opts.ScreenReader = "flag"
	if m.slides() {
		t.Error("with a screen reader")
	}
	fits("enough room", tableModel(t, "| a | b | c |\n|---|---|---|\n| one long cell of many words | two long cell of many words | heaven and more words |", 60))
	fits("two columns", tableModel(t, "| a | b |\n|---|---|\n| "+strings.Repeat("x", 70)+" | heaven |", 60))
}

// While an answer comes, the table begins to slide as soon as it must, with
// the same lines as at once.
func TestWideTableStreams(t *testing.T) {
	var grown, whole mdLayout
	st := newStyles(false)
	var got []string
	for i := range eightColumns {
		got = grown.appendTo(nil, eightColumns[:i], 58|slideBit, "● ", st, false, true)
	}
	got = grown.appendTo(nil, eightColumns, 58|slideBit, "● ", st, false, false)
	want := whole.appendTo(nil, eightColumns, 58|slideBit, "● ", st, false, false)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("in pieces:\n%s\nat once:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
