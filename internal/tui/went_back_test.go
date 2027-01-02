package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
)

// The conversation goes back in another place: it is drawn anew, what is
// being written stays, and this terminal's own /rewind is not told twice.
func TestWentBackElsewhere(t *testing.T) {
	m, s := rewindModel(t)
	m.drawAnew(s.entries)
	const told = "went back to an earlier message in another place"
	note := func(n client.Notification) {
		t.Helper()
		n.Type = "session.changed"
		if m.handleNote(n) != nil {
			next, cmd := m.Update(notifyDebounceMsg{})
			m = runCmds(t, next.(model), cmd)
		}
	}
	s.entries = s.entries[:2]
	for _, n := range []client.Notification{
		{SessionID: "ses_a"}, {SessionID: "ses_b", State: "rewound"}, {SessionID: "ses_a", State: "rewound", By: m.clientID},
	} {
		if note(n); !strings.Contains(screen(m), "second word") || strings.Contains(screen(m), told) {
			t.Fatalf("%+v:\n%s", n, screen(m))
		}
	}

	// Not in the middle of a turn, but after it.
	m.running = true
	m.input.SetValue("half a thought")
	m.handleNote(client.Notification{Type: "session.changed", SessionID: "ses_a", State: "rewound"})
	still, _ := m.Update(notifyDebounceMsg{}) // what it asks for while a turn runs repeats itself: not run here
	if m = still.(model); !m.aside.wentBack || !strings.Contains(screen(m), "second word") {
		t.Fatalf("while a turn runs:\n%s", screen(m))
	}
	m.running = false
	note(client.Notification{SessionID: "ses_a"})
	if out := screen(m); strings.Contains(out, "second word") || !strings.Contains(out, "first") || strings.Count(out, told) != 1 {
		t.Errorf("after it went back:\n%s", out)
	}
	if m.input.Value() != "half a thought" {
		t.Errorf("the input line: %q", m.input.Value())
	}
	if len(s.posts) > 0 {
		t.Errorf("it went back itself: %+v", s.posts)
	}

	// Again, and no news follow the turn that ran meanwhile: the slow look finds
	// it. The list to go back with and a wait for a limit are gone with it.
	s.entries = nil
	m.aside.wentBack, m.rewindPanel, m.aside.limits.wait, m.notes = true, &rewindSheet{}, &limitWait{}, &client.NotificationStream{}
	next, cmd := m.Update(inboxTickMsg{})
	m = next.(model)
	next, _ = m.Update(among[wentBackMsg](t, cmd)) // the next ticks are among them, too
	m = next.(model)
	m.notes = nil
	if out := screen(m); strings.Contains(out, "first") || strings.Count(out, told) != 1 {
		t.Errorf("before its first message:\n%s", out)
	}
	if m.rewindPanel != nil || m.aside.limits.wait != nil {
		t.Error("the list of messages, or the wait for a limit, is still there")
	}

	// Another conversation is open when the answer comes.
	m.drawWentBack(wentBackMsg{session: "ses_b"})
	if out := screen(m); strings.Count(out, told) != 1 {
		t.Errorf("another conversation's:\n%s", out)
	}
}

// among is the message of type T that cmd brings, with whatever else it does.
func among[T tea.Msg](t *testing.T, cmd tea.Cmd) T {
	t.Helper()
	found := make(chan T, 1)
	var run func(tea.Cmd)
	run = func(c tea.Cmd) {
		if c == nil {
			return
		}
		switch msg := c().(type) {
		case tea.BatchMsg:
			for _, c := range msg {
				go run(c)
			}
		case T:
			found <- msg
		}
	}
	go run(cmd)
	select {
	case msg := <-found:
		return msg
	case <-time.After(20 * time.Second):
		t.Fatal("it did not come")
		panic("unreachable")
	}
}
