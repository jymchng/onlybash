package tui

import (
	"strings"
	"testing"
)

// What TestEverySlashCommandOpens in test/e2e found (card #522).

func TestReloadedPluginsAreCounted(t *testing.T) {
	got := pluginChanges(nil, map[string]seenPlugin{"a@x": {on: true}, "b@x": {}}, nil)
	if got != "Reloaded: 2 plugins, 1 on. Changes count from the next prompt." {
		t.Errorf("%q", got)
	}
}

func TestTerminalSetupKeepsItsLines(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "")
	t.Setenv("LC_TERMINAL", "")
	t.Setenv("TMUX", "x")
	m := newModel(plainOpts())
	m.terminalSetup()
	if got := stripANSI(strings.Join(m.history, "")); strings.Contains(got, `\n`) || !strings.Contains(got, "\n       set -s extended-keys on\n") {
		t.Errorf("%s", got)
	}
}
