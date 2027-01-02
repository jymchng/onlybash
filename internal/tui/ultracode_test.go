package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/runtime"
)

func TestKeyword(t *testing.T) {
	for text, want := range map[string]bool{
		"ultracode: audit it": true, "do it, Ultracode": true, "ultracoded": false, "say `ultracode`": false,
		"```\nultracode\n```": false, "`a` ultracode `b`": true, "": false,
	} {
		if hasKeyword(text) != want {
			t.Errorf("%q: %v", text, !want)
		}
	}
	no := false
	ask := func(m model, text string, keys ...tea.KeyMsg) bool {
		m = typeText(t, m, text)
		for _, k := range keys {
			next, _ := m.Update(k)
			m = next.(model)
		}
		if got := m.composedInput(); got != text {
			t.Errorf("the prompt is %q", got)
		}
		md := map[string]string{}
		m.keepKeyword(text)
		m.keywordMetadata("another", md)
		m.keywordMetadata(text, md)
		return md[runtime.WorkflowKeywordKey] == "true"
	}
	altW := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("w"), Alt: true}
	back := tea.KeyMsg{Type: tea.KeyBackspace}
	off := plainOpts()
	off.Screen = &config.Settings{WorkflowKeywordTriggerEnabled: &no}
	if !ask(newModel(plainOpts()), "ultracode x") || ask(newModel(plainOpts()), "ultracode x", altW) || ask(newModel(plainOpts()), "do ultracode", back) || ask(newModel(off), "ultracode x") {
		t.Error("the word, alt+w, backspace or the setting")
	}
}

func TestUltracodeCommand(t *testing.T) {
	m := effortModel(t, "")
	on := func() bool {
		md := map[string]string{}
		m.opts.PutEffort(md)
		return md[runtime.UltracodeKey] == "true"
	}
	if on() {
		t.Fatal("on from the start")
	}
	wantIn(t, effortSaid(&m, "ultracode"), "Ultracode on (this session only)", "Effort stays auto.")
	wantIn(t, effortSaid(&m, "status"), "· Ultracode on", "auto")
	if !on() {
		t.Error("the task does not say it")
	}
	yes := true
	m.opts.Screen = &config.Settings{Ultracode: &yes}
	wantIn(t, effortSaid(&m, "ultracode off"), "Ultracode off. Effort stays auto.")
	if on() {
		t.Error("the setting goes before the command")
	}
	m.opts.Ultracode = nil
	if !on() {
		t.Error("the setting does nothing")
	}
	m.opts.Screen.DisableWorkflows = &yes
	wantIn(t, effortSaid(&m, "ultracode on"), "switched off")
	if on() {
		t.Error("on without workflows")
	}
}

func TestUltracodeInTheFooter(t *testing.T) {
	for _, shells := range []int{0, 1} {
		wantIn(t, footerStatusText(footerState{Ultracode: true, Shells: shells, Workflows: shells}), " · ultracode · ")
	}
}
