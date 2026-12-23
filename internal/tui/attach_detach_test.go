package tui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// An attached session (onlybash attach, or -c on a background session) is
// detached by ctrl+c twice: the server task is never cancelled.
func TestAttachedCtrlCDetachesWithoutCancelling(t *testing.T) {
	var mu sync.Mutex
	var cancelled []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/cancel") {
			mu.Lock()
			cancelled = append(cancelled, r.URL.Path)
			mu.Unlock()
		}
		_, _ = io.WriteString(w, `{}`)
	}))
	defer srv.Close()

	o := plainOpts()
	o.Attached = true
	o.Client = client.New(srv.URL)
	m := newModel(o)
	m.running, m.taskID = true, "tsk_bg"

	mm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	m = mm.(model)
	if !m.running || !m.detachArmed {
		t.Fatalf("first ctrl+c must arm a detach, not stop the turn (running %v)", m.running)
	}
	if v := stripANSI(m.View()); !strings.Contains(v, "Press Ctrl-C again to detach") {
		t.Fatalf("detach hint missing:\n%s", v)
	}
	_ = cmd
	mm, cmd = m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	m = mm.(model)
	if cmd == nil {
		t.Fatal("second ctrl+c did not quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("second ctrl+c did not quit")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(cancelled) != 0 {
		t.Fatalf("detaching cancelled the server task: %v", cancelled)
	}
}

// In a non-attached conversation ctrl+c still stops the turn (P84).
func TestCtrlCStillInterruptsOwnTurn(t *testing.T) {
	m := newModel(plainOpts())
	m.running, m.taskID = true, "tsk_own"
	mm, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if mm.(model).running {
		t.Fatal("ctrl+c did not stop the conversation's own turn")
	}
}

// /background acts at once during a turn: it is how to leave a running
// session without stopping it.
func TestBackgroundIsImmediateDuringTurn(t *testing.T) {
	if !immediateCommand("/background") || !immediateCommand("/bg") {
		t.Fatal("/background must run at once during a turn, not wait in the queue")
	}
}

// Enter on the slash menu fills "/<command> " and never runs the command.
func TestSlashMenuEnterFillsCommandAndSpace(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m = typeText(t, m, "/export")
	before := len(m.history)
	if !m.menuOpen {
		t.Fatal("slash menu not open")
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if got := m.input.Value(); got != "/export " {
		t.Fatalf("input %q, want %q", got, "/export ")
	}
	if m.menuOpen || len(m.history) != before || m.info != nil || m.picker != nil {
		t.Fatal("Enter ran /export instead of completing it")
	}
	// A partial name completes to the highlighted command with its space.
	m = newModel(plainOpts())
	m.width, m.height = 100, 40
	m = typeText(t, m, "/expo")
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if got := m.input.Value(); got != "/export " {
		t.Fatalf("partial: input %q, want %q", got, "/export ")
	}
}

// A session opened from the hub shows and keeps its own permission mode;
// leaving it restores the main conversation's.
func TestViewedSessionKeepsItsPermissionMode(t *testing.T) {
	m := newModel(plainOpts())
	m.opts.AllowBypass = true
	m.opts.Permission = core.PermAuto
	e := subagentEntry{TaskID: "tsk_v", SessionID: "ses_v", AgentID: "agt"}
	_ = m.viewAgent(e)
	mm, _ := m.Update(viewPermissionMsg{sessionID: "ses_v", mode: core.PermBypass, gen: m.permGen})
	m = mm.(model)
	if m.opts.Permission != core.PermBypass {
		t.Fatalf("viewed session shows %q, want bypassPermissions", m.opts.Permission)
	}
	if exec := m.opts.turnExecution(); exec.PermissionMode != core.PermBypass {
		t.Fatalf("follow-ups would run with %q", exec.PermissionMode)
	}
	m.viewMain()
	if m.opts.Permission != core.PermAuto {
		t.Fatalf("main conversation's mode not restored: %q", m.opts.Permission)
	}
	// Bypass disabled by settings is never adopted.
	m.opts.AllowBypass = false
	_ = m.viewAgent(e)
	m.applyViewPermission(viewPermissionMsg{sessionID: "ses_v", mode: core.PermBypass, gen: m.permGen})
	if m.opts.Permission != core.PermManual {
		t.Fatalf("bypass, disabled by the settings, shows as %q, want manual", m.opts.Permission)
	}
}
