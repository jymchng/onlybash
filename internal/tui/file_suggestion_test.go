package tui

import (
	"runtime"
	"slices"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// The command of fileSuggestion gives the files after @, in its order; one
// runs at a time.
func TestFileSuggestion(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a POSIX command")
	}
	m := newModel(Options{Workspace: t.TempDir(), FileSuggestion: `cat; echo; echo 'b dir/x.go'; echo a.go; seq 20`})
	m.files = []string{"other.go"}
	typed := func(s string) {
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
		m = next.(model)
	}
	ask := func() tea.Cmd { m.suggest.running, m.suggest.asked = false, false; return m.suggestFiles() }
	typed("@")
	typed("b")
	if !m.suggest.running || m.suggestFiles() != nil {
		t.Fatal("not one command at a time")
	}
	msg := ask()().(suggestedFilesMsg)
	if msg.query != "b" || len(msg.files) != maxSuggested || msg.files[0] != `{"query":"b"}` {
		t.Fatalf("%+v", msg)
	}
	next, _ := m.Update(msg)
	m = next.(model)
	var tokens []string
	for _, r := range m.mentionTargets("@b") {
		tokens = append(tokens, r.Token)
	}
	if !slices.Contains(tokens, `@"b dir/x.go"`) || !slices.Contains(tokens, "@a.go") || slices.Contains(tokens, "@other.go") {
		t.Errorf("%q", tokens)
	}
	if m.suggest.running || m.suggestFiles() != nil {
		t.Error("the same word is asked again")
	}
}
