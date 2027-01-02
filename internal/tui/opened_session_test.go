package tui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/skills"
)

// openedLab is a terminal in the conversation ses_main whose server notes
// what would change something.
func openedLab(t *testing.T) (m model, changed func() []string) {
	t.Helper()
	var mu sync.Mutex
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			body, _ := io.ReadAll(r.Body)
			mu.Lock()
			calls = append(calls, r.Method+" "+r.URL.Path+" "+string(body))
			mu.Unlock()
		}
		_ = json.NewEncoder(w).Encode(map[string]any{})
	}))
	t.Cleanup(srv.Close)
	o := plainOpts()
	o.Client, o.AgentID, o.SessionTitle = client.New(srv.URL), "agt_1", "MAIN-ONE"
	m = newModel(o)
	m.width, m.height, m.sessionID = 100, 40, "ses_main"
	m.tab = &tabTitle{}
	m.history = append(m.history, RenderUserTurn(&m.opts, "the main prompt"))
	return m, func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := calls
		calls = nil
		return out
	}
}

// ranOnce runs a command and what it is made of, without what follows from it.
func ranOnce(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	if b, ok := cmd().(tea.BatchMsg); ok {
		for _, c := range b {
			ranOnce(c)
		}
	}
}

// openOther opens ses_other as the hub or /tasks does.
func openOther(t *testing.T, m model, from string) model {
	t.Helper()
	if from == "hub" {
		m = update(t, m, agentHubLoadedMsg{sessions: []hubSession{
			{Current: true, SessionID: "ses_main", Title: "MAIN-ONE"},
			{SessionID: "ses_other", AgentID: "agt_1", TaskID: "tsk_other", Title: "OTHER-TWO", Brief: "the other prompt", State: core.TaskCompleted},
		}}, tea.KeyMsg{Type: tea.KeyDown}, tea.KeyMsg{Type: tea.KeyEnter})
	} else {
		m.viewAgent(subagentEntry{HubSession: true, SessionID: "ses_other", AgentID: "agt_1", TaskID: "tsk_other", Name: "OTHER-TWO", Title: "OTHER-TWO", Brief: "the other prompt", State: core.TaskCompleted})
	}
	if m.viewedSessionID() != "ses_other" {
		t.Fatalf("%s: opened %q", from, m.viewedSessionID())
	}
	return m
}

// /rename names the session on the screen, not the one the terminal was
// started with: on the server, on the input rule, in the terminal's title.
func TestRenameOfAnOpenedSession(t *testing.T) {
	for _, from := range []string{"hub", "tasks"} {
		t.Run(from, func(t *testing.T) {
			m, changed := openedLab(t)
			m = openOther(t, m, from)
			if v := stripANSI(m.View()); !strings.Contains(v, "OTHER-TWO -") {
				t.Errorf("its name is not on the input rule:\n%s", v)
			}
			m.input.SetValue("/rename NEW-NAME")
			next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
			m = runCmds(t, next.(model), cmd)
			got := changed()
			if len(got) != 1 || !strings.HasPrefix(got[0], "PATCH /v1/sessions/ses_other ") || !strings.Contains(got[0], "NEW-NAME") {
				t.Errorf("sent %q", got)
			}
			v := stripANSI(m.View())
			if !strings.Contains(v, "Session renamed to: NEW-NAME") || !strings.Contains(v, "NEW-NAME -") || strings.Contains(v, "OTHER-TWO") {
				t.Errorf("the screen does not say so:\n%s", v)
			}
			if m.showTitle(); m.tab.shown != "NEW-NAME" {
				t.Errorf("the terminal's title: %q", m.tab.shown)
			}
			if m.opts.SessionTitle != "MAIN-ONE" {
				t.Errorf("the other conversation is called %q", m.opts.SessionTitle)
			}
			// What the server says later counts, and an answer from before does not.
			m.applyViewPermission(viewPermissionMsg{sessionID: "ses_other", title: "OTHER-TWO", gen: m.permGen - 1})
			if m.viewEntry.Title != "NEW-NAME" {
				t.Errorf("an old answer named it %q", m.viewEntry.Title)
			}
			m.applyViewPermission(viewPermissionMsg{sessionID: "ses_other", title: "FROM-ELSEWHERE", gen: m.permGen})
			if m.viewEntry.Title != "FROM-ELSEWHERE" {
				t.Errorf("renamed in another terminal, here it is %q", m.viewEntry.Title)
			}
			m.viewMain()
			if v := stripANSI(m.View()); !strings.Contains(v, "MAIN-ONE -") {
				t.Errorf("back in the first one:\n%s", v)
			}
		})
	}
}

// A subagent has no name of its own to give: as in Claude Code the main
// conversation gets it, and the view says so.
func TestRenameWhileASubagentIsOnScreen(t *testing.T) {
	m, changed := openedLab(t)
	m.subagents = []subagentEntry{{TaskID: "tsk_sub", SessionID: "ses_sub", Name: "helper", State: core.TaskCompleted}}
	m.viewAgent(m.subagents[0])
	cmd := m.execCommandArgs("/rename", "NEW-NAME")
	m = runCmds(t, m, cmd)
	if got := changed(); len(got) != 1 || !strings.HasPrefix(got[0], "PATCH /v1/sessions/ses_main ") {
		t.Errorf("sent %q", got)
	}
	if v := stripANSI(m.View()); !strings.Contains(v, "Session renamed to: NEW-NAME") {
		t.Errorf("the view does not say so:\n%s", v)
	}
}

// What would change, or answer about, the conversation that is not on the
// screen does not run there: it says how to do it here.
func TestCommandsThatWouldActOnTheOtherConversation(t *testing.T) {
	for _, line := range []string{"/compact", "/compact the tests", "/rewind", "/rewind 1 both", "/rewind undo", "/background", "/background go on", "/branch", "/fork look", "/subtask look",
		"/init", "/add-dir /tmp", "/btw why", "/recap", "/export", "/copy", "/context", "/diff", "/plan do it", "/goal-max cancel", "/goal-max ship it", "/resume", "/cd /tmp", "/restart",
		"/doctor look", "/statusline make one", "/statusline", "/debug", "/debug it hangs",
		"/permissions allow Bash(make *)", "/permissions deny Bash(rm *)", "/permissions ask Bash(ls)", "/permissions remove Bash(ls)", "/allowed-tools deny Bash(rm *)", "/permissions", "/my-skill now", "!touch made"} {
		t.Run(line, func(t *testing.T) {
			m, changed := openedLab(t)
			m.skillCmds = []slashCommand{{Name: "/my-skill"}}
			m = openOther(t, m, "hub")
			before := len(m.history)
			if strings.HasPrefix(line, "!") {
				m.shellMode = true
			}
			m.input.SetValue(strings.TrimPrefix(line, "!"))
			next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
			m = next.(model)
			if m.running || m.compacting || m.shellRunning || m.backgrounded != nil || m.moved != nil || m.rewindPanel != nil || m.resumePanel != nil || m.diff != nil {
				t.Error("it began for the other conversation")
			}
			m = runCmds(t, m, cmd)
			if got := changed(); len(got) > 0 {
				t.Errorf("sent %q", got)
			}
			if v := stripANSI(m.View()); !strings.Contains(v, "onlybash attach ses_other") || len(m.history) != before {
				t.Errorf("the screen does not say so:\n%s", v)
			}
		})
	}
}

// What waits in the queue belongs to the conversation in which it was typed,
// whatever is on the screen when its turn comes.
func TestQueuedCommandsStayWithTheirConversation(t *testing.T) {
	for line, want := range map[string]string{"/rename QUEUED": "PATCH /v1/sessions/ses_main ", "/compact": "POST /v1/sessions/ses_main/compact "} {
		m, changed := openedLab(t)
		m = openOther(t, m, "hub")
		m.queued = []string{line}
		cmd := m.dispatchQueued()
		if m.viewedSessionID() != "ses_other" {
			t.Errorf("%s: the screen went to %q", line, m.viewedSessionID())
		}
		ranOnce(cmd)
		if got := changed(); len(got) != 1 || !strings.HasPrefix(got[0], want) {
			t.Errorf("%s: sent %q", line, got)
		}
	}
}

// A skill from the queue that had to be looked up first goes there, too.
func TestQueuedSkillStaysWithItsConversation(t *testing.T) {
	m, _ := openedLab(t)
	m = openOther(t, m, "hub")
	m.queued = []string{"/new-skill now"}
	msg, ok := m.dispatchQueued()().(commandLookedUpMsg)
	if !ok || !msg.main {
		t.Fatalf("%+v", msg)
	}
	msg.list = &client.SkillList{Skills: []skills.Skill{{Name: "new-skill", UserInvocable: true}}}
	m.applyLookedUp(msg)
	if !m.running || len(m.viewNotes) > 0 {
		t.Errorf("running %v, said %q", m.running, m.viewNotes)
	}
}

// The rules of a session in this terminal's folder are this folder's.
func TestPermissionsOfAnOpenedSessionInThisFolder(t *testing.T) {
	m, _ := openedLab(t)
	m = openOther(t, m, "tasks")
	m.viewEntry.Directory, _ = os.Getwd()
	if m.refusedHere("/permissions", "") {
		t.Error("the panel is refused")
	}
	if !m.refusedHere("/permissions", "deny Bash(rm *)") {
		t.Error("a rule is saved without a word on the screen")
	}
}
