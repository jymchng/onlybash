package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/memory"
)

func TestMemoryPanelListsImports(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "settings.json"))
	opts := plainOpts()
	opts.Workspace = t.TempDir()
	for name, text := range map[string]string{"CLAUDE.md": "@rules.md @docs/gone.md", "rules.md": "rule"} {
		if err := os.WriteFile(filepath.Join(opts.Workspace, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	m := newModel(opts)
	m.width, m.height = 160, 40
	m.execCommand("/memory")
	view := stripANSI(m.View())
	for _, want := range []string{"Import · rules.md\n    from CLAUDE.md · ", "Import · gone.md\n    not loaded: missing · from CLAUDE.md · "} {
		if !strings.Contains(strings.ReplaceAll(view, " \n", "\n"), want) && !strings.Contains(squeeze(view), squeeze(want)) {
			t.Errorf("missing %q in\n%s", want, view)
		}
	}
}

func TestImportsEvent(t *testing.T) {
	data := map[string]any{"files": []any{
		map[string]any{"named": "in.md", "from": "/p/CLAUDE.md", "tokens": 12.0},
		map[string]any{"named": "gone.md", "from": "/p/CLAUDE.md", "not_loaded": memory.ImportMissing},
		map[string]any{"named": "~/x\x1b[2J.md", "from": "/p/CLAUDE.md", "not_loaded": memory.ImportOutside},
	}}
	got := ImportsLeftOut(data)
	if strings.Contains(got, "in.md") || strings.Contains(got, "gone.md") || strings.Contains(got, "\x1b") ||
		!strings.Contains(got, "/p/CLAUDE.md (outside this folder") || !strings.Contains(got, "onlybash trust") {
		t.Errorf("stderr: %q", got)
	}
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	mm, _ := m.handleEvent(&core.Event{Type: "instructions.imports", Data: data})
	m = mm.(model)
	m.ctxUsed = 100
	m.contextCommand()
	if h := stripANSI(strings.Join(m.history, "")); !strings.Contains(h, "@in.md in CLAUDE.md · 12 tokens") || !strings.Contains(h, "@gone.md in CLAUDE.md · not loaded: missing") {
		t.Errorf("/context:\n%s", h)
	}
}

// Card #279: instructions that do not reach the model are said once, and in
// /memory and /status.
func TestCutInstructionsAreSaid(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ONLYBASH_AUTOCOMPACT_TOKENS", "400000")
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "settings.json"))
	opts := plainOpts()
	opts.Workspace = t.TempDir()
	for name, n := range map[string]int{"AGENTS.md": 45_000, "CLAUDE.md": 250_000, "ONLYBASH.md": 50_000} {
		if err := os.WriteFile(filepath.Join(opts.Workspace, name), []byte(strings.Repeat("x", n)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	m := newModel(opts)
	m.width, m.height = 160, 60
	m.openInfo("Status")
	status := squeeze(stripANSI(strings.Join(m.statusTab(), "\n")))
	m.info = nil
	m.execCommand("/memory")
	panel := squeeze(stripANSI(m.View()))
	for _, want := range []string{"large: 50000 characters", "only the first 1", "of 250 kB loaded", "not loaded (45 kB): no room left"} {
		if !strings.Contains(status, squeeze(want)) {
			t.Errorf("/status lacks %q:\n%s", want, status)
		}
		if !strings.Contains(panel, squeeze(want)) {
			t.Errorf("/memory lacks %q:\n%s", want, panel)
		}
	}

	ev := &core.Event{Type: "instructions.cut", Data: map[string]any{"files": []any{
		map[string]any{"path": "/p/CLAUDE.md", "bytes": 250000.0, "loaded_bytes": 149000.0},
		map[string]any{"path": "/p/A\x1b[2J.md", "bytes": 45000.0, "not_loaded": "no room"},
	}}}
	m = newModel(opts)
	for range 2 {
		mm, _ := m.handleEvent(ev)
		m = mm.(model)
	}
	h := stripANSI(strings.Join(m.history, ""))
	if strings.Count(h, "/p/CLAUDE.md: only the first 149 kB of 250 kB loaded") != 1 || !strings.Contains(h, "not loaded (45 kB): no room") || strings.Contains(h, "\x1b") || !strings.Contains(h, "/memory") {
		t.Errorf("said:\n%s", h)
	}
}
