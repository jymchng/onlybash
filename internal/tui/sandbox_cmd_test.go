package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/sandbox"
)

func TestSandboxCommand(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed.json"))
	t.Chdir(dir)
	m := newModel(plainOpts())
	m.opts.Workspace, m.width, m.height = dir, 100, 40
	var missing error
	m.opts.TrySandbox = func(context.Context) error { return missing }
	run := func(args string) {
		t.Helper()
		if cmd := m.runCommand("/sandbox", args); cmd != nil {
			m.applySandboxReady(cmd().(sandboxReadyMsg))
		}
	}
	said := func() string { return stripANSI(m.history[len(m.history)-1]) }
	now := func() string {
		s, err := config.SandboxSettingIn([]string{dir})
		if err != nil {
			t.Fatal(err)
		}
		return s.ModeName()
	}

	run("")
	if s := stripANSI(m.renderInfoSheet(100)); !strings.Contains(s, "❯ 3. No sandbox ✓") {
		t.Fatalf("%s", s)
	}
	m.handleInfoKey(tea.KeyMsg{Type: tea.KeyUp})
	m.handleInfoKey(tea.KeyMsg{Type: tea.KeyEnter})
	if m.info != nil || now() != "workspace-write" || !strings.Contains(said(), "✓ Sandbox enabled with regular bash permissions") {
		t.Errorf("%s: %s", now(), said())
	}
	if s, _ := config.SandboxSettingIn([]string{dir}); s.AutoAllowed() {
		t.Error("commands would not ask")
	}
	run("off")
	if now() != "off" || !strings.Contains(said(), "Sandbox off for this project") {
		t.Errorf("%s: %s", now(), said())
	}
	// Where there is none it is not turned on, or every command would fail.
	missing = errors.New("bwrap was not found")
	run("on")
	if now() != "off" || !strings.Contains(said(), "did not start just now") || !strings.Contains(said(), "bwrap was not found") {
		t.Errorf("%s: %s", now(), said())
	}
	missing = sandbox.ErrMissing
	run("on")
	if now() != "off" || !strings.Contains(said(), "there is no sandbox on this computer") {
		t.Errorf("%s: %s", now(), said())
	}
	missing = nil
	// The settings' own sandbox stays.
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"sandbox":{"mode":"read-only","autoAllow":false}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	run("off")
	if now() != "read-only" || !strings.Contains(said(), "stays on (read-only)") || !strings.Contains(strings.ReplaceAll(said(), "\n", ""), "settings.json") {
		t.Errorf("%s: %s", now(), said())
	}
	run("auto-allow")
	if !strings.Contains(said(), "turn auto-allow off") {
		t.Errorf("%s", said())
	}
	run("strict")
	if !strings.Contains(said(), "Usage: /sandbox") {
		t.Errorf("%s", said())
	}
}

// Card #488: /sandbox says that only listed hosts can be reached, and why.
func TestSandboxCommandClosedHosts(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed.json"))
	t.Chdir(dir)
	if err := os.WriteFile(config.ManagedSettingsPath(), []byte(`{"sandbox":{"network":{"allowManagedDomainsOnly":true}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	m := newModel(plainOpts())
	m.opts.Workspace, m.width, m.height = dir, 60, 40
	run := func(args string) { m.applySandboxReady(m.runCommand("/sandbox", args)().(sandboxReadyMsg)) }
	flat := func(s string) string { return strings.Join(strings.Fields(stripANSI(s)), " ") }
	run("")
	if s := flat(m.renderInfoSheet(60)); !strings.Contains(s, "listed hosts only") || !strings.Contains(s, "allowManagedDomainsOnly") {
		t.Errorf("the panel: %s", s)
	}
	m.info = nil
	run("on")
	if s := flat(m.history[len(m.history)-1]); !strings.Contains(s, "listed hosts only") || !strings.Contains(s, "allowManagedDomainsOnly") {
		t.Errorf("the answer: %s", s)
	}
}
