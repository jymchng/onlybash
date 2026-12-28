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
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
)

const ownPlan = "1. edit a.txt\n2. test it"

// planQuestion is a turn that asks about ownPlan. sent has the bodies of the
// answers and of the tasks that the client posts.
func planQuestion(t *testing.T, s *config.Settings) (model, func(path string) []map[string]any) {
	t.Helper()
	var mu sync.Mutex
	got := map[string][]map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var in map[string]any
		_ = json.Unmarshal(raw, &in)
		mu.Lock()
		at := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		got[at] = append(got[at], in)
		mu.Unlock()
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	o := plainOpts()
	o.Screen = s
	m := newModel(o)
	m.width, m.height = 100, 40
	m.opts.Client, m.opts.Permission = client.New(srv.URL), core.PermPlan
	m.running, m.taskID, m.sessionID, m.rootTasks = true, "tsk_1", "ses_old", []string{"tsk_1"}
	m.ctxPercent = 42
	pq := q(planHead+ownPlan+planTail, "Plan", false, "Yes, and auto-accept edits", "Yes, and manually approve edits", "No, keep planning")
	pq["kind"] = core.QuestionPlan
	m.openQuestions(questionEvent(pq))
	m.settleQuestion()
	return m, func(path string) []map[string]any {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(got[path])
	}
}

func TestPlanEditedIsShownAndApproved(t *testing.T) {
	m, sent := planQuestion(t, nil)
	if v := m.View(); !strings.Contains(v, "ctrl+g to edit the plan") || strings.Contains(v, "clear context") {
		t.Fatalf("the box:\n%s", v)
	}
	mm, _ := m.Update(planEditedMsg{approvalID: "apr_1", text: "1. edit b.txt"})
	m = mm.(model)
	if v := m.View(); !strings.Contains(v, "1. edit b.txt") || strings.Contains(v, "a.txt") || !strings.Contains(v, "edited by you") {
		t.Fatalf("not shown again:\n%s", v)
	}
	// An Enter typed too early is no answer to what nobody has read.
	mm, _ = m.Update(kEnter)
	if m = mm.(model); m.question == nil {
		t.Fatal("approved unseen")
	}
	m = answerWith(t, m, kEnter)
	in := sent("answer")
	if len(in) != 1 || in[0]["plan"] != "1. edit b.txt" || in[0]["clear_context"] != nil {
		t.Fatalf("%v", in)
	}
	if a, _ := in[0]["answers"].(map[string]any); a[planHead+ownPlan+planTail] != "Yes, and auto-accept edits" {
		t.Fatalf("the answer names another question: %v", a)
	}
	if m.lastPlan != "1. edit b.txt" || m.planMove != nil {
		t.Fatalf("%q, %v", m.lastPlan, m.planMove)
	}
}

func TestPlanNotEdited(t *testing.T) {
	m, sent := planQuestion(t, nil)
	for _, msg := range []planEditedMsg{{approvalID: "apr_1", text: ownPlan}, {approvalID: "apr_1"}, {approvalID: "apr_0", text: "of another"}, {approvalID: "apr_1", err: io.EOF}} {
		mm, _ := m.Update(msg)
		if m = mm.(model); m.question.plan.edited {
			t.Fatalf("%+v changed the plan", msg)
		}
	}
	answerWith(t, m, kDown, kEnter)
	in := sent("answer")
	if len(in) != 1 || in[0]["plan"] != nil {
		t.Fatalf("%v", in)
	}
}

func TestPlanGoesOnInANewConversation(t *testing.T) {
	yes := true
	m, sent := planQuestion(t, &config.Settings{ShowClearContextOnPlanAccept: &yes})
	if v := m.View(); !strings.Contains(v, "❯ 1. Yes, clear context (42% used) and auto-accept edits") {
		t.Fatalf("the box:\n%s", v)
	}
	mm, _ := m.Update(planEditedMsg{approvalID: "apr_1", text: "1. edit b.txt"})
	m = answerWith(t, mm.(model), kEnter)
	in := sent("answer")
	if len(in) != 1 || in[0]["clear_context"] != true || in[0]["plan"] != "1. edit b.txt" {
		t.Fatalf("%v", in)
	}
	if a, _ := in[0]["answers"].(map[string]any); a[planHead+ownPlan+planTail] != "Yes, and auto-accept edits" {
		t.Fatalf("%v", a)
	}
	// Nothing moves while the turn goes on.
	mm, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	if m = mm.(model); m.sessionID != "ses_old" || m.planMove == nil {
		t.Fatal("moved too early")
	}
	m.opts.Permission = core.PermAcceptEdits // the daemon's permission.mode
	m.running = false
	mm, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	m = mm.(model)
	if all := strings.Join(m.history, ""); m.sessionID != "" || !m.running || !strings.Contains(all, "Implement the following plan:") || !strings.Contains(all, "1. edit b.txt") {
		t.Fatalf("session %q, running %v:\n%s", m.sessionID, m.running, all)
	}
	if m.previous != "ses_old" || m.opts.Permission != core.PermAcceptEdits || m.planMove != nil {
		t.Fatalf("previous %q, mode %q", m.previous, m.opts.Permission)
	}
}

func TestPlanStaysAfterAStop(t *testing.T) {
	yes := true
	m, _ := planQuestion(t, &config.Settings{ShowClearContextOnPlanAccept: &yes})
	m = answerWith(t, m, kEnter)
	m.running, m.notify.turnEnd = false, turnStopped
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	if m = mm.(model); m.sessionID != "ses_old" || m.planMove != nil || m.running {
		t.Fatal("a stopped turn went on elsewhere")
	}
}

// A plan longer than the window can be read whole.
func TestLongPlanPages(t *testing.T) {
	m, _ := planQuestion(t, nil)
	m.width, m.height = 60, 24
	mm, _ := m.Update(planEditedMsg{approvalID: "apr_1", text: strings.Repeat("a line\n", 60) + "the last line"})
	m = mm.(model)
	if v := m.View(); !strings.Contains(v, "pgdown to read on") || !strings.Contains(v, "Would you like to proceed?") {
		t.Fatalf("no pages:\n%s", v)
	}
	for range 20 {
		m.question.pauseEnds = time.Time{}
		mm, _ = m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
		m = mm.(model)
	}
	if v := m.View(); !strings.Contains(v, "the last line") {
		t.Fatalf("the end is out of reach:\n%s", v)
	}
}
