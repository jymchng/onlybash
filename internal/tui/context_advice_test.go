package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/skills"
)

func TestContextAdvice(t *testing.T) {
	entries := []map[string]any{
		{"role": "assistant", "tool_calls": []any{map[string]any{"id": "a", "name": "bash", "arguments": `{"command":"npm test"}`}, map[string]any{"id": "b", "name": "bash", "arguments": `{"command":"ls"}`}}},
		{"role": "tool", "tool_call_id": "b", "content": "x"},
		{"role": "tool", "tool_call_id": "a", "content": strings.Repeat("word ", 16_000)},
	}
	results := toolResultParts(entries)
	if len(results) != 2 || results[0] != (contextPart{"bash(npm test)", 20_000}) {
		t.Fatalf("%+v", results)
	}
	f := contextFacts{files: []contextPart{{"/p/AGENTS.md", 12_000}}, servers: []contextPart{{"github", 40}}, results: results, mcp: 15_000}
	out := f.text(170_000, 200_000, false)
	for _, w := range []string{"Little room is left", "bash(npm test) takes 20", "AGENTS.md takes 12", "github", "on-demand", "/context all"} {
		if !strings.Contains(out, w) {
			t.Errorf("no %q in\n%s", w, out)
		}
	}
	if small := f.text(20_000, 1_000_000, false); strings.Contains(small, "What would help") {
		t.Errorf("advice about small parts:\n%s", small)
	}
	all := f.text(20_000, 1_000_000, true)
	for _, w := range []string{"Instruction files\n/p/AGENTS.md · 12", "github · 40 tools", "bash(ls) · 1 tokens"} {
		if !strings.Contains(all, w) {
			t.Errorf("no %q in\n%s", w, all)
		}
	}
}

func TestShellLine(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for text, want := range map[string]bool{
		"show the branch and the cost": false, "Show the model's name, please": false, "make it green": false, "model: name & cost": false,
		"echo hi": true, "~/bin/line.sh": true, "$HOME/x": true, `"my line" -x`: true, "FOO=1 x": true,
	} {
		if got := shellLine(text); got != want {
			t.Errorf("%q: %t", text, got)
		}
	}
}

// Words go to the agent, and what it wrote counts after its turn.
func TestStatusLineInWords(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("HOME", home)
	m := newModel(plainOpts())
	m.width = 100
	m.statusLineCommand("show the branch and the cost")
	if !m.running || !m.statusAsked || !strings.Contains(stripANSI(strings.Join(m.history, "")), "/statusline show the branch and the cost") {
		t.Fatalf("not asked: %v", m.history)
	}
	if m.applyAskedStatus() != nil || !m.statusAsked {
		t.Fatal("nothing was written yet")
	}
	if err := saveStatusLine("echo hi"); err != nil {
		t.Fatal(err)
	}
	if m.applyAskedStatus() == nil || m.statusAsked || m.opts.StatusLine.Command != "echo hi" {
		t.Fatalf("not taken: %+v", m.opts.StatusLine)
	}
	m.running = false
	m.statusLineCommand("delete it")
	if st, _ := config.LoadSettings(); st.StatusLine != nil || m.opts.StatusLine.Command != "" {
		t.Fatal("not removed")
	}
	// The terminal's own commands stand once in the menu.
	if hasCommand(skillCommands(skills.WithBundled(nil, nil)), "/statusline") || hasCommand(skillCommands(skills.WithBundled(nil, nil)), "/doctor") {
		t.Error("offered twice")
	}
}

func TestNotesOverLimit(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("HOME", home)
	dir := t.TempDir()
	_, notes, err := config.ProjectMemory(dir)
	if err != nil || notes == nil {
		t.Fatal(err)
	}
	path := notes.File().Path()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	for text, over := range map[string]bool{
		strings.Repeat("a", memory.MaxNotesBytes): false, strings.Repeat("a", memory.MaxNotesBytes+2000): true,
		strings.Repeat("a\n", memory.MaxNotesLines): false, strings.Repeat("a\n", memory.MaxNotesLines+1): true,
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := NotesOverLimit(dir); (got != "") != over {
			t.Errorf("%d bytes: %q", len(text), got)
		}
	}
}
