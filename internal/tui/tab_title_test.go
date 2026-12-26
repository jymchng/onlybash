package tui

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
)

// The tab shows the conversation and what it does, and is written only when
// that changes.
func TestTabTitle(t *testing.T) {
	no := false
	m := newModel(Options{Out: &bytes.Buffer{}, Screen: &config.Settings{}})
	m.tab = newTabTitle()
	shows := func(want string) {
		t.Helper()
		got := ""
		if cmd := m.showTitle(); cmd != nil {
			got = fmt.Sprint(cmd())
		}
		if got != want {
			t.Errorf("the title %q, want %q", got, want)
		}
	}
	shows("onlybash")
	m.sessionID, m.running = "ses_1", true
	shows("● onlybash")
	m.titled("Login \x1b]0;x\abutton bug", true)
	shows(`● Login \u001b]0;x\u0007button bug`)
	m.titled("Login button bug", true)
	shows("● Login button bug")
	shows("") // no change, nothing is sent
	m.question = &questionSheet{}
	shows("? Login button bug")
	m.question, m.running = nil, false
	shows("✓ Login button bug")

	m.renameCommand("mine")
	shows("✓ mine")
	m.titled("Generated later", true)
	shows("")
	m.opts.Screen.TerminalTitleFromRename = &no
	shows("✓ Login button bug")
	m.sessionID = "ses_2" // a name of a conversation without a generated title
	shows("✓ onlybash")
	m.conv++
	shows("onlybash")

	md := map[string]string{}
	m.askTitle(shellTurnHead+"<bash-input>ls</bash-input>", md)
	if md[core.MetaTitle] != "" {
		t.Error("a title for a shell command")
	}
	if m.askTitle("fix it", md); md[core.MetaTitle] != "true" {
		t.Error("no title is asked for")
	}
	for _, name := range []string{envvar.DisableTerminalTitle, envvar.DisableTerminalTitleCC} {
		t.Setenv(name, "1")
		m.tab, md = newTabTitle(), map[string]string{}
		m.askTitle("fix it", md)
		if shows(""); len(md) > 0 {
			t.Errorf("%s: %v", name, md)
		}
		t.Setenv(name, "")
	}
}
