package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
)

func sheetModel(t *testing.T) model {
	t.Helper()
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("ONLYBASH_AUTOCOMPACT_TOKENS", "")
	m := newModel(plainOpts())
	m.width, m.height = 140, 45
	m.execCommand("/autocompact")
	if m.autocompact == nil {
		t.Fatal("/autocompact did not open the sheet")
	}
	return m
}

func press(t *testing.T, m model, keys ...tea.KeyType) model {
	t.Helper()
	for _, k := range keys {
		mm, _ := m.Update(tea.KeyMsg{Type: k})
		m = mm.(model)
	}
	return m
}

func TestAutocompactSheetLayout(t *testing.T) {
	m := sheetModel(t)
	out := m.renderAutocompactSheet(140)
	for _, want := range []string{
		"Auto-compact window",
		"Current setting for claude-sonnet-5-5: 400k tokens (default)",
		"Window: auto",
		"auto  100k  200k  300k  400k  500k  600k  700k  800k  900k   1m",
		"←/→ to adjust · enter to apply · esc to cancel",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("sheet missing %q:\n%s", want, out)
		}
	}
	// ▲ sits under the second cell of "auto", as in the reference.
	if !strings.Contains(out, "\n  ─▲─") {
		t.Fatalf("marker not under auto:\n%s", out)
	}
	m = press(t, m, tea.KeyRight, tea.KeyRight, tea.KeyRight, tea.KeyRight)
	out = m.renderAutocompactSheet(140)
	if !strings.Contains(out, "Window: 400k tokens") || !strings.Contains(out, "\n  "+strings.Repeat("─", 25)+"▲") {
		t.Fatalf("marker did not move to 400k:\n%s", out)
	}
	// ← stops at auto.
	m = press(t, m, tea.KeyLeft, tea.KeyLeft, tea.KeyLeft, tea.KeyLeft, tea.KeyLeft, tea.KeyLeft)
	if m.autocompact.sel != 0 {
		t.Fatalf("sel %d", m.autocompact.sel)
	}
}

func TestAutocompactSheetApplyAndCancel(t *testing.T) {
	m := sheetModel(t)
	m = press(t, m, tea.KeyRight, tea.KeyRight, tea.KeyRight, tea.KeyEnter)
	if m.autocompact != nil {
		t.Fatal("enter should close the sheet")
	}
	if n := config.AutoCompactWindow("claude-sonnet-5-5"); n != 300_000 {
		t.Fatalf("saved %d", n)
	}
	if h := strings.Join(m.history, ""); !strings.Contains(h, "⎿  Auto-compact window for claude-sonnet-5-5 set to 300k tokens") {
		t.Fatalf("no confirmation:\n%s", h)
	}

	// Reopening starts on the saved stop; esc leaves it unchanged.
	m.execCommand("/autocompact")
	if m.autocompact.sel != 3 {
		t.Fatalf("reopened at %d", m.autocompact.sel)
	}
	m = press(t, m, tea.KeyRight, tea.KeyEsc)
	if config.AutoCompactWindow("claude-sonnet-5-5") != 300_000 {
		t.Fatal("esc changed the setting")
	}
	if h := strings.Join(m.history, ""); !strings.Contains(h, "unchanged: 300k tokens") {
		t.Fatalf("no unchanged notice:\n%s", h)
	}

	// auto removes the saved threshold; applying also turns compaction on.
	if err := config.SetSetting("autoCompact", "false"); err != nil {
		t.Fatal(err)
	}
	m.execCommand("/autocompact")
	if !strings.Contains(m.renderAutocompactSheet(140), "applying a window turns it on") {
		t.Fatal("off state not explained")
	}
	m = press(t, m, tea.KeyHome, tea.KeyEnter)
	if n := config.AutoCompactWindow("claude-sonnet-5-5"); n != config.DefaultAutoCompactTokens {
		t.Fatalf("auto: %d", n)
	}
}
