package tui

import (
	"strings"
	"testing"
)

const plainCode = "def area(r):\n    if r < 0:\n        raise ValueError(\"a radius is not negative\")\n\n\treturn 3.14 * r * r  # about"

// Without colours the code of an answer keeps its indentation and its inner
// spaces, while it comes, in the history, and when it is copied.
func TestPlainAnswerKeepsIndentation(t *testing.T) {
	want := strings.ReplaceAll(plainCode, "\t", "    ")
	text := "Here:\n\n```python\n" + plainCode + "\n```\n\n- one\n  - two\n\n| a   | b |\n"
	o := plainOpts()
	for _, width := range []int{100, 60, 40} {
		u := newMouser(t, width, RenderAssistant(&o, text, flowWidth))
		if width == 100 {
			for _, l := range append(strings.Split(want, "\n"), "- one", "  - two", "| a   | b |") {
				if !strings.Contains(u.m.View(), strings.TrimRight("\n  "+l, " ")) {
					t.Errorf("%q is not there:\n%s", l, u.m.View())
				}
			}
		}
		u.drag("def", "# about")
		u.want(want)
		// The same while it comes.
		m := newModel(plainOpts())
		m.width, m.height = width, 40
		m.startTurn()
		m.answer = strings.TrimSpace(text)
		if got, want := strings.TrimRight(m.streamedAnswer(), "\n"), strings.TrimRight(layoutText(RenderAssistant(&o, text, flowWidth), m.contentWidth()), "\n"); got != want {
			t.Errorf("width %d, while it comes:\n%s\nwant\n%s", width, got, want)
		}
	}
	if got := RenderAssistant(&o, "a\n    b", 80); got != "● a\n      b\n" {
		t.Errorf("laid out at once: %q", got)
	}
}
