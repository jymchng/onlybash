package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

const codePrompt = "Why does this fail?\n\ndef total(rows):\n    count = 0\n    for row in rows:\n        count += row[\"n\"]   # each\n    return count\n\n- first\n  - under it\n\t- a tab before it"

// The lines of a prompt stand as they were typed: in the conversation, in one
// that was resumed, in the transcript and when copied (card #471).
func TestPromptKeepsItsIndentation(t *testing.T) {
	prev := lipgloss.ColorProfile()
	defer lipgloss.SetColorProfile(prev)
	shown := strings.ReplaceAll(codePrompt, "\t", "    ")
	onScreen := "❯ " + strings.ReplaceAll(shown, "\n", "\n  ")
	entries := []map[string]any{{"role": "user", "content": codePrompt}}
	for _, plain := range []bool{false, true} {
		for _, width := range []int{100, 60} {
			lipgloss.SetColorProfile(termenv.ANSI256)
			o := Options{}
			if plain {
				lipgloss.SetColorProfile(termenv.Ascii)
				o = plainOpts()
			}
			sent := newModel(o)
			sent.addPrompt(codePrompt)
			for name, history := range map[string][]string{
				"sent":    sent.history,
				"resumed": {renderTranscriptEntries(&o, nil, entries, flowWidth)},
			} {
				u := newMouser(t, width, history...)
				view := trimLines(ansi.Strip(u.m.View()))
				if !strings.Contains(view, trimLines(onScreen)) {
					t.Errorf("%s, plain %v, width %d: want\n%s\nin\n%s", name, plain, width, onScreen, view)
					continue
				}
				u.drag("Why", "a tab before it")
				u.want(shown)
			}
		}
	}
}

// A line that does not fit goes on under where its text starts, and is one
// line when copied.
func TestLongPromptLineHangsUnderItsText(t *testing.T) {
	line := "        " + longText
	o := plainOpts()
	m := newModel(o)
	m.addPrompt("Explain:\n" + line)
	u := newMouser(t, 60, m.history...)
	for _, l := range strings.Split(ansi.Strip(u.m.View()), "\n") {
		if strings.Contains(l, "evening") && !strings.HasPrefix(l, strings.Repeat(" ", 10)+"r") && !strings.HasPrefix(l, strings.Repeat(" ", 10)+"t") {
			t.Errorf("the row does not hang under its text: %q", l)
		}
	}
	u.drag("Explain", "sleeps.")
	u.want("Explain:\n" + line)
	// The narrow view of an agent has the same.
	rows := strings.Split(wrapPrompt("a\n    "+longText, 40), "\n")
	if len(rows) < 3 {
		t.Fatalf("not wrapped: %q", rows)
	}
	for _, r := range rows[1:] {
		if !strings.HasPrefix(r, "      ") || ansi.StringWidth(r) > 40 {
			t.Errorf("row %q", r)
		}
	}
}

// What is sent is what stands in the prompt: blank lines and the last line's
// indentation too. Only the space around the whole of it goes.
func TestSentPromptIsWhatWasWritten(t *testing.T) {
	for _, c := range []struct{ paste, want string }{
		{"if x:\n    run()", "if x:\n    run()"},
		{"if x:\n\trun()", "if x:\n    run()"},
		{"one\n\ntwo", "one\n\ntwo"},
		{"\n    a\n    b ", "    a\n    b"},
		{"  one line \n", "one line"},
		{"\n  /compact\n", "/compact"},
		{" \n ", ""},
	} {
		m := newModel(plainOpts())
		m.handlePaste(c.paste)
		if got := m.composedInput(); got != c.want {
			t.Errorf("%q sends %q, want %q", c.paste, got, c.want)
		}
	}
	// To another row and back changes nothing.
	m := newModel(plainOpts())
	m.setComposed("if x {\n\trun()\n}")
	m.rowUp()
	m.rowDown()
	if got := m.composedInput(); got != "if x {\n    run()\n}" {
		t.Errorf("after ↑ and ↓: %q", got)
	}
}

func trimLines(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return strings.Join(lines, "\n")
}
