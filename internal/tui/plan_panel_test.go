package tui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
)

// recordingClient is a server that takes everything; sent has the bodies by
// the last word of the path.
func recordingClient(t *testing.T) (url string, sent func(path string) []map[string]any) {
	t.Helper()
	var mu sync.Mutex
	got := map[string][]map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var in map[string]any
		_ = json.Unmarshal(raw, &in)
		mu.Lock()
		if at := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]; r.Method == "POST" {
			got[at] = append(got[at], in)
		}
		mu.Unlock()
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	return srv.URL, func(path string) []map[string]any {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(got[path])
	}
}

func asText(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

// askedAt is planQuestion in a window of a size.
func askedAt(t *testing.T, width, height int) (model, func(string) []map[string]any) {
	t.Helper()
	m, sent := planQuestion(t, nil)
	next, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	m = next.(model)
	m.question.pauseEnds = m.question.pauseEnds.Add(-questionPause)
	return m, sent
}

func TestPlanBesideItsQuestion(t *testing.T) {
	m, sent := askedAt(t, 120, 30)
	v := stripANSI(m.View())
	if strings.Count(v, "edit a.txt") != 1 || !strings.Contains(v, "│ ") || !strings.Contains(v, "plan is beside the conversation") {
		t.Fatalf("beside:\n%s", v)
	}
	m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyRight})
	if v = stripANSI(m.View()); !strings.Contains(v, "❯ 1 1. edit a.txt") || m.questionReady() {
		t.Fatalf("the plan has no keys:\n%s", v)
	}
	m = pressKeys(t, m, keyRunes("why"), tea.KeyMsg{Type: tea.KeySpace}, keyRunes("a?"), kEnter, kDown, keyRunes("no y 1"))
	if v = stripANSI(m.View()); !strings.Contains(v, "Comment: why a?") || !strings.Contains(v, "Comment: no y 1█") || m.question == nil {
		t.Fatalf("comments:\n%s", v)
	}
	m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyTab})
	if v = stripANSI(m.View()); !strings.Contains(v, "2 comments on the plan go with your answer") || !strings.Contains(v, "❯ 3. No, keep planning") {
		t.Fatalf("back at the question:\n%s", v)
	}
	m = answerWith(t, m, kEnter)
	in := sent("answer")
	if len(in) != 1 || asText(in[0]["plan_comments"]) != `[{"line":1,"quote":"1. edit a.txt","text":"why a?"},{"line":2,"quote":"2. test it","text":"no y 1"}]` {
		t.Fatalf("%v", in)
	}
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m = next.(model)
	if v = stripANSI(m.View()); m.planBeside() || strings.Contains(v, "│") || !strings.Contains(v, `Line 1 ("1. edit a.txt"): why a?`) {
		t.Errorf("after the answer:\n%s", v)
	}
}

func TestPlanOnTheWholeScreen(t *testing.T) {
	m, _ := askedAt(t, 60, 20)
	if v := stripANSI(m.View()); m.planBeside() || !strings.Contains(v, "1. edit a.txt") {
		t.Fatalf("the question:\n%s", v)
	}
	m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyRight})
	v := stripANSI(m.View())
	if rows := strings.Split(v, "\n"); !m.planFull() || len(rows) != 20 || !strings.HasPrefix(rows[0], "Plan") || !strings.Contains(v, "A question is waiting") {
		t.Fatalf("%d rows:\n%s", len(rows), v)
	}
	for _, row := range strings.Split(v, "\n") {
		if len([]rune(row)) > 60 {
			t.Errorf("too wide: %q", row)
		}
	}
	m = pressKeys(t, m, keyRunes("x"), kEsc)
	if len(m.side.plan.notes) != 0 || !m.planFull() {
		t.Error("esc keeps the comment, or closes the plan")
	}
	m = pressKeys(t, m, kEsc)
	if m.planFull() || m.question == nil || m.question.cursor[0] != 0 {
		t.Error("esc does not lead back to the question")
	}
	if next, _ := m.Update(kEnter); next.(model).question == nil {
		t.Error("an Enter pressed right then answered")
	}
}

func TestPlanCommentIsChangedAndRemoved(t *testing.T) {
	m, _ := askedAt(t, 120, 30)
	m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyRight}, keyRunes("one"), kEnter, keyRunes("two"), kEnter)
	if n := m.side.plan.notes; len(n) != 1 || n[0].Text != "one two" {
		t.Fatalf("%+v", n)
	}
	m = pressKeys(t, m, kEnter, tea.KeyMsg{Type: tea.KeyCtrlU}, kEnter)
	if n := m.side.plan.notes; len(n) != 0 {
		t.Errorf("not removed: %+v", n)
	}
}

func TestPlanCommentsFollowTheirLines(t *testing.T) {
	m, sent := askedAt(t, 120, 30)
	m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyRight}, kDown, keyRunes("how"), kEnter, tea.KeyMsg{Type: tea.KeyTab})
	next, _ := m.Update(planEditedMsg{approvalID: "apr_1", text: "0. look\n1. edit a.txt\n2. test it"})
	m = next.(model)
	if v := stripANSI(m.View()); !strings.Contains(v, "0. look") || !strings.Contains(v, "changed by you") {
		t.Fatalf("not shown:\n%s", v)
	}
	m = answerWith(t, m, tea.KeyMsg{Type: tea.KeyUp}, tea.KeyMsg{Type: tea.KeyUp}, kEnter)
	in := sent("answer")
	if len(in) != 1 || !strings.HasPrefix(asText(in[0]["plan"]), `"0. look`) || !strings.Contains(asText(in[0]["plan_comments"]), `"line":3`) || !strings.Contains(asText(in[0]["answers"]), "Yes, and auto-accept") {
		t.Fatalf("%v", in)
	}
}

// A plan that is no longer asked about gives the place back, and its keys.
func TestPlanCloses(t *testing.T) {
	m, _ := askedAt(t, 120, 30)
	m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyRight}, keyRunes("x"))
	next, _ := m.handleEvent(&core.Event{Type: "question.answered", Data: map[string]any{"approval_id": "apr_1"}})
	m = *next
	m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyPgUp})
	if m.planBeside() || m.sideShown() || m.width != 120 {
		t.Errorf("beside %v, width %d", m.planBeside(), m.width)
	}
	m = pressKeys(t, m, keyRunes("y"))
	if m.input.Value() != "y" {
		t.Errorf("the prompt got %q", m.input.Value())
	}
}

func TestLongPlanScrolls(t *testing.T) {
	m, _ := askedAt(t, 120, 20)
	next, _ := m.Update(planEditedMsg{approvalID: "apr_1", text: strings.Repeat("- step\n", 60) + "- the last"})
	m = next.(model)
	if v := stripANSI(m.View()); strings.Contains(v, "- the last") || !strings.Contains(v, "of 61") {
		t.Fatalf("at the start:\n%s", v)
	}
	m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyRight}, tea.KeyMsg{Type: tea.KeyEnd}, keyRunes("here"))
	if v := stripANSI(m.View()); !strings.Contains(v, "❯ 61 - the last") || !strings.Contains(v, "Comment: here█") {
		t.Fatalf("at the end:\n%s", v)
	}
	m = pressKeys(t, m, kEnter, tea.KeyMsg{Type: tea.KeyHome})
	if v := stripANSI(m.View()); !strings.Contains(v, "❯  1 - step") {
		t.Fatalf("back:\n%s", v)
	}
}

func TestPlanForAScreenReader(t *testing.T) {
	o := plainOpts()
	o.ScreenReader = "on"
	m := newModel(o)
	m.width, m.height, m.side.window = readerWidth, readerHeight, readerWidth
	m.lastPlan = ownPlan
	m.openLastPlan()
	if m.planBeside() || !m.planFull() {
		t.Fatal("a screen reader gets one thing at a time")
	}
	was := flatLines(m.renderPlanScreen(readerWidth))
	m.handlePlanKey(kDown)
	news := newLines(was, flatLines(m.renderPlanScreen(readerWidth)), true)
	if len(news) != 1 || news[0] != "selected: 2 2. test it" {
		t.Errorf("read: %q", news)
	}
	m.handlePlanKey(keyRunes("why"))
	if prefix, text, _ := (&reader{}).promptLine(&m); prefix != "Your comment, then Enter: " || text != "why" {
		t.Errorf("the line that is typed on: %q %q", prefix, text)
	}
	if strings.Contains(m.renderPlanScreen(readerWidth), "why") {
		t.Error("the comment is read again with every key")
	}
}
