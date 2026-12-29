package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
)

// The setting, the variable and Alt+T, and what the daemon is told.
func TestThinkingSetting(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed.json"))
	t.Setenv("MAX_THINKING_TOKENS", "")
	settings := filepath.Join(home, "settings.json")
	if err := os.WriteFile(settings, []byte(`{"provider":"p","providers":{"p":{"api":"anthropic","baseUrl":"http://127.0.0.1:1"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	effort, err := config.LoadEffort(nil)
	if err != nil {
		t.Fatal(err)
	}
	opts := plainOpts()
	opts.Provider, opts.Model, opts.SavedEffort = "p", "claude-opus-5-0", effort
	m := newModel(opts)
	m.provider = "p"
	m.width, m.height = 100, 40
	press := func() string {
		m.openInfo("Config")
		m.renderInfoSheet(100)
		pressInfo(&m, "thinking", "enter")
		return stripANSI(m.renderInfoSheet(100))
	}
	saved := func() string { data, _ := os.ReadFile(settings); return string(data) }

	if v := press(); !strings.Contains(saved(), `"alwaysThinkingEnabled": false`) || !m.opts.NoThinking || !strings.Contains(v, "Thinking mode") {
		t.Fatalf("off is not saved: %s\n%s", saved(), v)
	}
	if md := TaskMetadata(&m.opts); md["thinking"] != "off" {
		t.Errorf("sent %q", md["thinking"])
	}
	m.info = nil
	if m = pressAll(t, m, "alt+t"); m.opts.NoThinking || TaskMetadata(&m.opts)["thinking"] != "on" || !strings.Contains(saved(), `"alwaysThinkingEnabled": false`) {
		t.Errorf("alt+t is for this session, and says so to the daemon: %q", TaskMetadata(&m.opts)["thinking"])
	}

	t.Setenv("MAX_THINKING_TOKENS", "0")
	if v := press(); !strings.Contains(v, "MAX_THINKING_TOKENS is set") {
		t.Errorf("the variable counts more:\n%s", v)
	}

	m.opts.Model = "claude-opus-5-5"
	was := saved()
	if v := press(); !strings.Contains(v, "Thinking can't be turned off for this model") || saved() != was {
		t.Errorf("a model that always thinks:\n%s", v)
	}
}

func TestWorkflowsRow(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed.json"))
	t.Setenv("ONLYBASH_DISABLE_WORKFLOWS", "")
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m.openInfo("Config")
	m.renderInfoSheet(100)
	pressInfo(&m, "dynamic", "enter")
	if data, _ := os.ReadFile(filepath.Join(home, "settings.json")); !strings.Contains(string(data), `"enableWorkflows": false`) {
		t.Errorf("saved %s", data)
	}
	m.info = nil
	wantIn(t, effortSaid(&m, "ultracode on"), "switched off")
}
