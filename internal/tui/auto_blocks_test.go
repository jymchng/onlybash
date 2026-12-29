package tui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// blockServer serves two blocked commands and records what is posted.
type blockServer struct {
	mu     sync.Mutex
	blocks []core.AutoBlock
	posts  []string
}

func (b *blockServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if r.Method == "POST" {
		body, _ := io.ReadAll(r.Body)
		b.posts = append(b.posts, r.URL.Path+" "+strings.TrimSpace(string(body)))
	}
	switch {
	case strings.HasSuffix(r.URL.Path, "/approve"), strings.HasSuffix(r.URL.Path, "/hold"):
		w.WriteHeader(http.StatusNoContent)
	case strings.HasSuffix(r.URL.Path, "/blocks"):
		_ = json.NewEncoder(w).Encode(map[string]any{"blocks": b.blocks})
	case strings.HasSuffix(r.URL.Path, "/tasks"):
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"task_id":"tsk_new","session_id":"ses_1"}`))
	default:
		http.NotFound(w, r)
	}
}

func (b *blockServer) sent(part string) (out []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, p := range b.posts {
		if strings.Contains(p, part) {
			out = append(out, p)
		}
	}
	return out
}

func blockModel(t *testing.T, blocks ...core.AutoBlock) (model, *blockServer) {
	t.Helper()
	permEnv(t, "", "")
	b := &blockServer{blocks: blocks}
	srv := httptest.NewServer(b)
	t.Cleanup(srv.Close)
	o := plainOpts()
	o.Client = client.New(srv.URL)
	o.AgentID = "agt_1"
	m := newModel(o)
	m.width, m.height, m.sessionID = 100, 40, "ses_1"
	return m, b
}

func block(id, detail string, approvable bool) core.AutoBlock {
	return core.AutoBlock{ID: id, Tool: "bash", Detail: detail, Reason: "Auto mode: risky.", At: time.Now(), Approvable: approvable}
}

func pressCmd(t *testing.T, m model, key tea.KeyMsg) (model, tea.Msg) {
	t.Helper()
	next, cmd := m.update(key)
	if cmd == nil {
		return *next, nil
	}
	return *next, cmd()
}

func openBlocked(t *testing.T, m model) model {
	t.Helper()
	m = update(t, m, m.permissionsCommand("")())
	return update(t, m, keyMsg("left"), keyMsg("down"))
}

func TestApproveBlockedCommandInPermissions(t *testing.T) {
	m, srv := blockModel(t, block("blk_b", "rm -rf b", true), block("blk_a", "rm -rf  'a  a'", true), block("blk_e", ".onlybash/x", false))
	m.recordPermBlock("Bash(rm c)", `Error: Permission to use bash has been denied by the rule "Bash(rm:*)" in the settings.`)
	m.permBlocks[0].at = time.Now().Add(-time.Hour)
	m = openBlocked(t, m)
	labels := m.blockRows()
	pick := func(id string) {
		t.Helper()
		for i, r := range labels {
			if r.auto != nil && r.auto.ID == id || r.auto == nil && id == "deny" {
				m.permPanel.sel = i
				return
			}
		}
		t.Fatal("no row " + id)
	}
	pick("blk_a")
	if v := stripANSI(m.View()); !strings.Contains(v, "rm -rf  'a  a'") || !strings.Contains(v, "r to approve and retry") || !strings.Contains(v, "Bash(rm c)") {
		t.Fatalf("the command is not shown as it is:\n%s", v)
	}
	for _, id := range []string{"deny", "blk_e"} {
		pick(id)
		m = update(t, m, keyMsg("r"), keyMsg("enter"))
		if len(m.permPanel.approve) != 0 || !strings.Contains(stripANSI(m.View()), cannotApprove()) {
			t.Fatalf("%s can be approved:\n%s", id, stripANSI(m.View()))
		}
	}
	pick("blk_b")
	m = update(t, m, keyMsg("enter"), keyMsg("enter")) // approve, take back
	if len(m.permPanel.approve) != 0 {
		t.Fatal("not taken back")
	}
	m = update(t, m, keyMsg("enter"))
	pick("blk_a")
	m = update(t, m, keyMsg("r"))
	if len(srv.sent("approve")) != 0 {
		t.Fatal("sent before the dialog closed")
	}
	m, msg := pressCmd(t, m, keyMsg("esc"))
	if got := srv.sent("/approve"); len(got) != 2 || !strings.Contains(strings.Join(got, "\n"), "blk_a") {
		t.Fatalf("sent %v", got)
	}
	m = update(t, m, msg)
	if !m.running || m.permPanel != nil {
		t.Fatal("the agent did not go on")
	}
	// Only the r row is named to the agent, space for space.
	if again := msg.(blocksApprovedMsg).retry; len(again) != 1 || again[0] != "rm -rf  'a  a'" {
		t.Fatalf("told the agent %q", again)
	}
}

func TestDiscardApprovals(t *testing.T) {
	m, srv := blockModel(t, block("blk_a", "rm -rf a", true))
	m = openBlocked(t, m)
	m = update(t, m, keyMsg("r"), tea.KeyMsg{Type: tea.KeyCtrlC})
	if m.permPanel == nil || !strings.Contains(stripANSI(m.View()), "ctrl+c again") {
		t.Fatal("closed at once")
	}
	m, _ = pressCmd(t, m, tea.KeyMsg{Type: tea.KeyCtrlC})
	if m.permPanel != nil || len(srv.sent("approve")) != 0 {
		t.Fatal("not discarded")
	}
}

// A command that does not fit the window cannot be approved.
func TestLongBlockedCommandCannotBeApproved(t *testing.T) {
	m, _ := blockModel(t, block("blk_a", "rm -rf a"+strings.Repeat("\n# x", 100), true))
	m = openBlocked(t, m)
	m = update(t, m, keyMsg("r"))
	if v := stripANSI(m.View()); len(m.permPanel.approve) != 0 || !strings.Contains(v, cannotApprove()) || !strings.Contains(v, "lines not shown") {
		t.Fatalf("view:\n%s", v)
	}
}

func TestOfferAfterTurnThatStopped(t *testing.T) {
	for key, always := range map[string]string{"o": `"always":false`, "y": `"always":true`} {
		m, srv := blockModel(t, block("blk_a", "rm -rf a", true))
		m.startTurn()
		m.started = time.Now().Add(-time.Hour)
		m.taskID = "tsk_1"
		m = update(t, m,
			eventMsg{ev: &core.Event{Type: "tool.start", Data: map[string]any{"tool": "bash", "tool_call_id": "c1", "command": "rm -rf a"}}},
			eventMsg{ev: &core.Event{Type: "tool.end", Data: map[string]any{"tool_call_id": "c1", "is_error": true, "summary": "Error: Auto mode blocked this action because it could be destructive"}}})
		if !m.turnBlocked || !strings.Contains(m.toast, "bash blocked by auto mode · /permissions") {
			t.Fatalf("notice %q", m.toast)
		}
		m = update(t, m, resultMsg{res: &client.TaskResult{Output: "It was blocked."}})
		m = update(t, m, m.loadAutoBlocks(true)())
		if v := stripANSI(m.View()); !strings.Contains(v, "Blocked by auto mode") || !strings.Contains(v, "ctrl+x o") {
			t.Fatalf("not offered:\n%s", v)
		}
		m = update(t, m, keyMsg(key)) // typed text, not an answer
		if len(srv.sent("approve")) != 0 || m.input.Value() != key {
			t.Fatal("a plain key approved")
		}
		m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlX})
		m, msg := pressCmd(t, m, keyMsg(key))
		if got := srv.sent("approve"); len(got) != 1 || !strings.Contains(got[0], always) {
			t.Fatalf("%s sent %v", key, got)
		}
		if m = update(t, m, msg); !m.running || m.stopped != nil {
			t.Fatal("the agent did not go on")
		}
	}
}

func TestQuestionCountdown(t *testing.T) {
	ask := func(m model) model {
		return update(t, m, eventMsg{ev: &core.Event{Type: "question.asked", At: time.Now(), Data: map[string]any{"approval_id": "apr_1",
			"questions": []core.Question{{Kind: core.QuestionPermission, Action: actionAutoBlock, Header: "Blocked by auto mode", Question: "rm -rf  a\n\nAllow?",
				TimeoutSeconds: 120, Options: []core.QuestionOption{{Label: "Yes, this once"}, {Label: "No"}}}}}}})
	}
	m, srv := blockModel(t)
	m.running = true
	m = ask(m)
	v := stripANSI(m.View())
	if !strings.Contains(v, "OnlyBash will automatically block this request in 2:00") && !strings.Contains(v, "in 1:59") || !strings.Contains(v, "rm -rf  a") {
		t.Fatalf("no countdown:\n%s", v)
	}
	if !m.counting {
		t.Fatal("the countdown does not move")
	}
	m.question.pauseEnds = time.Time{} // the 0.7 s in which only esc counts are over (card #276)
	m, msg := pressCmd(t, m, keyMsg("down"))
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			if c != nil {
				c()
			}
		}
	}
	if got := srv.sent("/hold"); len(got) != 1 || strings.Contains(stripANSI(m.View()), "automatically block") {
		t.Fatalf("not held: %v", got)
	}

	// Someone who is writing is there too: the question waits for the draft.
	busy := m
	busy.question = nil
	busy = ask(typing(t, busy, "wait"))
	if v := stripANSI(busy.View()); busy.question.counting() || strings.Contains(v, "automatically block") || !strings.Contains(v, "rm -rf  a") {
		t.Fatalf("the clock runs while a draft is written:\n%s", v)
	}

	// Without an answer the daemon closes it.
	m = ask(m)
	m = update(t, m, eventMsg{ev: &core.Event{Type: "question.answered", Data: map[string]any{"approval_id": "apr_1", "expired": true}}})
	if m.question != nil || !strings.Contains(stripANSI(strings.Join(m.history, "")), "Nobody answered in time") {
		t.Fatal("the dialog stayed open")
	}
}

// The reason of the selected call is there to its end in a narrow window, and
// so are the keys and the whole command over them.
func TestBlockedReasonWhole(t *testing.T) {
	b := block("blk_a", "rm -rf a"+strings.Repeat("\n# x", 12), true)
	b.Reason = strings.Repeat("it could be destructive or reach outside ", 4) + "THE END"
	m, _ := blockModel(t, b)
	m.width, m.height = 60, 30
	m = openBlocked(t, m)
	v := strings.Join(strings.Fields(stripANSI(m.View())), " ")
	for _, want := range []string{"rm -rf a # x", "THE END", "r to approve and retry · enter to approve for later · esc to close"} {
		if !strings.Contains(v, want) {
			t.Errorf("no %q in:\n%s", want, stripANSI(m.View()))
		}
	}
}

// A host the sandbox refused is offered after the turn, by its name.
func TestOfferHost(t *testing.T) {
	for key, want := range map[string][3]string{
		"o": {`"always":false`, "may connect to example.test in this session"},
		"y": {`"always":true`, "may always connect to example.test"},
	} {
		b := block("blk_h", "example.test", true)
		b.Tool = toolNetwork
		m, srv := blockModel(t, b)
		m.startTurn()
		m.started = time.Now().Add(-time.Hour)
		m.taskID = "tsk_1"
		m = update(t, m, eventMsg{ev: &core.Event{Type: core.EventHostRefused, Data: map[string]any{"host": "example.test"}}})
		if !m.turnBlocked || !strings.Contains(m.toast, "refused a connection to example.test") {
			t.Fatalf("notice %q", m.toast)
		}
		m = update(t, m, resultMsg{res: &client.TaskResult{Output: "I could not connect."}})
		m = update(t, m, m.loadAutoBlocks(true)())
		if v := stripANSI(m.View()); !strings.Contains(v, "The sandbox refused a connection to") || !strings.Contains(v, "ctrl+x y to always allow it") {
			t.Fatalf("not offered:\n%s", v)
		}
		m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlX})
		m, msg := pressCmd(t, m, keyMsg(key))
		if got := srv.sent("approve"); len(got) != 1 || !strings.Contains(got[0], want[0]) {
			t.Fatalf("%s sent %v", key, got)
		}
		m = update(t, m, msg)
		if h := stripANSI(strings.Join(m.history, "")); !m.running || !strings.Contains(h, want[1]) || !strings.Contains(h, "Run again what needs it.") || strings.Contains(h, "auto mode") {
			t.Errorf("after it:\n%s", h)
		}
	}
}

// When a subagent ended, the note offers what was blocked in it, also after
// the turn that its answer starts.
func TestOfferABlockOfASubagent(t *testing.T) {
	old := block("blk_1", "rm -rf build", true)
	old.Agent, old.Dir, old.At = "scout", "/w/tree", time.Now().Add(-time.Hour)
	m, b := blockModel(t, old)
	ended := eventMsg{ev: &core.Event{Type: "subagent.finished", Data: map[string]any{"child_task_id": "tsk_c", "blocked": 1.0}}}
	m = update(t, m, ended)
	if !m.agentBlocked {
		t.Fatal("not noticed")
	}
	load := func() { t.Helper(); m = update(t, m, m.loadAutoBlocks(true)()) }
	load()
	for _, width := range []int{100, 60} {
		m.width = width
		if v := stripANSI(m.View()); !strings.Contains(v, "Blocked by auto mode in the subagent scout") || !strings.Contains(v, "rm -rf build") || !strings.Contains(v, "it runs in /w/tree") || !strings.Contains(v, "ctrl+x o") {
			t.Fatalf("no note:\n%s", v)
		}
	}
	m.startTurn() // with the subagent's answer
	if v := stripANSI(m.View()); strings.Contains(v, "in the subagent") {
		t.Fatalf("a note during a turn:\n%s", v)
	}
	m = update(t, m, resultMsg{res: &client.TaskResult{Output: "ok"}})
	load()
	if m.stopped == nil || m.agentBlocked {
		t.Fatal("not offered after the turn")
	}
	m.startTurn()
	m = update(t, m, resultMsg{res: &client.TaskResult{Output: "ok"}})
	if load(); m.stopped != nil || m.agentBlocked {
		t.Fatal("offered a third time")
	}
	// Another one ends while nothing runs: only its row says so. Its block is
	// offered, the old one is not.
	row := subagentEntry{TaskID: "tsk_d", Background: true, State: core.TaskRunning}
	done := row
	done.State = core.TaskCompleted
	m.noteTransition(row, done, time.Now())
	if load(); m.stopped != nil || m.agentBlocked {
		t.Fatal("an old one is offered again")
	}
	m.offered, m.offeredTwice = "", ""
	m.noteTransition(row, done, time.Now())
	load()
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlX})
	m, msg := pressCmd(t, m, keyMsg("o"))
	m = update(t, m, msg)
	if got := b.sent("/approve"); len(got) != 1 || !strings.Contains(got[0], "blk_1") || !m.running {
		t.Fatalf("approved %q", got)
	}
	if got := strings.Join(strings.Fields(stripANSI(strings.Join(m.history, " "))), " "); !strings.Contains(got, "scout, a subagent, in the folder /w/tree") {
		t.Fatalf("the agent was told %q", got)
	}
}
