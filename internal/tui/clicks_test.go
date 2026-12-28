package tui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// press clicks on a text of the screen, by cells from its start.
func (u *mouser) press(text string, by int) {
	u.Helper()
	x, y := u.at(text)
	u.click(x+by, y)
}

func (u *mouser) key(keys ...tea.KeyMsg) {
	u.Helper()
	for _, k := range keys {
		u.send(k)
	}
}

func (u *mouser) typed(text string) {
	u.Helper()
	for _, r := range text {
		u.send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
}

// ready ends the pause of an open question.
func (u *mouser) ready() {
	if u.m.question != nil {
		u.m.question.pauseEnds = time.Time{}
	}
}

func TestClickInThePrompt(t *testing.T) {
	u := newMouser(t, 60)
	u.m.input.SetValue("one two three")
	u.press("two", 0)
	u.typed("X")
	if got := u.m.input.Value(); got != "one Xtwo three" {
		t.Errorf("one line: %q", got)
	}
	u.press("three", 30)
	u.typed("!")
	if got := u.m.input.Value(); got != "one Xtwo three!" {
		t.Errorf("behind the text: %q", got)
	}

	// A wrapped line, and wide characters.
	long := strings.Repeat("alpha beta ", 8) + "日本語 gamma"
	for _, width := range []int{100, 60} {
		u = newMouser(t, width)
		u.m.input.SetValue(long)
		u.press("本", 1)
		u.typed("X")
		if want := strings.Replace(long, "本", "X本", 1); u.m.input.Value() != want {
			t.Errorf("%d columns, wrapped: %q", width, u.m.input.Value())
		}
		u.press("gamma", 0)
		u.typed("Y")
		if !strings.HasSuffix(u.m.input.Value(), " Ygamma") {
			t.Errorf("%d columns, second row: %q", width, u.m.input.Value())
		}
	}

	// Several lines: up, down, and one that is wrapped.
	u = newMouser(t, 60)
	u.m.setInputLines("first line", strings.Repeat("middle ", 12)+"end", "", "last line")
	u.press("irst", 0)
	u.typed("1")
	u.press("end", 0)
	u.typed("2")
	u.press("last", 4)
	u.typed("3")
	if got := strings.Join(u.m.inputLines(), "|"); got != "f1irst line|"+strings.Repeat("middle ", 12)+"2end||last3 line" {
		t.Errorf("several lines: %q", got)
	}
	_, y := u.at("last")
	u.click(2, y-1)
	u.typed("4")
	if got := u.m.inputLines()[2]; got != "4" {
		t.Errorf("the empty line: %q", got)
	}

	t.Setenv("ONLYBASH_DISABLE_MOUSE_CLICKS", "1")
	at := u.m.input.Position()
	u.press("irst", 0)
	if len(u.m.pasteHead) != 2 || u.m.input.Position() != at {
		t.Error("a click with clicks turned off")
	}
}

// setInputLines puts a prompt of several lines in the box, the cursor in the
// last one.
func (m *model) setInputLines(lines ...string) {
	n := len(lines) - 1
	m.pasteHead, m.pasteTail = append([]string(nil), lines[:n]...), nil
	m.input.SetValue(lines[n])
	m.input.CursorEnd()
}

func TestClickInTheMenus(t *testing.T) {
	for _, width := range []int{100, 60} {
		u := newMouser(t, width)
		u.typed("/he")
		if len(filterSlash("he")) < 2 {
			t.Fatal("one command only")
		}
		name := filterSlash("he")[1].Name
		u.press(name+" ", 1)
		byKey := newMouser(t, width)
		byKey.typed("/he")
		byKey.key(kDown, kEnter)
		if got, want := u.m.input.Value(), byKey.m.input.Value(); got != want || u.m.menuOpen != byKey.m.menuOpen {
			t.Errorf("%d columns: the click left %q, the keys %q", width, got, want)
		}

		// The wheel moves the list, and chooses nothing.
		u = newMouser(t, width)
		u.typed("/")
		x, y := u.at("❯ /")
		u.send(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown, X: x, Y: y})
		u.send(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown, X: x, Y: y})
		if u.m.menuSel != 2 || u.m.input.Value() != "/" {
			t.Errorf("the wheel: row %d, %q", u.m.menuSel, u.m.input.Value())
		}
		for range 4 {
			u.send(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp, X: x, Y: y})
		}
		if u.m.menuSel != 0 || !u.m.menuOpen {
			t.Errorf("the wheel up: row %d, open %v", u.m.menuSel, u.m.menuOpen)
		}
	}
}

func TestClickOnAnOption(t *testing.T) {
	ask := func(width int, qs ...map[string]any) *mouser {
		u := newMouser(t, width)
		u.m.handleEvent(questionEvent(qs...))
		u.send(focusNothing{})
		return u
	}
	for _, width := range []int{100, 60} {
		u := ask(width, q("Which one?", "Pick", false, "Alpha", "Beta", "Gamma"))
		u.press("Beta", 1)
		if u.m.question == nil || u.m.question.cursor[0] != 0 {
			t.Fatal("a click in the pause counts")
		}
		if !time.Now().Before(u.m.question.pauseEnds) {
			t.Error("a click in the pause does not renew it")
		}
		u.ready()
		s := u.m.question
		u.press("Beta", 1)
		if u.m.question != nil || !s.picked[0][1] {
			t.Errorf("%d columns: open %v, picked %v", width, u.m.question != nil, s.picked[0])
		}

		// The free-text row waits for text.
		u = ask(width, q("Which one?", "Pick", false, "Alpha", "Beta"))
		u.ready()
		u.press("Type something else", 2)
		u.typed("mine")
		if s := u.m.question; s == nil || s.other[0] != "mine" {
			t.Error("the free-text row")
		}

		// Boxes, and the double click that must not answer the next question.
		u = ask(width, q("Which ones?", "Many", true, "Alpha", "Beta"), q("And?", "One", false, "Gamma", "Delta"))
		u.ready()
		u.press("Beta", 0)
		u.press("Alpha", 0)
		s = u.m.question
		if !s.picked[0][0] || !s.picked[0][1] || s.tab != 0 {
			t.Errorf("boxes: %v, tab %d", s.picked[0], s.tab)
		}
		x, y := u.at("Next")
		u.click(x, y)
		if s.tab != 1 {
			t.Fatalf("Next: tab %d", s.tab)
		}
		u.click(x, y)
		if s.tab != 1 || u.m.question == nil {
			t.Error("the second click of a double click chose something")
		}
		u.press("Delta", 0)
		if s.tab != 2 {
			t.Fatalf("tab %d", s.tab)
		}
		u.press("Submit answers", 0)
		if u.m.question != nil {
			t.Error("Submit answers")
		}
	}
}

// focusNothing is a message that means nothing: Update settles a question.
type focusNothing struct{}

// A click that only brings the window to the front approves nothing.
func TestClickThatRaisesTheWindow(t *testing.T) {
	permission := func() *mouser {
		u := newMouser(t, 100)
		u.m = arriving(t, u.m, "")
		u.ready()
		return u
	}
	open := func(u *mouser) bool { return u.m.question != nil }

	// The terminal tells: the click within the pause after it does not count.
	u := permission()
	u.send(tea.BlurMsg{})
	u.ready()
	u.press("1. Yes", 3)
	if !open(u) {
		t.Fatal("the click that came before the focus report approved")
	}
	u = permission()
	u.send(tea.BlurMsg{})
	u.send(tea.FocusMsg{})
	u.press("1. Yes", 3)
	if !open(u) {
		t.Fatal("the click right after the focus report approved")
	}
	u.m.clicked().cameAt = time.Now().Add(-time.Second)
	u.ready()
	u.press("1. Yes", 3)
	if open(u) {
		t.Error("the next click does not choose")
	}

	// It does not tell: the first click only goes to the row.
	u = permission()
	u.press("3. No", 3)
	if !open(u) || u.m.question.cursor[0] != 2 || !strings.Contains(u.m.View(), "Click it once more") {
		t.Fatalf("the first click:\n%s", u.m.View())
	}
	u.press("1. Yes", 3)
	if !open(u) || u.m.question.cursor[0] != 0 {
		t.Fatal("a click on another row chose it")
	}
	u.key(kDown, kUp)
	u.press("1. Yes", 3)
	if !open(u) {
		t.Fatal("a key in between does not begin again")
	}
	u.press("1. Yes", 3)
	if open(u) {
		t.Error("the second click does not choose")
	}
}

func TestClickInAList(t *testing.T) {
	for _, width := range []int{100, 60} {
		u := newMouser(t, width)
		u.m.leaving = &leaveSheet{stops: []string{"a"}, rows: []string{"Stay here", "Go", "Go now"}}
		u.press("2. Go", 3)
		byKey := newMouser(t, width)
		byKey.m.leaving = &leaveSheet{stops: []string{"a"}, rows: []string{"Stay here", "Go", "Go now"}}
		byKey.key(kDown, kEnter)
		if (u.m.leaving == nil) != (byKey.m.leaving == nil) || u.m.leaving != nil {
			t.Errorf("%d columns: open %v, by key %v", width, u.m.leaving != nil, byKey.m.leaving != nil)
		}
	}
}

func TestClickOnASetting(t *testing.T) {
	for _, width := range []int{100, 60} {
		u := newMouser(t, width)
		u.typed("/config")
		u.key(kEnter)
		if u.m.info == nil {
			u.key(kEnter)
		}
		v := u.m.info.config
		var at int
		for i, r := range v.rows {
			if len(r.values) == 2 && !r.fixed && i > 1 {
				at = i
				break
			}
		}
		label, was := v.rows[at].label, v.rows[at].now
		u.press(label+":", 2)
		v = u.m.info.config
		if got := v.rows[at].now; got == was || v.sel != at {
			t.Errorf("%d columns: %s stays %q, row %d of %d", width, label, got, v.sel, at)
		}
		u.press("↓ ", 1)
		if v.sel != len(v.rows)-1 {
			t.Errorf("↓ N more goes to row %d of %d", v.sel, len(v.rows))
		}
	}
}

// A result that is shown cut opens in place, and closes again.
func TestClickOnACutResult(t *testing.T) {
	var out []string
	for i := range 40 {
		out = append(out, fmt.Sprintf("row %d", i))
	}
	content, _ := json.Marshal(map[string]any{"stdout": strings.Join(out, "\n") + "\n", "exit_code": 0})
	entries := []map[string]any{
		{"role": "user", "content": "go"},
		{"role": "assistant", "content": "", "tool_calls": []map[string]any{{"id": "call_1", "name": "bash", "arguments": `{"command":"seq"}`}}},
		{"role": "tool", "tool_call_id": "call_1", "name": "bash", "content": string(content)},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"entries": entries})
	}))
	defer srv.Close()
	for _, width := range []int{100, 60} {
		for _, resumed := range []bool{false, true} {
			u := newMouser(t, width, anAnswer(strings.Repeat("before\n\n", 20)))
			u.m.opts.Client, u.m.sessionID = client.New(srv.URL), "ses_1"
			if resumed {
				var loaded []map[string]any
				b, _ := json.Marshal(entries)
				_ = json.Unmarshal(b, &loaded)
				u.m.history = append(u.m.history, renderTranscriptEntries(&u.m.opts, u.m.styles, loaded, flowWidth))
			} else {
				u.m.handleEvent(&core.Event{Type: "tool.start", Data: map[string]any{"tool": "bash", "command": "seq", "tool_call_id": "call_1"}})
				u.m.handleEvent(&core.Event{Type: "tool.end", Data: map[string]any{"tool": "bash", "tool_call_id": "call_1", "summary": "row 0", "output": []any{"row 1", "row 2"}, "more": 37.0}})
			}
			u.m.history = append(u.m.history, anAnswer("after"))
			_, y := u.at("row 0")
			more := map[bool]string{false: "… +37 lines", true: "… +36 lines"}[resumed]
			u.press(more, 2)
			if _, now := u.at("row 0"); now != y {
				t.Errorf("%d columns, resumed %v: it moved from row %d to %d", width, resumed, y, now)
			}
			if v := u.m.View(); !strings.Contains(v, "row 4") || strings.Contains(v, more) {
				t.Fatalf("%d columns, resumed %v: not open:\n%s", width, resumed, v)
			}
			lines := strings.Join(u.m.displayLines(), "\n")
			if !strings.Contains(lines, "row 39") || !strings.Contains(lines, "after") {
				t.Error("the end lacks")
			}
			u.m.clicked().chose, u.m.sel.at = time.Time{}, time.Time{}
			u.press("Bash", 1) // the call belongs to it
			if v := u.m.View(); !strings.Contains(v, more) || strings.Contains(v, "row 9") {
				t.Fatalf("%d columns, resumed %v: not closed:\n%s", width, resumed, v)
			}
			u.press("after", 1)
			if v := u.m.View(); !strings.Contains(v, more) {
				t.Error("a click on other text opened it")
			}
		}
	}
}

func TestClickOnFoldedCalls(t *testing.T) {
	u := newMouser(t, 100)
	for i := range 3 {
		id := fmt.Sprintf("call_%d", i)
		u.m.handleEvent(&core.Event{Type: "tool.start", Data: map[string]any{"tool": "bash", "command": "echo " + id, "tool_call_id": id}})
		u.m.handleEvent(&core.Event{Type: "tool.end", Data: map[string]any{"tool": "bash", "tool_call_id": id, "summary": "out " + id}})
	}
	u.press("ctrl+o to expand", 1)
	if v := u.m.View(); !strings.Contains(v, "out call_0") || !strings.Contains(v, "out call_2") {
		t.Fatalf("not open:\n%s", v)
	}
	u.press("out call_1", 1)
	if v := u.m.View(); !strings.Contains(v, "out call_0") {
		t.Error("a click on a result closed the group")
	}
	u.press("click to close", 1)
	if v := u.m.View(); strings.Contains(v, "out call_0") {
		t.Errorf("not closed:\n%s", v)
	}

	// An error, and what a "!" command wrote.
	u = newMouser(t, 100)
	var long []string
	for i := range shellBlockLines + 10 {
		long = append(long, fmt.Sprintf("line %d", i))
	}
	u.m.history = append(u.m.history, u.m.errorLine(strings.Join(long, "\n")))
	u.press("line 3", 1)
	if v := u.m.View(); !strings.Contains(v, "line 20") {
		t.Errorf("the error:\n%s", v)
	}
	u = newMouser(t, 100)
	u.m.shellRunning = true
	u.m.finishShell(shellDoneMsg{command: "seq", stdout: strings.Join(long, "\n") + "\n"})
	last := fmt.Sprintf("line %d", shellBlockLines+9)
	u.press("… +10 lines", 1)
	if l := strings.Join(u.m.displayLines(), "\n"); !strings.Contains(l, last) {
		t.Errorf("the ! command:\n%s", l)
	}
	u.m.sel.at = time.Time{}
	u.press(fmt.Sprintf("line %d", shellBlockLines-2), 1)
	if l := strings.Join(u.m.displayLines(), "\n"); strings.Contains(l, last) {
		t.Errorf("the ! command stays open:\n%s", l)
	}
}

// Lists whose cursor is not simply moved by the arrow keys.
func TestClickInPanels(t *testing.T) {
	for _, width := range []int{100, 60} {
		u := newMouser(t, width)
		u.m.openPermissions()
		u.press("Add a new rule", 2)
		if s := u.m.permPanel; s == nil || s.form == nil {
			t.Fatalf("%d columns, /permissions:\n%s", width, u.m.View())
		}
		u = newMouser(t, width)
		u.m.info = &infoSheet{tabs: []string{"Export"}, export: &exportView{}}
		u.press("Save to a file", 2)
		if !u.m.info.export.naming {
			t.Errorf("%d columns, /export:\n%s", width, u.m.View())
		}
		u = newMouser(t, width)
		u.m.openMemory()
		u.press("Auto-memory", 2)
		if p := u.m.memoryPanel; !p.toggleFocused || p.problem == "" { // there is no project to save it for
			t.Errorf("%d columns, /memory:\n%s", width, u.m.View())
		}
	}
}

func TestCutPen(t *testing.T) {
	for _, id := range []uint32{0, 1, 1 << 31, 0xdeadbeef, 1<<32 - 1} {
		if got, ok := cutIn("text " + cutPen(id) + "  ⎿ "); !ok || got != id {
			t.Errorf("%x came back as %x, %v", id, got, ok)
		}
		if w := textWidth(cutPen(id)); w != 0 {
			t.Errorf("the mark is %d cells wide", w)
		}
	}
}
