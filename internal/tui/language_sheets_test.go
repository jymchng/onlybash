package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/changelog"
	"github.com/jymchng/onlybash/internal/i18n"
)

func TestGermanDiff(t *testing.T) {
	inGerman(t)
	m := newModel(plainOpts())
	m.height = 30
	files := []diffFile{{path: "a.go", add: 1}, {path: "b.bin", state: "new, binary"}, {path: "a_test.go", add: 3}, {path: "c.go", was: "d.go"}}
	turns := []diffTurn{{task: "tsk_1", text: "one"}}
	for name, d := range map[string]*diffPanel{
		"this conversation": {turn: -1, base: diffSession, files: files, turns: turns, repos: []string{"/shop", "/api"}, cut: true},
		"a branch":          {turn: -1, base: diffBranch, files: files, noise: true, sel: 1}, "no commit": {turn: -1, base: diffUncommitted},
		"a turn": {base: diffSession, files: files, turns: turns}, "loading": {turn: -1, loading: true}, "sources": {turn: -1, turns: turns, focus: diffOnSource},
		"a file": {turn: -1, files: files, sel: 1, focus: diffOnFile}, "ask": {turn: -1, files: files, sel: 1, focus: diffOnAsk},
	} {
		m.diff = d
		for _, width := range []int{60, 100} {
			m.width = width
			fitsAsEnglish(t, name, width, func() string { return m.renderDiffPanel(width) })
		}
	}
	// The panel shows a sentence by itself, and any other note in its title.
	d := &diffPanel{turn: -1, note: i18n.T("Not known: ") + "no snapshot"}
	m.diff = d
	if got := m.diffInstead(d); got != "Nicht bekannt: no snapshot" {
		t.Errorf("%q", got)
	}
}

func TestGermanSheets(t *testing.T) {
	inGerman(t)
	m := newModel(plainOpts())
	m.height = 40
	show := func(name string, draw func(int) string) {
		t.Helper()
		for _, width := range []int{60, 100} {
			m.width = width
			fitsAsEnglish(t, name, width, func() string { return draw(width) })
		}
	}
	m.autocompact = &autocompactSheet{enabled: true}
	show("/autocompact", m.renderAutocompactSheet)
	m.autocompact = &autocompactSheet{sel: 3, envOverride: true}
	show("/autocompact, off", m.renderAutocompactSheet)

	m.info = &infoSheet{tabs: []string{"Effort"}, effort: &effortSlider{levels: []string{"low", "medium", "high", "xhigh", "max"}, takenAs: []string{"low", "medium", "high", "xhigh", "max"}, sel: 2, withUltracode: true, own: &effortOwn{}}}
	show("/effort", m.renderInfoSheet)
	for _, v := range []*sandboxView{{dirs: []string{t.TempDir()}}, {dirs: []string{t.TempDir()}, missing: i18n.T("there is no sandbox on this computer: ") + "no bwrap", closed: "x"}} {
		m.info = &infoSheet{tabs: []string{"Sandbox"}, sandbox: v}
		show("/sandbox", m.renderInfoSheet)
	}
	if v := stripANSI(m.renderInfoSheet(100)); !strings.Contains(v, "  Auf diesem Rechner gibt es keine Sandbox: no bwrap") {
		t.Errorf("%s", v)
	}
	m.info = &infoSheet{tabs: []string{"Copy"}, copy: &copyView{items: []copyItem{{name: "go", text: "a\nb"}}}}
	show("/copy", m.renderInfoSheet)
	m.info = &infoSheet{tabs: []string{"Changelog"}, log: &changelogView{query: "nothing has this"}}
	show("/changelog", m.renderInfoSheet)
	for _, n := range []int{1, 2} {
		r := changelog.Release{}
		for _, name := range []string{"Added", "Fixed", "Security", "Changed"} {
			r.Sections = append(r.Sections, changelog.Section{Name: name, Items: make([]string, n)})
		}
		if got := releaseSummary(r); got != map[int]string{1: "1 Neuerung, 1 Korrektur, 1 Korrektur zur Sicherheit, 1 andere Änderung", 2: "2 Neuerungen, 2 Korrekturen, 2 Korrekturen zur Sicherheit, 2 andere Änderungen"}[n] {
			t.Errorf("%q", got)
		}
	}
	m.aside.asked = []*sideExchange{{question: "Why?", answer: "So."}, {question: "And now?"}}
	for at := range m.aside.asked {
		m.openSide()
		m.aside.at = at
		show("/btw", m.renderInfoSheet)
	}
	m.info = nil
	m.switchAsk = &switchAsk{title: i18n.T("Each model has a cache of its own"), keep: "x"}
	show("a dearer model", m.renderSwitchAsk)
	for _, tr := range []*transcriptView{{loaded: true}, {loaded: true, help: true}, {loading: true}, {printed: true}, {problem: "x"}} {
		m.transcript = tr
		show("ctrl+o", m.renderTranscriptBar)
	}
}

func TestGermanThemes(t *testing.T) {
	inGerman(t)
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	m := newModel(plainOpts())
	m.height = 50
	draw := func(width int) func() string {
		return func() string {
			edit := m.themes
			if edit.edit == nil { // the rows are made when it is opened
				edit = m.themeList()
				edit.addNew()
			}
			m.themes = edit
			return m.renderThemePicker(width)
		}
	}
	m.themes = m.themeList()
	for _, width := range []int{60, 100} {
		m.width = width
		m.themes.edit = nil
		fitsAsEnglish(t, "/theme", width, draw(width))
		for name, e := range map[string]*themeEditor{"a name": {naming: true}, "colours": {slug: "x", file: map[string]any{}}, "a colour": {slug: "x", file: map[string]any{}, typing: true, sel: 2}} {
			m.themes.edit = e
			fitsAsEnglish(t, name, width, draw(width))
		}
	}
	if err := m.createTheme(&themeEditor{}); err == nil || errors.Is(err, errNoText) || !strings.Contains(err.Error(), "ein Name braucht") {
		t.Errorf("%v", err)
	}
}
