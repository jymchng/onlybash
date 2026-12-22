package tui

import (
	"os"
	"path/filepath"
	"testing"
)

// PRD-051 S51-5: the edited text replaces the input; a failed or empty
// edit keeps it.
func TestApplyExternalEdit(t *testing.T) {
	m := newModel(plainOpts())
	m.setComposed("first line")
	m.applyExternalEdit(externalEditorMsg{text: "first line\nadded by editor"})
	if got := m.input.Value(); got != "first line\nadded by editor" && got != "added by editor" {
		t.Fatalf("input %q", got)
	}
	if lines := m.inputLines(); len(lines) != 2 || lines[1] != "added by editor" {
		t.Fatalf("lines %q", lines)
	}
	m.applyExternalEdit(externalEditorMsg{text: "  "})
	if lines := m.inputLines(); len(lines) != 2 {
		t.Fatalf("empty edit changed input: %q", lines)
	}
}

func TestEditorCommand(t *testing.T) {
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "code --wait")
	if got := editorCommand(); len(got) != 2 || got[0] != "code" {
		t.Fatalf("%q", got)
	}
	t.Setenv("VISUAL", "nano")
	if got := editorCommand(); got[0] != "nano" {
		t.Fatalf("%q", got)
	}
	_ = os.Remove(filepath.Join(t.TempDir(), "x"))
}
