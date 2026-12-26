package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func anAnswer(text string) string {
	return RenderAssistant(&Options{}, text, flowWidth)
}

// mouser drives a model with the mouse. Tests with one do not run in
// parallel: what is copied goes to a variable of the package.
type mouser struct {
	*testing.T
	m      model
	copied string
}

func newMouser(t *testing.T, width int, history ...string) *mouser {
	t.Setenv("PATH", t.TempDir()) // no clipboard tools
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	u := &mouser{T: t, m: newModel(Options{})}
	was := osc52
	osc52 = func(s string) { u.copied = s }
	t.Cleanup(func() { osc52 = was })
	u.m.width, u.m.height, u.m.input.Width = width, 30, width-4
	u.m.history = append([]string(nil), history...)
	u.m.View()
	return u
}

func (u *mouser) send(msg tea.Msg) {
	u.Helper()
	next, cmd := u.m.Update(msg)
	u.m = next.(model)
	if mouse, ok := msg.(tea.MouseMsg); ok && mouse.Action == tea.MouseActionRelease && cmd != nil {
		if done := cmd(); done != nil {
			next, _ = u.m.Update(done)
			u.m = next.(model)
		}
	}
	u.m.View()
}

func (u *mouser) mouse(action tea.MouseAction, x, y int) {
	u.Helper()
	u.send(tea.MouseMsg{Action: action, Button: tea.MouseButtonLeft, X: x, Y: y})
}

func (u *mouser) click(x, y int) {
	u.Helper()
	u.mouse(tea.MouseActionPress, x, y)
	u.mouse(tea.MouseActionRelease, x, y)
}

// at is where a text stands on the screen.
func (u *mouser) at(text string) (x, y int) {
	u.Helper()
	for y, l := range strings.Split(ansi.Strip(u.m.View()), "\n") {
		if i := strings.Index(l, text); i >= 0 {
			return ansi.StringWidth(l[:i]), y
		}
	}
	u.Fatalf("%q is not on the screen:\n%s", text, u.m.View())
	return 0, 0
}

// drag marks from the start of one text to the end of another.
func (u *mouser) drag(from, to string) {
	u.Helper()
	x, y := u.at(from)
	x1, y1 := u.at(to)
	u.mouse(tea.MouseActionPress, x, y)
	u.mouse(tea.MouseActionMotion, x+1, y)
	u.mouse(tea.MouseActionMotion, x1+ansi.StringWidth(to)-1, y1)
	u.mouse(tea.MouseActionRelease, x1+ansi.StringWidth(to)-1, y1)
}

// marked is what the screen shows in reverse.
func (u *mouser) marked() string {
	var out []string
	for _, l := range strings.Split(u.m.View(), "\n") {
		if _, rest, ok := strings.Cut(l, "\x1b[7m"); ok && !strings.Contains(l, "❯") {
			rest, _, _ = strings.Cut(rest, "\x1b[")
			out = append(out, rest)
		}
	}
	return strings.Join(out, "\n")
}

func (u *mouser) want(copied string) {
	u.Helper()
	if u.copied != copied {
		u.Fatalf("copied\n%q\nwant\n%q", u.copied, copied)
	}
	u.copied = ""
}

const longText = "The quick brown fox jumps over the lazy dog, and then it runs along the river until the evening comes and it sleeps."

func TestDragCopiesWhatIsMarked(t *testing.T) {
	o := plainOpts()
	for _, width := range []int{100, 60, 24} {
		u := newMouser(t, width, RenderUserTurn(&o, "What is it?"), anAnswer(longText+"\n\nSecond part."))
		u.drag("quick", "part.")
		u.want(longText[4:] + "\n\nSecond part.")
		if !strings.HasPrefix(u.marked(), "quick brown fox") {
			t.Errorf("marked: %q", u.marked())
		}
		if v := u.m.View(); !strings.Contains(ansi.Strip(v), "Copied ") {
			t.Errorf("width %d: nothing says so:\n%s", width, v)
		}
		u.drag("What", "Second")
		u.want("What is it?\n\n" + longText + "\n\nSecond")
		// Backwards it is the same.
		x, y := u.at("fox")
		x0, y0 := u.at("quick")
		u.mouse(tea.MouseActionPress, x+2, y)
		u.mouse(tea.MouseActionMotion, x0, y0)
		u.mouse(tea.MouseActionRelease, x0, y0)
		u.want("quick brown fox")
	}
}

func TestDragOverCodeWordsAndWideText(t *testing.T) {
	address := "https://example.com/a/very/long/path/that/does/not/fit/in/one/row/of/this/window.html"
	code := "func main() {\n    if true {\n        run()\n    }\n}"
	u := newMouser(t, 40, anAnswer("Look at "+address+" now.\n\n```\n"+code+"\n```\n\n日本語のテキスト。"))
	x, y := u.at("func")
	u.mouse(tea.MouseActionPress, x, y)
	u.mouse(tea.MouseActionMotion, 39, y+4)
	u.mouse(tea.MouseActionRelease, 39, y+4)
	u.want(code)
	x, y = u.at("Look")
	u.mouse(tea.MouseActionPress, x, y)
	u.mouse(tea.MouseActionMotion, x, y+1)
	_, y = u.at("now.")
	u.mouse(tea.MouseActionMotion, 39, y)
	u.mouse(tea.MouseActionRelease, 39, y)
	u.want("Look at " + address + " now.")
	// Half of a wide character marks all of it.
	x, y = u.at("本語")
	u.mouse(tea.MouseActionPress, x+1, y)
	u.mouse(tea.MouseActionMotion, x+2, y)
	u.mouse(tea.MouseActionRelease, x+2, y)
	u.want("本語")
	if got := u.marked(); got != "本語" {
		t.Errorf("marked %q", got)
	}
}

func TestClickTwiceAndThreeTimes(t *testing.T) {
	address := "https://example.com/a/very/long/path/that/does/not/fit/in/one/row.html"
	u := newMouser(t, 44, anAnswer("See (internal/tui/app.go:42), then\n"+address+".\n\n"+longText))
	x, y := u.at("tui/app")
	u.click(x, y)
	if u.copied != "" || u.marked() != "" {
		t.Fatalf("one click marks %q", u.marked())
	}
	u.click(x, y)
	u.want("internal/tui/app.go:42")
	u.click(x, y)
	u.want("See (internal/tui/app.go:42), then")
	x, y = u.at("https")
	u.click(x, y)
	u.click(x, y)
	u.want(address)
	x, y = u.at("jumps")
	u.click(x, y)
	u.click(x, y)
	u.want("jumps")
	u.click(x, y)
	u.want(longText)
}

func TestShiftMakesTheMarkLonger(t *testing.T) {
	u := newMouser(t, 100, anAnswer("one two three\nfour five six"))
	x, y := u.at("two")
	u.click(x, y)
	x1, _ := u.at("three")
	u.send(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: x1 + 4, Y: y, Shift: true})
	u.send(tea.MouseMsg{Action: tea.MouseActionRelease, Button: tea.MouseButtonLeft, X: x1 + 4, Y: y, Shift: true})
	u.want("two three")
	for _, step := range []struct {
		key  tea.KeyType
		want string
	}{{tea.KeyShiftLeft, "two thre"}, {tea.KeyShiftDown, "two three\nfour five si"}, {tea.KeyShiftHome, "two three\nf"},
		{tea.KeyShiftEnd, "two three\nfour five six"}, {tea.KeyShiftUp, "two three"}, {tea.KeyShiftRight, "two three\nf"}} {
		u.send(tea.KeyMsg{Type: step.key})
		if got := strings.ReplaceAll(u.marked(), "\n  ", "\n"); got != step.want {
			t.Fatalf("%s marks %q, want %q", tea.KeyMsg{Type: step.key}, got, step.want)
		}
	}
}

// Code keeps its indentation where it was wrapped, and a quote loses its bar.
func TestDragOverWrappedCodeAndQuotes(t *testing.T) {
	code := "if ready {\n\tstart(firstArgument, secondArgument, thirdArgument)\n}"
	u := newMouser(t, 40, anAnswer("Before.\n\n```go\n"+strings.ReplaceAll(code, "\t", "    ")+"\n```\n\n> "+longText+"\n\nAfter."))
	u.drag("Before", "After.")
	u.want("Before.\n\n" + strings.ReplaceAll(code, "\t", "    ") + "\n\n" + longText + "\n\nAfter.")
	// The same in the transcript of ctrl+o.
	u.m.transcript = &transcriptView{}
	u.m.View()
	u.drag("Before", "After.")
	u.want("Before.\n\n" + strings.ReplaceAll(code, "\t", "    ") + "\n\n" + longText + "\n\nAfter.")
}

// After a word was clicked the keys move its end.
func TestShiftAfterAWord(t *testing.T) {
	u := newMouser(t, 100, anAnswer("one two three"))
	x, y := u.at("two")
	u.click(x, y)
	u.click(x, y)
	for _, want := range []string{"tw", "two", "two ", "two t"} {
		k := tea.KeyShiftRight
		if want == "tw" {
			k = tea.KeyShiftLeft
		}
		if u.send(tea.KeyMsg{Type: k}); u.marked() != want {
			t.Fatalf("marked %q, want %q", u.marked(), want)
		}
	}
}

func TestCtrlCCopiesTheMark(t *testing.T) {
	u := newMouser(t, 100, anAnswer("one two three"))
	u.m.running, u.m.taskID = true, "tsk_1"
	u.drag("two", "three")
	u.want("two three")
	next, cmd := u.m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	u.m = next.(model)
	if cmd == nil || !u.m.running {
		t.Fatal("ctrl+c did not copy")
	}
	cmd()
	u.want("two three")
	if u.marked() != "" {
		t.Error("the mark stays, and with it ctrl+c for ever a copy")
	}
	// Any other key takes the mark away and does what it does.
	u.drag("two", "three")
	u.send(kEsc)
	if u.marked() == "" {
		t.Error("esc took the mark away")
	}
	u.send(keyRunes("a"))
	if u.marked() != "" || u.m.input.Value() != "a" {
		t.Errorf("a letter: marked %q, prompt %q", u.marked(), u.m.input.Value())
	}
}

func TestMouseIsOptional(t *testing.T) {
	u := newMouser(t, 100, anAnswer("one two three"))
	if err := os.WriteFile(filepath.Join(os.Getenv("ONLYBASH_HOME"), "settings.json"), []byte(`{"copyOnSelect": false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	u.drag("two", "three")
	u.want("")
	if u.marked() != "two three" {
		t.Fatalf("copyOnSelect false marks %q", u.marked())
	}
	t.Setenv("ONLYBASH_DISABLE_MOUSE_CLICKS", "1")
	u.send(keyRunes("a"))
	u.drag("two", "three")
	if u.marked() != "" {
		t.Error("ONLYBASH_DISABLE_MOUSE_CLICKS does not count")
	}
	u.m.history = append(u.m.history, strings.Repeat("a line\n", 100))
	if u.send(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp}); u.m.scroll == 0 {
		t.Error("the wheel does not scroll without clicks")
	}
}

// At the edge the view goes on by itself, and text that arrives does not move
// the mark.
func TestDragAtTheEdgeScrolls(t *testing.T) {
	var lines []string
	for i := range 100 {
		lines = append(lines, fmt.Sprintf("line %02d", i))
	}
	u := newMouser(t, 100, anAnswer(strings.Join(lines, "\n\n")))
	x, y := u.at("line 99")
	u.mouse(tea.MouseActionPress, x+6, y)
	next, cmd := u.m.Update(tea.MouseMsg{Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft, X: 2, Y: 0})
	for range 10 {
		if cmd == nil {
			t.Fatal("the view does not go on")
		}
		next, cmd = next.Update(cmd())
	}
	if u.m = next.(model); u.m.scroll != 10 {
		t.Fatalf("scrolled %d lines", u.m.scroll)
	}
	u.m.View()
	u.mouse(tea.MouseActionRelease, 2, 0)
	if !strings.HasSuffix(u.copied, "line 98\n\nline 99") || strings.Count(u.copied, "line") < 14 {
		t.Fatalf("copied %q", u.copied)
	}
	u.m.scroll = 0
	was := u.marked()
	u.m.history = append(u.m.history, "\n")
	u.send(bgMsg(func(*model) tea.Cmd { return nil }))
	if u.marked() == "" || !strings.HasSuffix(was, "line 99") {
		t.Errorf("marked %q, then %q", was, u.marked())
	}
	u.m.history = []string{"something else\n"}
	if u.send(bgMsg(func(*model) tea.Cmd { return nil })); u.marked() != "" {
		t.Errorf("marks %q in another text", u.marked())
	}
}

// The answer that is still coming, and the whole conversation of ctrl+o, are
// joined like the rest.
func TestDragOverRunningAnswer(t *testing.T) {
	u := newMouser(t, 50, "● earlier\n")
	u.m.running, u.m.answer, u.m.started = true, longText, time.Now()
	u.m.View()
	u.drag("quick", "sleeps.")
	u.want(longText[4:])
}

func BenchmarkMouseMotion(b *testing.B) {
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	for range 2000 {
		m.history = append(m.history, anAnswer(longText))
	}
	m.View()
	var t tea.Model = m
	t, _ = t.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: 5, Y: 5})
	for i := range b.N {
		t, _ = t.Update(tea.MouseMsg{Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft, X: 5 + i%50, Y: 5 + i%20})
		_ = t.View()
	}
}
