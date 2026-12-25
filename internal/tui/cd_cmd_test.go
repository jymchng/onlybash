package tui

import (
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

func TestCdCommand(t *testing.T) {
	home, old, dir := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed.json"))
	t.Chdir(old)
	trusted, asked := false, 0
	start := func() model {
		m := newModel(plainOpts())
		m.width, m.height, m.sessionID = 100, 40, "ses_1"
		m.opts.Workspace, m.opts.Permission = old, core.PermManual
		m.opts.DisallowedTools, m.opts.AddDirs = []string{"WebFetch"}, []string{home}
		m.opts.AskToMove = func(got string, in io.Reader, _ io.Writer) (bool, func(), error) {
			if got != dir {
				t.Errorf("asked about %s", got)
			}
			asked++
			return trusted, nil, nil
		}
		return m
	}
	said := func(m *model) string {
		return strings.Join(strings.Fields(stripANSI(m.history[len(m.history)-1])), " ")
	}

	// Nothing is sent while the question is open, and a no stays here.
	m := start()
	m.queued = []string{"after the move"}
	if cmd := m.runCommand("/cd", dir); cmd == nil || m.moved != nil || m.canDrainQueue() {
		t.Fatalf("went without an answer, or sent what waits: %+v", m.moved)
	}
	m.applyCd(&cdAnswerMsg{command: "/cd " + dir, dir: dir})
	if m.moved != nil || !m.canDrainQueue() || !strings.Contains(said(&m), "you did not trust") {
		t.Errorf("after a no: %+v %s", m.moved, said(&m))
	}

	// What was typed after a /cd that waits is not for the turn that runs.
	w := start()
	w.queued = []string{"for this turn", "/cd " + dir, "after the move"}
	if got := w.takeSteerable(); len(got) != 1 || got[0].text != "for this turn" || len(w.queued) != 2 {
		t.Errorf("sent %+v, waiting %q", got, w.queued)
	}

	// A yes: the mode, the flags and what waits go along.
	trusted = true
	m.runCommand("/cd", dir)
	e := m.moved
	if e == nil || e.Dir != dir || e.SessionID != "ses_1" || e.Permission != core.PermManual || !reflect.DeepEqual(e.Denied, []string{"WebFetch"}) || !reflect.DeepEqual(e.AddDirs, []string{home}) {
		t.Fatalf("%+v", e)
	}
	e.from = &m
	o := plainOpts()
	o.CameFrom = e
	next := newModel(o)
	if !reflect.DeepEqual(next.queued, []string{"after the move"}) || !strings.Contains(said(&next), "Now in") {
		t.Errorf("%q %s", next.queued, said(&next))
	}

	// Rules for Cd come before any question.
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	refused := func(what string, edit func(*model)) {
		t.Helper()
		m := start()
		edit(&m)
		asked = 0
		m.runCommand("/cd", dir)
		if m.moved != nil || asked > 0 || !strings.Contains(said(&m), "Not moved") {
			t.Errorf("%s: moved %v, asked %d times: %s", what, m.moved != nil, asked, said(&m))
		}
	}
	refused("--disallowedTools", func(m *model) { m.opts.DisallowedTools = []string{"Cd"} })
	refused("not on the list of --allowedTools", func(m *model) { m.opts.AllowedTools = []string{"Cd(./sub/**)"} })
	project := filepath.Join(old, ".onlybash", "settings.json")
	write(project, `{"permissions":{"deny":["Cd"]}}`)
	refused("the project's rule", func(*model) {})
	// A repository's own allow rule does not open what the person's list closes.
	write(project, `{"permissions":{"allow":["Cd"]}}`)
	write(filepath.Join(home, "settings.json"), `{"permissions":{"allow":["Cd(~/no-such-folder/**)"]}}`)
	refused("the repository's allow rule", func(*model) {})
	write(filepath.Join(home, "settings.json"), `{"permissions":`)
	refused("rules that cannot be read", func(*model) {})

	for args, want := range map[string]string{"": "Usage: /cd", ".": "already", "no-such-folder": "There is no folder"} {
		m := start()
		m.runCommand("/cd", args)
		if m.moved != nil || !strings.Contains(said(&m), want) {
			t.Errorf("/cd %s: %s", args, said(&m))
		}
	}
	m = start()
	m.opts.RemoteServer = true
	if m.runCommand("/cd", dir); m.moved != nil {
		t.Error("moved on another server")
	}
}
