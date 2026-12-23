package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// promptBox is the rows between the two rules around the prompt.
func promptBox(t *testing.T, view string) []string {
	t.Helper()
	var rules []int
	lines := strings.Split(stripANSI(view), "\n")
	for i, l := range lines {
		if len(l) > 0 && strings.Trim(l, "─") == "" {
			rules = append(rules, i)
		}
	}
	if len(rules) < 2 {
		t.Fatalf("no prompt box in:\n%s", strings.Join(lines, "\n"))
	}
	return lines[rules[len(rules)-2]+1 : rules[len(rules)-1]]
}

// Every line of a prompt wraps at the window's width, whichever is edited,
// and no text is lost.
func TestEveryPromptLineWraps(t *testing.T) {
	t.Parallel()
	lines := []string{
		"The first line has words enough to wrap in every window that this test tries, and then some more of them to be sure.",
		"日本語のとても長い行です。" + strings.Repeat("これは折り返されるべきです。", 8),
		"",
		"\tif a tab opens the line {" + strings.Repeat(" 👩‍👩‍👧 family", 14) + " }",
		strings.Repeat("unbroken", 20),
		"short",
	}
	want := strings.ReplaceAll(strings.Join(lines, ""), "\t", " ")
	for _, mode := range []string{"", "vim", "selecting"} {
		for _, width := range []int{20, 21, 37, 60, 100, 200} {
			o := plainOpts()
			o.Plain = false
			m := update(t, newModel(o), tea.WindowSizeMsg{Width: width, Height: 200})
			m.setComposed(strings.Join(lines, "\n"))
			if mode != "" {
				m.setEditorMode("vim")
				m = keys(t, m, tea.KeyEsc)
			}
			if mode == "selecting" {
				m = typed(t, m, "V")
			}
			for edited := len(lines) - 1; edited >= 0; edited-- {
				name := fmt.Sprintf("mode %q, width %d, line %d", mode, width, edited)
				rows := promptBox(t, m.View())
				var got strings.Builder
				for i, row := range rows {
					if w := lipgloss.Width(row); w > width {
						t.Fatalf("%s: a row of %d columns: %q", name, w, row)
					}
					lead := "  "
					if i == 0 {
						lead = "❯ "
					}
					text, ok := strings.CutPrefix(row, lead)
					if !ok {
						t.Fatalf("%s: row %d does not begin with %q: %q", name, i, lead, row)
					}
					got.WriteString(text)
				}
				// The cursor behind a line, and an empty line that is
				// selected, show as a space.
				if a, b := strings.ReplaceAll(got.String(), " ", ""), strings.ReplaceAll(want, " ", ""); a != b {
					t.Fatalf("%s: the prompt shows\n%s\nwant\n%s", name, strings.Join(rows, "\n"), want)
				}
				if mode == "" {
					m = keys(t, m, tea.KeyUp)
				} else {
					m = typed(t, m, "k")
				}
			}
		}
	}
}

// A prompt taller than the window shows the part with the cursor, and the
// view stays within the window.
func TestTallPromptKeepsTheCursorInView(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{20, 12}, {60, 16}, {100, 30}} {
		o := plainOpts()
		o.Plain = false // the rules are lines then
		m := update(t, newModel(o), tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		var lines []string
		for i := range 40 {
			lines = append(lines, fmt.Sprintf("<%d> %s", i, strings.Repeat("word ", 30)))
		}
		m.setComposed(strings.Join(lines, "\n"))
		m = keys(t, m, tea.KeyHome)
		for i := 39; i >= 0; i-- {
			view := m.View()
			if n := len(strings.Split(strings.TrimRight(view, "\n"), "\n")); n > size[1] {
				t.Fatalf("%v, line %d: %d rows", size, i, n)
			}
			box := promptBox(t, view)
			if !strings.Contains(strings.Join(box, "\n"), fmt.Sprintf("<%d>", i)) {
				t.Fatalf("%v: line %d is edited and not shown:\n%s", size, i, strings.Join(box, "\n"))
			}
			if glyph := strings.HasPrefix(box[0], "❯ "); glyph != strings.Contains(box[0], "<0>") {
				t.Fatalf("%v, line %d: the glyph belongs to the first line only: %q", size, i, box[0])
			}
			m = keys(t, m, tea.KeyUp)
		}
	}
}

// Only the lines near the cursor are wrapped, however many there are.
func TestPromptRowsWorkDoesNotGrow(t *testing.T) {
	work := func(lines int) float64 {
		m := update(t, newModel(plainOpts()), tea.WindowSizeMsg{Width: 60, Height: 30})
		m.setComposed(strings.Repeat(strings.Repeat("word ", 30)+"\n", lines))
		for range lines / 2 {
			m.rowUp()
		}
		return testing.AllocsPerRun(10, func() { m.promptRows([]string{"x"}, 0, "❯ ", 25) })
	}
	if small, large := work(100), work(4000); large > small*1.1 {
		t.Errorf("%v allocations with 100 lines, %v with 4,000", small, large)
	}
}
