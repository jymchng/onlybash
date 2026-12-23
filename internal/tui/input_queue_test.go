package tui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

func TestQueuedCommandAndMessage(t *testing.T) {
	postedCh := make(chan string, 4)
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/sessions/ses_original/messages", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Text string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		postedCh <- body.Text
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"status":"queued"}`))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{}`)) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	o := plainOpts()
	o.Client = client.New(srv.URL)
	m := newModel(o)
	m.width, m.height = 100, 40
	m.startTurn()
	m.taskID, m.sessionID = "tsk_original", "ses_original"
	m.history = append(m.history, "● earlier answer\n")
	// /compact rewrites the conversation, so it waits for the turn; the prompt
	// after it is edited from the queue and posted to the running turn.
	m.queued = []string{"/compact", "follow up"}
	next, _ := m.Update(keyMsg("up"))
	m = next.(model)
	if m.input.Value() != "follow up" || len(m.queued) != 1 {
		t.Fatalf("edit queue %q, draft %q", m.queued, m.input.Value())
	}
	next, cmd := m.Update(keyMsg("enter"))
	m = next.(model)
	if cmd != nil {
		m = run(t, m, cmd)
	}
	if len(m.posted) != 1 || m.posted[0].text != "follow up" || len(m.queued) != 1 || m.queued[0] != "/compact" {
		t.Fatalf("posted %v queued %q", m.posted, m.queued)
	}
	select {
	case got := <-postedCh:
		if got != "follow up" {
			t.Fatalf("posted %q", got)
		}
	default:
		t.Fatal("the prompt was not posted to the running turn")
	}
	if m.running == false {
		t.Fatal("posting a prompt must not stop the turn")
	}
	id := m.posted[0].id
	next, _ = m.Update(eventMsg{ev: &core.Event{TaskID: m.taskID, SessionID: "ses_original", Type: "user.message",
		Data: map[string]any{"ids": []any{id}, "texts": []any{"follow up"}}}})
	m = next.(model)
	if len(m.posted) != 0 || !strings.Contains(stripANSI(strings.Join(m.history, "")), "follow up") {
		t.Fatalf("read prompt not in conversation: posted %v", m.posted)
	}
	// The turn ends: a queued /clear now runs.
	m.queued = []string{"/clear"}
	m.finishTurn(&core.Event{Type: "task.completed"}, &client.TaskResult{TaskID: "tsk_original", Output: "done"}, nil)
	next, _ = m.Update(animTickMsg{})
	m = next.(model)
	if m.running || len(m.queued) != 0 || strings.Contains(strings.Join(m.history, ""), "earlier answer") {
		t.Fatalf("queued /clear did not run after the turn: running=%v queue=%q", m.running, m.queued)
	}
}

func TestAgentHubEntry(t *testing.T) {
	opts := plainOpts()
	opts.AgentHub = true
	m := newModel(opts)
	m.width, m.height = 100, 35
	if m.overlay == nil || !strings.Contains(m.View(), "Completed") {
		t.Fatal("agents should open its hub")
	}
	_, cmd := m.Update(keyMsg("esc"))
	if cmd == nil {
		t.Fatal("esc should close standalone hub")
	}
}

// Commands that only show something or change a setting for the next turn
// run at once during a turn, as Claude Code's immediate commands do; the
// conversation-changing ones and prompts wait in the queue.
func TestImmediateCommandsWhileRunning(t *testing.T) {
	m := newModel(plainOpts())
	m.startTurn()
	m.taskID = "tsk_running"
	for _, key := range []string{"/effort high", "enter"} {
		next, _ := m.Update(keyMsg(key))
		m = next.(model)
	}
	if len(m.queued) != 0 || m.opts.Effort != "high" || !strings.Contains(strings.Join(m.history, ""), "Set effort level to high") {
		t.Fatalf("/effort should apply at once: queued %q effort %q", m.queued, m.opts.Effort)
	}
	for _, key := range []string{"/help", "enter", "enter"} {
		next, _ := m.Update(keyMsg(key))
		m = next.(model)
	}
	if m.info == nil || len(m.queued) != 0 {
		t.Fatalf("/help should open at once, queued %q", m.queued)
	}
	next, _ := m.Update(keyMsg("esc"))
	m = next.(model)
	for _, key := range []string{"/compact", "enter", "enter", "use more subagents", "enter"} {
		next, _ := m.Update(keyMsg(key))
		m = next.(model)
	}
	if len(m.queued) != 2 || m.queued[0] != "/compact" || m.queued[1] != "use more subagents" {
		t.Fatalf("queue %q", m.queued)
	}
	if !m.running {
		t.Fatal("an immediate command must not end the turn")
	}
}

// The queued prompts are one block: a blank line after the transcript, the
// prompts together, then the hint.
func TestQueuedBlockSpacing(t *testing.T) {
	m := newModel(plainOpts())
	m.width = 80
	m.startTurn()
	m.history = append(m.history, "● Agent(Survey repository structure)\n  ⎿  Read(README.md)\n")
	m.queued = []string{"first", "second"}
	body := m.conversationBody()
	want := "  ⎿  Read(README.md)\n\n❯ first\n❯ second\n  ⎿  Queued · ctrl+x ctrl+s to send now\n"
	if !strings.HasSuffix(body, want) {
		t.Fatalf("queued block:\n%q\nwant suffix\n%q", body[max(0, len(body)-200):], want)
	}
}

// With the focus moved down to the agent list, the input bar shows no
// cursor; back up, it does again.
func TestInputCursorHiddenWhilePanelFocused(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI)
	defer lipgloss.SetColorProfile(prev)
	opts := plainOpts()
	opts.Plain = false // the cursor is drawn only when styled
	m := newModel(opts)
	m.width, m.height = 80, 30
	m.input.SetValue("draft")
	m.input.Focus()
	focused := m.input.View()
	blurred := m.input
	blurred.Blur()
	if focused == blurred.View() {
		t.Fatal("a focused input should draw a cursor")
	}
	m.panelFocus = true
	if v := m.View(); strings.Contains(v, focused) || !strings.Contains(v, blurred.View()) {
		t.Fatal("cursor still drawn in the input bar while the agent list has focus")
	}
	m.panelFocus = false
	if v := m.View(); !strings.Contains(v, m.input.View()) || strings.Contains(v, blurred.View()) {
		t.Fatal("cursor not back when the focus returns")
	}
}

// The wheel and PgUp/PgDn scroll the conversation (the TUI owns the screen,
// so the terminal's scrollback cannot); scrolling stops at the top and the
// bottom.
func TestConversationScrolls(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 60, 20
	for i := 0; i < 60; i++ {
		m.history = append(m.history, fmt.Sprintf("line %02d\n", i))
	}
	_ = m.View()
	if !strings.Contains(m.View(), "line 59") || strings.Contains(m.View(), "line 00") {
		t.Fatal("should start at the bottom")
	}
	next, _ := m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp})
	m = next.(model)
	if m.scroll != scrollLines || strings.Contains(m.View(), "line 59") {
		t.Fatalf("wheel up: scroll %d", m.scroll)
	}
	for i := 0; i < 50; i++ {
		next, _ = m.Update(tea.KeyMsg{Type: tea.KeyPgUp})
		m = next.(model)
	}
	v := m.View()
	if !strings.Contains(v, "line 00") || m.scroll != m.maxScroll() {
		t.Fatalf("pgup should stop at the top: scroll %d max %d", m.scroll, m.maxScroll())
	}
	m.history = append(m.history, "new 1\n", "new 2\n")
	for i := 0; i < 50; i++ {
		next, _ = m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
		m = next.(model)
	}
	if m.scroll != 0 || !strings.Contains(m.View(), "new 2") {
		t.Fatalf("pgdown should return to the bottom: scroll %d", m.scroll)
	}
	next, _ = m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown})
	m = next.(model)
	if m.scroll != 0 {
		t.Fatal("cannot scroll below the bottom")
	}
}

// TestRuneBurstIsTyped: letters read in one burst are text, never key
// names ("end" used to jump to the line end and vanish).
func TestRuneBurstIsTyped(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	for _, w := range []string{"Also ", "end", " your ", "up", " ", "enter"} {
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(w)})
		m = next.(model)
	}
	if got := m.input.Value(); got != "Also end your up enter" {
		t.Fatalf("input %q", got)
	}
}
