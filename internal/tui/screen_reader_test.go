package tui

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// readerSession is a conversation in screen reader mode and what the
// terminal was sent.
type readerSession struct {
	t   *testing.T
	m   *readerModel
	out *bytes.Buffer
}

func newReaderSession(t *testing.T, change func(*Options)) *readerSession {
	t.Helper()
	o := plainOpts()
	o.ScreenReader = "flag"
	if change != nil {
		change(&o)
	}
	m := newModel(o)
	m.width = 80
	s := &readerSession{t: t, out: &bytes.Buffer{}}
	s.m = newReaderModel(&m, s.out)
	s.m.r.marks = true
	s.send(readerQuietMsg{})
	return s
}

func (s *readerSession) send(msgs ...tea.Msg) {
	s.t.Helper()
	for _, msg := range msgs {
		if q := s.m.m.question; q != nil && q.ready {
			q.pauseEnds = time.Time{} // the person has heard it
		}
		next, _ := s.m.Update(msg)
		s.m = next.(*readerModel)
	}
}

func (s *readerSession) typeText(text string) {
	for _, r := range text {
		s.send(keyRunes(string(r)))
	}
}

// fresh is what was sent since the last call.
func (s *readerSession) fresh() string {
	defer s.out.Reset()
	return s.out.String()
}

func toolEvents(id, command, summary string, failed bool) []tea.Msg {
	return []tea.Msg{
		eventMsg{&core.Event{Type: "tool.start", TaskID: "tsk_1", Data: map[string]any{"tool": "bash", "tool_call_id": id, "command": command, "arguments": `{"command":"` + command + `"}`}}},
		eventMsg{&core.Event{Type: "tool.end", TaskID: "tsk_1", Data: map[string]any{"tool": "bash", "tool_call_id": id, "summary": summary, "output": []any{"second line"}, "is_error": failed}}},
	}
}

var escapes = regexp.MustCompile("\x1b\\][^\a]*\a|\x1b\\[[0-9;?]*[A-Za-z]")

// One conversation as a screen reader gets it, in full: everything is
// labelled, nothing is said twice, and no box or colour is needed.
func TestScreenReaderTranscript(t *testing.T) {
	t.Parallel()
	s := newReaderSession(t, func(o *Options) { o.Warning = "the provider has no key" })
	m := s.m.m
	m.addPrompt("list the files")
	m.startTurn()
	m.taskID = "tsk_1"
	s.send(nil)
	s.send(toolEvents("c1", "ls", "main.go", false)...)
	s.send(toolEvents("c2", "cat nothing", "Error: no such file", true)...)
	m = s.m.m
	m.answer = "Two files:\n\n| File | Size |\n| --- | ---: |\n| main.go | 1 kB |\n| go.mod | |\n\n```\n| not | a table |\n```"
	m.flushAnswer()
	m.history = append(m.history, m.errorLine("the model did not answer"))
	m.running = false
	s.send(nil)
	s.send(tea.KeyMsg{Type: tea.KeyShiftTab})
	got := s.fresh()
	if strings.Count(got, "\a") != 1+3 { // the bell, and the end of three marks
		t.Errorf("%d bells and marks", strings.Count(got, "\a"))
	}
	for _, mark := range []string{"\x1b]133;C\a", "\x1b]133;D\a", "\x1b]133;A\a"} {
		if !strings.Contains(got, mark) {
			t.Errorf("no mark %q", mark)
		}
	}
	got = strings.ReplaceAll(strings.ReplaceAll(escapes.ReplaceAllString(got, ""), "\a", ""), "\r\n", "\n")
	got = strings.ReplaceAll(got, "> \r", "") // the prompt line, taken off again
	golden := filepath.Join("testdata", "screen_reader.golden")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if got != strings.ReplaceAll(string(want), "\r\n", "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// What was printed is never printed again, whatever happens around it.
func TestScreenReaderSaysThingsOnce(t *testing.T) {
	t.Parallel()
	s := newReaderSession(t, nil)
	s.m.m.addPrompt("first")
	s.send(nil)
	s.fresh()
	for range 5 {
		s.send(animTickMsg{}, tea.WindowSizeMsg{Width: 80, Height: 24})
	}
	if got := s.fresh(); got != "" {
		t.Errorf("nothing happened, yet it wrote %q", got)
	}
	s.m.m.history = append(s.m.m.history, "second\n")
	s.send(nil)
	if got := s.fresh(); strings.Contains(got, "first") || strings.Count(got, "second") != 1 {
		t.Errorf("got %q", got)
	}
}

// Typing and Backspace at the end write only that; a deleted word is said.
func TestScreenReaderPromptLine(t *testing.T) {
	t.Parallel()
	s := newReaderSession(t, nil)
	s.fresh()
	s.typeText("one two")
	if got := s.fresh(); got != "one two" {
		t.Errorf("typing wrote %q", got)
	}
	s.send(tea.KeyMsg{Type: tea.KeyBackspace})
	if got := s.fresh(); got != "\b \b" {
		t.Errorf("Backspace wrote %q", got)
	}
	s.send(tea.KeyMsg{Type: tea.KeyLeft})
	if got := s.fresh(); got != "\x1b[1D" {
		t.Errorf("← wrote %q", got)
	}
	s.send(tea.KeyMsg{Type: tea.KeyEnd}, tea.KeyMsg{Type: tea.KeyCtrlW})
	if got := s.fresh(); !strings.Contains(got, "deleted: tw\r\n") || !strings.HasSuffix(got, "> one ") {
		t.Errorf("ctrl+w wrote %q", got)
	}
	// Past the edge of the window the line goes on in the next row.
	s.typeText(strings.Repeat("x", 100))
	s.fresh()
	s.send(tea.KeyMsg{Type: tea.KeyHome})
	if got := s.fresh(); got != "\x1b[1A\x1b[24D" {
		t.Errorf("Home wrote %q", got)
	}
}

// A permission question is read out as it is.
func TestScreenReaderPermissionIsExact(t *testing.T) {
	t.Parallel()
	s := newReaderSession(t, nil)
	s.m.m.running, s.m.m.taskID = true, "tsk_1"
	pq := q("if x:\n  a\n    b\n        c\n● d\necho selected: ─e\n\nDo you want to proceed?", "Bash command", false, "Yes", "No")
	pq["kind"] = core.QuestionPermission
	ev := questionEvent(pq)
	ev.TaskID = "tsk_1"
	mm, _ := s.m.m.Update(eventMsg{ev: ev})
	m := mm.(model)
	s.m.m = &m
	s.fresh()
	s.send(nil)
	got := s.fresh()
	if want := "Permission Required: Bash command\r\nif x:\r\n  a\r\n    b\r\n        c\r\n● d\r\necho selected: ─e\r\nDo you want to proceed?\r\n  1. Yes\r\n"; !strings.Contains(got, want) {
		t.Errorf("no %q in %q", want, got)
	}
}

func TestScreenReaderQuestion(t *testing.T) {
	t.Parallel()
	ask := func() *readerSession {
		s := newReaderSession(t, nil)
		s.m.m.running, s.m.m.taskID = true, "tsk_1"
		s.send(nil)
		m := arriving(t, *s.m.m, "tsk_1")
		s.m.m = &m
		s.fresh()
		s.send(nil)
		return s
	}
	s := ask()
	got := s.fresh()
	for _, want := range []string{"Permission Required: Bash command\r\n", "\r\ntouch b.txt\r\n", "\r\n  1. Yes\r\n", "\r\n  3. No, and",
		"Select with numbers 1 to 3, or y or n, then Enter, or Escape to cancel: ", "\a"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %q", want, got)
		}
	}
	if strings.ContainsAny(got, "❯─↑") {
		t.Errorf("signs for the eye in %q", got)
	}
	s.typeText("7")
	s.send(kEnter)
	if got := s.fresh(); s.m.m.question == nil || !strings.Contains(got, `"7" is not on the list. Type a number from 1 to 3.`) {
		t.Errorf("7 wrote %q", got)
	}
	s.send(kEnter)
	if s.m.m.question == nil {
		t.Error("Enter alone answered")
	}
	for typed, row := range map[string]int{"1": 0, "2": 1, "3": 2, "y": 0, "no": 2} {
		s := ask()
		q := s.m.m.question
		s.typeText(typed)
		if s.m.m.question == nil {
			t.Errorf("%s answered before Enter", typed)
		}
		s.send(kEnter)
		if s.m.m.question != nil || !q.picked[0][row] {
			t.Errorf("%s did not answer row %d: %v", typed, row, q.picked)
		}
	}
	s = ask()
	q := s.m.m.question
	q.questions[0].Options[2].Comment = true
	s.typeText("3")
	s.send(tea.KeyMsg{Type: tea.KeyTab})
	s.typeText("use rm")
	if got := s.fresh(); !strings.Contains(got, "Your comment, then Enter: ") {
		t.Errorf("Tab wrote %q", got)
	}
	s.send(kEnter)
	if !q.picked[0][2] || q.comments[2] != "use rm" {
		t.Errorf("the comment went astray: %v %v", q.picked, q.comments)
	}
	s = ask()
	q = s.m.m.question
	s.send(kEsc)
	if s.m.m.question != nil || !q.picked[0][2] {
		t.Error("Escape is not No")
	}
}

// Questions with boxes, free text and a last page are answered by number too.
func TestScreenReaderQuestionForms(t *testing.T) {
	t.Parallel()
	s := newReaderSession(t, nil)
	s.m.m.running, s.m.m.taskID = true, "tsk_1"
	ev := questionEvent(q("Which?", "Parts", true, "Auth", "Search"), q("Name?", "Name", false, "A", "B"))
	ev.TaskID = "tsk_1"
	s.send(eventMsg{ev})
	sheet := s.m.m.question
	s.typeText("1")
	s.send(kEnter)
	s.typeText("3")
	s.send(kEnter)
	s.typeText("mine")
	s.send(kEnter)
	s.fresh()
	s.typeText("4") // Next
	s.send(kEnter)
	if got := s.fresh(); sheet.tab != 1 || !strings.Contains(got, "Name?") {
		t.Fatalf("page %d: %q", sheet.tab, got)
	}
	s.typeText("2")
	s.send(kEnter)
	if got := s.fresh(); !strings.Contains(got, "1. Submit answers") || !strings.Contains(got, "numbers 1 to 2,") {
		t.Fatalf("the last page: %q", got)
	}
	s.typeText("1")
	s.send(kEnter)
	if s.m.m.question != nil || sheet.answer(0) != "Auth, mine" || sheet.answer(1) != "B" {
		t.Errorf("answers %v", sheet.answers())
	}
}

// A sheet is read once; then an arrow key reads the row it goes to.
func TestScreenReaderSheets(t *testing.T) {
	t.Parallel()
	s := newReaderSession(t, nil)
	s.m.m.picker = &modelPicker{}
	s.send(modelCatalogMsg{catalog: &client.ModelCatalog{Providers: []client.ProviderModels{
		{Name: "p", Title: "P", Configured: true, Models: []string{"alpha", "beta"}}}}})
	if got := s.fresh(); !strings.Contains(got, "alpha") || !strings.Contains(got, "Escape closes") {
		t.Fatalf("the list: %q", got)
	}
	s.send(kDown)
	if got := s.fresh(); strings.Count(got, "selected: ") != 1 || strings.Contains(got, "alpha") {
		t.Errorf("↓ read %q", got)
	}
	s.send(kEsc)
	if got := s.fresh(); !strings.HasSuffix(got, "> ") {
		t.Errorf("Escape left %q", got)
	}
}

func TestScreenReaderWaitsBeforeThePrompt(t *testing.T) {
	t.Parallel()
	m, out := newModel(plainOpts()), bytes.Buffer{}
	r := newReaderModel(&m, &out)
	r.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if out.Len() > 0 {
		t.Fatalf("too soon: %q", out.String())
	}
	r.Update(keyRunes("a")) // ends the wait, and is not lost
	if got := out.String(); !strings.HasSuffix(got, "> a") {
		t.Fatalf("got %q", got)
	}
}

// Who hears that the mode is on begins to type. Before the program reads the
// keys an Enter is a line's end, and "hi" was not sent.
func TestScreenReaderSaysItIsOnWhenItReads(t *testing.T) {
	t.Parallel()
	o, out := plainOpts(), bytes.Buffer{}
	o.ScreenReader = "flag"
	m := newModel(o)
	r := newReaderModel(&m, &out)
	if out.Len() > 0 {
		t.Fatalf("too soon: %q", out.String())
	}
	r.Init() // comes once the terminal is set up
	if got := out.String(); got != "[Screen Reader Mode: on via flag]\r\n" {
		t.Errorf("got %q", got)
	}
}

// With reduced motion the working line's sign stands still and the time
// goes on once a second.
func TestReducedMotion(t *testing.T) {
	t.Parallel()
	for _, still := range []bool{false, true} {
		o := plainOpts()
		o.ReduceMotion = still
		m := newModel(o)
		m.startTurn()
		first, tip := m.spinnerGlyph(), m.tip
		for i := range 5 {
			m.advanceAnimation(time.Now().Add(time.Duration(i) * tipInterval))
		}
		if moved := m.spinnerGlyph() != first || m.tip != tip; moved == still {
			t.Errorf("reduced motion %v: moved %v", still, moved)
		}
		if !m.animationVisible() {
			t.Error("the working line is gone")
		}
	}
}
