package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Notification hooks hear that a sign-in is done, or that it could not be kept.
func TestLoginTellsTheHooks(t *testing.T) {
	for _, kind := range []string{"auth_success", "auth_storage_failure"} {
		with, calls := clearModel(t)
		m, flow := loginModel(t)
		m.opts.Client, m.sessionID = with.opts.Client, "ses_1"
		if kind == "auth_storage_failure" {
			file := filepath.Join(t.TempDir(), "home")
			if err := os.WriteFile(file, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("ONLYBASH_HOME", file) // no folder: nothing can be saved in it
		}
		m, _ = openedLogin(t, m)
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(page(t, flow.PasteURL)), Paste: true})
		m = next.(model)
		next, cmd := m.Update(kEnter)
		m = next.(model)
		for deadline := time.Now().Add(10 * time.Second); m.login.busy && time.Now().Before(deadline); {
			next, cmd = m.Update(m.loginResult(cmd))
			m = next.(model)
		}
		afterwards(cmd)
		if got := strings.Join(hookCalls(calls()), "\n"); !strings.Contains(got, `"kind":"`+kind+`"`) || strings.Count(got, `"kind":"auth_`) != 1 {
			t.Errorf("%s: %q, %s", kind, got, m.login.err)
		}
	}
}
