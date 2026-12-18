package tui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
)

// drain runs cmd and every command it batches, returning their messages
// (ticks are skipped: they would only wait).
func drain(t *testing.T, cmd tea.Cmd) []tea.Msg {
	t.Helper()
	if cmd == nil {
		return nil
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(300 * time.Millisecond):
		return nil // a tick
	}
	if b, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, c := range b {
			out = append(out, drain(t, c)...)
		}
		return out
	}
	return []tea.Msg{msg}
}

// Regression (PRD-002 follow-up): when a turn ended, a push notification,
// the agent poll and the reconciliation tick refreshed the agents hub with
// loadHub(false), which opens it, so the conversation was replaced by
// "Your session moved to the background". Background refreshes must only
// update an open hub.
func TestBackgroundRefreshesNeverOpenTheHub(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/v1/sessions"):
			_, _ = io.WriteString(w, `{"sessions":[]}`)
		case strings.HasPrefix(r.URL.Path, "/v1/tasks"):
			_, _ = io.WriteString(w, `{"tasks":[]}`)
		default:
			_, _ = io.WriteString(w, `{}`)
		}
	}))
	defer srv.Close()
	o := plainOpts()
	o.Client = client.New(srv.URL)
	for name, trigger := range map[string]func(*model) tea.Cmd{
		"notification": func(m *model) tea.Cmd {
			m.notes = &client.NotificationStream{Status: 200}
			m.notePending = true
			return m.applyDebouncedNote()
		},
		"agent poll": func(m *model) tea.Cmd {
			_, cmd := m.Update(agentPollMsg{})
			return cmd
		},
		"reconcile tick": func(m *model) tea.Cmd {
			m.polling = true
			_, cmd := m.Update(notifyTickMsg{})
			return cmd
		},
	} {
		m := newModel(o)
		m.width, m.height = 100, 30
		m.notesOff = true
		for _, msg := range drain(t, trigger(&m)) {
			if _, ok := msg.(agentHubLoadedMsg); !ok {
				continue
			}
			mm, _ := m.Update(msg)
			m = mm.(model)
		}
		if m.overlay != nil {
			t.Errorf("%s opened the agents hub", name)
		}
	}
}
