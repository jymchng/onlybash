package tui

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// drawn is an answer in the history, laid out for width, without colours.
func drawn(text string, width int) string {
	o := styledOpts()
	out := stripANSI(layoutText(RenderAssistant(&o, text, flowWidth), width))
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return strings.Join(lines, "\n")
}

func TestMarkdownIsDrawn(t *testing.T) {
	for _, c := range []struct {
		name, text string
		width      int
		want       string
	}{
		{"marks", "**Bold**, *it*, _it_, ***both***, ~~old~~ and `a*b*`.", 80, "● Bold, it, it, both, old and a*b*."},
		{"nested marks", "**a *b* c** and *a **b** c*", 80, "● a b c and a b c"},
		{"not marks", "2 * 3 * 4, snake_case_name, *.go, a**, \\*x\\*, ~/x, `open", 80, "● 2 * 3 * 4, snake_case_name, *.go, a**, *x*, ~/x, `open"},
		{"headings", "# Fruit\n\n## Red ones\n#no\nC#", 80, "● Fruit\n\n  Red ones\n  #no\n  C#"},
		{"lists", "* one\n  * two\n    + three\n1. first\n2) second", 80, "● - one\n    - two\n      - three\n  1. first\n  2) second"},
		{"list wraps under its text", "10. alpha beta gamma delta", 20, "● 10. alpha beta\n      gamma delta"},
		{"quote", "> alpha beta gamma\n>> deep", 14, "● ▎ alpha beta\n  ▎ gamma\n  ▎ ▎ deep"},
		{"rule", "a\n\n---\n* * *", 10, "● a\n\n  ────────\n  ────────"},
		{"links", "[docs](https://x.dev/a_b_c \"t\"), ![pic](p.png), [https://x.dev](https://x.dev), [1] and a[0]", 90,
			"● docs (https://x.dev/a_b_c), pic (p.png), https://x.dev, [1] and a[0]"},
		{"code", "Run:\n```sh\nif  x; then\n\techo '**a**  | b'\n\n  # no heading\nfi\n```\ndone", 80,
			"● Run:\n    if  x; then\n        echo '**a**  | b'\n\n      # no heading\n    fi\n  done"},
		{"long code", "```\nabcdefghij klm\n```", 12, "●   abcdefgh\n    ij klm"},
		{"longer fence", "````\n```\nx\n```\n````\ny", 80, "●   ```\n    x\n    ```\n  y"},
		{"code in a list", "1. do\n   ```\n   a\n     b\n   ```\n2. next", 80, "● 1. do\n       a\n         b\n  2. next"},
		{"indented code", "so:\n\n    a  *b*\n\nend", 80, "● so:\n\n    a  *b*\n\n  end"},
		{"table", "| Name | Red? |\n|:--|--:|\n| **Apple** | `yes` |\n| 苹果 🍎 | a\\|b |\n\nend", 80,
			"● ┌─────────┬──────┐\n  │ Name    │ Red? │\n  ├─────────┼──────┤\n  │ Apple   │  yes │\n  │ 苹果 🍎 │  a|b │\n  └─────────┴──────┘\n\n  end"},
		{"table without outer bars", "A | B\n--|--\n1 | 2", 80, "● ┌───┬───┐\n  │ A │ B │\n  ├───┼───┤\n  │ 1 │ 2 │\n  └───┴───┘"},
		{"table that wraps", "| K | Text |\n|---|---|\n| a | one two three four |\n| b | x |", 20,
			"● ┌───┬────────────┐\n  │ K │ Text       │\n  ├───┼────────────┤\n  │ a │ one two    │\n  │   │ three four │\n  ├───┼────────────┤\n  │ b │ x          │\n  └───┴────────────┘"},
		{"table that does not fit", "| Name | Colour | Where |\n|---|---|---|\n| Apple | Red | everywhere |\n| Plum | | south |", 22,
			"● Name: Apple\n  Colour: Red\n  Where: everywhere\n  ────────────────────\n  Name: Plum\n  Where: south"},
		{"no table", "a | b\nc | d\n| x |", 80, "● a | b\n  c | d\n  | x |"},
		{"blank lines around", "\n\n# A\n\n", 80, "● A"},
	} {
		if got := drawn(c.text, c.width); got != c.want {
			t.Errorf("%s: got\n%s\nwant\n%s", c.name, got, c.want)
		}
	}
}

func TestMarkdownColours(t *testing.T) {
	defer lipgloss.SetColorProfile(lipgloss.ColorProfile())
	lipgloss.SetColorProfile(termenv.ANSI256)
	o := styledOpts()
	got := layoutText(RenderAssistant(&o, "**a b** `c` *d*", flowWidth), 80)
	if want := answerMark(&o) + "\x1b[1ma b\x1b[0m \x1b[38;5;37m" + mdPathPen + "c\x1b[0m \x1b[3md\x1b[0m\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestPlainAnswerStaysRaw: NO_COLOR, a pipe and the screen reader.
func TestPlainAnswerStaysRaw(t *testing.T) {
	o := plainOpts()
	text := "# A\n**b** | c"
	if got := RenderAssistant(&o, text, 80); got != "● # A\n  **b** | c\n" {
		t.Errorf("plain: %q", got)
	}
	o.Plain, o.ScreenReader = false, "flag"
	if got := RenderAssistant(&o, text, 80); got != replyLabel+text+"\n" {
		t.Errorf("screen reader: %q", got)
	}
}

const mdSample = "\n# A *title* of the answer that is long enough to take two rows\n\nSome **bold text that wraps** and `code with | bar`, https://x.dev/a_b see [the docs](https://x.dev/docs).\nowner/repo#12 and (a/b-html_x#3), *c/d#4*.\n" +
	"an **open mark and *another\n\n- one\n  1. two is a longer item with **bold**\n\n     more\n\n> quote **b**\n> ```\n> in quote\n> ```\nafter\n\n" +
	"| Name | What it is | N |\n|---|:-:|--:|\n| a | short | 1 |\n| `b` | rather a long cell with **bold** text in it | 22 |\n| 苹果 | 🍎 | 3 |\ntext\n\nx | y\n--|--\n1 | 2\n\n" +
	"```go\nfunc a() {\n\tx := \"a long line of code that has to be cut 苹果 somewhere\"\n}\n```\n---\n\n    indented\n\n    more\n\n* * *\nlast ~~gone~~ \\* line\x1b[2J with\x1b]0;t\x07 more a|b\n"

// TestMarkdownStreams: after each piece the lines are those of the text drawn
// at once, whatever the pieces; finished ones never change, and there are
// never fewer of them while the shape of a table stands.
func TestMarkdownStreams(t *testing.T) {
	soup := []string{"*", "**", "_", "`", "```", "\n", "\n\n", "|", "|--|", "[", "](", ")", "a", "word ", "  ", "# ", "- ", "> ", "~~", "\\", "h", "https://", "\t", "é", "🍎", "\x1b[1m", "1. ", "-", "a/b#12", "#", "/", "3", strings.Repeat("x", 30), strings.Repeat("ab ", 400)}
	for seed := range int64(60) {
		r := rand.New(rand.NewSource(seed))
		text := mdSample
		if seed%3 > 0 {
			var b strings.Builder
			for range 1 + r.Intn(60) {
				b.WriteString(soup[r.Intn(len(soup))])
			}
			text = b.String()
		}
		width := 4 + r.Intn(70)
		var a mdLayout
		for n, size := 0, 1+r.Intn(9); n < len(text); {
			n = min(len(text), n+1+r.Intn(size))
			for n < len(text) && text[n]&0xC0 == 0x80 {
				n++
			}
			var kept []string
			kept = append(kept, a.lines...)
			got := strings.Join(a.appendTo(nil, text[:n], width, "● ", themedStyles(), false, true), "\n")
			var whole mdLayout
			if want := strings.Join(whole.appendTo(nil, text[:n], width, "● ", themedStyles(), false, true), "\n"); got != want {
				t.Fatalf("seed %d, width %d, after %q: got\n%s\nwant\n%s", seed, width, text[:n], got, want)
			}
			for i := range min(len(kept), len(a.lines)) {
				if a.table == nil && a.lines[i] != kept[i] && !strings.ContainsAny(kept[i], "┌│") && !strings.Contains(text, "|") {
					t.Fatalf("seed %d: finished line %d changed from %q to %q", seed, i, kept[i], a.lines[i])
				}
			}
		}
	}
}

// TestMarkdownStreamsUndecided: a mark in a word that does not fit can turn
// out to be none of the text, and the word fits after all.
func TestMarkdownStreamsUndecided(t *testing.T) {
	text := "b a~~~~*é é*https://"
	var a mdLayout
	for n := 6; n <= len(text); n += 6 {
		got := a.appendTo(nil, text[:n], 8, "● ", themedStyles(), false, true)
		var whole mdLayout
		if want := whole.appendTo(nil, text[:n], 8, "● ", themedStyles(), false, true); strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("after %q: %q, want %q", text[:n], got, want)
		}
	}
}

// TestMarkdownTableGrows: while a table that fits streams, no line goes away
// and no raw bar is seen.
func TestMarkdownTableGrows(t *testing.T) {
	text := "Here:\n\n| Name | Colour |\n|---|---|\n| Apple | Red |\n| Pineapple | Yellow and green |\n\n```sh\nls\n```\nend"
	var a mdLayout
	was := 0
	for n := range len(text) {
		got := a.appendTo(nil, text[:n+1], 70, "● ", themedStyles(), false, true)
		if len(got) < was {
			t.Fatalf("after %q %d lines became %d:\n%s", text[:n+1], was, len(got), strings.Join(got, "\n"))
		}
		was = len(got)
		if s := strings.Join(got, "\n"); strings.ContainsAny(s, "|`") {
			t.Fatalf("after %q raw marks are seen:\n%s", text[:n+1], s)
		}
	}
}

// TestMarkdownFitsAndIsSafe: rows keep to the width, code keeps its
// characters, and no control character of the model gets through.
func TestMarkdownFitsAndIsSafe(t *testing.T) {
	bad := "a\x1b[2Jb\x1b]52;c;eA==\x07c\x9bd\u009b1me\rf\x00g\x1dh\x1fi\x1ej\x7f"
	text := mdSample + "\n" + bad + " `" + bad + "` **" + bad + "** [" + bad + "](" + bad + ")\n```\né" + bad + "\n```\n|" + bad + "|\n|--|\n|" + bad + "|\n"
	o := styledOpts()
	for width := 12; width < 100; width += 7 {
		for _, l := range strings.Split(layoutText(RenderAssistant(&o, text, flowWidth), width), "\n") {
			if w := ansi.StringWidth(l); w > width {
				t.Errorf("width %d: %d cells: %q", width, w, l)
			}
			for _, r := range strings.NewReplacer(mdRefPen, "", mdPathPen, "", "\x1b[0m", "").Replace(l) { // no colours: only references and paths have a mark
				if r < ' ' || r >= 0x7f && r < 0xa0 {
					t.Fatalf("width %d: %q in %q", width, r, l)
				}
			}
		}
	}
	code := "  x := `a`  **b**   # 苹果🍎é | \\n &lt; _y_"
	got := strings.TrimSuffix(strings.ReplaceAll(layoutText(RenderAssistant(&o, "```\n"+code+"\n```", flowWidth), 23), "\n    ", ""), "\n")
	if got != "●   "+code {
		t.Errorf("code: got %q", got)
	}
}

func TestSideAnswerAndGoalMaxDrawMarkdown(t *testing.T) {
	m := newModel(styledOpts())
	m.width, m.height = 80, 30
	m.sessionReply("/btw why", "asking aside…", false)
	m = update(t, m, sideAnswerMsg{at: len(m.history) - 2, command: "/btw why", text: "**Because**"})
	if got := stripANSI(strings.Join(m.displayLines(), "\n")); !strings.Contains(got, "● Because") {
		t.Errorf("side answer: %s", got)
	}
	m.flow = &flowState{run: &core.WorkflowRun{}, goals: &client.GoalList{}}
	row := m.flowRow(&core.Event{Type: "workflow.completed", Data: map[string]any{"summary": "# Done\n**all**"}})
	if got := stripANSI(layoutText(row, 80)); !strings.Contains(got, "● Done\n  all\n") {
		t.Errorf("goal-max: %s", got)
	}
}

// TestTranscriptKeepsMarkdown: ctrl+o shows the answer as the model wrote it.
func TestTranscriptKeepsMarkdown(t *testing.T) {
	m := newModel(styledOpts())
	m.width, m.height = 80, 30
	m.transcript = &transcriptView{loaded: true, entries: []map[string]any{{"role": "assistant", "content": "# A\n**b**\n```\n  if  x\n\ty"}}}
	if got := stripANSI(strings.Join(m.displayLines(), "\n")); !strings.Contains(got, "● # A\n  **b**\n  ```\n    if  x\n      y") {
		t.Errorf("transcript: %s", got)
	}
}

// TestMarkdownLongLinesCost: a line of any length costs in line with it, also
// one that is full of marks.
func TestMarkdownLongLinesCost(t *testing.T) {
	for i, unit := range []string{"*a ", "**a ", "`a ``b ", "[a ", "xy", "a_b__c ", "| a | b |\n", "- *a `b\n", "\x1b]0;",
		"```go\n", "x := \"a", "/* a ", "if(a);", "'\\"} {
		cost := func(n int) float64 {
			text := strings.Repeat(unit, n/len(unit))
			if i >= 9 { // code
				text = "```go\n" + text
			}
			return allocated(func() {
				var a mdLayout
				for i := 0; i < len(text); i += 40 {
					a.appendTo(nil, text[:min(len(text), i+40)], 80, "● ", themedStyles(), false, true)
				}
			})
		}
		// The lines are copied for each frame; take that out.
		small, large := cost(8_000), cost(40_000)
		if large > small*30 {
			t.Errorf("%q: %s, and %s for five times the length", unit, fmt.Sprintf("%.1f MB", small/1e6), fmt.Sprintf("%.1f MB", large/1e6))
		}
	}
}

// TestPlainAnswerStreams: without colours the pieces give the lines of the
// whole text, as the model wrote it.
func TestPlainAnswerStreams(t *testing.T) {
	text := "\n" + strings.ReplaceAll(mdSample, "\x1b", "") + strings.Repeat("x", 70)
	for width := 14; width < 90; width += 11 {
		m := newModel(plainOpts())
		m.width, m.height = width, 30
		m.startTurn()
		_ = stream(m, strings.ReplaceAll(text, "\a", ""), 7, func(m model) {
			if got, want := strings.Join(m.displayLines(), "\n"), strings.TrimRight(legacyConversationBody(m), "\n"); got != want {
				t.Fatalf("width %d: got\n%s\nwant\n%s", width, got, want)
			}
		})
	}
}

// The first line of a code block may hold a "|", and a line of dashes may
// follow it: found by FuzzAnswer.
func TestCodeBlockIsNoTable(t *testing.T) {
	o := styledOpts()
	for _, text := range []string{"```sh a|b\n---|---\necho\n```\n", "> ~~~ a|b\n> ---|---\n> ~~~\n"} {
		got := stripANSI(layoutText(RenderAssistant(&o, text, flowWidth), 60))
		if strings.Contains(got, "┌") || !strings.Contains(got, "---|---") {
			t.Errorf("%q is drawn as\n%s", text, got)
		}
	}
}
