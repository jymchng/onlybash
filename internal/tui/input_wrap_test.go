package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func TestWrapInputLongValue(t *testing.T) {
	t.Parallel()
	val := strings.Repeat("abcdefghij", 6) // 60 cells
	// usable = textinput's Width (value cells per row, prompt outside it).
	rows, _ := wrapInput(val, len(val), "❯ ", 36, true, true, newStyles(true))
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2: %q", len(rows), rows)
	}
	// Row 0 = prompt (2) + 36; row 1 = 2 (frame indent) + 24.
	if lipgloss.Width(rows[0]) > 38 {
		t.Fatalf("row 0 too wide (%d): %q", lipgloss.Width(rows[0]), rows[0])
	}
}

func TestWrapInputEveryRowFitsWidth(t *testing.T) {
	t.Parallel()
	// Wide (CJK) chars and emoji as well as ASCII: no row may exceed the
	// usable width, and no character is dropped (spaces included).
	for _, val := range []string{
		strings.Repeat("abcdefghij", 10),
		strings.Repeat("日本語テキスト", 8),
		strings.Repeat("hi ", 40),
		"a" + strings.Repeat("é", 5) + strings.Repeat("z", 100),
		strings.Repeat("a", 18) + " b",
		"  " + strings.Repeat("x", 25),
	} {
		for _, w := range []int{18, 26, 36, 56} {
			rows, _ := wrapInput(val, len([]rune(val)), "❯ ", w, true, true, newStyles(true))
			for i, r := range rows {
				limit := w
				if i == 0 {
					limit += 2 // the prompt glyph "❯ " sits outside the usable width
				}
				if lipgloss.Width(r) > limit {
					t.Fatalf("width %d val %q row %d overflows (%d > %d): %q", w, val[:min(12, len(val))], i, lipgloss.Width(r), limit, r)
				}
			}
			got := rows[0]
			if strings.HasPrefix(got, "❯ ") {
				got = got[len("❯ "):]
			}
			all := got + strings.Join(rows[1:], "")
			if all != val {
				t.Fatalf("width %d: text lost/altered:\n got %q\nwant %q", w, all, val)
			}
		}
	}
}

func TestWrapInputSpaceAtRowEndKept(t *testing.T) {
	t.Parallel()
	// A space that would land past the row is kept (never dropped), and the
	// cursor maps onto the cell it occupies.
	val := strings.Repeat("a", 18) + " b"
	rows, row, col := wrapWithCursor(val, 18, 18) // cursor on the space
	if strings.Join(rows, "") != val {
		t.Fatalf("space dropped: rows=%q", rows)
	}
	if row != 1 || col != 0 {
		t.Fatalf("cursor on the wrapped space at (%d,%d), want (1,0)", row, col)
	}
	r, row, c := wrapWithCursor(val, 0, 18)
	if strings.Join(r, "") != val || row != 0 || c != 0 {
		t.Fatalf("cursor at start: (%d,%d) rows=%q", row, c, r)
	}
	// Leading spaces are preserved too.
	val2 := "  " + strings.Repeat("x", 25)
	r2, _, _ := wrapWithCursor(val2, 0, 18)
	if strings.Join(r2, "") != val2 {
		t.Fatalf("leading spaces lost: %q", r2)
	}
}

func TestTypingLongPromptWrapsInView(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m = update(t, m, tea.WindowSizeMsg{Width: 40, Height: 20})
	m.input.SetValue(strings.Repeat("abcdefghij", 6))
	lines := strings.Split(stripANSI(m.View()), "\n")
	first := -1
	for i, l := range lines {
		if strings.HasPrefix(l, "❯ abcdefghij") {
			first = i
		}
	}
	if first < 0 {
		t.Fatalf("prompt row missing:\n%s", strings.Join(lines, "\n"))
	}
	next := first + 1
	if next >= len(lines) || !strings.HasPrefix(lines[next], "  ") || !strings.Contains(lines[next], "ij") {
		t.Fatalf("continuation row missing after %q", lines[first])
	}
	for _, l := range lines {
		if lipgloss.Width(l) > 40 {
			t.Fatalf("line overflows width %d: %q", 40, l)
		}
	}
}

func TestTypingOverWidthWrapsNotClips(t *testing.T) {
	t.Parallel()
	// Width 20: value cells per row = 16, prompt 2 => 18 used; 17 chars must
	// wrap (not scroll/clip inside textinput's narrower viewport).
	m := newModel(plainOpts())
	m = update(t, m, tea.WindowSizeMsg{Width: 20, Height: 20})
	m.input.SetValue(strings.Repeat("x", 17))
	lines := strings.Split(stripANSI(m.View()), "\n")
	count := 0
	for _, l := range lines {
		if strings.Contains(l, "x") {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("17 chars at width 20 should span 2 rows, got %d:\n%s", count, strings.Join(lines, "\n"))
	}
	// No input line exceeds the width and no x is clipped.
	xs := 0
	for _, l := range lines {
		if strings.HasPrefix(l, "❯ ") {
			if lipgloss.Width(l) > 20 {
				t.Fatalf("input row overflows: %q", l)
			}
			xs += strings.Count(l, "x")
		}
	}
	if xs != 16 {
		t.Fatalf("row 0 shows %d x, want 16 (one clipped?)", xs)
	}
}

func TestViewHeightBoundedWithLongInput(t *testing.T) {
	t.Parallel()
	for _, running := range []bool{false, true} {
		for _, tc := range [][2]int{{20, 10}, {40, 12}, {80, 24}} {
			w, h := tc[0], tc[1]
			m := newModel(plainOpts())
			m = update(t, m, tea.WindowSizeMsg{Width: w, Height: h})
			if running {
				m.running = true
				m.started = m.launched
			}
			m.input.SetValue(strings.Repeat("a", w*4))
			lines := strings.Split(strings.TrimRight(stripANSI(m.View()), "\n"), "\n")
			if len(lines) > h {
				t.Fatalf("running=%v %dx%d: view has %d lines", running, w, h, len(lines))
			}
			// The input rows themselves stay within the width (the tip
			// line's width is unrelated and pre-existing).
			for _, l := range lines {
				if strings.Contains(l, "aaaa") && lipgloss.Width(l) > w {
					t.Fatalf("running=%v %dx%d: input row overflows (%d): %q", running, w, h, lipgloss.Width(l), l)
				}
			}
		}
	}
}

func TestCursorLandsOnWrappedRow(t *testing.T) {
	// Cursor after rune 42 (row 2, inside the second row of a 38-wide usable area).
	val := strings.Repeat("abcdefghij", 6)
	rows, row, col := wrapWithCursor(val, 42, 38)
	if row != 1 || col != 42-38 {
		t.Fatalf("cursor at (%d,%d), want (1,%d); rows=%q", row, col, 42-38, rows)
	}
	// Cursor at the end of a full first row wraps to the start of row two.
	rows, row, col = wrapWithCursor(strings.Repeat("a", 38), 38, 38)
	if len(rows) != 2 || row != 1 || col != 0 {
		t.Fatalf("end-of-row cursor at (%d,%d) rows=%d, want (1,0) 2 rows", row, col, len(rows))
	}
}

// The height cap counts the todo checklist and stacked paste rows too, so the
// view never exceeds the terminal height with a long input.
func TestViewHeightBoundedWithTodoAndPaste(t *testing.T) {
	t.Parallel()
	// The wrapped long input must not make the view taller than the same
	// state with a one-line input (the window keeps at least one row).
	for _, tc := range [][2]int{{20, 10}, {40, 12}, {80, 24}} {
		w, h := tc[0], tc[1]
		viewLines := func(setup func(m *model), text string) int {
			m := newModel(plainOpts())
			m = update(t, m, tea.WindowSizeMsg{Width: w, Height: h})
			setup(&m)
			m.input.SetValue(text)
			return len(strings.Split(strings.TrimRight(stripANSI(m.View()), "\n"), "\n"))
		}
		todos := func(m *model) {
			m.running = true
			m.started = m.launched
			m.todos = []todoItem{{Content: "one", Status: "pending"}, {Content: "two", Status: "in_progress", ActiveForm: "Doing two"}}
		}
		if short, long := viewLines(todos, "x"), viewLines(todos, strings.Repeat("a", w*4)); long > max(h, short) {
			t.Fatalf("%dx%d: long input with todos has %d lines, short input %d", w, h, long, short)
		}
		paste := func(m *model) {
			m.pasteHead = []string{"pasted line", "pasted line", "pasted line", "pasted line"}
		}
		if short, long := viewLines(paste, "x"), viewLines(paste, strings.Repeat("a", w*4)); long > max(h, short) {
			t.Fatalf("%dx%d: long input with pasteHead has %d lines, short input %d", w, h, long, short)
		}
	}
}
