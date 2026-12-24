package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
)

// teaKeyMsg builds a rune key message for tests.
func teaKeyMsg(r string) tea.KeyMsg { return keyMsg(r) }

func TestFilterSlashEmpty(t *testing.T) {
	t.Parallel()
	if got := filterSlash(""); len(got) != len(slashCommands) {
		t.Fatalf("empty filter should match all: %d", len(got))
	}
}

func TestFilterSlashNarrows(t *testing.T) {
	t.Parallel()
	got := filterSlash("/cl")
	for _, c := range got {
		if !strings.Contains(c.Name, "cl") {
			t.Fatalf("bad match %q", c.Name)
		}
	}
	if len(got) == 0 {
		t.Fatal("expected matches for /cl")
	}
}

func TestFilterSlashNoMatch(t *testing.T) {
	t.Parallel()
	if got := filterSlash("/zzz"); len(got) != 0 {
		t.Fatalf("expected no matches, got %d", len(got))
	}
}

func TestSlashMenuRendersCursor(t *testing.T) {
	t.Parallel()
	st := newStyles(true)
	got := slashMenu("/c", 0, 80, st, "")
	if !strings.Contains(got, "❯") {
		t.Fatalf("menu missing cursor:\n%s", got)
	}
	if !strings.Contains(got, "/clear") && !strings.Contains(got, "/help") {
		t.Fatalf("menu missing commands:\n%s", got)
	}
}

func TestSlashMenuSelectedMoves(t *testing.T) {
	t.Parallel()
	st := newStyles(true)
	got := slashMenu("", 1, 80, st, "")
	lines := strings.Split(strings.TrimRight(got, "\n"), "\n")
	if len(lines) < 2 {
		t.Fatalf("menu too short:\n%s", got)
	}
	if !strings.Contains(lines[1], "❯") {
		t.Fatalf("row 1 should carry the cursor:\n%s", got)
	}
	if strings.Contains(lines[0], "❯") {
		t.Fatalf("row 0 should not carry the cursor:\n%s", got)
	}
}

func TestSelectedSlash(t *testing.T) {
	t.Parallel()
	cmd, ok := selectedSlash("/he", 0)
	if !ok || cmd.Name != "/help" {
		t.Fatalf("got %v ok=%v", cmd, ok)
	}
	if _, ok := selectedSlash("/zzz", 0); ok {
		t.Fatal("no-match selection should fail")
	}
}

func TestMenuOpenOnSlash(t *testing.T) {
	m := newModel(plainOpts())
	mm, _ := m.Update(teaKeyMsg("/"))
	m2 := mm.(model)
	if !m2.menuOpen {
		t.Fatal("menu did not open on /")
	}
	// Typing more after "/" keeps it open while the text still starts with /.
	m2.input.SetValue("/h")
	mm, _ = m2.Update(teaKeyMsg("x"))
	m3 := mm.(model)
	if !m3.menuOpen {
		t.Fatal("menu should stay open while input starts with /")
	}
	// Removing the slash closes it.
	m3.input.SetValue("hello")
	mm, _ = m3.Update(teaKeyMsg("x"))
	m4 := mm.(model)
	if m4.menuOpen {
		t.Fatal("menu should close when input no longer starts with /")
	}
}

func TestMenuNavigateAndSelect(t *testing.T) {
	m := newModel(plainOpts())
	mm, _ := m.Update(teaKeyMsg("/"))
	m1 := mm.(model)
	mm, _ = m1.Update(teaKeyMsg("down"))
	m2 := mm.(model)
	if m2.menuSel != 1 {
		t.Fatalf("menuSel %d", m2.menuSel)
	}
	// esc closes without executing.
	mm, _ = m2.Update(teaKeyMsg("esc"))
	m3 := mm.(model)
	if m3.menuOpen {
		t.Fatal("esc did not close the menu")
	}
}

func TestExecClearCommand(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 100, 30
	m.history = append(m.history, "garbage")
	m.execCommand("/clear")
	joined := strings.Join(m.history, "")
	if strings.Contains(joined, "garbage") {
		t.Fatalf("clear did not reset history:\\n%s", joined)
	}
	if !strings.Contains(joined, headerMarker) || !strings.Contains(m.View(), "OnlyBash") {
		t.Fatalf("clear should restore the header:\\n%s", m.View())
	}
}

func TestParseSlashLine(t *testing.T) {
	if name, args, ok := parseSlashLine("  /compact focus on the API "); !ok || name != "/compact" || args != "focus on the API" {
		t.Fatalf("got %q %q %v", name, args, ok)
	}
	if _, _, ok := parseSlashLine("/usr/bin is a path"); ok {
		t.Fatal("unknown command should go to the model")
	}
	if _, _, ok := parseSlashLine("hello /compact"); ok {
		t.Fatal("only a leading command counts")
	}
}

func TestAutocompactCommand(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("ONLYBASH_AUTOCOMPACT_TOKENS", "")
	m := newModel(plainOpts())
	m.execCommandArgs("/autocompact", "off")
	if config.AutoCompactThreshold() != 0 {
		t.Fatal("off did not disable auto-compaction")
	}
	m.execCommandArgs("/autocompact", "on")
	if config.AutoCompactThreshold() != config.DefaultAutoCompactTokens {
		t.Fatalf("on: %d", config.AutoCompactThreshold())
	}
	m.execCommandArgs("/autocompact", "300k")
	if config.AutoCompactThreshold() != 300_000 {
		t.Fatalf("threshold: %d", config.AutoCompactThreshold())
	}
	if !strings.Contains(strings.Join(m.history, ""), "auto-compact on at 300") {
		t.Fatalf("no confirmation:\n%s", strings.Join(m.history, ""))
	}
	m.execCommandArgs("/autocompact", "bogus")
	if !strings.Contains(strings.Join(m.history, ""), "usage: /autocompact") {
		t.Fatal("bad argument not reported")
	}
}

func TestCompactNeedsSession(t *testing.T) {
	m := newModel(plainOpts())
	if cmd := m.execCommand("/compact"); cmd != nil {
		t.Fatal("compact without a session should not call the server")
	}
	if !strings.Contains(strings.Join(m.history, ""), "nothing to compact yet") {
		t.Fatal("missing notice")
	}
}

func TestDisableSlashCommands(t *testing.T) {
	o := plainOpts()
	o.DisableSlashCommands = true
	m := newModel(o)
	mm, _ := m.Update(teaKeyMsg("/"))
	if mm.(model).menuOpen {
		t.Fatal("menu opened with slash commands disabled")
	}
	m2 := mm.(model)
	if _, _, ok := m2.slashLine("/compact focus"); ok {
		t.Fatal("/compact parsed as a command")
	}
	if md := taskMetadata(&o); md["disable_skills"] != "true" {
		t.Fatalf("metadata %v", md)
	}
}

// /model's menu description names the conversation's current model, as in
// Claude Code's "Switch model (currently …)"; with none known it does not.
func TestSlashMenuShowsCurrentModel(t *testing.T) {
	t.Parallel()
	st := newStyles(true)
	got := slashMenu("/model", 0, 120, st, "gpt-6-luna")
	if !strings.Contains(got, "(currently gpt-6-luna)") {
		t.Fatalf("current model missing from the menu:\n%s", got)
	}
	if got := slashMenu("/model", 0, 120, st, ""); strings.Contains(got, "currently") {
		t.Fatalf("no model known, but the menu says otherwise:\n%s", got)
	}
}

// The description follows the conversation on screen.
func TestCurrentModelName(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.opts.Model = "launch-model"
	if got := m.currentModelName(); got != "launch-model" {
		t.Fatalf("launch model %q", got)
	}
	m.viewKey = "agent-1"
	m.viewEntry = &subagentEntry{SessionID: "ses_1", Model: "viewed-model"}
	if got := m.currentModelName(); got != "viewed-model" {
		t.Fatalf("viewed model %q", got)
	}
}
